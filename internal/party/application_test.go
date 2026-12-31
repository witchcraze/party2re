package party

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/runhost"
)

type mockPartyRepository struct {
	parties         map[string]Party
	members         map[string]map[string]Member // partyID -> characterID -> Member
	memberParty     map[string]string            // characterID -> partyID
	savePartyErr    error
	deletePartyErr  error
	removeMemberErr error
	advLocksMu      sync.Mutex
	advLocks        map[string]string
}

func newMockPartyRepository() *mockPartyRepository {
	return &mockPartyRepository{
		parties:     make(map[string]Party),
		members:     make(map[string]map[string]Member),
		memberParty: make(map[string]string),
		advLocks:    make(map[string]string),
	}
}

func (r *mockPartyRepository) WithPartyAdventureLock(ctx context.Context, partyID string, fn func(ctx context.Context) error) error {
	if partyID == "" {
		return fn(ctx)
	}
	if isPartyAdventureLocked(ctx, partyID) {
		return fn(ctx)
	}

	r.advLocksMu.Lock()
	if r.advLocks == nil {
		r.advLocks = make(map[string]string)
	}
	if _, locked := r.advLocks[partyID]; locked {
		r.advLocksMu.Unlock()
		return ErrPartyNotRecruiting
	}
	r.advLocks[partyID] = "locked"
	r.advLocksMu.Unlock()

	defer func() {
		r.advLocksMu.Lock()
		delete(r.advLocks, partyID)
		r.advLocksMu.Unlock()
	}()

	lockedCtx := withPartyAdventureLockedContext(ctx, partyID)
	return fn(lockedCtx)
}

func (r *mockPartyRepository) SaveParty(ctx context.Context, p Party, members ...Member) error {
	if r.savePartyErr != nil {
		return r.savePartyErr
	}
	r.parties[p.ID] = p
	for _, member := range members {
		if err := r.AddMember(ctx, member); err != nil {
			return err
		}
	}
	return nil
}

func (r *mockPartyRepository) GetParty(_ context.Context, id string) (Party, error) {
	p, ok := r.parties[id]
	if !ok {
		return Party{}, ErrNotFound
	}
	return p, nil
}

func (r *mockPartyRepository) GetPartyForUpdate(_ context.Context, id string) (Party, error) {
	return r.GetParty(context.Background(), id)
}

func (r *mockPartyRepository) ListParties(_ context.Context, status string, limit, offset int) ([]PartySummary, int, error) {
	var list []PartySummary
	for _, p := range r.parties {
		if status != "" && p.Status != status {
			continue
		}
		memCount := len(r.members[p.ID])
		list = append(list, PartySummary{
			ID:                p.ID,
			Name:              p.Name,
			LeaderCharacterID: p.LeaderCharacterID,
			StageID:           p.StageID,
			Speed:             p.Speed,
			CurrentMembers:    memCount,
			MaxMembers:        p.MaxMembers,
			HasPassword:       p.PasswordHash != "",
			Status:            p.Status,
			CreatedAt:         p.CreatedAt,
		})
	}
	total := len(list)
	if offset >= len(list) {
		return []PartySummary{}, total, nil
	}
	end := offset + limit
	if end > len(list) {
		end = len(list)
	}
	return list[offset:end], total, nil
}

func (r *mockPartyRepository) DeleteParty(_ context.Context, id string) error {
	if r.deletePartyErr != nil {
		return r.deletePartyErr
	}
	delete(r.parties, id)
	for charID := range r.members[id] {
		delete(r.memberParty, charID)
	}
	delete(r.members, id)
	return nil
}

func (r *mockPartyRepository) AddMember(_ context.Context, m Member) error {
	if _, ok := r.members[m.PartyID]; !ok {
		r.members[m.PartyID] = make(map[string]Member)
	}
	m.BattleActor = m.BattleActor.Clone()
	r.members[m.PartyID][m.CharacterID] = m
	r.memberParty[m.CharacterID] = m.PartyID
	return nil
}

func (r *mockPartyRepository) GetMembers(_ context.Context, partyID string) ([]Member, error) {
	mMap, ok := r.members[partyID]
	if !ok {
		return []Member{}, nil
	}
	var list []Member
	for _, m := range mMap {
		m.BattleActor = m.BattleActor.Clone()
		list = append(list, m)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].IsLeader != list[j].IsLeader {
			return list[i].IsLeader
		}
		return list[i].JoinedAt.Before(list[j].JoinedAt)
	})
	return list, nil
}

func (r *mockPartyRepository) GetMember(_ context.Context, partyID, characterID string) (Member, error) {
	mMap, ok := r.members[partyID]
	if !ok {
		return Member{}, ErrCharacterNotInParty
	}
	m, ok := mMap[characterID]
	if !ok {
		return Member{}, ErrCharacterNotInParty
	}
	return m, nil
}

func (r *mockPartyRepository) GetActivePartyByCharacter(_ context.Context, characterID string) (Party, Member, error) {
	partyID, ok := r.memberParty[characterID]
	if !ok {
		return Party{}, Member{}, ErrNotFound
	}
	p, ok := r.parties[partyID]
	if !ok {
		return Party{}, Member{}, ErrNotFound
	}
	m := r.members[partyID][characterID]
	return p, m, nil
}

func (r *mockPartyRepository) RemoveMember(_ context.Context, partyID, characterID string) error {
	if r.removeMemberErr != nil {
		return r.removeMemberErr
	}
	mMap := r.members[partyID]
	delete(mMap, characterID)
	delete(r.memberParty, characterID)
	if p, ok := r.parties[partyID]; ok && p.LeaderCharacterID == characterID {
		var next Member
		for _, m := range mMap {
			if next.CharacterID == "" || m.JoinedAt.Before(next.JoinedAt) {
				next = m
			}
		}
		if next.CharacterID != "" {
			next.IsLeader = true
			mMap[next.CharacterID] = next
			p.LeaderCharacterID = next.CharacterID
			r.parties[partyID] = p
		}
	}
	return nil
}

type mockCharacterRepository struct {
	chars     map[string]corecharacter.Character
	updateErr error
}

func newMockCharacterRepository() *mockCharacterRepository {
	return &mockCharacterRepository{
		chars: make(map[string]corecharacter.Character),
	}
}

