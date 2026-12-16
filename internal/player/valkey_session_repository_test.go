package player_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/player"
	"github.com/witchcraze/party2re/internal/testutil"
)

func TestMemorySessionRepository_Lifecycle(t *testing.T) {
	ctx := context.Background()
	repo := newMemorySessionRepository()

	now := time.Now().UTC()
	sess := coreplayer.Session{
		ID:        "test-token-123",
		PlayerID:  "player-456",
		CreatedAt: now,
		ExpiresAt: now.Add(player.SessionDuration),
	}

	// 1. Find non-existent session
	_, err := repo.FindByID(ctx, sess.ID)
	if !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Fatalf("expected ErrInvalidSession, got %v", err)
	}

	// 2. Save session
	if err := repo.Save(ctx, sess); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	// 3. Find saved session
	got, err := repo.FindByID(ctx, sess.ID)
	if err != nil {
		t.Fatalf("FindByID failed: %v", err)
	}
	if got.ID != sess.ID || got.PlayerID != sess.PlayerID {
		t.Fatalf("FindByID mismatch: got %+v, want %+v", got, sess)
	}

	// 4. Revoke session
	if err := repo.Revoke(ctx, sess.ID, now); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}

	// 5. Find revoked session
	_, err = repo.FindByID(ctx, sess.ID)
	if !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Fatalf("expected ErrInvalidSession after revoke, got %v", err)
	}

	// 6. Revoking already revoked session returns ErrInvalidSession
	if err := repo.Revoke(ctx, sess.ID, now); !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Fatalf("expected ErrInvalidSession on duplicate revoke, got %v", err)
	}
}

func TestMemorySessionRepository_DeleteByPlayerID(t *testing.T) {
	ctx := context.Background()
	repo := newMemorySessionRepository()

	now := time.Now().UTC()
	sess1 := coreplayer.Session{ID: "token-1", PlayerID: "target-player", CreatedAt: now, ExpiresAt: now.Add(player.SessionDuration)}
	sess2 := coreplayer.Session{ID: "token-2", PlayerID: "target-player", CreatedAt: now, ExpiresAt: now.Add(player.SessionDuration)}
	sess3 := coreplayer.Session{ID: "token-3", PlayerID: "other-player", CreatedAt: now, ExpiresAt: now.Add(player.SessionDuration)}

	_ = repo.Save(ctx, sess1)
	_ = repo.Save(ctx, sess2)
	_ = repo.Save(ctx, sess3)

	if err := repo.DeleteByPlayerID(ctx, "target-player"); err != nil {
		t.Fatalf("DeleteByPlayerID failed: %v", err)
	}

	// sess1 and sess2 must be deleted
	if _, err := repo.FindByID(ctx, "token-1"); !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Errorf("token-1 should be deleted, got err: %v", err)
	}
	if _, err := repo.FindByID(ctx, "token-2"); !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Errorf("token-2 should be deleted, got err: %v", err)
	}

	// sess3 must remain
	got, err := repo.FindByID(ctx, "token-3")
	if err != nil || got.PlayerID != "other-player" {
		t.Errorf("token-3 should remain, got %+v, err: %v", got, err)
	}
}

