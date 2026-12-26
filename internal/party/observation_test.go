package party

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/playercontext"
)

type stubPartyObservationRepo struct {
	*MemoryRepository
	activeErr error
	getErr    error
	override  *struct {
		party  Party
		member Member
	}
}

func (r *stubPartyObservationRepo) GetActivePartyByCharacter(ctx context.Context, characterID string) (Party, Member, error) {
	if r.activeErr != nil {
		return Party{}, Member{}, r.activeErr
	}
	if r.override != nil {
		return r.override.party, r.override.member, nil
	}
	return r.MemoryRepository.GetActivePartyByCharacter(ctx, characterID)
}

func (r *stubPartyObservationRepo) GetParty(ctx context.Context, partyID string) (Party, error) {
	if r.getErr != nil {
		return Party{}, r.getErr
	}
	return r.MemoryRepository.GetParty(ctx, partyID)
}

func newObservationService(t *testing.T, repo Repository) *Service {
	t.Helper()
	svc, err := NewService(repo, newMockCharacterRepository(), &mockStageProvider{}, adventure.CalculateExitFatigue, WithStubs(),
		WithTransactionProvider(&mockTransactionProvider{}), WithChallengeStages(&fakeChallengeStages{}), WithDungeonStages(&fakeDungeonStages{}))
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestReadActivityRolePhaseAndStartAction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	for _, tc := range []struct {
		name   string
		kind   string
		status string
		leader bool
		want   []string
	}{
		{"normal leader", "", StatusRecruiting, true, []string{"party_leave", "party_invite", "place_say", "place_whisper", "place_screenshot", "party_start", "party_kick"}},
		{"normal member", "", StatusRecruiting, false, []string{"party_leave", "party_invite", "place_say", "place_whisper", "place_screenshot"}},
		{"challenge leader", KindChallenge, StatusRecruiting, true, []string{"party_leave", "party_invite", "place_say", "place_whisper", "place_screenshot", "challenge_party_start", "party_kick"}},
		{"dungeon leader", KindDungeon, StatusRecruiting, true, []string{"party_leave", "party_invite", "place_say", "place_whisper", "place_screenshot", "dungeon_party_start", "party_kick"}},
		{"dungeon member", KindDungeon, StatusRecruiting, false, []string{"party_leave", "party_invite", "place_say", "place_whisper", "place_screenshot"}},
		{"in progress member", "", "in_progress", false, []string{"party_leave"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := NewMemoryRepository()
			leaderID := "peer"
			if tc.leader {
				leaderID = "hero"
			}
			p := Party{ID: "p1", Name: "Quest", Kind: tc.kind, Status: tc.status, LeaderCharacterID: leaderID, MaxMembers: 4}
			hero := Member{PartyID: "p1", CharacterID: "hero", CharacterName: "Hero", IsLeader: tc.leader, BattleActor: battle.LifetimeActor{Participant: battle.Participant{HP: 30, MaxHP: 40, MP: 5, MaxMP: 6}}}
			peer := Member{PartyID: "p1", CharacterID: "peer", CharacterName: "Peer", IsLeader: !tc.leader, BattleActor: battle.LifetimeActor{Participant: battle.Participant{HP: 10, MaxHP: 10}}}
			if err := repo.SaveParty(ctx, p, hero, peer); err != nil {
				t.Fatal(err)
			}
			svc := newObservationService(t, repo)

			got, err := svc.ReadActivity(ctx, "owner", "hero")
			if err != nil || got == nil {
				t.Fatalf("ReadActivity: %+v %v", got, err)
			}
			wantRole := playercontext.RoleMember
			if tc.leader {
				wantRole = playercontext.RoleLeader
			}
			if got.Kind != "party" || got.ID != "p1" || got.Phase != tc.status || got.Role != wantRole || !slices.Equal(got.Actions, tc.want) {
				t.Fatalf("got=%+v wantRole=%s wantActions=%v", got, wantRole, tc.want)
			}
			if tc.status == StatusRecruiting && (got.MatchRoom == nil || got.MatchRoom.Name != "Quest" || len(got.MatchRoom.Actors) != 2) {
				t.Fatalf("missing recruiting MatchRoom: %+v", got.MatchRoom)
			}
			if got.MatchRoom != nil {
				for _, a := range got.MatchRoom.Actors {
					if a.ID == "hero" && (a.HP != 30 || a.MaxHP != 40 || a.MP != 5 || a.MaxMP != 6) {
						t.Fatalf("hero vitals = HP %d/%d MP %d/%d, want 30/40 5/6", a.HP, a.MaxHP, a.MP, a.MaxMP)
					}
					if a.ID == "peer" && (a.HP != 10 || a.MaxHP != 10) {
						t.Fatalf("peer HP = %d/%d, want 10/10", a.HP, a.MaxHP)
					}
				}
			}
			if tc.status != StatusRecruiting && got.MatchRoom != nil {
				t.Fatalf("unexpected MatchRoom for %s: %+v", tc.status, got.MatchRoom)
			}
			active, err := svc.HasPublicActivity(ctx, "hero")
			if err != nil || !active {
				t.Fatalf("HasPublicActivity = %v %v", active, err)
			}
		})
	}
}