func (r *mockCharacterRepository) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	c, ok := r.chars[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (r *mockCharacterRepository) FindByIDForUpdate(_ context.Context, id string) (corecharacter.Character, error) {
	return r.FindByID(context.Background(), id)
}

func (r *mockCharacterRepository) Update(_ context.Context, value corecharacter.Character) error {
	if r.updateErr != nil {
		return r.updateErr
	}
	r.chars[value.ID] = value
	return nil
}

type mockTransactionProvider struct {
	rollbacks int
	commits   int
	commitErr error
	// afterCommitErr runs once the failed commit has rolled back.
	afterCommitErr func()
}

func (p *mockTransactionProvider) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if err := fn(ctx); err != nil {
		p.rollbacks++
		return err
	}
	if p.commitErr != nil {
		p.rollbacks++
		if p.afterCommitErr != nil {
			p.afterCommitErr()
		}
		return p.commitErr
	}
	p.commits++
	return nil
}

type mockStageProvider struct {
	stages      map[string]LobbyStage
	reqJobLevel map[string]int
}

func (p *mockStageProvider) FindLobbyStage(id string) (LobbyStage, error) {
	s, ok := p.stages[id]
	if !ok {
		return LobbyStage{}, adventure.ErrStageNotFound
	}
	return s, nil
}

func (*mockStageProvider) AdmitMode(_ context.Context, _, mode string) (string, error) {
	return adventure.ValidateCrawlMode(mode)
}

func (p *mockStageProvider) CanAccessStage(c corecharacter.Character, stageID string) error {
	if _, ok := p.stages[stageID]; !ok {
		return adventure.ErrStageNotFound
	}
	if req := p.reqJobLevel[stageID]; req > 0 && c.JobLevel < req {
		return adventure.ErrJobLevelRequirementNotMet
	}
	return nil
}

