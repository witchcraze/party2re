package party

import (
	"context"
	"errors"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

var errStageGate = errors.New("stage gate")

type fakeChallengeStages struct {
	gate      error
	recordErr error
	calls     []string
}

func (f *fakeChallengeStages) FindChallengeStage(id string) (ChallengeStage, error) {
	if id != "3" {
		return ChallengeStage{}, ErrStageNotFound
	}
	return ChallengeStage{Name: "試練の塔", MaxMembers: 2, NeedJoin: "hp_100_o"}, nil
}

func (f *fakeChallengeStages) AdmitChallengeMember(id string, c corecharacter.Character, creator bool) error {
	role := "joiner"
	if creator {
		role = "creator"
	}
	f.calls = append(f.calls, id+"/"+c.ID+"/"+role)
	return f.gate
}

func (f *fakeChallengeStages) ChallengeRecord(context.Context, string) (int, error) {
	return 0, f.recordErr
}

func TestChallengeLobbyFixesStageFactsAndGatesMembers(t *testing.T) {
	stages := &fakeChallengeStages{}
	svc, repo, chars, _ := setupTestService(t, WithChallengeStages(stages))
	for _, id := range []string{"lead", "ally", "weak", "third"} {
		chars.chars[id] = corecharacter.Character{ID: id, Name: id, Stats: corecharacter.Stats{HP: 10, MaxHP: 200}}
	}
	weak := chars.chars["weak"]
	weak.Stats.MaxHP = 50
	chars.chars["weak"] = weak
	ctx := context.Background()

	if _, err := svc.CreateParty(ctx, "lead", CreatePartyRequest{Name: "Trial", Kind: KindChallenge, StageID: "9", Speed: 3}); !errors.Is(err, ErrStageNotFound) {
		t.Fatalf("unknown stage: %v", err)
	}
	stages.gate = errStageGate
	if _, err := svc.CreateParty(ctx, "lead", CreatePartyRequest{Name: "Trial", Kind: KindChallenge, StageID: "3", Speed: 3}); !errors.Is(err, errStageGate) || len(repo.parties) != 0 {
		t.Fatalf("creator gate: %v %v", err, repo.parties)
	}
	stages.gate = nil
	// The stage, not the client, fixes the cap and join condition.
	detail, err := svc.CreateParty(ctx, "lead", CreatePartyRequest{Name: "Trial", Kind: KindChallenge, StageID: "3", Speed: 3, MaxMembers: 4, NeedJoin: "joblv_1_o", Mode: "hard"})
	if err != nil {
		t.Fatal(err)
	}
	p := detail.Party
	if p.Kind != KindChallenge || p.StageID != "3" || p.MaxMembers != 2 || p.NeedJoin != "hp_100_o" || p.Mode != "" {
		t.Fatalf("lobby = %+v", p)
	}
	summary, err := svc.GetPartySummary(ctx, p.ID)
	if err != nil || summary.Kind != KindChallenge || summary.StageName != "試練の塔" {
		t.Fatalf("summary = %+v, %v", summary, err)
	}

	if _, err := svc.JoinParty(ctx, p.ID, "weak", ""); !errors.Is(err, ErrNeedJoinNotMet) {
		t.Fatalf("join condition: %v", err)
	}
	stages.gate = errStageGate
	if _, err := svc.JoinParty(ctx, p.ID, "ally", ""); !errors.Is(err, errStageGate) {
		t.Fatalf("joiner gate: %v", err)
	}
	stages.gate = nil
	if _, err := svc.JoinParty(ctx, p.ID, "ally", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinParty(ctx, p.ID, "third", ""); !errors.Is(err, ErrPartyFull) {
		t.Fatalf("cap: %v", err)
	}
	want := []string{"3/lead/creator", "3/lead/creator", "3/ally/joiner", "3/ally/joiner"}
	if len(stages.calls) != len(want) {
		t.Fatalf("gate calls = %v, want %v", stages.calls, want)
	}
	for i := range want {
		if stages.calls[i] != want[i] {
			t.Fatalf("gate calls = %v, want %v", stages.calls, want)
		}
	}

	// An Adventure start never reads a Challenge stage as an Adventure stage.
	called := false
	err = svc.WithLobbyRoster(ctx, "", "lead", p.ID, func(context.Context, Party, []Member) error { called = true; return nil })
	if !errors.Is(err, ErrLobbyKind) || called {
		t.Fatalf("adventure start of a Challenge lobby: %v called=%v", err, called)
	}
	if err := svc.WithLobbyRoster(ctx, KindChallenge, "lead", p.ID, func(context.Context, Party, []Member) error { called = true; return nil }); err != nil || !called {
		t.Fatalf("Challenge roster: %v called=%v", err, called)
	}
}

func TestChallengeLobbyNeedsTheStageCatalog(t *testing.T) {
	svc, _, chars, _ := setupTestService(t)
	chars.chars["lead"] = corecharacter.Character{ID: "lead", Stats: corecharacter.Stats{HP: 10, MaxHP: 10}}
	if _, err := svc.CreateParty(context.Background(), "lead", CreatePartyRequest{Name: "Trial", Kind: KindChallenge, StageID: "3", Speed: 3}); !errors.Is(err, ErrStageNotFound) {
		t.Fatalf("without catalog: %v", err)
	}
	if _, err := svc.CreateParty(context.Background(), "lead", CreatePartyRequest{Name: "Trial", Kind: "arena", StageID: "forest", Speed: 3}); !errors.Is(err, ErrStageNotFound) {
		t.Fatalf("unknown kind: %v", err)
	}
}

func TestChallengeLobbyRecordReadFailureLeavesNoLobby(t *testing.T) {
	readErr := errors.New("record unavailable")
	svc, repo, chars, _ := setupTestService(t, WithChallengeStages(&fakeChallengeStages{recordErr: readErr}))
	chars.chars["lead"] = corecharacter.Character{ID: "lead", Stats: corecharacter.Stats{HP: 10, MaxHP: 200}}
	ctx := context.Background()
	_, err := svc.CreateParty(ctx, "lead", CreatePartyRequest{Name: "Trial", Kind: KindChallenge, StageID: "3", Speed: 3})
	if !errors.Is(err, readErr) || len(repo.parties) != 0 {
		t.Fatalf("lobby publication after failed record read: parties=%v err=%v", repo.parties, err)
	}
	if _, _, err := svc.GetActiveParty(ctx, "lead"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("leader membership after failed record read: %v", err)
	}
}