func TestValkeySessionRepository_RealValkeyIntegration(t *testing.T) {
	client := testutil.OpenValkey(t)

	ctx := context.Background()
	testSessionPrefix := "party2:test:session:" + id.New() + ":"
	testPlayerPrefix := "party2:test:player:sessions:" + id.New() + ":"

	repo := player.NewValkeySessionRepository(client,
		player.WithSessionKeyPrefix(testSessionPrefix),
		player.WithPlayerSessionsKeyPrefix(testPlayerPrefix),
	)

	now := time.Now().UTC()
	sess1 := coreplayer.Session{
		ID:        "vk-token-1",
		PlayerID:  "vk-player-1",
		CreatedAt: now,
		ExpiresAt: now.Add(7 * 24 * time.Hour),
	}
	sess2 := coreplayer.Session{
		ID:        "vk-token-2",
		PlayerID:  "vk-player-1",
		CreatedAt: now,
		ExpiresAt: now.Add(7 * 24 * time.Hour),
	}

	t.Cleanup(func() {
		if err := repo.DeleteByPlayerID(ctx, "vk-player-1"); err != nil {
			t.Errorf("cleanup DeleteByPlayerID vk-player-1: %v", err)
		}
	})

	// 1. Save sessions
	if err := repo.Save(ctx, sess1); err != nil {
		t.Fatalf("Save(sess1) failed: %v", err)
	}
	if err := repo.Save(ctx, sess2); err != nil {
		t.Fatalf("Save(sess2) failed: %v", err)
	}

	// 2. Verify FindByID returns the session
	got1, err := repo.FindByID(ctx, sess1.ID)
	if err != nil {
		t.Fatalf("FindByID(sess1) failed: %v", err)
	}
	if got1.ID != sess1.ID || got1.PlayerID != sess1.PlayerID {
		t.Errorf("got session %+v, want %+v", got1, sess1)
	}

	// Verify TTL on Valkey key
	ttl, err := client.Do(ctx, client.B().Ttl().Key(testSessionPrefix+sess1.ID).Build()).AsInt64()
	if err != nil {
		t.Fatalf("TTL error: %v", err)
	}
	if ttl <= 0 || ttl > int64(7*24*time.Hour/time.Second) {
		t.Errorf("expected positive TTL up to 7 days, got %d", ttl)
	}

	// Verify Player session sorted set has both tokens
	members, err := client.Do(ctx, client.B().Zrange().Key(testPlayerPrefix+"vk-player-1").Min("0").Max("-1").Build()).AsStrSlice()
	if err != nil {
		t.Fatalf("zrange failed: %v", err)
	}
	if len(members) != 2 {
		t.Errorf("expected 2 sessions in player sorted set, got %v", members)
	}

	// 3. Test string-only token mapping fallback in Valkey
	rawTokenKey := testSessionPrefix + "raw-token"
	if err := client.Do(ctx, client.B().Set().Key(rawTokenKey).Value("raw-player-id").ExSeconds(60).Build()).Error(); err != nil {
		t.Fatalf("set raw token failed: %v", err)
	}
	t.Cleanup(func() {
		if err := client.Do(ctx, client.B().Del().Key(rawTokenKey).Build()).Error(); err != nil {
			t.Errorf("cleanup DEL %s: %v", rawTokenKey, err)
		}
	})

	rawSess, err := repo.FindByID(ctx, "raw-token")
	if err != nil {
		t.Fatalf("FindByID(raw-token) failed: %v", err)
	}
	if rawSess.PlayerID != "raw-player-id" {
		t.Errorf("expected player_id 'raw-player-id', got %s", rawSess.PlayerID)
	}

	// 4. Revoke sess1
	if err := repo.Revoke(ctx, sess1.ID, now); err != nil {
		t.Fatalf("Revoke(sess1) failed: %v", err)
	}
	if _, err := repo.FindByID(ctx, sess1.ID); !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Errorf("expected ErrInvalidSession after revoke, got %v", err)
	}

	// Ensure sess1 removed from player sorted set
	membersAfterRevoke, err := client.Do(ctx, client.B().Zrange().Key(testPlayerPrefix+"vk-player-1").Min("0").Max("-1").Build()).AsStrSlice()
	if err != nil {
		t.Fatal(err)
	}
	if len(membersAfterRevoke) != 1 || membersAfterRevoke[0] != sess2.ID {
		t.Errorf("expected only sess2 in player sorted set, got %v", membersAfterRevoke)
	}

	// 5. DeleteByPlayerID cleans up remaining sess2 and the set
	if err := repo.DeleteByPlayerID(ctx, "vk-player-1"); err != nil {
		t.Fatalf("DeleteByPlayerID failed: %v", err)
	}
	if _, err := repo.FindByID(ctx, sess2.ID); !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Errorf("expected sess2 deleted by player deletion, got %v", err)
	}
	exists, err := client.Do(ctx, client.B().Exists().Key(testPlayerPrefix+"vk-player-1").Build()).AsInt64()
	if err != nil {
		t.Fatal(err)
	}
	if exists != 0 {
		t.Errorf("expected player sessions set deleted, exists = %d", exists)
	}
}