func TestNewService_RequiresDependencies(t *testing.T) {
	idle, sleep := struct{ LobbyTimeoutRepository }{}, struct{ SleepTimer }{}
	without := map[string]Option{
		"":                         WithStubs(),
		"transaction provider":     WithTransactionProvider(nil),
		"lifetime actor builder":   WithLifetimeActorBuilder(nil),
		"once quota":               WithOnceQuota(nil),
		"lobby timeout repository": WithIdleSweep(nil, sleep),
		"sleep timer":              WithIdleSweep(idle, nil),
		"activity reader":          WithActivityReader(nil),
		"challenge stages":         WithChallengeStages(nil),
		"dungeon stages":           WithDungeonStages(nil),
		"action wait writer":       WithActionWait(nil),
		"kick log publisher":       WithKickLog(nil),
		"leave log publisher":      WithLeaveLog(nil),
		"quest names":              WithQuestNames(nil),
	}
	for missing, remove := range without {
		svc, err := NewService(newMockPartyRepository(), newMockCharacterRepository(), &mockStageProvider{}, adventure.CalculateExitFatigue,
			WithTransactionProvider(&mockTransactionProvider{}), WithStubs(), remove)
		if missing == "" {
			if err != nil || svc == nil {
				t.Fatalf("NewService with every dependency = %v, %v", svc, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), missing) || svc != nil {
			t.Errorf("NewService without %s = %v, %v", missing, svc, err)
		}
	}
}

func setupTestService(t *testing.T, opts ...Option) (*Service, *mockPartyRepository, *mockCharacterRepository) {
	t.Helper()
	partyRepo := newMockPartyRepository()
	charRepo := newMockCharacterRepository()
	stages := &mockStageProvider{
		stages: map[string]LobbyStage{
			"forest": {
				ID:   "forest",
				Name: "はじまりの森",
			},
		},
	}
	serviceOpts := append([]Option{WithStubs(), WithRNG(func(n int) int { return 0 }), WithTransactionProvider(&mockTransactionProvider{})}, opts...)
	svc, err := NewService(partyRepo, charRepo, stages, adventure.CalculateExitFatigue, serviceOpts...)
	if err != nil {
		t.Fatal(err)
	}
	return svc, partyRepo, charRepo
}

func TestPartyService_CreateAndGet(t *testing.T) {
	svc, _, charRepo := setupTestService(t)

	// Setup leader character
	leader := corecharacter.Character{
		ID:    "char-leader",
		Name:  "LeaderHero",
		JobID: "warrior",
		Level: 10,
		Stats: corecharacter.Stats{HP: 50, MaxHP: 50, Attack: 20, Defense: 10},
	}
	charRepo.chars[leader.ID] = leader

	// 1. Successful party creation
	req := CreatePartyRequest{
		Name:       "勇者パーティ",
		StageID:    "forest",
		Password:   "secret",
		Speed:      3,
		MaxMembers: 4,
	}
	detail, err := svc.CreateParty(context.Background(), leader.ID, req)
	if err != nil {
		t.Fatalf("CreateParty failed: %v", err)
	}
	if detail.Party.Name != "勇者パーティ" || detail.Party.LeaderCharacterID != leader.ID {
		t.Fatalf("unexpected party details: %+v", detail.Party)
	}
	if len(detail.Members) != 1 || !detail.Members[0].IsLeader {
		t.Fatalf("expected leader member, got: %+v", detail.Members)
	}

	// 2. Fetch created party
	fetched, err := svc.GetParty(context.Background(), detail.Party.ID)
	if err != nil {
		t.Fatalf("GetParty failed: %v", err)
	}
	if fetched.Party.ID != detail.Party.ID || len(fetched.Members) != 1 {
		t.Fatalf("unexpected fetched party: %+v", fetched)
	}

	// 3. Duplicate party creation rejection (already in party)
	if _, err := svc.CreateParty(context.Background(), leader.ID, req); !errors.Is(err, ErrAlreadyInParty) {
		t.Fatalf("expected ErrAlreadyInParty, got %v", err)
	}

	// 4. Invalid party name (empty, whitespace, prohibited characters, too long)
	for _, invalid := range []string{"", "   ", "has space", "全角　空白", "bad@name", "＠冒険", "bad/name", strings.Repeat("あ", 51)} {
		if _, err := svc.CreateParty(context.Background(), "char-other", CreatePartyRequest{Speed: 18, Name: invalid}); !errors.Is(err, ErrInvalidPartyName) {
			t.Fatalf("expected ErrInvalidPartyName for %q, got %v", invalid, err)
		}
	}

	// 5. Stage not found
	if _, err := svc.CreateParty(context.Background(), "char-other", CreatePartyRequest{Speed: 18, Name: "Party", StageID: "invalid-stage"}); !errors.Is(err, ErrStageNotFound) {
		t.Fatalf("expected ErrStageNotFound, got %v", err)
	}
}

func TestPartyService_JoinAndLeave(t *testing.T) {
	svc, _, charRepo := setupTestService(t)

	// Setup Leader & Members
	leader := corecharacter.Character{
		ID:    "char-leader",
		Name:  "Leader",
		Level: 10,
		Stats: corecharacter.Stats{HP: 50, MaxHP: 50},
	}
	m1 := corecharacter.Character{
		ID:    "char-m1",
		Name:  "Member1",
		Level: 10,
		Stats: corecharacter.Stats{HP: 40, MaxHP: 40},
	}
	mLowLevel := corecharacter.Character{
		ID:    "char-low",
		Name:  "LowLevel",
		Level: 2,
		Stats: corecharacter.Stats{HP: 20, MaxHP: 20},
	}
	charRepo.chars[leader.ID] = leader
	charRepo.chars[m1.ID] = m1
	charRepo.chars[mLowLevel.ID] = mLowLevel

	detail, err := svc.CreateParty(context.Background(), leader.ID, CreatePartyRequest{
		Speed:      18,
		Name:       "AdventureSquad",
		StageID:    "forest",
		Password:   "pass123",
		MaxMembers: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	partyID := detail.Party.ID

	// 1. Password mismatch
	if _, err := svc.JoinParty(context.Background(), partyID, m1.ID, "wrongpass"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("expected ErrInvalidPassword, got %v", err)
	}

	// 2. Joiners face no stage or job-level gate (quest.cgi add_member).
	stages := svc.stages.(*mockStageProvider)
	stages.reqJobLevel = map[string]int{"forest": 5}
	if err := stages.CanAccessStage(mLowLevel, "forest"); err == nil {
		t.Fatal("fixture must fail the creator stage gate")
	}
	if _, err := svc.JoinParty(context.Background(), partyID, mLowLevel.ID, "pass123"); err != nil {
		t.Fatalf("low-level joiner rejected: %v", err)
	}
	if _, err := svc.LeaveParty(context.Background(), partyID, mLowLevel.ID); err != nil {
		t.Fatal(err)
	}

	// 3. Successful join
	joinedDetail, err := svc.JoinParty(context.Background(), partyID, m1.ID, "pass123")
	if err != nil {
		t.Fatalf("JoinParty failed: %v", err)
	}
	if len(joinedDetail.Members) != 2 {
		t.Fatalf("expected 2 members, got %d", len(joinedDetail.Members))
	}

	// 4. Party full rejection
	mExtra := corecharacter.Character{
		ID:    "char-extra",
		Name:  "Extra",
		Level: 10,
		Stats: corecharacter.Stats{HP: 50, MaxHP: 50},
	}
	charRepo.chars[mExtra.ID] = mExtra
	if _, err := svc.JoinParty(context.Background(), partyID, mExtra.ID, "pass123"); !errors.Is(err, ErrPartyFull) {
		t.Fatalf("expected ErrPartyFull, got %v", err)
	}

	// 5. Member leaves party
	if left, err := svc.LeaveParty(context.Background(), partyID, m1.ID); err != nil || left != (LeaveResult{RoomKept: true}) {
		t.Fatalf("LeaveParty = %+v, %v", left, err)
	}
	detailAfterLeave, _ := svc.GetParty(context.Background(), partyID)
	if len(detailAfterLeave.Members) != 1 {
		t.Fatalf("expected 1 member after leave, got %d", len(detailAfterLeave.Members))
	}
}

func TestPartyService_KickAndLeave(t *testing.T) {
	svc, _, charRepo := setupTestService(t)

	leader := corecharacter.Character{ID: "leader", Name: "Leader", Level: 10, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}}
	m1 := corecharacter.Character{ID: "m1", Name: "M1", Level: 10, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}}
	m2 := corecharacter.Character{ID: "m2", Name: "M2", Level: 10, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}}
	for _, c := range []corecharacter.Character{leader, m1, m2} {
		charRepo.chars[c.ID] = c
	}

	detail, _ := svc.CreateParty(context.Background(), leader.ID, CreatePartyRequest{
		Speed:   18,
		Name:    "PartyX",
		StageID: "forest",
	})
	partyID := detail.Party.ID
	for _, c := range []corecharacter.Character{m1, m2} {
		if _, err := svc.JoinParty(context.Background(), partyID, c.ID, ""); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond) // distinct join order
	}

	// 1. Non-leader cannot kick
	if _, err := svc.KickMember(context.Background(), partyID, m1.ID, leader.ID); !errors.Is(err, ErrNotPartyLeader) {
		t.Fatalf("expected ErrNotPartyLeader, got %v", err)
	}

	// 2. Leader cannot kick self
	if _, err := svc.KickMember(context.Background(), partyID, leader.ID, leader.ID); !errors.Is(err, ErrCannotKickSelf) {
		t.Fatalf("expected ErrCannotKickSelf, got %v", err)
	}

	// 3. The leader leaving hands leadership to the earliest remaining member.
	if left, err := svc.LeaveParty(context.Background(), partyID, leader.ID); err != nil || left != (LeaveResult{RoomKept: true}) {
		t.Fatalf("LeaveParty(leader) = %+v, %v", left, err)
	}
	after, err := svc.GetParty(context.Background(), partyID)
	if err != nil || after.Party.LeaderCharacterID != m1.ID || len(after.Members) != 2 || after.Members[0].CharacterID != m1.ID || !after.Members[0].IsLeader {
		t.Fatalf("leadership not handed over: %+v err=%v", after, err)
	}

	// 4. The new leader kicks a member.
	res, err := svc.KickMember(context.Background(), partyID, m1.ID, m2.ID)
	if err != nil {
		t.Fatalf("KickMember failed: %v", err)
	}
	if res.TargetName != m2.Name {
		t.Fatalf("unexpected kick result: %+v", res)
	}

	// 5. The last member leaving deletes the lobby.
	if left, err := svc.LeaveParty(context.Background(), partyID, m1.ID); err != nil || left != (LeaveResult{}) {
		t.Fatalf("LeaveParty(last) = %+v, %v", left, err)
	}
	if _, err := svc.GetParty(context.Background(), partyID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after the last leave, got %v", err)
	}
	if _, err := svc.LeaveParty(context.Background(), partyID, m1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound leaving a deleted lobby, got %v", err)
	}
}

