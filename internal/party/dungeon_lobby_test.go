package party

import (
	"context"
	"errors"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type fakeDungeonStages struct {
	gate  error
	once  bool
	calls []string
}

func (f *fakeDungeonStages) FindDungeonStage(id string) (DungeonStage, error) {
	if id != "native-map-3" {
		return DungeonStage{}, ErrStageNotFound
	}
	return DungeonStage{Name: "幻影の迷宮", InitialFloorName: "幻影の迷宮１階", InitialRoundLimit: 30}, nil
}

func (f *fakeDungeonStages) AdmitDungeonLeader(id string, c corecharacter.Character) (bool, error) {
	f.calls = append(f.calls, id+"/"+c.ID)
	if f.gate != nil {
		return false, f.gate
	}
	_, err := f.FindDungeonStage(id)
	return f.once, err
}

// The ＠ダンジョン form chooses the map, cap and join condition; only the
// creator passes the map gate (quest.cgi:532–541 vs add_member), and only a
// Dungeon start takes the roster.
func TestDungeonLobbyGatesOnlyTheCreator(t *testing.T) {
	stages := &fakeDungeonStages{}
	svc, repo, chars, _ := setupTestService(t, WithDungeonStages(stages))
	for _, id := range []string{"lead", "ally", "third"} {
		chars.chars[id] = corecharacter.Character{ID: id, Name: id, Stats: corecharacter.Stats{HP: 10, MaxHP: 200}}
	}
	ctx := context.Background()
	if _, err := svc.CreateParty(ctx, "lead", CreatePartyRequest{Name: "Delve", Kind: KindDungeon, StageID: "native-map-99", Speed: 3}); !errors.Is(err, ErrStageNotFound) {
		t.Fatalf("unknown map: %v", err)
	}
	stages.gate = errStageGate
	if _, err := svc.CreateParty(ctx, "lead", CreatePartyRequest{Name: "Delve", Kind: KindDungeon, StageID: "native-map-3", Speed: 3}); !errors.Is(err, errStageGate) || len(repo.parties) != 0 {
		t.Fatalf("creator gate: %v %v", err, repo.parties)
	}
	stages.gate = nil
	detail, err := svc.CreateParty(ctx, "lead", CreatePartyRequest{Name: "Delve", Kind: KindDungeon, StageID: "native-map-3", Speed: 3, MaxMembers: 2, NeedJoin: "hp_100_o", Mode: "hard"})
	if err != nil {
		t.Fatal(err)
	}
	p := detail.Party
	if p.Kind != KindDungeon || p.StageID != "native-map-3" || p.MaxMembers != 2 || p.NeedJoin != "hp_100_o" || p.Mode != "" || p.Season != "" {
		t.Fatalf("lobby = %+v", p)
	}
	if summary, err := svc.GetPartySummary(ctx, p.ID); err != nil || summary.Kind != KindDungeon || summary.StageName != "幻影の迷宮" {
		t.Fatalf("summary = %+v, %v", summary, err)
	}
	if room, err := svc.WaitingRoom(ctx, p.ID); err != nil || room == nil || room.Room != (WaitingRoomHeader{Kind: KindDungeon, StageName: "幻影の迷宮１階", RoundLimit: 30}) {
		t.Fatalf("WaitingRoom dungeon header = %+v, %v", room, err)
	}
	stages.gate = errStageGate // a joiner is never gated by the map
	if _, err := svc.JoinParty(ctx, p.ID, "ally", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinParty(ctx, p.ID, "third", ""); !errors.Is(err, ErrPartyFull) {
		t.Fatalf("cap: %v", err)
	}
	if len(stages.calls) != 2 {
		t.Fatalf("gate calls = %v, want the creator's two attempts", stages.calls)
	}
	called := false
	for _, kind := range []string{"", KindChallenge} {
		if err := svc.WithLobbyRoster(ctx, kind, "lead", p.ID, func(context.Context, Party, []Member) error { called = true; return nil }); !errors.Is(err, ErrLobbyKind) || called {
			t.Fatalf("%q start of a Dungeon lobby: %v called=%v", kind, err, called)
		}
	}
	if err := svc.WithLobbyRoster(ctx, KindDungeon, "lead", p.ID, func(context.Context, Party, []Member) error { called = true; return nil }); err != nil || !called {
		t.Fatalf("Dungeon roster: %v called=%v", err, called)
	}
}

// Creating a room on a once map consumes the creator's quota, as legacy's
// room creation does (quest.cgi:653): leaving keeps it consumed and a second
// room is rejected. An ordinary map and a joiner consume nothing.
func TestDungeonLobbyOnceMapClaimsCreatorQuota(t *testing.T) {
	ctx := context.Background()
	quota := timer.NewOnceQuota(timertest.NewMemoryService())
	stages := &fakeDungeonStages{}
	svc, _, chars, _ := setupTestService(t, WithDungeonStages(stages), WithOnceQuota(quota))
	for _, id := range []string{"lead", "ally"} {
		chars.chars[id] = corecharacter.Character{ID: id, Name: id, Stats: corecharacter.Stats{HP: 10, MaxHP: 10}}
	}
	used := func(id string) bool {
		t.Helper()
		locked, err := quota.Used(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return locked
	}
	create := func() (PartyDetail, error) {
		return svc.CreateParty(ctx, "lead", CreatePartyRequest{Name: "Delve", Kind: KindDungeon, StageID: "native-map-3", Speed: 3})
	}
	plain, err := create()
	if err != nil || used("lead") {
		t.Fatalf("ordinary map: err=%v used=%v", err, used("lead"))
	}
	if _, err := svc.LeaveParty(ctx, plain.Party.ID, "lead"); err != nil {
		t.Fatal(err)
	}
	stages.once = true
	detail, err := create()
	if err != nil || !used("lead") {
		t.Fatalf("once map: err=%v used=%v", err, used("lead"))
	}
	if _, err := svc.JoinParty(ctx, detail.Party.ID, "ally", ""); err != nil || used("ally") {
		t.Fatalf("joiner: err=%v used=%v", err, used("ally"))
	}
	for _, id := range []string{"lead", "ally"} {
		if _, err := svc.LeaveParty(ctx, detail.Party.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := create(); err != timer.ErrOnceQuotaUsed || !used("lead") {
		t.Fatalf("second room: err=%v used=%v", err, used("lead"))
	}
}

func TestDungeonLobbyOnceMapFailsClosedWithoutQuota(t *testing.T) {
	ctx := context.Background()
	stages := &fakeDungeonStages{}
	svc, repo, chars, _ := setupTestService(t, WithDungeonStages(stages))
	chars.chars["lead"] = corecharacter.Character{ID: "lead", Name: "lead", Stats: corecharacter.Stats{HP: 10, MaxHP: 10}}

	stages.once = true
	if _, err := svc.CreateParty(ctx, "lead", CreatePartyRequest{Name: "Delve", Kind: KindDungeon, StageID: "native-map-3", Speed: 3}); !errors.Is(err, errOnceQuotaUnavailable) {
		t.Fatalf("once map without quota: err=%v want %v", err, errOnceQuotaUnavailable)
	}
	if _, _, err := repo.GetActivePartyByCharacter(ctx, "lead"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected no dungeon lobby persisted on fail-closed once creation, got: %v", err)
	}

	stages.once = false
	if detail, err := svc.CreateParty(ctx, "lead", CreatePartyRequest{Name: "Delve", Kind: KindDungeon, StageID: "native-map-3", Speed: 3}); err != nil || detail.Party.ID == "" {
		t.Fatalf("ordinary map without quota: detail=%+v err=%v", detail, err)
	}
}

func TestDungeonLobbyNeedsTheMapCatalog(t *testing.T) {
	svc, _, chars, _ := setupTestService(t)
	chars.chars["lead"] = corecharacter.Character{ID: "lead", Stats: corecharacter.Stats{HP: 10, MaxHP: 10}}
	if _, err := svc.CreateParty(context.Background(), "lead", CreatePartyRequest{Name: "Delve", Kind: KindDungeon, StageID: "native-map-3", Speed: 3}); !errors.Is(err, ErrStageNotFound) {
		t.Fatalf("without catalog: %v", err)
	}
}