func TestMemorySessionRepository_Eviction(t *testing.T) {
	ctx := context.Background()
	repo := newMemorySessionRepository()

	now := time.Now().UTC()
	activeSess := coreplayer.Session{
		ID:        "active-token",
		PlayerID:  "p1",
		CreatedAt: now,
		ExpiresAt: now.Add(1 * time.Hour),
	}
	expiredSess := coreplayer.Session{
		ID:        "expired-token",
		PlayerID:  "p1",
		CreatedAt: now.Add(-2 * time.Hour),
		ExpiresAt: now.Add(-1 * time.Hour),
	}

	if err := repo.Save(ctx, activeSess); err != nil {
		t.Fatalf("Save(activeSess) failed: %v", err)
	}
	if err := repo.Save(ctx, expiredSess); err != nil {
		t.Fatalf("Save(expiredSess) failed: %v", err)
	}

	// Expired session should not be found and should be lazily evicted
	_, err := repo.FindByID(ctx, expiredSess.ID)
	if !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Fatalf("expected ErrInvalidSession for expired session, got %v", err)
	}

	// Calling Save on a new session should also trigger eviction
	newSess := coreplayer.Session{
		ID:        "new-token",
		PlayerID:  "p2",
		CreatedAt: now,
		ExpiresAt: now.Add(1 * time.Hour),
	}
	if err := repo.Save(ctx, newSess); err != nil {
		t.Fatalf("Save(newSess) failed: %v", err)
	}

	// Only activeSess and newSess should remain.
	if count := repo.sessionCount(); count != 2 {
		t.Errorf("expected 2 active sessions in memory store, got %d", count)
	}
}

func TestValkeySessionRepository_ZSet_TrackingAndLazyPurge(t *testing.T) {
	client := testutil.OpenValkey(t)

	ctx := context.Background()
	testSessionPrefix := "party2:test:session:" + id.New() + ":"
	testPlayerPrefix := "party2:test:player:sessions:" + id.New() + ":"
	playerID := "p-zset-test"
	playerKey := testPlayerPrefix + playerID

	repo := player.NewValkeySessionRepository(client,
		player.WithSessionKeyPrefix(testSessionPrefix),
		player.WithPlayerSessionsKeyPrefix(testPlayerPrefix),
	)

	t.Cleanup(func() {
		if err := repo.DeleteByPlayerID(ctx, playerID); err != nil {
			t.Errorf("cleanup DeleteByPlayerID %s: %v", playerID, err)
		}
	})

	now := time.Now().UTC()
	activeSess := coreplayer.Session{
		ID:        "vk-zset-active",
		PlayerID:  playerID,
		CreatedAt: now,
		ExpiresAt: now.Add(1 * time.Hour),
	}

	if err := repo.Save(ctx, activeSess); err != nil {
		t.Fatalf("Save(activeSess) failed: %v", err)
	}

	// 1. Verify playerKey is a Sorted Set (zset)
	keyType, err := client.Do(ctx, client.B().Type().Key(playerKey).Build()).ToString()
	if err != nil {
		t.Fatalf("Type command failed: %v", err)
	}
	if keyType != "zset" {
		t.Fatalf("expected key type 'zset', got %q", keyType)
	}

	// 2. Inject an expired session token into the Sorted Set
	expiredToken := "vk-zset-expired"
	expiredScore := float64(now.Add(-10 * time.Minute).Unix())
	if err := client.Do(ctx, client.B().Zadd().Key(playerKey).ScoreMember().ScoreMember(expiredScore, expiredToken).Build()).Error(); err != nil {
		t.Fatalf("inject expired token failed: %v", err)
	}

	// Verify ZSet has 2 members before lazy purge
	members, err := client.Do(ctx, client.B().Zrange().Key(playerKey).Min("0").Max("-1").Build()).AsStrSlice()
	if err != nil || len(members) != 2 {
		t.Fatalf("expected 2 members before purge, got %v (err: %v)", members, err)
	}

	// 3. FindByID on active session triggers lazy purge of expired tokens
	found, err := repo.FindByID(ctx, activeSess.ID)
	if err != nil || found.ID != activeSess.ID {
		t.Fatalf("FindByID failed: %v", err)
	}

	// 4. Verify expiredToken was purged by ZREMRANGEBYSCORE
	membersAfterPurge, err := client.Do(ctx, client.B().Zrange().Key(playerKey).Min("0").Max("-1").Build()).AsStrSlice()
	if err != nil {
		t.Fatalf("Zrange failed: %v", err)
	}
	if len(membersAfterPurge) != 1 || membersAfterPurge[0] != activeSess.ID {
		t.Errorf("expected only active token %q in ZSet after lazy purge, got %v", activeSess.ID, membersAfterPurge)
	}
}

