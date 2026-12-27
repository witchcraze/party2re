package party

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
)

type stubLobbyReplayCopier struct {
	prepareCalls int
	stageCalls   int
	publishCalls int
	preparedFor  []string
	publishedFor []string
	emptyScenes  bool
	prepareErr   error
	stageErr     error
	publishErr   error
	events       *[]string
}

func (s *stubLobbyReplayCopier) record(ev string) {
	if s.events != nil {
		*s.events = append(*s.events, ev)
	}
}

func (s *stubLobbyReplayCopier) PrepareLobbyExitCopy(_ context.Context, partyID string) (func(context.Context, string) (string, error), error) {
	s.prepareCalls++
	s.preparedFor = append(s.preparedFor, partyID)
	s.record("prepare")
	if s.prepareErr != nil {
		return nil, s.prepareErr
	}
	if s.emptyScenes {
		return nil, nil
	}
	return func(_ context.Context, recipientID string) (string, error) {
		s.stageCalls++
		s.record("stage:" + recipientID)
		if s.stageErr != nil {
			return "", s.stageErr
		}
		return "copy-1", nil
	}, nil
}

func (s *stubLobbyReplayCopier) Publish(_ context.Context, recipientID string) error {
	s.publishCalls++
	s.publishedFor = append(s.publishedFor, recipientID)
	s.record("publish:" + recipientID)
	return s.publishErr
}

func seedPartyCharacter(repo *mockCharacterRepository, id, name string) {
	repo.chars[id] = corecharacter.Character{
		ID:       id,
		PlayerID: "player-" + id,
		Name:     name,
		JobID:    "novice",
		Level:    10,
		Stats:    corecharacter.Stats{HP: 100, MaxHP: 100, MP: 50, MaxMP: 50},
	}
}

