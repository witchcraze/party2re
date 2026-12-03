package gvg_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/runhost"
)

// mockStandingRepo implements gvg.StandingRepository for tests.
type mockStandingRepo struct {
	standings   map[string]gvg.GvGStanding
	settlements []gvg.MatchSettlement
	roundWins   map[string]int
	transitions map[string][]byte
	rounds      map[string]int
	chars       *mockCharRepo
}

func newMockStandingRepo() *mockStandingRepo {
	return &mockStandingRepo{
		standings:   make(map[string]gvg.GvGStanding),
		roundWins:   make(map[string]int),
		transitions: make(map[string][]byte),
		rounds:      make(map[string]int),
	}
}

func (m *mockStandingRepo) GetOrCreateStanding(_ context.Context, guildID string) (gvg.GvGStanding, error) {
	if st, ok := m.standings[guildID]; ok {
		return st, nil
	}
	st := gvg.GvGStanding{
		GuildID:   guildID,
		UpdatedAt: time.Now(),
	}
	m.standings[guildID] = st
	return st, nil
}

func (m *mockStandingRepo) GetLeaderboard(_ context.Context, limit int) ([]gvg.GvGStanding, error) {
	var list []gvg.GvGStanding
	for _, st := range m.standings {
		list = append(list, st)
	}
	if len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

func (m *mockStandingRepo) FindRoundTransition(_ context.Context, roomID string) (gvg.RoundTransition, bool, error) {
	var transition gvg.RoundTransition
	if m.rounds[roomID] == 0 {
		return transition, false, nil
	}
	err := json.Unmarshal(m.transitions[roomID], &transition)
	transition.ResolvedRound = m.rounds[roomID]
	return transition, true, err
}

func (m *mockStandingRepo) CommitRoundTransition(ctx context.Context, roomID string, round int, transition gvg.RoundTransition) (gvg.RoundTransition, error) {
	if saved, found, err := m.FindRoundTransition(ctx, roomID); err != nil || (found && (saved.ResolvedRound >= round || saved.Result.MatchCompleted)) {
		return saved, err
	}
	if transition.Result.WinnerGuildID != "" && (transition.Settlement == nil || transition.Settlement.IsDraw) {
		if err := m.addRoundWinGP(ctx, transition.Result.WinnerGuildID, gvg.RoundWinGP); err != nil {
			return gvg.RoundTransition{}, err
		}
	}
	if transition.Settlement != nil {
		if err := m.recordMatchSettlement(ctx, *transition.Settlement); err != nil {
			return gvg.RoundTransition{}, err
		}
	}
	if m.chars != nil {
		for charID, count := range transition.KillCounts {
			if count <= 0 {
				continue
			}
			char, err := m.chars.FindByID(ctx, charID)
			if err != nil {
				return gvg.RoundTransition{}, err
			}
			char.PvPWins += count
			if err := m.chars.Update(ctx, char); err != nil {
				return gvg.RoundTransition{}, err
			}
		}
	}
	data, err := json.Marshal(transition)
	if err != nil {
		return gvg.RoundTransition{}, err
	}
	m.transitions[roomID] = data
	m.rounds[roomID] = round
	transition.ResolvedRound = round
	return transition, nil
}

func (m *mockStandingRepo) addRoundWinGP(_ context.Context, guildID string, gp int) error {
	st, _ := m.GetOrCreateStanding(context.Background(), guildID)
	st.VictoryPoints += int64(gp)
	m.standings[guildID] = st
	m.roundWins[guildID] += gp
	return nil
}

func (m *mockStandingRepo) recordMatchSettlement(_ context.Context, settlement gvg.MatchSettlement) error {
	m.settlements = append(m.settlements, settlement)
	for _, gID := range settlement.GuildIDs {
		st, _ := m.GetOrCreateStanding(context.Background(), gID)
		extraGP := settlement.ParticipantGP[gID]
		if settlement.IsDraw {
			st.Draws++
		} else if gID == settlement.WinnerGuildID {
			st.Wins++
			st.VictoryPoints += int64(settlement.WinnerPrizeGP + extraGP)
			st.BronzeMedals++
			st.PromoteMedals()
		} else {
			st.Losses++
			st.VictoryPoints += int64(extraGP)
		}
		m.standings[gID] = st
	}
	return nil
}

// mockGuildRepo implements gvg.GuildRepository for tests.
type mockGuildRepo struct {
	guilds     map[string]guild.Guild
	charGuilds map[string]string
	members    map[string][]guild.Member
	lookupErr  error
}

func newMockGuildRepo() *mockGuildRepo {
	return &mockGuildRepo{
		guilds:     make(map[string]guild.Guild),
		charGuilds: make(map[string]string),
		members:    make(map[string][]guild.Member),
	}
}

func (m *mockGuildRepo) GetGuild(_ context.Context, guildID string) (guild.Guild, []guild.Member, error) {
	g, ok := m.guilds[guildID]
	if !ok {
		return guild.Guild{}, nil, guild.ErrGuildNotFound
	}
	return g, m.members[guildID], nil
}

func (m *mockGuildRepo) GetGuildByCharacter(_ context.Context, characterID string) (guild.Guild, guild.Member, error) {
	if m.lookupErr != nil {
		return guild.Guild{}, guild.Member{}, m.lookupErr
	}
	gID, ok := m.charGuilds[characterID]
	if !ok {
		return guild.Guild{}, guild.Member{}, guild.ErrCharacterNotInGuild
	}
	g, ok := m.guilds[gID]
	if !ok {
		return guild.Guild{}, guild.Member{}, guild.ErrGuildNotFound
	}
	return g, guild.Member{GuildID: gID, CharacterID: characterID, Role: guild.RoleMember}, nil
}

// mockCharRepo implements gvg.CharacterRepository for tests.
type mockCharRepo struct {
	characters        map[string]corecharacter.Character
	findForUpdateHook func()
	lookupErr         error
}

func newMockCharRepo() *mockCharRepo {
	return &mockCharRepo{characters: make(map[string]corecharacter.Character)}
}

func (m *mockCharRepo) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	if m.lookupErr != nil {
		return corecharacter.Character{}, m.lookupErr
	}
	c, ok := m.characters[id]
	if !ok {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return c, nil
}

func (m *mockCharRepo) FindByIDForUpdate(ctx context.Context, id string) (corecharacter.Character, error) {
	if m.findForUpdateHook != nil {
		m.findForUpdateHook()
	}
	return m.FindByID(ctx, id)
}

func (m *mockCharRepo) Update(_ context.Context, character corecharacter.Character) error {
	m.characters[character.ID] = character
	return nil
}

// mockBattleEngine implements gvg.BattleEngine for tests.
type mockBattleEngine struct {
	outcome corebattle.Outcome
	calls   int
}

func (m *mockBattleEngine) ResolvePartyBattle(_ corebattle.PartyBattleRequest) (corebattle.PartyBattleResult, error) {
	m.calls++
	return corebattle.PartyBattleResult{
		Outcome: m.outcome,
		Turns:   3,
	}, nil
}

func createTestCharacter(id, name string, hp int, tired int) corecharacter.Character {
	return corecharacter.Character{
		ID:    id,
		Name:  name,
		JobID: "warrior",
		Level: 10,
		Stats: corecharacter.Stats{
			HP:    hp,
			MaxHP: 100,
		},
		Tired: tired,
	}
}

func TestTrophyMedalPromotion(t *testing.T) {
	// Test 7-tier cascading promotion:
	// Bronze (5) -> Silver (5) -> Gold (5) -> Order (5) -> Trophy (5) -> Championship Cup (5) -> Champion Cup
	st := gvg.GvGStanding{
		BronzeMedals: 26, // 26 -> 1 Bronze + 5 Silver -> 1 Bronze + 0 Silver + 1 Gold
	}
	st.PromoteMedals()
	if st.BronzeMedals != 1 || st.SilverMedals != 0 || st.GoldMedals != 1 {
		t.Fatalf("expected 1 bronze, 0 silver, 1 gold, got B=%d S=%d G=%d", st.BronzeMedals, st.SilverMedals, st.GoldMedals)
	}

	// 5^6 = 15625 Bronze Medals = 1 Champion Cup
	st2 := gvg.GvGStanding{
		BronzeMedals: 15625 * 2,
	}
	st2.PromoteMedals()
	if st2.ChampionCups != 2 || st2.BronzeMedals != 0 {
		t.Fatalf("expected 2 champion cups, got %d (bronze=%d)", st2.ChampionCups, st2.BronzeMedals)
	}

	// Test Orders tier promotion
	st3 := gvg.GvGStanding{
		Orders: 5,
	}
	st3.PromoteMedals()
	if st3.Orders != 0 || st3.Trophies != 1 {
		t.Fatalf("expected 0 orders, 1 trophy, got O=%d T=%d", st3.Orders, st3.Trophies)
	}
}

func TestRoomAdmissionLookupErrors(t *testing.T) {
	storageErr := errors.New("lookup unavailable")
	for _, tc := range []struct {
		name                           string
		characterErr, guildErr, runErr error
		want                           error
	}{
		{name: "missing character", characterErr: fmt.Errorf("read character: %w", corecharacter.ErrNotFound), want: gvg.ErrCharacterNotFound},
		{name: "character lookup failure", characterErr: storageErr, want: storageErr},
		{name: "missing membership", guildErr: fmt.Errorf("read membership: %w", guild.ErrCharacterNotInGuild), want: gvg.ErrActorNotInGuild},
		{name: "membership lookup failure", guildErr: context.Canceled, want: context.Canceled},
		{name: "run lookup failure", runErr: storageErr, want: storageErr},
		{name: "active run", runErr: runhost.ErrBusy, want: runhost.ErrBusy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			rooms := gvg.NewMemoryRoomRepository()
			room := gvg.GvGRoom{ID: "room", Status: gvg.StatusRecruiting, MaxMembers: 2, PrizePool: 2}
			members := []gvg.GvGMember{{CharacterID: "leader", IsLeader: true}}
			if err := rooms.SaveRoom(ctx, room, members); err != nil {
				t.Fatal(err)
			}
			before, err := rooms.GetRoom(ctx, room.ID)
			if err != nil {
				t.Fatal(err)
			}
			chars := newMockCharRepo()
			chars.characters["applicant"] = createTestCharacter("applicant", "Applicant", 100, 0)
			chars.lookupErr = tc.characterErr
			guilds := newMockGuildRepo()
			guilds.lookupErr = tc.guildErr
			svc, err := gvg.NewService(rooms, newMockStandingRepo(), guilds, chars, &mockBattleEngine{})
			if err != nil {
				t.Fatal(err)
			}
			svc.SetEntryCheck(func(context.Context, string) error { return tc.runErr })

			for _, operation := range []struct {
				name string
				call func() (gvg.RoomDetail, error)
			}{
				{"create", func() (gvg.RoomDetail, error) {
					return svc.CreateRoom(ctx, "applicant", gvg.CreateRoomRequest{Name: "NewRoom"})
				}},
				{"join", func() (gvg.RoomDetail, error) { return svc.JoinRoom(ctx, "applicant", room.ID, "") }},
			} {
				t.Run(operation.name, func(t *testing.T) {
					_, err := operation.call()
					if !errors.Is(err, tc.want) || errors.Is(err, gvg.ErrAlreadyInRoom) != (tc.want == runhost.ErrBusy) {
						t.Fatalf("admission returned %v, want %v", err, tc.want)
					}
					after, err := rooms.GetRoom(ctx, room.ID)
					if err != nil || !reflect.DeepEqual(after, before) {
						t.Fatalf("room state changed: %+v, %v", after, err)
					}
					if listed, err := rooms.ListRooms(ctx); err != nil || len(listed) != 1 {
						t.Fatalf("room list changed: %+v, %v", listed, err)
					}
					if roomID, err := rooms.GetCharacterRoom(ctx, "applicant"); !errors.Is(err, gvg.ErrRoomNotFound) {
						t.Fatalf("applicant mapping changed: %q, %v", roomID, err)
					}
				})
			}
		})
	}
}

