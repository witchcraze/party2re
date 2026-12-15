package player

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/testutil/valkeytest"
)

func TestValkeySessionRepository_RequiresClient(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected nil Valkey client to be rejected")
		}
	}()
	NewValkeySessionRepository(nil)
}

func TestValkeySessionRepository_Options(t *testing.T) {
	client := valkeytest.NewMockClient()

	repoDef := NewValkeySessionRepository(client)
	if repoDef.sessionPrefix != DefaultSessionKeyPrefix || repoDef.playerPrefix != DefaultPlayerSessionsKeyPrefix {
		t.Errorf("expected default prefixes, got %q, %q", repoDef.sessionPrefix, repoDef.playerPrefix)
	}

	repoCustom := NewValkeySessionRepository(
		client,
		WithSessionKeyPrefix("custom:sess:"),
		WithPlayerSessionsKeyPrefix("custom:player:"),
		nil, // Nil option safely ignored
	)
	if repoCustom.sessionPrefix != "custom:sess:" || repoCustom.playerPrefix != "custom:player:" {
		t.Errorf("expected custom prefixes, got %q, %q", repoCustom.sessionPrefix, repoCustom.playerPrefix)
	}

	repoEmpty := NewValkeySessionRepository(client, WithSessionKeyPrefix(""), WithPlayerSessionsKeyPrefix(""))
	if repoEmpty.sessionPrefix != DefaultSessionKeyPrefix || repoEmpty.playerPrefix != DefaultPlayerSessionsKeyPrefix {
		t.Errorf("expected default prefixes on empty string, got %q, %q", repoEmpty.sessionPrefix, repoEmpty.playerPrefix)
	}
}

func TestValkeySessionRepository_KeyHelpers(t *testing.T) {
	repo := NewValkeySessionRepository(valkeytest.NewMockClient())
	if got := repo.sessionKey("token123"); got != DefaultSessionKeyPrefix+"token123" {
		t.Errorf("unexpected sessionKey: %q", got)
	}
	if got := repo.playerSessionsKey("player456"); got != DefaultPlayerSessionsKeyPrefix+"player456" {
		t.Errorf("unexpected playerSessionsKey: %q", got)
	}
}

func TestValkeySessionRepository_Save_Validations(t *testing.T) {
	ctx := context.Background()
	repo := NewValkeySessionRepository(valkeytest.NewMockClient())
	testCases := []coreplayer.Session{
		{ID: "", PlayerID: "p1", ExpiresAt: time.Now().Add(time.Hour)},
		{ID: "   \t", PlayerID: "p1", ExpiresAt: time.Now().Add(time.Hour)},
		{ID: "tok1", PlayerID: "", ExpiresAt: time.Now().Add(time.Hour)},
		{ID: "tok1", PlayerID: "  \n  ", ExpiresAt: time.Now().Add(time.Hour)},
	}
	for i, sess := range testCases {
		if err := repo.Save(ctx, sess); !errors.Is(err, coreplayer.ErrInvalidSession) {
			t.Errorf("case %d: expected ErrInvalidSession, got %v", i, err)
		}
	}
}

func sessionSaveResult(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
	switch cmd.Commands()[0] {
	case "ZRANGE":
		return valkeytest.MakeStringSliceResult(nil)
	case "EXEC":
		return valkeytest.MakeIntSliceResult([]int64{0, 1, 1, 1})
	default:
		return valkeytest.MakeOKResult()
	}
}

func TestValkeySessionRepository_Save_MockClient(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	client := valkeytest.NewMockClient(valkeytest.WithDoHandler(sessionSaveResult))
	repo := NewValkeySessionRepository(client)
	sess := coreplayer.Session{
		ID:        "tok-success",
		PlayerID:  "player-success",
		CreatedAt: now,
		ExpiresAt: now.Add(2 * time.Hour),
	}

	if err := repo.Save(ctx, sess); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	var commands []string
	for _, command := range client.RecordedCommandStrings() {
		commands = append(commands, command[0])
	}
	want := []string{"WATCH", "ZRANGE", "MULTI", "ZREMRANGEBYSCORE", "ZADD", "SET", "EXPIRE", "EXEC"}
	if !slices.Equal(commands, want) {
		t.Fatalf("Save commands = %v, want %v", commands, want)
	}
}