func TestLeavePartyLobbyReplayLifecycle(t *testing.T) {
	ctx := t.Context()

	t.Run("partial Adventure leave stages inside tx and publishes after without disposing", func(t *testing.T) {
		var events []string
		tx := &mockTransactionProvider{}
		svc, partyRepo, charRepo := setupTestService(t, WithTransactionProvider(tx))
		seedPartyCharacter(charRepo, "leader", "Leader")
		seedPartyCharacter(charRepo, "member", "Member")
		copier := &stubLobbyReplayCopier{events: &events}
		disposed := 0
		svc.SetLobbyDisposeHook(func(context.Context, string) error {
			disposed++
			events = append(events, "dispose")
			return nil
		})
		svc.SetLobbyReplayCopier(copier)

		created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{
			Name: "adv-lobby", StageID: "forest", Speed: 3, MaxMembers: 4,
		})
		if err != nil {
			t.Fatalf("CreateParty: %v", err)
		}
		if _, err := svc.JoinParty(ctx, created.Party.ID, "member", ""); err != nil {
			t.Fatalf("JoinParty: %v", err)
		}

		if _, err := svc.LeaveParty(ctx, created.Party.ID, "member"); err != nil {
			t.Fatalf("LeaveParty(member): %v", err)
		}
		if copier.prepareCalls != 1 || copier.stageCalls != 1 || copier.publishCalls != 1 {
			t.Fatalf("calls = prepare:%d stage:%d publish:%d", copier.prepareCalls, copier.stageCalls, copier.publishCalls)
		}
		if disposed != 0 {
			t.Fatalf("disposed = %d on partial leave, want 0", disposed)
		}
		if len(events) != 3 || events[0] != "prepare" || events[1] != "stage:member" || events[2] != "publish:member" {
			t.Fatalf("event order = %v", events)
		}
		if _, err := partyRepo.GetParty(ctx, created.Party.ID); err != nil {
			t.Fatalf("party missing after partial leave: %v", err)
		}
	})

	t.Run("last-member Adventure leave stages before commit and disposes after commit then publishes", func(t *testing.T) {
		var events []string
		tx := &mockTransactionProvider{}
		svc, partyRepo, charRepo := setupTestService(t, WithTransactionProvider(tx))
		seedPartyCharacter(charRepo, "leader", "Leader")
		copier := &stubLobbyReplayCopier{events: &events}
		disposed := 0
		svc.SetLobbyDisposeHook(func(_ context.Context, partyID string) error {
			disposed++
			events = append(events, "dispose:"+partyID)
			return nil
		})
		svc.SetLobbyReplayCopier(copier)

		created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{
			Name: "solo-adv", StageID: "forest", Speed: 3, MaxMembers: 4,
		})
		if err != nil {
			t.Fatalf("CreateParty: %v", err)
		}

		if _, err := svc.LeaveParty(ctx, created.Party.ID, "leader"); err != nil {
			t.Fatalf("LeaveParty(leader): %v", err)
		}
		if copier.prepareCalls != 1 || copier.stageCalls != 1 || disposed != 1 || copier.publishCalls != 1 {
			t.Fatalf("calls = prepare:%d stage:%d dispose:%d publish:%d", copier.prepareCalls, copier.stageCalls, disposed, copier.publishCalls)
		}
		want := []string{"prepare", "stage:leader", "dispose:" + created.Party.ID, "publish:leader"}
		if len(events) != len(want) {
			t.Fatalf("events = %v, want %v", events, want)
		}
		for i := range want {
			if events[i] != want[i] {
				t.Fatalf("events = %v, want %v", events, want)
			}
		}
		if _, err := partyRepo.GetParty(ctx, created.Party.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("party still exists after last leave: %v", err)
		}
	})

	t.Run("empty staged scenes succeed without staging while still resuming publish", func(t *testing.T) {
		svc, _, charRepo := setupTestService(t)
		seedPartyCharacter(charRepo, "leader", "Leader")
		copier := &stubLobbyReplayCopier{emptyScenes: true}
		svc.SetLobbyReplayCopier(copier)

		created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{
			Name: "empty-adv", StageID: "forest", Speed: 3, MaxMembers: 4,
		})
		if err != nil {
			t.Fatalf("CreateParty: %v", err)
		}
		if _, err := svc.LeaveParty(ctx, created.Party.ID, "leader"); err != nil {
			t.Fatalf("LeaveParty: %v", err)
		}
		if copier.prepareCalls != 1 || copier.stageCalls != 0 || copier.publishCalls != 1 {
			t.Fatalf("calls = prepare:%d stage:%d publish:%d", copier.prepareCalls, copier.stageCalls, copier.publishCalls)
		}
	})

	t.Run("stage failure rolls back leave without disposing or publishing", func(t *testing.T) {
		tx := &mockTransactionProvider{}
		svc, partyRepo, charRepo := setupTestService(t, WithTransactionProvider(tx))
		seedPartyCharacter(charRepo, "leader", "Leader")
		copier := &stubLobbyReplayCopier{stageErr: errors.New("stage failed")}
		disposed := 0
		svc.SetLobbyDisposeHook(func(context.Context, string) error {
			disposed++
			return nil
		})
		svc.SetLobbyReplayCopier(copier)

		created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{
			Name: "fail-stage", StageID: "forest", Speed: 3, MaxMembers: 4,
		})
		if err != nil {
			t.Fatalf("CreateParty: %v", err)
		}
		if _, err := svc.LeaveParty(ctx, created.Party.ID, "leader"); err == nil {
			t.Fatal("LeaveParty succeeded despite stage failure")
		}
		if tx.rollbacks != 1 || disposed != 0 || copier.publishCalls != 0 {
			t.Fatalf("rollbacks=%d disposed=%d publish=%d", tx.rollbacks, disposed, copier.publishCalls)
		}
		if _, err := partyRepo.GetParty(ctx, created.Party.ID); err != nil {
			t.Fatalf("party deleted despite stage failure: %v", err)
		}
	})

	t.Run("publish failure logs warning and preserves committed leave", func(t *testing.T) {
		svc, partyRepo, charRepo := setupTestService(t)
		seedPartyCharacter(charRepo, "leader", "Leader")
		copier := &stubLobbyReplayCopier{publishErr: errors.New("publish failed")}
		svc.SetLobbyReplayCopier(copier)

		created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{
			Name: "fail-pub", StageID: "forest", Speed: 3, MaxMembers: 4,
		})
		if err != nil {
			t.Fatalf("CreateParty: %v", err)
		}
		if _, err := svc.LeaveParty(ctx, created.Party.ID, "leader"); err != nil {
			t.Fatalf("LeaveParty returned error on publish failure: %v", err)
		}
		if copier.publishCalls != 1 {
			t.Fatalf("publishCalls = %d, want 1", copier.publishCalls)
		}
		if _, err := partyRepo.GetParty(ctx, created.Party.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("party still exists: %v", err)
		}
	})

	t.Run("non-Adventure lobbies and non-members skip replay copy and publish", func(t *testing.T) {
		for _, kind := range []string{KindDungeon, KindChallenge} {
			svc, partyRepo, charRepo := setupTestService(t)
			seedPartyCharacter(charRepo, "leader", "Leader")
			copier := &stubLobbyReplayCopier{}
			svc.SetLobbyReplayCopier(copier)

			p := Party{
				ID:                "p-" + kind,
				LeaderCharacterID: "leader",
				Name:              kind,
				Kind:              kind,
				StageID:           "stage-1",
				Speed:             3,
				MaxMembers:        4,
				Status:            StatusRecruiting,
			}
			if err := partyRepo.SaveParty(ctx, p, Member{PartyID: p.ID, CharacterID: "leader", CharacterName: "Leader", IsLeader: true, BattleActor: corebattle.LifetimeActor{Participant: corebattle.Participant{HP: 100, MaxHP: 100}}}); err != nil {
				t.Fatalf("SaveParty: %v", err)
			}
			if _, err := svc.LeaveParty(ctx, p.ID, "leader"); err != nil {
				t.Fatalf("LeaveParty(%s): %v", kind, err)
			}
			if copier.prepareCalls != 0 || copier.stageCalls != 0 || copier.publishCalls != 0 {
				t.Fatalf("%s called replay: prepare=%d stage=%d publish=%d", kind, copier.prepareCalls, copier.stageCalls, copier.publishCalls)
			}
		}

		// Non-member rejection skips prepare and publish.
		svc, _, charRepo := setupTestService(t)
		seedPartyCharacter(charRepo, "leader", "Leader")
		seedPartyCharacter(charRepo, "outsider", "Outsider")
		copier := &stubLobbyReplayCopier{}
		svc.SetLobbyReplayCopier(copier)
		created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{
			Name: "adv", StageID: "forest", Speed: 3, MaxMembers: 4,
		})
		if err != nil {
			t.Fatalf("CreateParty: %v", err)
		}
		if _, err := svc.LeaveParty(ctx, created.Party.ID, "outsider"); !errors.Is(err, ErrCharacterNotInParty) {
			t.Fatalf("LeaveParty(outsider) err = %v, want ErrCharacterNotInParty", err)
		}
		if copier.prepareCalls != 0 || copier.stageCalls != 0 || copier.publishCalls != 0 {
			t.Fatalf("outsider called replay: prepare=%d stage=%d publish=%d", copier.prepareCalls, copier.stageCalls, copier.publishCalls)
		}
	})

	t.Run("transient pre-read GetParty or GetMembers error fails closed without leaving", func(t *testing.T) {
		for _, tc := range []struct {
			name         string
			failParty    bool
			failMembers  bool
			expectedText string
		}{
			{name: "GetParty transient error", failParty: true, expectedText: "valkey read party failed"},
			{name: "GetMembers transient error", failMembers: true, expectedText: "valkey read members failed"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				baseRepo := newMockPartyRepository()
				repo := &transientReadErrPartyRepo{
					mockPartyRepository: baseRepo,
					getPartyErrOnce:     boolErr(tc.failParty, tc.expectedText),
					getMembersErrOnce:   boolErr(tc.failMembers, tc.expectedText),
				}
				charRepo := newMockCharacterRepository()
				seedPartyCharacter(charRepo, "leader", "Leader")
				svc, err := NewService(repo, charRepo, &mockStageProvider{
					stages: map[string]LobbyStage{"forest": {ID: "forest", Name: "はじまりの森"}},
				}, adventure.CalculateExitFatigue, WithStubs(), WithTransactionProvider(&mockTransactionProvider{}))
				if err != nil {
					t.Fatal(err)
				}
				copier := &stubLobbyReplayCopier{}
				disposed := 0
				svc.SetLobbyDisposeHook(func(context.Context, string) error {
					disposed++
					return nil
				})
				svc.SetLobbyReplayCopier(copier)

				created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{
					Name: "adv", StageID: "forest", Speed: 3, MaxMembers: 4,
				})
				if err != nil {
					t.Fatalf("CreateParty: %v", err)
				}

				_, err = svc.LeaveParty(ctx, created.Party.ID, "leader")
				if err == nil || err.Error() != tc.expectedText {
					t.Fatalf("LeaveParty err = %v, want %q", err, tc.expectedText)
				}
				if copier.prepareCalls != 0 || copier.stageCalls != 0 || copier.publishCalls != 0 || disposed != 0 {
					t.Fatalf("unexpected side effects: prepare=%d stage=%d publish=%d dispose=%d",
						copier.prepareCalls, copier.stageCalls, copier.publishCalls, disposed)
				}
				if _, err := baseRepo.GetParty(ctx, created.Party.ID); err != nil {
					t.Fatalf("party deleted despite pre-read error: %v", err)
				}
			})
		}
	})

	t.Run("ErrNotFound during pre-read defers to withWaitingLobbyTx", func(t *testing.T) {
		svc, _, charRepo := setupTestService(t)
		seedPartyCharacter(charRepo, "leader", "Leader")
		copier := &stubLobbyReplayCopier{}
		svc.SetLobbyReplayCopier(copier)

		if _, err := svc.LeaveParty(ctx, "missing-party", "leader"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("LeaveParty(missing) err = %v, want ErrNotFound", err)
		}
		if copier.prepareCalls != 0 || copier.publishCalls != 0 {
			t.Fatalf("missing party called replay: prepare=%d publish=%d", copier.prepareCalls, copier.publishCalls)
		}

		// When the lobby was handed off to a run, the boundary error inside withWaitingLobbyTx wins.
		handedErr := runhost.HandedOffError{Admission: runhost.Admission{PartyID: "missing-party"}}
		svc.SetLobbyBoundaries(map[string]LobbyBoundary{"": LobbyBoundaryStub{ReadErr: handedErr}})
		if _, err := svc.LeaveParty(ctx, "missing-party", "leader"); !errors.Is(err, runhost.ErrBusy) {
			t.Fatalf("LeaveParty(handed off) err = %v, want ErrBusy (HandedOffError)", err)
		}
	})
}