func TestListParties(t *testing.T) {
	svc, _, charRepo := setupTestService(t)

	leader := corecharacter.Character{
		ID:    "char-leader",
		Name:  "LeaderHero",
		JobID: "warrior",
		Level: 10,
		Stats: corecharacter.Stats{HP: 50, MaxHP: 50, Attack: 20, Defense: 10},
	}
	charRepo.chars[leader.ID] = leader

	_, err := svc.CreateParty(context.Background(), leader.ID, CreatePartyRequest{
		Name:    "PartyOne",
		StageID: "forest",
		Speed:   3,
	})
	if err != nil {
		t.Fatalf("CreateParty failed: %v", err)
	}

	page, err := svc.ListParties(context.Background(), StatusRecruiting, 10, 0)
	if err != nil {
		t.Fatalf("ListParties failed: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Limit != 10 || page.Offset != 0 {
		t.Fatalf("unexpected page result: %+v", page)
	}
	if page.Items[0].Name != "PartyOne" {
		t.Errorf("expected party name 'PartyOne', got %s", page.Items[0].Name)
	}
	if page.Items[0].StageName != "はじまりの森" {
		t.Errorf("expected stage name 'はじまりの森', got %q", page.Items[0].StageName)
	}
}

func TestPartyService_NeedJoinCondition(t *testing.T) {
	svc, _, charRepo := setupTestService(t)

	leaderUnder := corecharacter.Character{
		ID:       "leader-under",
		Name:     "LeaderUnder",
		Level:    5,
		JobLevel: 1,
		Stats:    corecharacter.Stats{HP: 50, MaxHP: 50},
	}
	leaderOver := corecharacter.Character{
		ID:       "leader-over",
		Name:     "LeaderOver",
		Level:    5,
		JobLevel: 5,
		Stats:    corecharacter.Stats{HP: 50, MaxHP: 50},
	}
	memberUnder := corecharacter.Character{
		ID:       "member-under",
		Name:     "MemberUnder",
		Level:    5,
		JobLevel: 1,
		Stats:    corecharacter.Stats{HP: 50, MaxHP: 50},
	}
	memberOver := corecharacter.Character{
		ID:       "member-over",
		Name:     "MemberOver",
		Level:    5,
		JobLevel: 5,
		Stats:    corecharacter.Stats{HP: 50, MaxHP: 50},
	}
	charRepo.chars[leaderUnder.ID] = leaderUnder
	charRepo.chars[leaderOver.ID] = leaderOver
	charRepo.chars[memberUnder.ID] = memberUnder
	charRepo.chars[memberOver.ID] = memberOver

	ctx := context.Background()

	// Leader with JobLevel 1 tries to create party requiring JobLevel >= 3 -> fails
	_, err := svc.CreateParty(ctx, leaderUnder.ID, CreatePartyRequest{
		Speed:    18,
		Name:     "HighLevelOnly",
		StageID:  "forest",
		NeedJoin: "joblv_3_o",
	})
	if !errors.Is(err, ErrNeedJoinNotMet) {
		t.Fatalf("expected ErrNeedJoinNotMet when leader doesn't meet requirement, got %v", err)
	}

	// Leader with JobLevel 5 creates party requiring JobLevel >= 3 -> succeeds
	detail, err := svc.CreateParty(ctx, leaderOver.ID, CreatePartyRequest{
		Speed:    18,
		Name:     "HighLevelOnly",
		StageID:  "forest",
		NeedJoin: "joblv_3_o",
	})
	if err != nil {
		t.Fatalf("CreateParty failed: %v", err)
	}
	if detail.Party.NeedJoin != "joblv_3_o" {
		t.Errorf("NeedJoin = %s, want joblv_3_o", detail.Party.NeedJoin)
	}

	// Member with JobLevel 1 tries to join -> fails
	_, err = svc.JoinParty(ctx, detail.Party.ID, memberUnder.ID, "")
	if !errors.Is(err, ErrNeedJoinNotMet) {
		t.Fatalf("expected ErrNeedJoinNotMet on join, got %v", err)
	}

	// Member with JobLevel 5 joins -> succeeds
	_, err = svc.JoinParty(ctx, detail.Party.ID, memberOver.ID, "")
	if err != nil {
		t.Fatalf("JoinParty failed for qualified member: %v", err)
	}
}

func TestPartyService_ExhaustedCharacter(t *testing.T) {
	svc, _, charRepo := setupTestService(t)

	exhaustedChar := corecharacter.Character{
		ID:    "tired-char",
		Name:  "Sleepy",
		Level: 5,
		Tired: 100,
		Stats: corecharacter.Stats{HP: 50, MaxHP: 50},
	}
	normalChar := corecharacter.Character{
		ID:    "normal-char",
		Name:  "Fresh",
		Level: 5,
		Tired: 0,
		Stats: corecharacter.Stats{HP: 50, MaxHP: 50},
	}
	charRepo.chars[exhaustedChar.ID] = exhaustedChar
	charRepo.chars[normalChar.ID] = normalChar

	ctx := context.Background()

	// Tired character cannot create party
	_, err := svc.CreateParty(ctx, exhaustedChar.ID, CreatePartyRequest{
		Speed:   18,
		Name:    "TiredParty",
		StageID: "forest",
	})
	if !errors.Is(err, ErrCharacterExhausted) {
		t.Fatalf("expected ErrCharacterExhausted on CreateParty, got %v", err)
	}

	// Normal character creates party
	detail, err := svc.CreateParty(ctx, normalChar.ID, CreatePartyRequest{
		Speed:   18,
		Name:    "FreshParty",
		StageID: "forest",
	})
	if err != nil {
		t.Fatalf("CreateParty failed: %v", err)
	}

	// Tired character cannot join party
	_, err = svc.JoinParty(ctx, detail.Party.ID, exhaustedChar.ID, "")
	if !errors.Is(err, ErrCharacterExhausted) {
		t.Fatalf("expected ErrCharacterExhausted on JoinParty, got %v", err)
	}
}

func TestPartyService_SpeedSettings(t *testing.T) {
	svc, _, charRepo := setupTestService(t)

	c := corecharacter.Character{
		ID:    "speed-tester",
		Name:  "Speedy",
		Level: 5,
		Stats: corecharacter.Stats{HP: 50, MaxHP: 50},
	}
	charRepo.chars[c.ID] = c

	ctx := context.Background()

	// Speed 3, 18, 25 allowed
	for _, speed := range []int{3, 18, 25} {
		det, err := svc.CreateParty(ctx, c.ID, CreatePartyRequest{
			Name:    fmt.Sprintf("Party-%d", speed),
			StageID: "forest",
			Speed:   speed,
		})
		if err != nil {
			t.Fatalf("CreateParty speed %d failed: %v", speed, err)
		}
		if det.Party.Speed != speed {
			t.Errorf("Speed = %d, want %d", det.Party.Speed, speed)
		}
		_, _ = svc.LeaveParty(ctx, det.Party.ID, c.ID)
	}

	// Unknown speeds are rejected (quest.cgi:551–552).
	for _, speed := range []int{0, 99} {
		if _, err := svc.CreateParty(ctx, c.ID, CreatePartyRequest{Name: "Party-InvalidSpeed", StageID: "forest", Speed: speed}); !errors.Is(err, ErrInvalidSpeed) {
			t.Fatalf("speed %d: %v", speed, err)
		}
	}
}

type stubLifetimePartyBuilder struct {
	actors map[string]battle.LifetimeActor
	err    error
}

func (b *stubLifetimePartyBuilder) BuildParticipant(_ context.Context, characterID string) (battle.Participant, error) {
	if b.err != nil {
		return battle.Participant{}, b.err
	}
	return b.actors[characterID].Participant, nil
}

func (b *stubLifetimePartyBuilder) BuildLifetimeActor(_ context.Context, characterID, _ string) (battle.LifetimeActor, error) {
	if b.err != nil {
		return battle.LifetimeActor{}, b.err
	}
	return b.actors[characterID].Clone(), nil
}

func TestCreateAndJoinPartyCaptureBattleRowAndPublicJSON(t *testing.T) {
	ctx := context.Background()
	repo := newMockPartyRepository()
	charRepo := newMockCharacterRepository()
	stages, _ := adventure.InitialStageCatalog()

	builder := &stubLifetimePartyBuilder{
		actors: map[string]battle.LifetimeActor{
			"leader": {
				Participant: battle.Participant{
					ID: "leader", Name: "Hero1", HP: 120, MaxHP: 220, MP: 20, MaxMP: 30,
					Attack: 50, Defense: 25, Agility: 15,
					Gear: &battle.BattleGearStats{WeaponID: "weapon-01"},
				},
				Tension: 1, Hit: 95,
			},
			"joiner": {
				Participant: battle.Participant{
					ID: "joiner", Name: "Hero2", HP: 90, MaxHP: 90, MP: 40, MaxMP: 140,
					Attack: 30, Defense: 40, Agility: 20,
					Gear: &battle.BattleGearStats{ArmorID: "armor-01"},
				},
				Tension: 1, Hit: 95,
			},
		},
	}

	svc, err := NewService(repo, charRepo, testAdventureStages{StageCatalog: stages}, adventure.CalculateExitFatigue, WithStubs(), WithLifetimeActorBuilder(builder), WithTransactionProvider(&mockTransactionProvider{}))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	charRepo.chars["leader"] = corecharacter.Character{
		ID: "leader", Name: "Hero1", Level: 5,
		Stats: corecharacter.Stats{HP: 120, MaxHP: 120, MP: 20, MaxMP: 30},
	}
	charRepo.chars["joiner"] = corecharacter.Character{
		ID: "joiner", Name: "Hero2", Level: 5,
		Stats: corecharacter.Stats{HP: 90, MaxHP: 90, MP: 40, MaxMP: 40},
	}

	created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{Speed: 18, Name: "BattleRowParty", StageID: adventure.StarterAdventure})
	if err != nil {
		t.Fatalf("CreateParty failed: %v", err)
	}
	if len(created.Members) != 1 || created.Members[0].BattleActor.MaxHP != 220 {
		t.Fatalf("leader battle row not captured on CreateParty: %+v", created.Members)
	}

	joined, err := svc.JoinParty(ctx, created.Party.ID, "joiner", "")
	if err != nil {
		t.Fatalf("JoinParty failed: %v", err)
	}
	if len(joined.Members) != 2 || joined.Members[1].BattleActor.MaxMP != 140 {
		t.Fatalf("joiner battle row not captured on JoinParty: %+v", joined.Members)
	}

	// Public lobby response must not serialize internal battle row or unequipped persistent fields.
	raw, err := json.Marshal(joined)
	if err != nil {
		t.Fatalf("json.Marshal(PartyDetail) failed: %v", err)
	}
	for _, forbidden := range []string{"battle_actor", "weapon-01", "armor-01", "max_mp"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("public PartyDetail JSON unexpectedly included %q: %s", forbidden, string(raw))
		}
	}

	// Builder error must abort CreateParty and JoinParty cleanly without leaving a partial lobby.
	builder.err = errors.New("builder unavailable")
	charRepo.chars["other"] = corecharacter.Character{ID: "other", Name: "Other", Level: 5, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}}
	if _, err := svc.CreateParty(ctx, "other", CreatePartyRequest{Speed: 18, Name: "FailCreate", StageID: adventure.StarterAdventure}); err == nil {
		t.Fatal("expected CreateParty to fail when battle row capture fails")
	}
	if _, _, err := svc.GetActiveParty(ctx, "other"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("failed CreateParty left active party for leader: %v", err)
	}
	if page, err := svc.ListParties(ctx, StatusRecruiting, 10, 0); err != nil || page.Total != 1 {
		t.Fatalf("failed CreateParty left partial lobby in listing: page=%+v err=%v", page, err)
	}
	if _, err := svc.JoinParty(ctx, created.Party.ID, "other", ""); err == nil {
		t.Fatal("expected JoinParty to fail when battle row capture fails")
	}
	if _, _, err := svc.GetActiveParty(ctx, "other"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("failed JoinParty left active party for joiner: %v", err)
	}

	// Verify against ValkeyRepository (in-memory) that CreateParty failure leaves zero lobby or character keys.
	valkeyRepo := NewMemoryRepository()
	valkeySvc, err := NewService(valkeyRepo, charRepo, testAdventureStages{StageCatalog: stages}, adventure.CalculateExitFatigue, WithStubs(), WithLifetimeActorBuilder(builder), WithTransactionProvider(&mockTransactionProvider{}))
	if err != nil {
		t.Fatalf("NewService(ValkeyRepository) failed: %v", err)
	}
	if _, err := valkeySvc.CreateParty(ctx, "other", CreatePartyRequest{Speed: 18, Name: "FailValkeyCreate", StageID: adventure.StarterAdventure}); err == nil {
		t.Fatal("expected CreateParty to fail when battle row capture fails")
	}
	if page, err := valkeySvc.ListParties(ctx, StatusRecruiting, 10, 0); err != nil || page.Total != 0 {
		t.Fatalf("failed CreateParty left partial Valkey lobby: page=%+v err=%v", page, err)
	}
	if _, _, err := valkeySvc.GetActiveParty(ctx, "other"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("failed CreateParty left character-party mapping: %v", err)
	}
}