func TestReadActivityAndPublicActivityAbsentErrorsAndMismatch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	repo := &stubPartyObservationRepo{MemoryRepository: NewMemoryRepository()}
	svc := newObservationService(t, repo)

	if got, err := svc.ReadActivity(ctx, "owner", "hero"); err != nil || got != nil {
		t.Fatalf("absent ReadActivity: %+v %v", got, err)
	}
	if active, err := svc.HasPublicActivity(ctx, "hero"); err != nil || active {
		t.Fatalf("absent HasPublicActivity: %v %v", active, err)
	}

	repo.override = &struct {
		party  Party
		member Member
	}{party: Party{ID: "p1"}, member: Member{CharacterID: "other", PartyID: "p1"}}
	if got, err := svc.ReadActivity(ctx, "owner", "hero"); got != nil || err == nil {
		t.Fatalf("mismatch ReadActivity: %+v %v", got, err)
	}
	if active, err := svc.HasPublicActivity(ctx, "hero"); active || err == nil {
		t.Fatalf("mismatch HasPublicActivity: %v %v", active, err)
	}

	repo.override = nil
	activeErr := errors.New("repo down")
	repo.activeErr = activeErr
	if got, err := svc.ReadActivity(ctx, "owner", "hero"); got != nil || !errors.Is(err, activeErr) {
		t.Fatalf("ReadActivity error: %+v %v", got, err)
	}
	if active, err := svc.HasPublicActivity(ctx, "hero"); active || !errors.Is(err, activeErr) {
		t.Fatalf("HasPublicActivity error: %v %v", active, err)
	}

	repo.activeErr = nil
	if err := repo.SaveParty(ctx, Party{ID: "p1", Status: StatusRecruiting, MaxMembers: 4}, Member{PartyID: "p1", CharacterID: "hero"}); err != nil {
		t.Fatal(err)
	}
	waitErr := errors.New("waiting room read failed")
	repo.getErr = waitErr
	if got, err := svc.ReadActivity(ctx, "owner", "hero"); got != nil || !errors.Is(err, waitErr) {
		t.Fatalf("waiting room error: %+v %v", got, err)
	}
}

func TestService_HasParty(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := &stubPartyObservationRepo{MemoryRepository: NewMemoryRepository()}
	if err := repo.SaveParty(ctx, Party{ID: "p1", Status: StatusRecruiting, MaxMembers: 4}, Member{PartyID: "p1", CharacterID: "hero"}); err != nil {
		t.Fatal(err)
	}
	svc := newObservationService(t, repo)

	if ok, err := svc.HasParty(ctx, "actor", "p1"); err != nil || !ok {
		t.Fatalf("existing party = (%t, %v), want (true, nil)", ok, err)
	}
	if ok, err := svc.HasParty(ctx, "actor", "missing"); err != nil || ok {
		t.Fatalf("missing party = (%t, %v), want (false, nil)", ok, err)
	}
	repo.getErr = errors.New("valkey down")
	if ok, err := svc.HasParty(ctx, "actor", "p1"); ok || !errors.Is(err, repo.getErr) {
		t.Fatalf("read error = (%t, %v), want (false, %v)", ok, err, repo.getErr)
	}
}
