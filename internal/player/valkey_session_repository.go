package player

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/valkey-io/valkey-go"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
)

const (
	// DefaultSessionKeyPrefix is the default Valkey key prefix for player sessions.
	DefaultSessionKeyPrefix = "party2:session:"

	// DefaultPlayerSessionsKeyPrefix is the default Valkey key prefix for the player session index.
	DefaultPlayerSessionsKeyPrefix = "party2:player:sessions:"
)

// ValkeySessionOption defines configuration options for ValkeySessionRepository.
type ValkeySessionOption func(*ValkeySessionRepository)

// ValkeySessionRepository stores player sessions in Valkey.
type ValkeySessionRepository struct {
	client        valkey.Client
	sessionPrefix string
	playerPrefix  string
}

// NewValkeySessionRepository creates a session store. It panics if client is nil.
func NewValkeySessionRepository(client valkey.Client, opts ...ValkeySessionOption) *ValkeySessionRepository {
	if client == nil {
		panic("player: Valkey client is required")
	}
	r := &ValkeySessionRepository{
		client:        client,
		sessionPrefix: DefaultSessionKeyPrefix,
		playerPrefix:  DefaultPlayerSessionsKeyPrefix,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

func expiredSessionMembers(b valkey.Builder, playerKey string, now time.Time) valkey.Completed {
	// Unix-second scores still include sessions that expire later in this second.
	return b.Zremrangebyscore().Key(playerKey).Min("-inf").Max(fmt.Sprintf("(%d", now.Unix())).Build()
}

func (r *ValkeySessionRepository) purgeExpiredZSet(ctx context.Context, playerKey string, now time.Time) {
	cmd := expiredSessionMembers(r.client.B(), playerKey, now)
	//lint:ignore error-swallow pruning is opportunistic and session validity uses the token's expiry
	_ = r.client.Do(ctx, cmd).Error()
}

// Save persists a player session with native TTL in Valkey and tracks the session ID in the player's session sorted set.
func (r *ValkeySessionRepository) Save(ctx context.Context, session coreplayer.Session) error {
	if strings.TrimSpace(session.ID) == "" || strings.TrimSpace(session.PlayerID) == "" {
		return coreplayer.ErrInvalidSession
	}

	now := time.Now().UTC()
	ttl := session.ExpiresAt.Sub(now)
	if ttl <= 0 {
		ttl = SessionDuration
	}
	ttlSeconds := max(int64(ttl/time.Second), 1)

	data, err := json.Marshal(session)
	if err != nil {
		return fmt.Errorf("marshal session: %w", err)
	}

	sessionKey := r.sessionKey(session.ID)
	playerKey := r.playerSessionsKey(session.PlayerID)

	err = r.updateSessionIndex(ctx, playerKey, func(client valkey.DedicatedClient) ([]valkey.Completed, error) {
		b := client.B()
		latest, err := client.Do(ctx, b.Zrange().Key(playerKey).Min("0").Max("0").Rev().Withscores().Build()).AsZScores()
		indexTTL := ttlSeconds
		var commands []valkey.Completed
		if err != nil && strings.HasPrefix(err.Error(), "WRONGTYPE") {
			keyType, err := client.Do(ctx, b.Type().Key(playerKey).Build()).ToString()
			if err != nil {
				return nil, fmt.Errorf("read session index type: %w", err)
			}
			if keyType != "set" && keyType != "none" && keyType != "zset" {
				return nil, fmt.Errorf("unexpected session index type %q", keyType)
			}
			if keyType == "set" {
				legacyExpiry, err := client.Do(ctx, b.Expiretime().Key(playerKey).Build()).AsInt64()
				if err != nil {
					return nil, fmt.Errorf("read legacy session index expiry: %w", err)
				}
				if legacyExpiry < 0 {
					legacyExpiry = now.Add(SessionDuration).Unix()
				}
				// Legacy members have no individual scores. Keep them through the old index's lifetime.
				indexTTL = max(indexTTL, legacyExpiry-now.Unix()+1)
				commands = append(commands, b.Zunionstore().Destination(playerKey).Numkeys(1).Key(playerKey).Weights(legacyExpiry).Build())
			}
		} else if err != nil {
			return nil, fmt.Errorf("read session index expiry: %w", err)
		} else if len(latest) > 0 {
			indexTTL = max(indexTTL, int64(latest[0].Score)-now.Unix()+1)
		}
		return append(commands,
			expiredSessionMembers(b, playerKey, now),
			b.Zadd().Key(playerKey).ScoreMember().ScoreMember(float64(session.ExpiresAt.Unix()), session.ID).Build(),
			b.Set().Key(sessionKey).Value(string(data)).ExSeconds(ttlSeconds).Build(),
			b.Expire().Key(playerKey).Seconds(indexTTL).Build(),
		), nil
	})
	if err != nil {
		// A partial or unconfirmed EXEC may have stored an unissued token. Its native TTL removes it.
		return fmt.Errorf("save session to valkey: %w", err)
	}
	return nil
}

// FindByID retrieves a session by its token/ID from Valkey Master.
func (r *ValkeySessionRepository) FindByID(ctx context.Context, id string) (coreplayer.Session, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return coreplayer.Session{}, coreplayer.ErrInvalidSession
	}

	now := time.Now().UTC()

	sessionKey := r.sessionKey(id)
	cmd := r.client.B().Get().Key(sessionKey).Build()
	val, err := r.client.Do(ctx, cmd).ToString()
	if valkey.IsValkeyNil(err) {
		return coreplayer.Session{}, coreplayer.ErrInvalidSession
	}
	if err != nil {
		return coreplayer.Session{}, fmt.Errorf("read session from valkey: %w", err)
	}

	var sess coreplayer.Session
	trimmed := strings.TrimSpace(val)
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal([]byte(trimmed), &sess); err != nil {
			return coreplayer.Session{}, fmt.Errorf("decode session from valkey: %w", err)
		}
	} else {
		// Direct string token -> player_id mapping
		sess = coreplayer.Session{
			ID:        id,
			PlayerID:  trimmed,
			CreatedAt: now,
			ExpiresAt: now.Add(SessionDuration),
		}
	}

	if !sess.Active(now) {
		return coreplayer.Session{}, coreplayer.ErrInvalidSession
	}

	// Lazily purge expired sessions from player's ZSET
	if sess.PlayerID != "" {
		r.purgeExpiredZSet(ctx, r.playerSessionsKey(sess.PlayerID), now)
	}

	return sess, nil
}