func TestLeaveParty_LegacyRound0Effects(t *testing.T) {
	ctx := context.Background()

	t.Run("normal mode applies +1 fatigue and clamps battle-row HP/MP", func(t *testing.T) {
		builder := &stubLifetimePartyBuilder{
			actors: map[string]battle.LifetimeActor{
				"leader": {
					Participant: battle.Participant{ID: "leader", Name: "Hero1", HP: 150, MaxHP: 200, MP: 45, MaxMP: 50},
				},
				"member": {
					Participant: battle.Participant{ID: "member", Name: "Hero2", HP: 70, MaxHP: 100, MP: 15, MaxMP: 30},
				},
			},
		}
		tx := &mockTransactionProvider{}
		svc, repo, charRepo := setupTestService(t, WithLifetimeActorBuilder(builder), WithTransactionProvider(tx))

		charRepo.chars["leader"] = corecharacter.Character{
			ID: "leader", Name: "Hero1", Level: 5, Tired: 10,
			Stats: corecharacter.Stats{HP: 100, MaxHP: 100, MP: 30, MaxMP: 30},
		}
		charRepo.chars["member"] = corecharacter.Character{
			ID: "member", Name: "Hero2", Level: 5, Tired: 4,
			Stats: corecharacter.Stats{HP: 70, MaxHP: 100, MP: 15, MaxMP: 30},
		}

		created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{Speed: 18, Name: "NormalLeave", StageID: "forest"})
		if err != nil {
			t.Fatalf("CreateParty failed: %v", err)
		}
		if _, err := svc.JoinParty(ctx, created.Party.ID, "member", ""); err != nil {
			t.Fatalf("JoinParty failed: %v", err)
		}

		// Simulate live HP/MP differing from the captured battle row before leaving.
		m := charRepo.chars["member"]
		m.Stats.HP, m.Stats.MP = 95, 28
		charRepo.chars["member"] = m

		if _, err := svc.LeaveParty(ctx, created.Party.ID, "member"); err != nil {
			t.Fatalf("LeaveParty(member) failed: %v", err)
		}
		gotMember := charRepo.chars["member"]
		if gotMember.Tired != 5 || gotMember.Stats.HP != 70 || gotMember.Stats.MP != 15 {
			t.Fatalf("member after leave = tired:%d hp:%d mp:%d, want tired:5 hp:70 mp:15", gotMember.Tired, gotMember.Stats.HP, gotMember.Stats.MP)
		}
		if _, err := repo.GetMember(ctx, created.Party.ID, "member"); !errors.Is(err, ErrCharacterNotInParty) {
			t.Fatalf("member still in lobby: err=%v", err)
		}

		// Leader (last leave) deletes the lobby and clamps battle-row HP/MP to SQL MaxHP/MaxMP.
		if _, err := svc.LeaveParty(ctx, created.Party.ID, "leader"); err != nil {
			t.Fatalf("LeaveParty(leader) failed: %v", err)
		}
		gotLeader := charRepo.chars["leader"]
		if gotLeader.Tired != 11 || gotLeader.Stats.HP != 100 || gotLeader.Stats.MP != 30 {
			t.Fatalf("leader after leave = tired:%d hp:%d mp:%d, want tired:11 hp:100 mp:30", gotLeader.Tired, gotLeader.Stats.HP, gotLeader.Stats.MP)
		}
		if _, err := svc.GetParty(ctx, created.Party.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("expected lobby deleted after last leave, got %v", err)
		}
		if tx.commits != 4 || tx.rollbacks != 0 {
			t.Fatalf("unexpected tx counts: commits=%d rollbacks=%d", tx.commits, tx.rollbacks)
		}
	})

	t.Run("fallen waiting member displays 0 HP and writes fallen state on leave", func(t *testing.T) {
		svc, repo, charRepo := setupTestService(t, WithTransactionProvider(&mockTransactionProvider{}))
		charRepo.chars["leader"] = corecharacter.Character{
			ID: "leader", Name: "Hero1", Level: 5, Tired: 10,
			Stats: corecharacter.Stats{HP: 100, MaxHP: 120, MP: 20, MaxMP: 30},
		}
		p := Party{ID: "p-fallen", LeaderCharacterID: "leader", Name: "FallenLobby", StageID: "forest", Speed: 18, MaxMembers: 4, Status: StatusRecruiting}
		m := Member{
			PartyID: p.ID, CharacterID: "leader", CharacterName: "Hero1", IsLeader: true,
			BattleActor: battle.LifetimeActor{Participant: battle.Participant{ID: "leader", HP: 0, MaxHP: 120, MP: 20, MaxMP: 30}},
		}
		if err := repo.SaveParty(ctx, p, m); err != nil {
			t.Fatal(err)
		}
		room, err := svc.WaitingRoom(ctx, p.ID)
		if err != nil || room == nil || len(room.Actors) != 1 {
			t.Fatalf("WaitingRoom = %+v, %v", room, err)
		}
		if room.Actors[0].HP != 0 || room.Actors[0].MaxHP != 120 {
			t.Fatalf("fallen waiting actor HP = %d/%d, want 0/120", room.Actors[0].HP, room.Actors[0].MaxHP)
		}
		if _, err := svc.LeaveParty(ctx, p.ID, "leader"); err != nil {
			t.Fatalf("LeaveParty(fallen) failed: %v", err)
		}
		got := charRepo.chars["leader"]
		if got.Stats.HP != 0 || got.Stats.MP != 20 || got.Tired != 11 {
			t.Fatalf("leader after fallen leave = hp:%d mp:%d tired:%d, want hp:0 mp:20 tired:11", got.Stats.HP, got.Stats.MP, got.Tired)
		}
	})

	t.Run("calm mode halves round-0 fatigue to 0 while preserving HP/MP copyback", func(t *testing.T) {
		builder := &stubLifetimePartyBuilder{
			actors: map[string]battle.LifetimeActor{
				"leader": {
					Participant: battle.Participant{ID: "leader", Name: "Hero1", HP: 60, MaxHP: 100, MP: 12, MaxMP: 30},
				},
			},
		}
		svc, _, charRepo := setupTestService(t, WithLifetimeActorBuilder(builder))
		charRepo.chars["leader"] = corecharacter.Character{
			ID: "leader", Name: "Hero1", Level: 5, Tired: 10,
			Stats: corecharacter.Stats{HP: 60, MaxHP: 100, MP: 12, MaxMP: 30},
		}

		created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{Speed: 18, Name: "CalmLeave", StageID: "forest", Mode: adventure.CrawlModeCalm})
		if err != nil {
			t.Fatalf("CreateParty failed: %v", err)
		}
		l := charRepo.chars["leader"]
		l.Stats.HP, l.Stats.MP = 90, 25
		charRepo.chars["leader"] = l

		if _, err := svc.LeaveParty(ctx, created.Party.ID, "leader"); err != nil {
			t.Fatalf("LeaveParty failed: %v", err)
		}
		got := charRepo.chars["leader"]
		if got.Tired != 10 || got.Stats.HP != 60 || got.Stats.MP != 12 {
			t.Fatalf("calm leader after leave = tired:%d hp:%d mp:%d, want tired:10 hp:60 mp:12", got.Tired, got.Stats.HP, got.Stats.MP)
		}
	})

	t.Run("character write failure preserves lobby membership", func(t *testing.T) {
		tx := &mockTransactionProvider{}
		svc, repo, charRepo := setupTestService(t, WithTransactionProvider(tx))
		charRepo.chars["leader"] = corecharacter.Character{
			ID: "leader", Name: "Hero1", Level: 5, Tired: 7,
			Stats: corecharacter.Stats{HP: 50, MaxHP: 50, MP: 10, MaxMP: 10},
		}
		created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{Speed: 18, Name: "FailUpdate", StageID: "forest"})
		if err != nil {
			t.Fatalf("CreateParty failed: %v", err)
		}

		writeErr := errors.New("sql write failed")
		charRepo.updateErr = writeErr
		if _, err := svc.LeaveParty(ctx, created.Party.ID, "leader"); !errors.Is(err, writeErr) {
			t.Fatalf("expected writeErr, got %v", err)
		}
		if tx.rollbacks != 1 {
			t.Fatalf("expected 1 rollback, got %d", tx.rollbacks)
		}
		if _, err := repo.GetMember(ctx, created.Party.ID, "leader"); err != nil {
			t.Fatalf("leader should remain in lobby on character write failure: %v", err)
		}
		if got := charRepo.chars["leader"]; got.Tired != 7 {
			t.Fatalf("tired mutated despite write failure: got %d, want 7", got.Tired)
		}
	})

	t.Run("tavern exit settles fullness and delivery or rolls back on failure", func(t *testing.T) {
		resetErr := errors.New("reset fullness failed")
		settleErr := errors.New("settle delivery failed")
		for _, tc := range []struct {
			name          string
			resetErr      error
			settleErr     error
			outcome       *DeliveryOutcome
			wantErr       error
			wantSettle    bool
			wantInLobby   bool
			wantRollbacks int
		}{
			{"paid delivery", nil, nil, &DeliveryOutcome{ItemName: "癒しの湧き水", Paid: true}, nil, true, false, 0},
			{"unpaid delivery", nil, nil, &DeliveryOutcome{ItemName: "完熟トマトジュース", Paid: false}, nil, true, false, 0},
			{"no delivery", nil, nil, nil, nil, true, false, 0},
			{"reset fullness failure", resetErr, nil, nil, resetErr, false, true, 1},
			{"settle delivery failure", nil, settleErr, nil, settleErr, true, true, 1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tx := &mockTransactionProvider{}
				settler := &mockTavernExitSettler{resetErr: tc.resetErr, settleErr: tc.settleErr, outcome: tc.outcome}
				svc, repo, charRepo := setupTestService(t, WithTransactionProvider(tx))
				svc.SetTavernExitSettler(settler)
				charRepo.chars["leader"] = corecharacter.Character{
					ID: "leader", Name: "Hero1", Level: 5, Tired: 7,
					Stats: corecharacter.Stats{HP: 50, MaxHP: 50, MP: 10, MaxMP: 10},
				}
				created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{Speed: 18, Name: "TavernLeave", StageID: "forest"})
				if err != nil {
					t.Fatalf("CreateParty failed: %v", err)
				}
				res, err := svc.LeaveParty(ctx, created.Party.ID, "leader")
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				if len(settler.resetCalls) != 1 || settler.resetCalls[0] != "leader" {
					t.Fatalf("resetCalls = %v, want [leader]", settler.resetCalls)
				}
				if wantSettleLen := map[bool]int{false: 0, true: 1}[tc.wantSettle]; len(settler.settleCalls) != wantSettleLen {
					t.Fatalf("settleCalls = %v, want len %d", settler.settleCalls, wantSettleLen)
				}
				if tc.wantErr == nil {
					if (res.Delivery == nil) != (tc.outcome == nil) || (res.Delivery != nil && *res.Delivery != *tc.outcome) {
						t.Fatalf("res.Delivery = %+v, want %+v", res.Delivery, tc.outcome)
					}
				}
				_, memberErr := repo.GetMember(ctx, created.Party.ID, "leader")
				if (memberErr == nil) != tc.wantInLobby {
					t.Fatalf("inLobby = %v (err=%v), want %v", memberErr == nil, memberErr, tc.wantInLobby)
				}
				if tx.rollbacks != tc.wantRollbacks {
					t.Fatalf("rollbacks = %d, want %d", tx.rollbacks, tc.wantRollbacks)
				}
			})
		}
	})
}