func TestValkeySessionRepository_Save_TTLEdgeCases(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	for _, tc := range []struct {
		name     string
		lifetime time.Duration
		want     string
	}{
		{"expired", -time.Hour, "604800"},
		{"subsecond", 900 * time.Millisecond, "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := valkeytest.NewMockClient(valkeytest.WithDoHandler(sessionSaveResult))
			repo := NewValkeySessionRepository(client)
			if err := repo.Save(ctx, coreplayer.Session{ID: "token", PlayerID: "player", ExpiresAt: now.Add(tc.lifetime)}); err != nil {
				t.Fatal(err)
			}
			for _, command := range client.RecordedCommandStrings() {
				if command[0] == "SET" && slices.Equal(command[3:], []string{"EX", tc.want}) {
					return
				}
			}
			t.Fatalf("Save did not set token TTL to %s seconds", tc.want)
		})
	}
}

func TestValkeySessionRepository_SavePreservesLegacyExpiryOnRetry(t *testing.T) {
	now := time.Now()
	legacyExpiry := now.Add(time.Hour).Unix()
	attempts := 0
	client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		switch cmd.Commands()[0] {
		case "ZRANGE":
			return valkeytest.MakeErrorResult(errors.New("WRONGTYPE"))
		case "TYPE":
			return valkeytest.MakeStringResult("set")
		case "TTL":
			// Model ten seconds of elapsed server time before the retried read.
			return valkeytest.MakeIntResult(3600 - 10*int64(attempts))
		case "EXPIRETIME":
			return valkeytest.MakeIntResult(legacyExpiry)
		case "EXEC":
			attempts++
			if attempts == 1 {
				return valkeytest.MakeNilResult()
			}
			return valkeytest.MakeIntSliceResult([]int64{1, 0, 1, 1, 1})
		}
		return sessionSaveResult(ctx, cmd)
	}))
	session := coreplayer.Session{ID: "token", PlayerID: "player", ExpiresAt: now.Add(time.Minute)}
	if err := NewValkeySessionRepository(client).Save(context.Background(), session); err != nil {
		t.Fatal(err)
	}
	var weights []string
	for _, command := range client.RecordedCommandStrings() {
		if command[0] == "ZUNIONSTORE" {
			weights = append(weights, command[len(command)-1])
		}
	}
	want := strconv.FormatInt(legacyExpiry, 10)
	if !slices.Equal(weights, []string{want, want}) {
		t.Fatalf("legacy member scores across attempts = %v, want %s for both", weights, want)
	}
}

func TestValkeySessionRepository_Save_ValkeyFailure(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	sess := coreplayer.Session{ID: "tok-err", PlayerID: "player-err", ExpiresAt: now.Add(time.Hour)}

	storeErr := errors.New("connection reset")
	for _, failingCommand := range []string{"WATCH", "ZRANGE", "TYPE", "EXPIRETIME", "ZUNIONSTORE", "ZADD", "EXPIRE", "SET", "EXEC"} {
		t.Run(failingCommand, func(t *testing.T) {
			client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
				command := cmd.Commands()[0]
				if command == failingCommand {
					return valkeytest.MakeErrorResult(storeErr)
				}
				switch command {
				case "ZRANGE":
					if failingCommand == "TYPE" || failingCommand == "EXPIRETIME" || failingCommand == "ZUNIONSTORE" {
						return valkeytest.MakeErrorResult(errors.New("WRONGTYPE"))
					}
				case "TYPE":
					return valkeytest.MakeStringResult("set")
				case "EXPIRETIME":
					return valkeytest.MakeIntResult(now.Add(time.Hour).Unix())
				}
				return sessionSaveResult(ctx, cmd)
			}))
			if err := NewValkeySessionRepository(client).Save(ctx, sess); !errors.Is(err, storeErr) {
				t.Fatalf("Save error = %v, want %v", err, storeErr)
			}
		})
	}
}

func TestValkeySessionRepository_FindByID_Validations(t *testing.T) {
	ctx := context.Background()
	repo := NewValkeySessionRepository(valkeytest.NewMockClient())
	if _, err := repo.FindByID(ctx, ""); !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Errorf("expected ErrInvalidSession for empty id, got %v", err)
	}
	if _, err := repo.FindByID(ctx, "   \t\n  "); !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Errorf("expected ErrInvalidSession for whitespace id, got %v", err)
	}
}

