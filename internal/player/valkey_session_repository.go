package player

import (
	"context"
	"encoding/json"
	"errors"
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

// Save persists a player session and indexes its token in a hash field that expires with it.
func (r *ValkeySessionRepository) Save(ctx context.Context, session coreplayer.Session) error {
	if strings.TrimSpace(session.ID) == "" || strings.TrimSpace(session.PlayerID) == "" {
		return coreplayer.ErrInvalidSession
	}

	ttl := time.Until(session.ExpiresAt)
	if ttl <= 0 {
		ttl = SessionDuration
	}
	ttlSeconds := max(int64(ttl/time.Second), 1)

	data, err := json.Marshal(session)
	if err != nil {
		return fmt.Errorf("marshal session: %w", err)
	}

	// One transaction, so a revocation that reads the index never misses an issued token.
	b := r.client.B()
	results := r.client.DoMulti(ctx,
		b.Multi().Build(),
		b.Set().Key(r.sessionKey(session.ID)).Value(string(data)).ExSeconds(ttlSeconds).Build(),
		b.Hsetex().Key(r.playerSessionsKey(session.PlayerID)).Ex(ttlSeconds).Fields().Numfields(1).FieldValue().FieldValue(session.ID, "1").Build(),
		b.Exec().Build(),
	)
	committed, err := results[len(results)-1].ToArray()
	for _, result := range results[:len(results)-1] {
		err = errors.Join(err, result.Error())
	}
	for _, result := range committed {
		err = errors.Join(err, result.Error())
	}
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

	cmd := r.client.B().Get().Key(r.sessionKey(id)).Build()
	val, err := r.client.Do(ctx, cmd).AsBytes()
	if valkey.IsValkeyNil(err) {
		return coreplayer.Session{}, coreplayer.ErrInvalidSession
	}
	if err != nil {
		return coreplayer.Session{}, fmt.Errorf("read session from valkey: %w", err)
	}

	var sess coreplayer.Session
	if err := json.Unmarshal(val, &sess); err != nil {
		return coreplayer.Session{}, fmt.Errorf("decode session from valkey: %w", err)
	}
	if !sess.Active(time.Now().UTC()) {
		return coreplayer.Session{}, coreplayer.ErrInvalidSession
	}
	return sess, nil
}

// Revoke revokes and removes a session from Valkey Master.
func (r *ValkeySessionRepository) Revoke(ctx context.Context, id string, _ time.Time) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return coreplayer.ErrInvalidSession
	}

	cmd := r.client.B().Getdel().Key(r.sessionKey(id)).Build()
	val, err := r.client.Do(ctx, cmd).AsBytes()
	if valkey.IsValkeyNil(err) {
		return coreplayer.ErrInvalidSession
	}
	if err != nil {
		return fmt.Errorf("revoke session from valkey: %w", err)
	}

	var sess coreplayer.Session
	if json.Unmarshal(val, &sess) == nil && sess.PlayerID != "" {
		//lint:ignore error-swallow the credential is already revoked and the index field expires with it
		_ = r.client.Do(ctx, r.client.B().Hdel().Key(r.playerSessionsKey(sess.PlayerID)).Field(id).Build()).Error()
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
		// HKEYS omits expired fields that Valkey has not reaped yet.
		members, err := client.Do(ctx, b.Hkeys().Key(playerKey).Build()).AsStrSlice()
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
		return []valkey.Completed{b.Del().Key(keys...).Build(), b.Hdel().Key(playerKey).Field(others...).Build()}, nil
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