type mockTavernExitSettler struct {
	resetCalls  []string
	settleCalls []string
	resetErr    error
	settleErr   error
	outcome     *DeliveryOutcome
}

func (m *mockTavernExitSettler) ResetFullness(_ context.Context, characterID string) error {
	m.resetCalls = append(m.resetCalls, characterID)
	return m.resetErr
}

func (m *mockTavernExitSettler) SettleDelivery(_ context.Context, characterID string) (*DeliveryOutcome, error) {
	m.settleCalls = append(m.settleCalls, characterID)
	return m.outcome, m.settleErr
}

func TestPartyPasswordVerifierContract(t *testing.T) {
	ctx := context.Background()
	svc, repo, charRepo := setupTestService(t)
	charRepo.chars["leader"] = corecharacter.Character{ID: "leader", Name: "Hero1", Level: 5, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}}
	charRepo.chars["joiner"] = corecharacter.Character{ID: "joiner", Name: "Hero2", Level: 5, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}}

	// Whitespace-only password yields unprotected party.
	open, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{Name: "OpenParty", StageID: "forest", Speed: 18, MaxMembers: 4, Password: "   "})
	if err != nil {
		t.Fatalf("CreateParty(blank): %v", err)
	}
	if open.Party.PasswordHash != "" || newSummary(open.Party, open.Members).HasPassword {
		t.Fatalf("expected unprotected party, got hash=%q", open.Party.PasswordHash)
	}
	_ = repo.DeleteParty(ctx, open.Party.ID)
	delete(repo.memberParty, "leader")

	// Over-length password propagates ErrPasswordTooLong without creating party.
	if _, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{Name: "TooLong", StageID: "forest", Speed: 18, MaxMembers: 4, Password: strings.Repeat("a", 73)}); !errors.Is(err, runhost.ErrPasswordTooLong) {
		t.Fatalf("CreateParty(>72 bytes) = %v, want ErrPasswordTooLong", err)
	}
	if len(repo.parties) != 0 {
		t.Fatalf("expected no party persisted on error, got %d", len(repo.parties))
	}

	// Protected party stores bcrypt cost 12 hash, trims spaces, and omits verifier from public JSON.
	created, err := svc.CreateParty(ctx, "leader", CreatePartyRequest{Name: "SecretParty", StageID: "forest", Speed: 18, MaxMembers: 4, Password: " pw ", AllowSpectators: true})
	if err != nil {
		t.Fatalf("CreateParty(protected): %v", err)
	}
	if !strings.HasPrefix(created.Party.PasswordHash, "$2a$12$") && !strings.HasPrefix(created.Party.PasswordHash, "$2b$12$") {
		t.Fatalf("expected bcrypt cost 12 hash, got %q", created.Party.PasswordHash)
	}
	raw, err := json.Marshal(created)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "password_hash") || strings.Contains(string(raw), created.Party.PasswordHash) {
		t.Fatalf("public JSON exposed verifier: %s", raw)
	}
	if _, err := svc.JoinParty(ctx, created.Party.ID, "joiner", "bad"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("JoinParty(bad) = %v, want ErrInvalidPassword", err)
	}
	rooms := runhost.WaitingRooms(svc.WaitingRoom)
	if err := rooms.AdmitSpectator(ctx, created.Party.ID, "bad"); !errors.Is(err, runhost.ErrInvalidPassword) {
		t.Fatalf("AdmitSpectator(bad) = %v, want ErrInvalidPassword", err)
	}
	if err := rooms.AdmitSpectator(ctx, created.Party.ID, "pw"); err != nil {
		t.Fatalf("AdmitSpectator(pw): %v", err)
	}
	if _, err := svc.JoinParty(ctx, created.Party.ID, "joiner", "pw"); err != nil {
		t.Fatalf("JoinParty(pw): %v", err)
	}

	// Legacy SHA-256 / malformed verifier never acts as passwordless.
	p := created.Party
	p.PasswordHash = strings.Repeat("a", 64)
	repo.parties[p.ID] = p // a lobby stored before the current verifier format
	if !newSummary(p, created.Members).HasPassword {
		t.Fatal("legacy verifier must report HasPassword=true")
	}
	if err := rooms.AdmitSpectator(ctx, p.ID, ""); !errors.Is(err, runhost.ErrInvalidPassword) {
		t.Fatalf("AdmitSpectator(legacy, empty) = %v, want ErrInvalidPassword", err)
	}
	charRepo.chars["third"] = corecharacter.Character{ID: "third", Name: "Hero3", Level: 5, Stats: corecharacter.Stats{HP: 50, MaxHP: 50}}
	if _, err := svc.JoinParty(ctx, p.ID, "third", ""); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("JoinParty(legacy, empty) = %v, want ErrInvalidPassword", err)
	}
}