func TestValkeySessionRepository_FindByID_MockClient(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	// 1. Successful JSON session retrieval
	validSess := coreplayer.Session{ID: "tok-find-json", PlayerID: "player-json", ExpiresAt: now.Add(time.Hour)}
	sessJSON, _ := json.Marshal(validSess)
	clJSON := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		if c := cmd.Commands(); len(c) > 0 && c[0] == "GET" {
			return valkeytest.MakeStringResult(string(sessJSON))
		}
		return valkeytest.MakeOKResult()
	}))
	got, err := NewValkeySessionRepository(clJSON).FindByID(ctx, validSess.ID)
	if err != nil || got.ID != validSess.ID || got.PlayerID != validSess.PlayerID {
		t.Fatalf("FindByID failed: got %+v, err: %v", got, err)
	}

	// 2. Legacy string-only token mapping fallback
	clPlain := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		if c := cmd.Commands(); len(c) > 0 && c[0] == "GET" {
			return valkeytest.MakeStringResult("legacy-player-777")
		}
		return valkeytest.MakeOKResult()
	}))
	gotPlain, err := NewValkeySessionRepository(clPlain).FindByID(ctx, "tok-plain")
	if err != nil || gotPlain.PlayerID != "legacy-player-777" || gotPlain.ID != "tok-plain" {
		t.Fatalf("FindByID(plain) failed: got %+v, err: %v", gotPlain, err)
	}

	// 3. Valkey Nil
	clNil := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, _ valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeNilResult()
	}))
	if _, err := NewValkeySessionRepository(clNil).FindByID(ctx, "nonexistent"); !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Errorf("expected ErrInvalidSession on Valkey nil, got %v", err)
	}

	// 4. Corrupted JSON returned
	clCorrupt := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, _ valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeStringResult("{corrupt-json")
	}))
	var syntaxErr *json.SyntaxError
	if _, err := NewValkeySessionRepository(clCorrupt).FindByID(ctx, "corrupt-tok"); !errors.As(err, &syntaxErr) {
		t.Errorf("expected a decode error on corrupt JSON, got %v", err)
	}

	// 5. Expired session JSON
	expJSON, _ := json.Marshal(coreplayer.Session{ID: "tok-exp", PlayerID: "p-exp", ExpiresAt: now.Add(-time.Hour)})
	clExp := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, _ valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeStringResult(string(expJSON))
	}))
	if _, err := NewValkeySessionRepository(clExp).FindByID(ctx, "tok-exp"); !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Errorf("expected ErrInvalidSession on expired session, got %v", err)
	}

	// 6. Transient network error is propagated
	storeErr := errors.New("valkey cluster down")
	clTrans := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, _ valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeErrorResult(storeErr)
	}))
	if _, err := NewValkeySessionRepository(clTrans).FindByID(ctx, "tok-trans"); !errors.Is(err, storeErr) {
		t.Errorf("expected Valkey error, got %v", err)
	}
}

func TestValkeySessionRepository_Revoke_MockClient(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	repoEmpty := NewValkeySessionRepository(valkeytest.NewMockClient())
	if err := repoEmpty.Revoke(ctx, "   \t", now); !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Errorf("expected ErrInvalidSession for whitespace id, got %v", err)
	}

	// 1. Normal JSON session revoked from Valkey
	validSess := coreplayer.Session{ID: "tok-rev-1", PlayerID: "p-rev-1", ExpiresAt: now.Add(time.Hour)}
	sessJSON, _ := json.Marshal(validSess)
	clJSON := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		if c := cmd.Commands(); len(c) > 0 && c[0] == "GETDEL" {
			return valkeytest.MakeStringResult(string(sessJSON))
		}
		return valkeytest.MakeOKResult()
	}))
	if err := NewValkeySessionRepository(clJSON).Revoke(ctx, validSess.ID, now); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}

	// 2. Legacy string session revoked from Valkey
	clLegacy := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		if c := cmd.Commands(); len(c) > 0 && c[0] == "GETDEL" {
			return valkeytest.MakeStringResult("legacy-player-revoke")
		}
		return valkeytest.MakeOKResult()
	}))
	if err := NewValkeySessionRepository(clLegacy).Revoke(ctx, "tok-legacy", now); err != nil {
		t.Fatalf("Revoke legacy failed: %v", err)
	}

	// 3. GETDEL returns nil
	clNil := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, _ valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeNilResult()
	}))
	if err := NewValkeySessionRepository(clNil).Revoke(ctx, "unknown-id", now); !errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Errorf("expected ErrInvalidSession, got %v", err)
	}

	// 4. GETDEL transport error is propagated without collapsing to ErrInvalidSession
	storeErr := errors.New("valkey connection refused")
	clErr := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, _ valkey.Completed) valkey.ValkeyResult {
		return valkeytest.MakeErrorResult(storeErr)
	}))
	if err := NewValkeySessionRepository(clErr).Revoke(ctx, "tok-err", now); !errors.Is(err, storeErr) || errors.Is(err, coreplayer.ErrInvalidSession) {
		t.Errorf("expected wrapped Valkey error (not ErrInvalidSession), got %v", err)
	}
}