// Revoke revokes and removes a session from Valkey Master.
func (r *ValkeySessionRepository) Revoke(ctx context.Context, id string, now time.Time) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return coreplayer.ErrInvalidSession
	}

	sessionKey := r.sessionKey(id)
	cmd := r.client.B().Getdel().Key(sessionKey).Build()
	val, err := r.client.Do(ctx, cmd).ToString()
	if valkey.IsValkeyNil(err) {
		return coreplayer.ErrInvalidSession
	}
	if err != nil {
		return fmt.Errorf("revoke session from valkey: %w", err)
	}

	trimmed := strings.TrimSpace(val)
	var sess coreplayer.Session
	var playerID string
	if strings.HasPrefix(trimmed, "{") {
		if json.Unmarshal([]byte(trimmed), &sess) == nil && sess.PlayerID != "" {
			playerID = sess.PlayerID
		}
	} else if trimmed != "" {
		playerID = trimmed
	}

	if playerID != "" {
		playerKey := r.playerSessionsKey(playerID)
		//lint:ignore error-swallow the credential is already revoked and lazy pruning still removes stale references
		_ = r.client.Do(ctx, r.client.B().Zrem().Key(playerKey).Member(id).Build()).Error()
		r.purgeExpiredZSet(ctx, playerKey, now)
	}

	return nil
}