func TestWaitingRoom_HeaderVitalityAndFrozenGuard(t *testing.T) {
	ctx := context.Background()
	t.Run("adventure header, MP vitality, and frozen lobby", func(t *testing.T) {
		svc, repo, charRepo := setupTestService(t, WithLifetimeActorBuilder(&stubLifetimePartyBuilder{
			actors: map[string]battle.LifetimeActor{
				"lead": {Participant: battle.Participant{ID: "lead", Name: "Lead", HP: 40, MaxHP: 120, MP: 15, MaxMP: 30}},
			},
		}))
		charRepo.chars["lead"] = corecharacter.Character{ID: "lead", Name: "Lead", Level: 5, Stats: corecharacter.Stats{HP: 40, MaxHP: 50, MP: 15, MaxMP: 30}}
		charRepo.chars["peer"] = corecharacter.Character{ID: "peer", Name: "Peer", Level: 5, Stats: corecharacter.Stats{HP: 20, MaxHP: 50}}

		created, err := svc.CreateParty(ctx, "lead", CreatePartyRequest{Name: "Adv", StageID: "forest", Speed: 3, Password: "pw", AllowSpectators: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.JoinParty(ctx, created.Party.ID, "peer", "pw"); err != nil {
			t.Fatal(err)
		}

		room, err := svc.WaitingRoom(ctx, created.Party.ID)
		if err != nil || room == nil {
			t.Fatalf("WaitingRoom = %+v, %v", room, err)
		}
		if room.Room != (WaitingRoomHeader{Kind: "normal", StageName: "はじまりの森", Background: "bg_stageforest"}) {
			t.Fatalf("header = %+v", room.Room)
		}
		if len(room.Actors) != 2 || room.Actors[0].MP != 15 || room.Actors[0].MaxMP != 30 {
			t.Fatalf("lead actor MP = %+v", room.Actors)
		}
		if room.Actors[1].MP != 0 || room.Actors[1].MaxMP != 0 {
			t.Fatalf("peer zero BattleActor MP = %+v", room.Actors[1])
		}
		raw, err := json.Marshal(room.Spectation)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "password") || strings.Contains(string(raw), created.Party.PasswordHash) {
			t.Fatalf("Spectation exposed verifier: %s", raw)
		}

		// Idle-frozen lobby returns (nil, nil) (#3877).
		frozen := repo.parties[created.Party.ID]
		frozen.sleepUntil = time.Now().Add(time.Minute).UnixMilli()
		repo.parties[created.Party.ID] = frozen
		if room, err := svc.WaitingRoom(ctx, created.Party.ID); err != nil || room != nil {
			t.Fatalf("frozen WaitingRoom = (%+v, %v), want (nil, nil)", room, err)
		}
	})

	t.Run("challenge header", func(t *testing.T) {
		svc, _, charRepo := setupTestService(t, WithChallengeStages(&fakeChallengeStages{}))
		charRepo.chars["lead"] = corecharacter.Character{ID: "lead", Name: "Lead", Level: 5, Stats: corecharacter.Stats{HP: 100, MaxHP: 200}}
		created, err := svc.CreateParty(ctx, "lead", CreatePartyRequest{Name: "Trial", Kind: KindChallenge, StageID: "3", Speed: 3})
		if err != nil {
			t.Fatal(err)
		}
		room, err := svc.WaitingRoom(ctx, created.Party.ID)
		if err != nil || room == nil || room.Room != (WaitingRoomHeader{Kind: KindChallenge, StageName: "試練の塔"}) {
			t.Fatalf("challenge WaitingRoom = %+v, %v", room, err)
		}
	})
}