type transientReadErrPartyRepo struct {
	*mockPartyRepository
	getPartyErrOnce   error
	getMembersErrOnce error
}

func (r *transientReadErrPartyRepo) GetParty(ctx context.Context, id string) (Party, error) {
	if r.getPartyErrOnce != nil {
		err := r.getPartyErrOnce
		r.getPartyErrOnce = nil
		return Party{}, err
	}
	return r.mockPartyRepository.GetParty(ctx, id)
}

func (r *transientReadErrPartyRepo) GetMembers(ctx context.Context, partyID string) ([]Member, error) {
	if r.getMembersErrOnce != nil {
		err := r.getMembersErrOnce
		r.getMembersErrOnce = nil
		return nil, err
	}
	return r.mockPartyRepository.GetMembers(ctx, partyID)
}

func boolErr(enabled bool, msg string) error {
	if !enabled {
		return nil
	}
	return errors.New(msg)
}

// The rows follow the commit: a failed leave, the last member's and a retry publish none.
func TestLeavePartyPublishesRows(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	var leaves []placelog.Leave
	var repo *mockPartyRepository
	svc, repo, chars := setupTestService(t, WithClock(func() time.Time { return now }),
		WithLeaveLog(func(ctx context.Context, l placelog.Leave) {
			// The Replay scene that follows shows the remaining members.
			if _, err := repo.GetMember(ctx, l.Room.ID, l.ActorID); !errors.Is(err, ErrCharacterNotInParty) {
				t.Errorf("published before %s left: %v", l.ActorID, err)
			}
			leaves = append(leaves, l)
		}))
	repo.parties["p"] = Party{ID: "p", Name: "冒険の旅", LeaderCharacterID: "c1", Status: StatusRecruiting}
	repo.members["p"] = map[string]Member{}
	for i, id := range []string{"c1", "c2", "c3"} {
		seedPartyCharacter(chars, id, "N"+id)
		c := chars.chars[id]
		c.Color = "#" + id
		chars.chars[id] = c
		repo.members["p"][id] = Member{PartyID: "p", CharacterID: id, CharacterName: "N" + id, IsLeader: i == 0, JoinedAt: now.Add(time.Duration(i) * time.Second)}
		repo.memberParty[id] = "p"
	}
	if _, err := svc.LeaveParty(ctx, "p", "stranger"); !errors.Is(err, ErrCharacterNotInParty) || len(leaves) != 0 {
		t.Fatalf("refused leave = %v, published %+v", err, leaves)
	}
	for _, id := range []string{"c1", "c3", "c2"} {
		if _, err := svc.LeaveParty(ctx, "p", id); err != nil {
			t.Fatalf("LeaveParty(%s): %v", id, err)
		}
		if _, err := svc.LeaveParty(ctx, "p", id); err == nil {
			t.Fatalf("repeated LeaveParty(%s) succeeded", id)
		}
	}
	left := func(id, newLeader string) placelog.Leave {
		return placelog.Leave{Room: placelog.Place{Kind: placelog.KindQuestRoom, ID: "p"}, RoomName: "冒険の旅",
			ActorID: id, ActorName: "N" + id, ActorColor: "#" + id, NewLeader: newLeader, OccurredAt: now}
	}
	if want := []placelog.Leave{left("c1", "Nc2"), left("c3", "")}; !slices.Equal(leaves, want) {
		t.Fatalf("published %+v, want %+v", leaves, want)
	}
}