func TestCreateRoom(t *testing.T) {
	ctx := context.Background()
	roomRepo := gvg.NewMemoryRoomRepository()
	standingRepo := newMockStandingRepo()
	guildRepo := newMockGuildRepo()
	charRepo := newMockCharRepo()
	battleEngine := &mockBattleEngine{outcome: corebattle.OutcomeWin}

	svc, err := gvg.NewService(roomRepo, standingRepo, guildRepo, charRepo, battleEngine)
	if err != nil {
		t.Fatal(err)
	}

	// Register characters
	charRepo.characters["c1"] = createTestCharacter("c1", "Leader", 100, 0)
	charRepo.characters["c_dead"] = createTestCharacter("c_dead", "Dead", 0, 0)
	charRepo.characters["c_tired"] = createTestCharacter("c_tired", "Tired", 100, 100)
	charRepo.characters["c_friendly"] = createTestCharacter("c_friendly", "Friendly", 100, 0)

	// Register guilds
	guildRepo.guilds["g1"] = guild.Guild{ID: "g1", Name: "Crimson", Color: "#FF3333"}
	guildRepo.charGuilds["c1"] = "g1"

	guildRepo.guilds["g_white"] = guild.Guild{ID: "g_white", Name: "WhiteGuild", Color: "#FFFFFF"}
	guildRepo.charGuilds["c_friendly"] = "g_white"

	t.Run("fails if character not in guild", func(t *testing.T) {
		charRepo.characters["c_no_guild"] = createTestCharacter("c_no_guild", "NoGuild", 100, 0)
		_, err := svc.CreateRoom(ctx, "c_no_guild", gvg.CreateRoomRequest{Name: "GvGArena"})
		if !errors.Is(err, gvg.ErrActorNotInGuild) {
			t.Fatalf("expected ErrActorNotInGuild, got %v", err)
		}
	})

	t.Run("fails if guild has friendly color #FFFFFF", func(t *testing.T) {
		_, err := svc.CreateRoom(ctx, "c_friendly", gvg.CreateRoomRequest{Name: "GvGArena"})
		if !errors.Is(err, gvg.ErrFriendlyGuildCannotBattle) {
			t.Fatalf("expected ErrFriendlyGuildCannotBattle, got %v", err)
		}
	})

	t.Run("fails if unconscious or exhausted", func(t *testing.T) {
		guildRepo.charGuilds["c_dead"] = "g1"
		guildRepo.charGuilds["c_tired"] = "g1"

		_, err := svc.CreateRoom(ctx, "c_dead", gvg.CreateRoomRequest{Name: "GvGArena"})
		if !errors.Is(err, gvg.ErrCharacterUnconscious) {
			t.Fatalf("expected ErrCharacterUnconscious, got %v", err)
		}

		_, err = svc.CreateRoom(ctx, "c_tired", gvg.CreateRoomRequest{Name: "GvGArena"})
		if !errors.Is(err, gvg.ErrCharacterExhausted) {
			t.Fatalf("expected ErrCharacterExhausted, got %v", err)
		}
	})

	t.Run("fails on invalid room name per legacy quest rules", func(t *testing.T) {
		for _, invalid := range []string{
			"",
			" ",
			" room",
			"room ",
			"room 1",
			"ギルド　戦",
			"room@1",
			"＠ギルド戦",
			"room/1",
			"room<1>",
			"room\x001",
			"room\u200B1",
			"room\u202E1",
			"Z\u20D0\u20D1\u20D2",
			strings.Repeat("あ", 51),
		} {
			if _, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: invalid}); !errors.Is(err, gvg.ErrInvalidRoomName) {
				t.Errorf("CreateRoom(%q) = %v, want ErrInvalidRoomName", invalid, err)
			}
		}
	})

	t.Run("rejects speeds other than 3, 18 and 25 (quest.cgi:551)", func(t *testing.T) {
		for _, speed := range []int{-1, 7, 12} {
			if _, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "Speedy", Speed: speed}); !errors.Is(err, gvg.ErrInvalidSpeed) {
				t.Errorf("CreateRoom(speed %d) = %v, want ErrInvalidSpeed", speed, err)
			}
		}
	})

	t.Run("normalizes valid room name with NFC", func(t *testing.T) {
		charRepo.characters["c_nfc"] = createTestCharacter("c_nfc", "NFCLdr", 100, 0)
		guildRepo.charGuilds["c_nfc"] = "g1"
		detail, err := svc.CreateRoom(ctx, "c_nfc", gvg.CreateRoomRequest{Name: "か\u3099Ka\u0301"})
		if err != nil {
			t.Fatalf("CreateRoom NFC failed: %v", err)
		}
		if detail.Room.Name != "がKa" {
			t.Errorf("expected normalized room name %q, got %q", "がKa", detail.Room.Name)
		}
	})

	t.Run("successfully creates room with initial 2 GP prize pool", func(t *testing.T) {
		detail, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{
			Name:       "CrimsonClanWar",
			MaxMembers: 8,
			TargetWins: 2,
		})
		if err != nil {
			t.Fatal(err)
		}

		if detail.Room.PrizePool != 2 || detail.Room.Speed != gvg.DefaultSpeed {
			t.Errorf("expected initial prize pool 2 GP and the default speed, got %d / %d", detail.Room.PrizePool, detail.Room.Speed)
		}
		if detail.Room.Status != gvg.StatusRecruiting {
			t.Errorf("expected status recruiting, got %s", detail.Room.Status)
		}
		if len(detail.Members) != 1 {
			t.Fatalf("expected 1 member, got %d", len(detail.Members))
		}
		if detail.Members[0].GuildColor != "#FF3333" {
			t.Errorf("expected leader guild color #FF3333, got %s", detail.Members[0].GuildColor)
		}

		// Character is mapped to active room
		inRoom, err := svc.GetCharacterRoom(ctx, "c1")
		if err != nil || inRoom.Room.ID != detail.Room.ID {
			t.Fatalf("expected character mapped to room %s, got %v", detail.Room.ID, err)
		}
	})

	t.Run("fails if character already in active room", func(t *testing.T) {
		_, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "Duplicate"})
		if !errors.Is(err, gvg.ErrAlreadyInRoom) {
			t.Fatalf("expected ErrAlreadyInRoom, got %v", err)
		}
	})
}