func TestValkeySessionRepository_DeleteByPlayerID_MockClient(t *testing.T) {
	ctx := context.Background()

	if err := NewValkeySessionRepository(valkeytest.NewMockClient()).DeleteByPlayerID(ctx, "   "); err != nil {
		t.Fatalf("expected nil for empty playerID, got %v", err)
	}

	// 1. Normal flow: ZRANGE returns 2 members
	clNormal := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		switch cmd.Commands()[0] {
		case "ZRANGE":
			return valkeytest.MakeStringSliceResult([]string{"tok-a", "tok-b"})
		case "EXEC":
			return valkeytest.MakeIntSliceResult([]int64{3})
		default:
			return valkeytest.MakeOKResult()
		}
	}))
	if err := NewValkeySessionRepository(clNormal).DeleteByPlayerID(ctx, "target-p1"); err != nil {
		t.Fatalf("DeleteByPlayerID failed: %v", err)
	}

	// 2. Empty ZRANGE result
	clEmpty := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		if c := cmd.Commands(); len(c) > 0 && c[0] == "ZRANGE" {
			return valkeytest.MakeStringSliceResult([]string{})
		}
		return valkeytest.MakeOKResult()
	}))
	if err := NewValkeySessionRepository(clEmpty).DeleteByPlayerID(ctx, "target-empty"); err != nil {
		t.Fatalf("DeleteByPlayerID(empty) failed: %v", err)
	}
	for _, command := range clEmpty.RecordedCommandStrings() {
		if command[0] == "DEL" {
			t.Fatal("missing index must not trigger deletion")
		}
	}

	// 3. WRONGTYPE recovery with SMEMBERS fallback
	clWrong := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		switch cmd.Commands()[0] {
		case "ZRANGE":
			return valkeytest.MakeErrorResult(errors.New("WRONGTYPE Operation against a key holding the wrong kind of value"))
		case "SMEMBERS":
			return valkeytest.MakeStringSliceResult([]string{"legacy-tok"})
		case "EXEC":
			return valkeytest.MakeIntSliceResult([]int64{2})
		default:
			return valkeytest.MakeOKResult()
		}
	}))
	if err := NewValkeySessionRepository(clWrong).DeleteByPlayerID(ctx, "target-legacy"); err != nil {
		t.Fatalf("DeleteByPlayerID(wrongtype) failed: %v", err)
	}
}

