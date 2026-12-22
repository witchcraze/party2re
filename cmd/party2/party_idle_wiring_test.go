package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/runhost"
)

// An idle waiting lobby's sleep ends in sleep.cgi's recovery (quest.cgi:172–184,
// sleep.cgi:19–38), even when a penalty write fails before commit or lobby
// deletion fails before or after applying.
func TestPartyIdleTimeoutWakeProductionWiring(t *testing.T) {
	fault := &valkeyCommandFault{Client: newIsolatedValkeyClient(t)}
	f := newHookWiringFixture(t, fault)
	ctx := t.Context()
	peer, err := database.CreateTestCharacter(ctx, f.db, "")
	if err != nil {
		t.Fatal(err)
	}
	database.RegisterCharacterCleanup(t, f.db, peer)
	actors := []string{f.char.ID, peer.ID}
	slices.Sort(actors)
	for _, actor := range actors {
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET hp = 5, max_hp = 30, mp = 1, max_mp = 6, tired = 40 WHERE id = ?`, actor); err != nil {
			t.Fatal(err)
		}
	}

	createdAt := time.Now().UTC().Add(-31 * time.Minute)
	repo := party.NewValkeyRepository(fault, party.WithLobbyClock(func() time.Time { return createdAt }))
	lobby := party.Party{ID: id.New(), LeaderCharacterID: actors[0], Name: "Idle", StageID: "stage-00", Speed: 3, MaxMembers: 4, Status: party.StatusRecruiting, CreatedAt: createdAt, UpdatedAt: createdAt}
	if err := repo.SaveParty(ctx, lobby); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := f.db.ExecContext(context.Background(), `DELETE FROM runs WHERE run_id = ?`, f.cmbt.normal.ID("party:"+lobby.ID)); err != nil {
			t.Error(err)
		}
	})
	// A member deleted while waiting must not block the others' penalty.
	for i, actor := range append(slices.Clone(actors), id.New()) {
		if err := repo.AddMember(ctx, party.Member{PartyID: lobby.ID, CharacterID: actor, IsLeader: i == 0, JoinedAt: createdAt.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}

	load := func(actor string) corecharacter.Character {
		t.Helper()
		c, err := f.core.charRepo.FindByID(ctx, actor)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	deadline := func(actor string) int64 {
		t.Helper()
		ms, err := fault.Do(ctx, fault.B().Pexpiretime().Key(timer.PrefixTimer+timer.CategorySleep+":"+actor).Build()).AsInt64()
		if err != nil {
			t.Fatal(err)
		}
		return ms
	}
	isDeleteLobbyCmd := func(command []string, lobbyID string) bool {
		if len(command) == 0 || (command[0] != "EVALSHA" && command[0] != "EVAL") {
			return false
		}
		return slices.Contains(command, "delete") && slices.Contains(command, lobbyID)
	}

	// 1. Pre-commit failure rolls back SQL wake obligations and preserves the frozen fixed deadline.
	sleepErr := errors.New("sleep write failed")
	fault.before = func(_ context.Context, command []string) error {
		if len(command) >= 2 && command[0] == "SET" && command[1] == timer.PrefixTimer+timer.CategorySleep+":"+actors[1] {
			return sleepErr
		}
		return nil
	}
	if err := f.cmbt.party.SweepIdle(ctx); !errors.Is(err, sleepErr) {
		t.Fatalf("interrupted sweep = %v", err)
	}
	if _, err := repo.GetParty(ctx, lobby.ID); err != nil {
		t.Fatalf("interrupted sweep lost the retry evidence: %v", err)
	}
	for _, actor := range actors {
		if load(actor).PendingWake {
			t.Fatalf("%s owes a wake before every sleep was published", actor)
		}
	}
	until := deadline(actors[0])

	// 2. Post-commit Valkey deletion failure before applying commits pending_wake once;
	// a Wake in between stays consumed and later HP/MP/fatigue survive the cleanup retry.
	deleteErr := errors.New("delete lobby failed before applying")
	fault.before = func(_ context.Context, command []string) error {
		if isDeleteLobbyCmd(command, lobby.ID) {
			return deleteErr
		}
		return nil
	}
	// The failed lobby is due again only after the millisecond of its retry score.
	time.Sleep(time.Millisecond)
	if err := f.cmbt.party.SweepIdle(ctx); !errors.Is(err, deleteErr) {
		t.Fatalf("post-commit delete failure sweep = %v, want %v", err, deleteErr)
	}
	if _, err := repo.GetParty(ctx, lobby.ID); err != nil {
		t.Fatalf("frozen lobby missing after failed delete: %v", err)
	}
	for _, actor := range actors {
		if c := load(actor); !c.PendingWake || c.Stats.HP != 5 || c.Tired != 40 || deadline(actor) != until {
			t.Fatalf("%s after commit: pending=%t HP=%d tired=%d deadline=%d, want deadline %d", actor, c.PendingWake, c.Stats.HP, c.Tired, deadline(actor), until)
		}
		if _, err := f.soc.home.Wake(ctx, actor); !errors.Is(err, home.ErrStillSleeping) {
			t.Fatalf("early wake = %v", err)
		}
		if err := f.soc.timer.ReleaseLock(ctx, timer.CategorySleep, actor); err != nil {
			t.Fatal(err)
		}
		if state, err := f.soc.home.GetSleepStatus(ctx, actor); err != nil || !state.CanWake {
			t.Fatalf("after the sleep: %+v %v", state, err)
		}
		woke, err := f.soc.home.Wake(ctx, actor)
		if err != nil || !woke.Recovered {
			t.Fatalf("wake = %+v %v", woke, err)
		}
		if c := load(actor); c.PendingWake || c.Stats.HP != 30 || c.Stats.MP != 6 || c.Tired != 0 {
			t.Fatalf("%s after wake: %+v", actor, c)
		}
		if again, err := f.soc.home.Wake(ctx, actor); err != nil || again.Recovered {
			t.Fatalf("immediate second wake = %+v %v", again, err)
		}
		if _, err := f.db.ExecContext(ctx, `UPDATE characters SET hp = 1, mp = 2, tired = 15 WHERE id = ?`, actor); err != nil {
			t.Fatal(err)
		}
	}

	fault.before = nil
	time.Sleep(time.Millisecond)
	if err := f.cmbt.party.SweepIdle(ctx); err != nil {
		t.Fatalf("cleanup retry sweep = %v", err)
	}
	if _, err := repo.GetParty(ctx, lobby.ID); !errors.Is(err, party.ErrNotFound) {
		t.Fatalf("timed out lobby after cleanup retry = %v", err)
	}
	for _, actor := range actors {
		if c := load(actor); c.PendingWake || c.Stats.HP != 1 || c.Stats.MP != 2 || c.Tired != 15 {
			t.Fatalf("%s after cleanup retry: pending=%t HP=%d MP=%d tired=%d", actor, c.PendingWake, c.Stats.HP, c.Stats.MP, c.Tired)
		}
		if remaining := deadline(actor); remaining > 0 {
			t.Fatalf("%s sleep timer resurrected until %d", actor, remaining)
		}
		if again, err := f.soc.home.Wake(ctx, actor); err != nil || again.Recovered {
			t.Fatalf("second wake after cleanup retry = %+v %v", again, err)
		}
		if c := load(actor); c.Stats.HP != 1 || c.Stats.MP != 2 || c.Tired != 15 {
			t.Fatalf("%s stats mutated by second wake: %+v", actor, c)
		}
	}

	// 3. Uncertain post-commit deletion failure (error after applying) with an already-elapsed
	// sleep deadline still grants one Wake and a subsequent retry has no additional effects.
	actor := actors[0]
	if _, err := f.db.ExecContext(ctx, `UPDATE characters SET hp = 5, max_hp = 30, mp = 1, max_mp = 6, tired = 40 WHERE id = ?`, actor); err != nil {
		t.Fatal(err)
	}
	elapsedSave := time.Now().UTC().Add(-2 * time.Hour)
	if _, err := f.db.ExecContext(ctx, `INSERT INTO character_activity (character_id, last_gameplay_at, is_baseline) VALUES (?, ?, FALSE) ON DUPLICATE KEY UPDATE last_gameplay_at = VALUES(last_gameplay_at), is_baseline = FALSE`, actor, elapsedSave.Unix()); err != nil {
		t.Fatal(err)
	}
	afterLobby := party.Party{ID: id.New(), LeaderCharacterID: actor, Name: "AfterDelete", StageID: "stage-00", Speed: 3, MaxMembers: 4, Status: party.StatusRecruiting, CreatedAt: createdAt, UpdatedAt: createdAt}
	if err := repo.SaveParty(ctx, afterLobby); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := f.db.ExecContext(context.Background(), `DELETE FROM runs WHERE run_id = ?`, f.cmbt.normal.ID("party:"+afterLobby.ID)); err != nil {
			t.Error(err)
		}
	})
	if err := repo.AddMember(ctx, party.Member{PartyID: afterLobby.ID, CharacterID: actor, IsLeader: true, JoinedAt: createdAt}); err != nil {
		t.Fatal(err)
	}

	deleteAfterErr := errors.New("delete reply lost after applying")
	fault.after = func(command []string) error {
		if isDeleteLobbyCmd(command, afterLobby.ID) {
			return deleteAfterErr
		}
		return nil
	}
	if err := f.cmbt.party.SweepIdle(ctx); !errors.Is(err, deleteAfterErr) {
		t.Fatalf("after-delete fault sweep = %v, want %v", err, deleteAfterErr)
	}
	fault.after = nil
	if _, err := repo.GetParty(ctx, afterLobby.ID); !errors.Is(err, party.ErrNotFound) {
		t.Fatalf("afterLobby should already be deleted: %v", err)
	}
	if c := load(actor); !c.PendingWake {
		t.Fatalf("%s missing pending_wake for initially elapsed deadline", actor)
	}
	if remaining := deadline(actor); remaining > 0 {
		t.Fatalf("%s unexpectedly got sleep timer %d for elapsed deadline", actor, remaining)
	}
	if woke, err := f.soc.home.Wake(ctx, actor); err != nil || !woke.Recovered || woke.Character.Stats.HP != 30 {
		t.Fatalf("wake after elapsed deadline = %+v %v", woke, err)
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE characters SET hp = 1, mp = 2, tired = 15 WHERE id = ?`, actor); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	if err := f.cmbt.party.SweepIdle(ctx); err != nil {
		t.Fatalf("retry sweep with missing lobby = %v", err)
	}
	if c := load(actor); c.PendingWake || c.Stats.HP != 1 || c.Stats.MP != 2 || c.Tired != 15 {
		t.Fatalf("%s after missing-lobby retry: %+v", actor, c)
	}
	if again, err := f.soc.home.Wake(ctx, actor); err != nil || again.Recovered {
		t.Fatalf("second wake after missing-lobby retry = %+v %v", again, err)
	}
}