func TestJoinAndLeaveRoom(t *testing.T) {
	ctx := context.Background()
	roomRepo := gvg.NewMemoryRoomRepository()
	standingRepo := newMockStandingRepo()
	guildRepo := newMockGuildRepo()
	charRepo := newMockCharRepo()
	battleEngine := &mockBattleEngine{outcome: corebattle.OutcomeWin}

	svc, _ := gvg.NewService(roomRepo, standingRepo, guildRepo, charRepo, battleEngine)

	charRepo.characters["c1"] = createTestCharacter("c1", "Leader", 100, 0)
	charRepo.characters["c2"] = createTestCharacter("c2", "Joiner", 100, 0)
	charRepo.characters["c3"] = createTestCharacter("c3", "Third", 100, 0)

	guildRepo.guilds["g1"] = guild.Guild{ID: "g1", Name: "Crimson", Color: "#FF3333"}
	guildRepo.charGuilds["c1"] = "g1"

	guildRepo.guilds["g2"] = guild.Guild{ID: "g2", Name: "Azure", Color: "#33CCFF"}
	guildRepo.charGuilds["c2"] = "g2"
	guildRepo.charGuilds["c3"] = "g2"

	detail, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{
		Name:       "TestGvG",
		Password:   "secret",
		MaxMembers: 2,
		TargetWins: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("fails join with wrong password", func(t *testing.T) {
		_, err := svc.JoinRoom(ctx, "c2", detail.Room.ID, "wrong")
		if !errors.Is(err, gvg.ErrInvalidPassword) {
			t.Fatalf("expected ErrInvalidPassword, got %v", err)
		}
	})

	t.Run("successful join adds 1 GP to prize pool and adopts guild color", func(t *testing.T) {
		joined, err := svc.JoinRoom(ctx, "c2", detail.Room.ID, "secret")
		if err != nil {
			t.Fatal(err)
		}
		if joined.Room.PrizePool != 3 { // 2 initial + 1 joiner = 3 GP
			t.Errorf("expected prize pool 3 GP, got %d", joined.Room.PrizePool)
		}
		if len(joined.Members) != 2 {
			t.Fatalf("expected 2 members, got %d", len(joined.Members))
		}
		if joined.Members[1].GuildColor != "#33CCFF" {
			t.Errorf("expected joiner guild color #33CCFF, got %s", joined.Members[1].GuildColor)
		}
		if listed, err := svc.ListRooms(ctx); err != nil || len(listed) != 1 || !slices.Equal(listed[0].MemberNames, []string{"Leader", "Joiner"}) {
			t.Fatalf("listed member names: %+v %v", listed, err)
		}
	})

	t.Run("fails join when room is full", func(t *testing.T) {
		_, err := svc.JoinRoom(ctx, "c3", detail.Room.ID, "secret")
		if !errors.Is(err, gvg.ErrRoomFull) {
			t.Fatalf("expected ErrRoomFull, got %v", err)
		}
	})

	t.Run("regular member leaves pre-start room and deducts 2 GP", func(t *testing.T) {
		_, err := svc.LeaveRoom(ctx, "c2", detail.Room.ID)
		if err != nil {
			t.Fatal(err)
		}
		afterLeave, err := svc.GetRoom(ctx, detail.Room.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(afterLeave.Members) != 1 {
			t.Fatalf("expected 1 member left, got %d", len(afterLeave.Members))
		}
		if afterLeave.Room.PrizePool != 1 {
			t.Errorf("expected prize pool reduced by 2 GP (3 -> 1), got %d", afterLeave.Room.PrizePool)
		}
	})

	t.Run("last member leaves and disbands room", func(t *testing.T) {
		_, err := svc.LeaveRoom(ctx, "c1", detail.Room.ID)
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.GetRoom(ctx, detail.Room.ID)
		if !errors.Is(err, gvg.ErrRoomNotFound) {
			t.Fatalf("expected ErrRoomNotFound after disband, got %v", err)
		}
	})
}

func TestGvGMatchFlow(t *testing.T) {
	ctx := context.Background()
	roomRepo := gvg.NewMemoryRoomRepository()
	standingRepo := newMockStandingRepo()
	guildRepo := newMockGuildRepo()
	charRepo := newMockCharRepo()
	battleEngine := &mockBattleEngine{outcome: corebattle.OutcomeWin}

	svc, _ := gvg.NewService(roomRepo, standingRepo, guildRepo, charRepo, battleEngine)

	charRepo.characters["c1"] = createTestCharacter("c1", "Leader Crimson", 50, 0)
	charRepo.characters["c2"] = createTestCharacter("c2", "Ally Crimson", 60, 0)
	charRepo.characters["c3"] = createTestCharacter("c3", "Enemy Azure", 70, 0)

	guildRepo.guilds["g_crimson"] = guild.Guild{ID: "g_crimson", Name: "Crimson", Color: "#FF3333"}
	guildRepo.charGuilds["c1"] = "g_crimson"
	guildRepo.charGuilds["c2"] = "g_crimson"

	guildRepo.guilds["g_azure"] = guild.Guild{ID: "g_azure", Name: "Azure", Color: "#33CCFF"}
	guildRepo.charGuilds["c3"] = "g_azure"

	detail, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{
		Name:       "WarOfTheGuilds",
		MaxMembers: 4,
		TargetWins: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("cannot start with only 1 participant", func(t *testing.T) {
		_, err := svc.StartMatch(ctx, "c1", detail.Room.ID)
		if !errors.Is(err, gvg.ErrNotEnoughParticipants) {
			t.Fatalf("expected ErrNotEnoughParticipants, got %v", err)
		}
	})

	// Add ally with same color
	_, err = svc.JoinRoom(ctx, "c2", detail.Room.ID, "")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("cannot start with only 1 guild color", func(t *testing.T) {
		_, err := svc.StartMatch(ctx, "c1", detail.Room.ID)
		if !errors.Is(err, gvg.ErrNeedAtLeastTwoGuilds) {
			t.Fatalf("expected ErrNeedAtLeastTwoGuilds, got %v", err)
		}
	})

	// Add opponent with different color
	_, err = svc.JoinRoom(ctx, "c3", detail.Room.ID, "")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("start match recovers HP and sets round 1 in progress", func(t *testing.T) {
		started, err := svc.StartMatch(ctx, "c1", detail.Room.ID)
		if err != nil {
			t.Fatal(err)
		}
		if started.Room.Status != gvg.StatusInProgress || started.Room.Round != 1 {
			t.Fatalf("expected in_progress round 1, got status=%s round=%d", started.Room.Status, started.Room.Round)
		}
		// Participant HP should be restored to MaxHP (100)
		for _, m := range started.Members {
			if m.HP != 100 {
				t.Errorf("expected HP restored to 100, got %d for %s", m.HP, m.CharacterName)
			}
		}
	})

	t.Run("advance round resolves combat and completes match on target wins", func(t *testing.T) {
		// Prize pool: 2 initial + 2 joiners (c2, c3) = 4 GP
		res, err := svc.AdvanceRound(ctx, "c1", detail.Room.ID, 1)
		if err != nil {
			t.Fatal(err)
		}

		if !res.MatchCompleted {
			t.Fatal("expected match to be completed on reaching 1 target win")
		}
		if res.Outcome != "match_won" {
			t.Errorf("expected outcome match_won, got %s", res.Outcome)
		}
		if res.OverallWinnerGuildID != "g_crimson" {
			t.Errorf("expected winner g_crimson, got %s", res.OverallWinnerGuildID)
		}

		// Verify Standings:
		// The deciding round receives only match settlement:
		//    - g_crimson (winner): +4 GP prize pool + (4 * 2 participants) = 12 GP, +1 Win, +1 Bronze Medal
		//    - g_azure (loser): +1 Loss, + (4 * 1 participant) = 4 GP
		stCrimson, err := standingRepo.GetOrCreateStanding(ctx, "g_crimson")
		if err != nil {
			t.Fatal(err)
		}
		if stCrimson.Wins != 1 {
			t.Errorf("expected 1 win for Crimson, got %d", stCrimson.Wins)
		}
		if stCrimson.BronzeMedals != 1 {
			t.Errorf("expected 1 bronze medal for Crimson, got %d", stCrimson.BronzeMedals)
		}
		if stCrimson.VictoryPoints != 12 {
			t.Errorf("expected 12 GP for Crimson, got %d", stCrimson.VictoryPoints)
		}

		stAzure, err := standingRepo.GetOrCreateStanding(ctx, "g_azure")
		if err != nil {
			t.Fatal(err)
		}
		if stAzure.Losses != 1 {
			t.Errorf("expected 1 loss for Azure, got %d", stAzure.Losses)
		}
		if stAzure.VictoryPoints != 4 {
			t.Errorf("expected 4 GP for Azure, got %d", stAzure.VictoryPoints)
		}
	})
}

func TestJoinRoom_GuildMemberLimit(t *testing.T) {
	ctx := context.Background()
	roomRepo := gvg.NewMemoryRoomRepository()
	standingRepo := newMockStandingRepo()
	guildRepo := newMockGuildRepo()
	charRepo := newMockCharRepo()
	battleEngine := &mockBattleEngine{outcome: corebattle.OutcomeWin}

	svc, err := gvg.NewService(roomRepo, standingRepo, guildRepo, charRepo, battleEngine)
	if err != nil {
		t.Fatal(err)
	}

	guildRepo.guilds["g1"] = guild.Guild{ID: "g1", Name: "GuildOne", Color: "#FF0000"}
	guildRepo.guilds["g2"] = guild.Guild{ID: "g2", Name: "GuildTwo", Color: "#0000FF"}

	// 5 characters for Guild 1: g1_1 (leader), g1_2, g1_3, g1_4, g1_5
	for i := 1; i <= 5; i++ {
		cID := fmt.Sprintf("c_g1_%d", i)
		charRepo.characters[cID] = createTestCharacter(cID, fmt.Sprintf("G1_Char%d", i), 100, 0)
		guildRepo.charGuilds[cID] = "g1"
	}

	// 5 characters for Guild 2: g2_1, g2_2, g2_3, g2_4, g2_5
	for i := 1; i <= 5; i++ {
		cID := fmt.Sprintf("c_g2_%d", i)
		charRepo.characters[cID] = createTestCharacter(cID, fmt.Sprintf("G2_Char%d", i), 100, 0)
		guildRepo.charGuilds[cID] = "g2"
	}

	detail, err := svc.CreateRoom(ctx, "c_g1_1", gvg.CreateRoomRequest{
		Name:       "GvGGuildMemberLimitTest",
		MaxMembers: 8,
		TargetWins: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	roomID := detail.Room.ID

	// 1. 同guild4人許可: 2nd, 3rd, 4th members of Guild 1 join successfully
	for i := 2; i <= 4; i++ {
		cID := fmt.Sprintf("c_g1_%d", i)
		res, joinErr := svc.JoinRoom(ctx, cID, roomID, "")
		if joinErr != nil {
			t.Fatalf("expected member %d of guild 1 to join successfully, got %v", i, joinErr)
		}
		if len(res.Members) != i {
			t.Fatalf("expected %d members, got %d", i, len(res.Members))
		}
	}

	// 2. 同guild5人拒否: 5th member of Guild 1 is rejected
	_, err5 := svc.JoinRoom(ctx, "c_g1_5", roomID, "")
	if !errors.Is(err5, gvg.ErrGuildMemberLimitExceeded) {
		t.Fatalf("expected ErrGuildMemberLimitExceeded for 5th member of guild 1, got %v", err5)
	}

	// 3. 拒否時membership不変: Verify membership and prize pool unchanged after rejection
	afterReject, err := svc.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterReject.Members) != 4 {
		t.Fatalf("expected member count to remain 4 after rejection, got %d", len(afterReject.Members))
	}
	// Initial prize 2 GP + 3 joiners * 1 GP = 5 GP
	if afterReject.Room.PrizePool != 5 {
		t.Fatalf("expected prize pool to remain 5 GP, got %d", afterReject.Room.PrizePool)
	}
	for _, m := range afterReject.Members {
		if m.CharacterID == "c_g1_5" {
			t.Fatalf("rejected character c_g1_5 should not be in room members")
		}
	}
	if _, err := svc.GetCharacterRoom(ctx, "c_g1_5"); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("expected c_g1_5 to have no active room, got %v", err)
	}

	// 4. 相手guild4人: 4 members of Guild 2 join successfully
	for i := 1; i <= 4; i++ {
		cID := fmt.Sprintf("c_g2_%d", i)
		res, joinErr := svc.JoinRoom(ctx, cID, roomID, "")
		if joinErr != nil {
			t.Fatalf("expected member %d of guild 2 to join successfully, got %v", i, joinErr)
		}
		expectedTotal := 4 + i
		if len(res.Members) != expectedTotal {
			t.Fatalf("expected %d total members, got %d", expectedTotal, len(res.Members))
		}
	}

	// Verify all 8 members are enrolled (4 from Guild 1, 4 from Guild 2)
	roomFinal, err := svc.GetRoom(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	if len(roomFinal.Members) != 8 {
		t.Fatalf("expected 8 members in room, got %d", len(roomFinal.Members))
	}
	// Initial 2 GP + 7 joiners * 1 GP = 9 GP
	if roomFinal.Room.PrizePool != 9 {
		t.Fatalf("expected prize pool 9 GP, got %d", roomFinal.Room.PrizePool)
	}

	// 5th member of Guild 2 fails because room is full (8/8)
	_, errFull := svc.JoinRoom(ctx, "c_g2_5", roomID, "")
	if !errors.Is(errFull, gvg.ErrRoomFull) {
		t.Fatalf("expected ErrRoomFull when room has 8 members, got %v", errFull)
	}
}

func TestGvG_PasswordVerifierContract(t *testing.T) {
	ctx := context.Background()
	roomRepo := gvg.NewMemoryRoomRepository()
	standingRepo := newMockStandingRepo()
	guildRepo := newMockGuildRepo()
	charRepo := newMockCharRepo()

	charRepo.characters["c1"] = createTestCharacter("c1", "Leader", 100, 0)
	charRepo.characters["c2"] = createTestCharacter("c2", "Joiner", 100, 0)
	charRepo.characters["c3"] = createTestCharacter("c3", "Third", 100, 0)
	guildRepo.guilds["g1"] = guild.Guild{ID: "g1", Name: "Red", Color: "#FF3333"}
	guildRepo.guilds["g2"] = guild.Guild{ID: "g2", Name: "Blue", Color: "#33CCFF"}
	guildRepo.charGuilds["c1"] = "g1"
	guildRepo.charGuilds["c2"] = "g2"
	guildRepo.charGuilds["c3"] = "g2"

	svc, err := gvg.NewService(roomRepo, standingRepo, guildRepo, charRepo, &mockBattleEngine{outcome: corebattle.OutcomeWin})
	if err != nil {
		t.Fatal(err)
	}

	// Whitespace + CR/LF-only password yields unprotected room.
	openRoom, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "OpenGvG", Password: "\r\n  ", MaxMembers: 4, TargetWins: 1})
	if err != nil {
		t.Fatalf("CreateRoom(blank): %v", err)
	}
	if openRoom.Room.PasswordHash != "" {
		t.Fatalf("expected empty PasswordHash, got %q", openRoom.Room.PasswordHash)
	}
	if _, err := svc.LeaveRoom(ctx, "c1", openRoom.Room.ID); err != nil {
		t.Fatal(err)
	}

	// Over-length password propagates ErrPasswordTooLong without saving room.
	if _, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "LongGvG", Password: strings.Repeat("a", 73), MaxMembers: 4, TargetWins: 1}); !errors.Is(err, coreplayer.ErrPasswordTooLong) {
		t.Fatalf("CreateRoom(>72 bytes) = %v, want ErrPasswordTooLong", err)
	}
	if _, err := svc.GetCharacterRoom(ctx, "c1"); !errors.Is(err, gvg.ErrRoomNotFound) {
		t.Fatalf("expected no active room on error, got %v", err)
	}

	// Protected room trims whitespace after StripLegacyText, stores bcrypt cost 12, and hides verifier in JSON.
	created, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "SecretGvG", Password: "\r\n  secret  ", MaxMembers: 4, TargetWins: 1})
	if err != nil {
		t.Fatalf("CreateRoom(protected): %v", err)
	}
	if !strings.HasPrefix(created.Room.PasswordHash, "$2a$12$") && !strings.HasPrefix(created.Room.PasswordHash, "$2b$12$") {
		t.Fatalf("expected bcrypt cost 12 hash, got %q", created.Room.PasswordHash)
	}
	raw, err := json.Marshal(created)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "password_hash") || strings.Contains(string(raw), created.Room.PasswordHash) {
		t.Fatalf("public JSON exposed verifier: %s", raw)
	}
	for _, bad := range []string{"", "wrong", strings.Repeat("a", 73)} {
		if _, err := svc.JoinRoom(ctx, "c2", created.Room.ID, bad); !errors.Is(err, gvg.ErrInvalidPassword) {
			t.Fatalf("JoinRoom(%q) = %v, want ErrInvalidPassword", bad, err)
		}
	}
	if _, err := svc.JoinRoom(ctx, "c2", created.Room.ID, " secret\n"); err != nil {
		t.Fatalf("JoinRoom(trimmed): %v", err)
	}

	// Non-bcrypt stored verifier fails closed and reports HasPassword=true.
	r := created.Room
	r.PasswordHash = strings.Repeat("a", 64)
	if err := roomRepo.SaveRoom(ctx, r, created.Members); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, "c3", r.ID, ""); !errors.Is(err, gvg.ErrInvalidPassword) {
		t.Fatalf("JoinRoom(legacy verifier) = %v, want ErrInvalidPassword", err)
	}
	list, err := svc.ListRooms(ctx)
	if err != nil || len(list) != 1 || !list[0].HasPassword {
		t.Fatalf("ListRooms(legacy verifier) = %+v, err=%v", list, err)
	}
}