func TestValkeySessionRepository_DeleteByPlayerID_ValkeyFailure(t *testing.T) {
	ctx := context.Background()
	storeErr := errors.New("connection reset")
	for _, failingCommand := range []string{"ZRANGE", "SMEMBERS", "DEL"} {
		t.Run(failingCommand, func(t *testing.T) {
			fail := true
			client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
				command := cmd.Commands()[0]
				if fail && command == failingCommand {
					return valkeytest.MakeErrorResult(storeErr)
				}
				switch command {
				case "ZRANGE":
					if failingCommand == "SMEMBERS" {
						return valkeytest.MakeErrorResult(errors.New("WRONGTYPE"))
					}
					return valkeytest.MakeStringSliceResult([]string{"token"})
				case "SMEMBERS":
					return valkeytest.MakeStringSliceResult([]string{"token"})
				case "EXEC":
					return valkeytest.MakeIntSliceResult([]int64{2})
				default:
					return valkeytest.MakeOKResult()
				}
			}))
			repo := NewValkeySessionRepository(client)
			if err := repo.DeleteByPlayerID(ctx, "player"); !errors.Is(err, storeErr) {
				t.Fatalf("DeleteByPlayerID error = %v, want %v", err, storeErr)
			}
			for _, command := range client.RecordedCommandStrings() {
				if command[0] == "DEL" && failingCommand != "DEL" {
					t.Fatalf("read failure attempted to delete %v", command[1:])
				}
			}
			fail = false
			beforeRetry := len(client.RecordedCommandStrings())
			if err := repo.DeleteByPlayerID(ctx, "player"); err != nil {
				t.Fatalf("retry DeleteByPlayerID: %v", err)
			}
			for _, command := range client.RecordedCommandStrings()[beforeRetry:] {
				if command[0] == "DEL" && len(command) == 3 && command[1] == repo.sessionKey("token") && command[2] == repo.playerSessionsKey("player") {
					return
				}
			}
			t.Fatal("retry did not delete the token and index together")
		})
	}
}

func TestValkeySessionRepository_PurgeKeepsCurrentSecond(t *testing.T) {
	client := valkeytest.NewMockClient()
	repo := NewValkeySessionRepository(client)
	playerKey := repo.playerSessionsKey("player")
	repo.purgeExpiredZSet(context.Background(), playerKey, time.Unix(42, 250*int64(time.Millisecond)))
	commands := client.RecordedCommandStrings()
	want := []string{"ZREMRANGEBYSCORE", playerKey, "-inf", "(42"}
	if len(commands) != 1 || !slices.Equal(commands[0], want) {
		t.Fatalf("purge commands = %v, want %v", commands, want)
	}
}

func TestValkeySessionRepository_RevokeOthers_MockClient(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, index, keep string
		want              [][]string
	}{
		{"keeps the caller", "ZRANGE", "keep", [][]string{{"DEL", "party2:session:a", "party2:session:b"}, {"ZREM", "party2:player:sessions:p", "a", "b"}}},
		{"keeps the caller in a legacy set index", "SMEMBERS", "keep", [][]string{{"DEL", "party2:session:a", "party2:session:b"}, {"SREM", "party2:player:sessions:p", "a", "b"}}},
		{"an unindexed caller keeps nothing", "ZRANGE", "pat_token", [][]string{{"DEL", "party2:session:a", "party2:session:keep", "party2:session:b", "party2:player:sessions:p"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
				switch c := cmd.Commands()[0]; {
				case c == "ZRANGE" && tc.index == "SMEMBERS":
					return valkeytest.MakeErrorResult(errors.New("WRONGTYPE Operation against a key holding the wrong kind of value"))
				case c == tc.index:
					return valkeytest.MakeStringSliceResult([]string{"a", "keep", "b"})
				case c == "EXEC":
					return valkeytest.MakeIntSliceResult([]int64{2, 2})
				default:
					return valkeytest.MakeOKResult()
				}
			}))
			if err := NewValkeySessionRepository(client).RevokeOthers(ctx, "p", tc.keep); err != nil {
				t.Fatal(err)
			}
			var writes [][]string
			for _, command := range client.RecordedCommandStrings() {
				switch command[0] {
				case "DEL", "ZREM", "SREM":
					writes = append(writes, command)
				}
			}
			if fmt.Sprint(writes) != fmt.Sprint(tc.want) {
				t.Fatalf("writes = %v, want %v", writes, tc.want)
			}
		})
	}

	onlyCaller := valkeytest.NewMockClient(valkeytest.WithDoHandler(func(_ context.Context, cmd valkey.Completed) valkey.ValkeyResult {
		if cmd.Commands()[0] == "ZRANGE" {
			return valkeytest.MakeStringSliceResult([]string{"keep"})
		}
		return valkeytest.MakeOKResult()
	}))
	if err := NewValkeySessionRepository(onlyCaller).RevokeOthers(ctx, "p", "keep"); err != nil {
		t.Fatal(err)
	}
	for _, command := range onlyCaller.RecordedCommandStrings() {
		if command[0] == "DEL" || command[0] == "ZREM" {
			t.Fatalf("the caller's only session was touched: %v", command)
		}
	}
}