func TestValkeySessionRepository_WrongTypeRecovery(t *testing.T) {
	client := testutil.OpenValkey(t)

	ctx := context.Background()
	testSessionPrefix := "party2:test:session:" + id.New() + ":"
	testPlayerPrefix := "party2:test:player:sessions:" + id.New() + ":"
	playerID := "p-wrongtype-test"
	playerKey := testPlayerPrefix + playerID

	repo := player.NewValkeySessionRepository(client,
		player.WithSessionKeyPrefix(testSessionPrefix),
		player.WithPlayerSessionsKeyPrefix(testPlayerPrefix),
	)

	defer func() {
		if err := repo.DeleteByPlayerID(ctx, playerID); err != nil {
			t.Errorf("cleanup DeleteByPlayerID %s: %v", playerID, err)
		}
	}()

	legacyToken := "old-legacy-token"
	legacyKey := testSessionPrefix + legacyToken
	if err := client.Do(ctx, client.B().Set().Key(legacyKey).Value(playerID).ExSeconds(3600).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Do(ctx, client.B().Del().Key(legacyKey).Build()).Error(); err != nil {
			t.Errorf("cleanup legacy session: %v", err)
		}
	})
	if err := client.Do(ctx, client.B().Sadd().Key(playerKey).Member(legacyToken).Build()).Error(); err != nil {
		t.Fatalf("SADD legacy set failed: %v", err)
	}

	now := time.Now().UTC()
	sess := coreplayer.Session{
		ID:        "vk-upgraded-token",
		PlayerID:  playerID,
		CreatedAt: now,
		ExpiresAt: now.Add(1 * time.Hour),
	}

	// 2. Save should transparently recover from WRONGTYPE and upgrade to ZSet
	if err := repo.Save(ctx, sess); err != nil {
		t.Fatalf("Save should recover from WRONGTYPE, got: %v", err)
	}

	keyType, err := client.Do(ctx, client.B().Type().Key(playerKey).Build()).ToString()
	if err != nil {
		t.Fatal(err)
	}
	if keyType != "zset" {
		t.Errorf("expected key type 'zset' after upgrade, got %q", keyType)
	}

	// 3. DeleteByPlayerID cleanly removes keys
	if err := repo.DeleteByPlayerID(ctx, playerID); err != nil {
		t.Fatalf("DeleteByPlayerID failed: %v", err)
	}
	for _, token := range []string{legacyToken, sess.ID} {
		if _, err := repo.FindByID(ctx, token); !errors.Is(err, coreplayer.ErrInvalidSession) {
			t.Fatalf("session %q survived bulk deletion: %v", token, err)
		}
	}
}

func TestValkeySessionRepository_SaveKeepsLongerIndexExpiry(t *testing.T) {
	client := testutil.OpenValkey(t)
	ctx := context.Background()
	playerPrefix := "party2:test:player:sessions:" + id.New() + ":"
	sessionPrefix := "party2:test:session:" + id.New() + ":"
	const playerID = "player"
	repo := player.NewValkeySessionRepository(client, player.WithSessionKeyPrefix(sessionPrefix), player.WithPlayerSessionsKeyPrefix(playerPrefix))
	t.Cleanup(func() {
		if err := repo.DeleteByPlayerID(ctx, playerID); err != nil {
			t.Errorf("cleanup sessions: %v", err)
		}
	})

	now := time.Now()
	longSession := coreplayer.Session{ID: "long", PlayerID: playerID, ExpiresAt: now.Add(time.Hour)}
	shortSession := coreplayer.Session{ID: "short", PlayerID: playerID, ExpiresAt: now.Add(time.Minute)}
	if err := repo.Save(ctx, longSession); err != nil {
		t.Fatal(err)
	}
	// An earlier save could have succeeded despite failing to set the index TTL.
	if err := client.Do(ctx, client.B().Persist().Key(playerPrefix+playerID).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, shortSession); err != nil {
		t.Fatal(err)
	}
	longExpiry, err := client.Do(ctx, client.B().Pexpiretime().Key(sessionPrefix+longSession.ID).Build()).AsInt64()
	if err != nil {
		t.Fatal(err)
	}
	indexExpiry, err := client.Do(ctx, client.B().Pexpiretime().Key(playerPrefix+playerID).Build()).AsInt64()
	if err != nil || indexExpiry < longExpiry {
		t.Fatalf("index expires at %d before long token expiry at %d: %v", indexExpiry, longExpiry, err)
	}
}