func TestMissingPartyLobbyWiring(t *testing.T) {
	f := newHookWiringFixture(t, newIsolatedValkeyClient(t))
	ctx := t.Context()
	for kind, runID := range map[string]func(string) string{
		"normal": f.cmbt.normal.ID, party.KindChallenge: f.cmbt.challenge.ID, party.KindDungeon: f.cmbt.dungeon.ID,
	} {
		t.Run(kind, func(t *testing.T) {
			lobby := id.New()
			key := runID("party:" + lobby)
			data, err := json.Marshal(runhost.Admission{PartyID: lobby})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.ExecContext(ctx, "INSERT INTO runs (run_id, admission_json) VALUES (?, ?)", key, data); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if _, err := f.db.ExecContext(ctx, "DELETE FROM runs WHERE run_id = ?", key); err != nil {
					t.Error(err)
				}
			})
			_, err = f.cmbt.party.LeaveParty(ctx, lobby, f.char.ID)
			var handed runhost.HandedOffError
			if !errors.As(err, &handed) || !errors.Is(err, runhost.ErrBusy) || handed.Admission.PartyID != lobby {
				t.Errorf("leave after handoff = %v, want admission for %s", err, lobby)
			}
			if _, err := f.db.ExecContext(ctx, "UPDATE runs SET admission_json = NULL, lobby_timed_out_at = UTC_TIMESTAMP(6) WHERE run_id = ?", key); err != nil {
				t.Fatal(err)
			}
			if _, err := f.cmbt.party.JoinParty(ctx, lobby, f.char.ID, ""); !errors.Is(err, runhost.ErrLobbyTimedOut) {
				t.Errorf("join after timeout = %v", err)
			}
		})
	}
	lobby := id.New()
	if _, err := f.cmbt.party.KickMember(ctx, lobby, f.char.ID, id.New()); !errors.Is(err, party.ErrNotFound) {
		t.Fatalf("kick from unknown lobby = %v", err)
	}
	gen := "party:" + lobby
	var rows int
	if err := f.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM runs WHERE run_id IN (?, ?, ?)", f.cmbt.normal.ID(gen), f.cmbt.challenge.ID(gen), f.cmbt.dungeon.ID(gen)).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("unknown lobby rows = %d, err = %v", rows, err)
	}
}