// DeleteByPlayerID deletes all active sessions associated with the specified player from Valkey Master.
func (r *ValkeySessionRepository) DeleteByPlayerID(ctx context.Context, playerID string) error {
	return r.deleteSessions(ctx, playerID, "")
}

// RevokeOthers deletes every session of the player except keepID.
func (r *ValkeySessionRepository) RevokeOthers(ctx context.Context, playerID, keepID string) error {
	return r.deleteSessions(ctx, playerID, strings.TrimSpace(keepID))
}

func (r *ValkeySessionRepository) deleteSessions(ctx context.Context, playerID, keepID string) error {
	playerID = strings.TrimSpace(playerID)
	if playerID == "" {
		return nil
	}

	playerKey := r.playerSessionsKey(playerID)
	err := r.updateSessionIndex(ctx, playerKey, func(client valkey.DedicatedClient) ([]valkey.Completed, error) {
		b := client.B()
		legacySet := false
		members, err := client.Do(ctx, b.Zrange().Key(playerKey).Min("0").Max("-1").Build()).AsStrSlice()
		if err != nil && strings.HasPrefix(err.Error(), "WRONGTYPE") {
			legacySet = true
			members, err = client.Do(ctx, b.Smembers().Key(playerKey).Build()).AsStrSlice()
		}
		if valkey.IsValkeyNil(err) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read session index: %w", err)
		}
		others := slices.DeleteFunc(slices.Clone(members), func(member string) bool { return member == keepID })
		if len(others) == 0 {
			return nil, nil
		}
		keys := make([]string, 0, len(others)+1)
		for _, member := range others {
			keys = append(keys, r.sessionKey(member))
		}
		if len(others) == len(members) {
			// Delete the index only in the same command that deletes its tokens.
			return []valkey.Completed{b.Del().Key(append(keys, playerKey)...).Build()}, nil
		}
		unindex := b.Zrem().Key(playerKey).Member(others...).Build()
		if legacySet {
			unindex = b.Srem().Key(playerKey).Member(others...).Build()
		}
		return []valkey.Completed{b.Del().Key(keys...).Build(), unindex}, nil
	})
	if err != nil {
		return fmt.Errorf("delete player sessions from valkey: %w", err)
	}
	return nil
}

// updateSessionIndex retries when the player index changes between the read and EXEC.
func (r *ValkeySessionRepository) updateSessionIndex(ctx context.Context, playerKey string, prepare func(valkey.DedicatedClient) ([]valkey.Completed, error)) error {
	return r.client.Dedicated(func(client valkey.DedicatedClient) error {
		b := client.B()
		for range 8 {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := client.Do(ctx, b.Watch().Key(playerKey).Build()).Error(); err != nil {
				client.Close()
				return err
			}
			commands, err := prepare(client)
			if err != nil || len(commands) == 0 {
				if unwatchErr := client.Do(ctx, b.Unwatch().Build()).Error(); unwatchErr != nil {
					client.Close()
				}
				return err
			}
			transaction := append([]valkey.Completed{b.Multi().Build()}, commands...)
			results := client.DoMulti(ctx, append(transaction, b.Exec().Build())...)
			for _, result := range results[:len(results)-1] {
				if err := result.Error(); err != nil {
					client.Close()
					return err
				}
			}
			committed, err := results[len(results)-1].ToArray()
			if valkey.IsValkeyNil(err) {
				continue
			}
			if err != nil {
				client.Close()
				return err
			}
			for _, result := range committed {
				if err := result.Error(); err != nil {
					return err
				}
			}
			return nil
		}
		return fmt.Errorf("session index changed concurrently; retry operation")
	})
}

func (r *ValkeySessionRepository) sessionKey(id string) string {
	return r.sessionPrefix + id
}

func (r *ValkeySessionRepository) playerSessionsKey(playerID string) string {
	return r.playerPrefix + playerID
}