type sessionIndexReadHook struct {
	valkey.Client
	afterRead func()
}

func (c sessionIndexReadHook) Dedicated(fn func(valkey.DedicatedClient) error) error {
	return c.Client.Dedicated(func(client valkey.DedicatedClient) error {
		return fn(sessionIndexReadConnection{DedicatedClient: client, afterRead: c.afterRead})
	})
}

type sessionIndexReadConnection struct {
	valkey.DedicatedClient
	afterRead func()
}

func (c sessionIndexReadConnection) Do(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
	isRead := cmd.Commands()[0] == "ZRANGE"
	result := c.DedicatedClient.Do(ctx, cmd)
	if isRead && result.Error() == nil {
		c.afterRead()
	}
	return result
}

func TestValkeySessionRepository_DeleteRetriesAfterConcurrentSave(t *testing.T) {
	client := testutil.OpenValkey(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	const playerID = "player"
	opts := []player.ValkeySessionOption{
		player.WithSessionKeyPrefix("party2:test:session:" + id.New() + ":"),
		player.WithPlayerSessionsKeyPrefix("party2:test:player:sessions:" + id.New() + ":"),
	}
	repo := player.NewValkeySessionRepository(client, opts...)
	t.Cleanup(func() {
		if err := repo.DeleteByPlayerID(context.Background(), playerID); err != nil {
			t.Errorf("cleanup sessions: %v", err)
		}
	})
	expiry := time.Now().Add(time.Hour)
	first := coreplayer.Session{ID: "first", PlayerID: playerID, ExpiresAt: expiry}
	second := coreplayer.Session{ID: "second", PlayerID: playerID, ExpiresAt: expiry}
	if err := repo.Save(ctx, first); err != nil {
		t.Fatal(err)
	}
	reads := 0
	var concurrentSaveErr error
	cleanup := player.NewValkeySessionRepository(sessionIndexReadHook{Client: client, afterRead: func() {
		reads++
		if reads == 1 {
			concurrentSaveErr = repo.Save(ctx, second)
		}
	}}, opts...)
	if err := cleanup.DeleteByPlayerID(ctx, playerID); err != nil {
		t.Fatal(err)
	}
	if concurrentSaveErr != nil {
		t.Fatalf("concurrent Save: %v", concurrentSaveErr)
	}
	if reads != 2 {
		t.Fatalf("read index %d times, want a retry after the concurrent save", reads)
	}
	for _, session := range []coreplayer.Session{first, second} {
		if _, err := repo.FindByID(ctx, session.ID); !errors.Is(err, coreplayer.ErrInvalidSession) {
			t.Fatalf("session %q survived cleanup: %v", session.ID, err)
		}
	}
}

func TestValkeySessionRepository_RevokeOthersRealValkey(t *testing.T) {
	client := testutil.OpenValkey(t)
	ctx := context.Background()
	repo := player.NewValkeySessionRepository(client,
		player.WithSessionKeyPrefix("party2:test:session:"),
		player.WithPlayerSessionsKeyPrefix("party2:test:player:sessions:"),
	)
	playerID, otherPlayerID := id.New(), id.New()
	defer func() {
		for _, owner := range []string{playerID, otherPlayerID} {
			if err := repo.DeleteByPlayerID(ctx, owner); err != nil {
				t.Errorf("cleanup DeleteByPlayerID %s: %v", owner, err)
			}
		}
	}()
	now := time.Now().UTC()
	save := func(owner string) string {
		sess := coreplayer.Session{ID: id.New(), PlayerID: owner, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
		if err := repo.Save(ctx, sess); err != nil {
			t.Fatal(err)
		}
		return sess.ID
	}
	caller, other, foreign := save(playerID), save(playerID), save(otherPlayerID)

	if err := repo.RevokeOthers(ctx, playerID, caller); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FindByID(ctx, other); !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Errorf("other session err = %v, want ErrInvalidSession", err)
	}
	for _, kept := range []string{caller, foreign} {
		if _, err := repo.FindByID(ctx, kept); err != nil {
			t.Errorf("session %s revoked: %v", kept, err)
		}
	}
	members, err := client.Do(ctx, client.B().Zrange().Key("party2:test:player:sessions:"+playerID).Min("0").Max("-1").Build()).AsStrSlice()
	if err != nil || len(members) != 1 || members[0] != caller {
		t.Fatalf("index = %v, %v; want only the caller", members, err)
	}
}
