package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/replay"
)

// A kick whose wait write failed is finished by the target's next command and
// never by an observation.
func TestDepartureRecoveryProductionWiring(t *testing.T) {
	for _, kind := range []string{"casino", "pvp"} {
		t.Run(kind, func(t *testing.T) {
			fault := &valkeyCommandFault{Client: newIsolatedValkeyClient(t)}
			f := newHookWiringFixture(t, fault)
			peer := createAdditionalTestCharacter(t, f)
			ctx := context.Background()
			for _, member := range []corecharacter.Character{f.char, peer} {
				member.Money = 10000
				if err := f.core.charRepo.Update(ctx, member); err != nil {
					t.Fatal(err)
				}
				if _, _, err := f.misc.casino.ExchangeGoldToCoins(ctx, member.ID, 100); err != nil {
					t.Fatal(err)
				}
			}
			var kick func() error
			var lobby, room placelog.Place
			if kind == "casino" {
				lobby = placelog.CasinoLobbyPlace
				created, err := f.misc.casino.CreateRoom(ctx, f.char.ID, casino.CreateRoomRequest{Name: "Recovery", GameType: casino.GameTypeHighLow, Speed: casino.SpeedNormal, MaxPlayers: 4, Rate: 10})
				if err != nil {
					t.Fatal(err)
				}
				room = placelog.Place{Kind: placelog.KindCasinoRoom, ID: created.Room.ID}
				if _, err := f.misc.casino.JoinRoom(ctx, created.Room.ID, peer.ID, ""); err != nil {
					t.Fatal(err)
				}
				kick = func() error {
					return f.misc.casino.KickMember(ctx, created.Room.ID, f.char.ID, peer.ID)
				}
			} else {
				lobby = placelog.QuestLobbyPlace
				created, err := f.cmbt.pvp.CreateRoom(ctx, f.char.ID, pvp.CreateRoomRequest{Name: questName("Recovery"), Bet: 10})
				if err != nil {
					t.Fatal(err)
				}
				room = placelog.Place{Kind: placelog.KindQuestRoom, ID: created.Room.ID}
				if _, err := f.cmbt.pvp.JoinRoom(ctx, peer.ID, created.Room.ID, ""); err != nil {
					t.Fatal(err)
				}
				kick = func() error {
					_, err := f.cmbt.pvp.KickMember(ctx, created.Room.ID, f.char.ID, peer.ID)
					return err
				}
			}

			failure := errors.New("wait write rejected")
			waitKey := timer.PrefixTimer + timer.CategoryActionWait + ":" + peer.ID
			fault.before = func(_ context.Context, args []string) error {
				if slices.Contains(args, waitKey) {
					return failure
				}
				return nil
			}
			if err := kick(); !errors.Is(err, failure) {
				t.Fatalf("kick = %v, want the injected wait failure", err)
			}
			fault.before = nil

			pc := newPlayerContext(f.core, f.soc, f.econ, f.cmbt, f.misc, playercontext.WithActionWait(f.soc.timer, playercontext.DefaultActionWait))
			if got, err := pc.Query(ctx, peer.ID, peer.PlayerID); err == nil && got.Snapshot.ActionWait != 0 {
				t.Fatalf("observation finished the kick: %+v", got.Snapshot)
			}
			assertKickRows(t, f, lobby, room, peer, 0)
			got, err := pc.QueryForCommand(ctx, peer.ID, peer.PlayerID)
			if err != nil || got.Snapshot.ActionWait <= timer.DefaultKickWait || len(got.Snapshot.Activities) != 0 {
				t.Fatalf("command preflight left the kick unfinished: %+v %v", got.Snapshot, err)
			}
			assertKickRows(t, f, lobby, room, peer, 1)
		})
	}
}

// assertKickRows checks the target's private lobby notice and the leader's room row.
func assertKickRows(t *testing.T, f hookWiringFixture, lobby, room placelog.Place, target corecharacter.Character, want int) {
	t.Helper()
	notices, err := f.soc.placeLog.ReadAll(t.Context(), lobby)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := f.soc.placeLog.ReadAll(t.Context(), room)
	if err != nil {
		t.Fatal(err)
	}
	if len(notices) != want || len(rows) != want {
		t.Fatalf("notices %+v, room rows %+v, want %d each", notices, rows, want)
	}
	if want == 1 && (notices[0].RecipientCharacterID != target.ID || rows[0].SpeakerCharacterID != f.char.ID || rows[0].Color != f.char.Color || !strings.HasPrefix(rows[0].Text, "＠きっく>"+target.Name)) {
		t.Fatalf("notice %+v, room row %+v", notices[0], rows[0])
	}
}

// A Party kick writes its rows and stages the Replay scene without HTTP.
func TestPartyKickProductionWiring(t *testing.T) {
	client := newIsolatedValkeyClient(t)
	f := newHookWiringFixture(t, client)
	peer := createAdditionalTestCharacter(t, f)
	ctx := t.Context()
	created, err := f.cmbt.party.CreateParty(ctx, f.char.ID, party.CreatePartyRequest{Name: questName("KickParty"), StageID: "stage-00", Speed: 18, MaxMembers: 4})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.cmbt.party.JoinParty(ctx, created.Party.ID, peer.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.cmbt.party.KickMember(ctx, created.Party.ID, f.char.ID, peer.ID); err != nil {
		t.Fatal(err)
	}
	if wait, err := f.soc.timer.GetRemainingLock(ctx, timer.CategoryActionWait, peer.ID); err != nil || wait <= timer.DefaultKickWait {
		t.Fatalf("kick wait %v, %v, want the configured wait", wait, err)
	}
	assertKickRows(t, f, placelog.QuestLobbyPlace, placelog.Place{Kind: placelog.KindQuestRoom, ID: created.Party.ID}, peer, 1)
	scenes, err := replay.NewValkeyLobbySceneStore(client, timer.RoomIdle{}).Read(ctx, created.Party.ID)
	if err != nil || len(scenes) != 1 {
		t.Fatalf("staged scenes %+v, %v, want one", scenes, err)
	}
}

// A Party leave writes its rows without HTTP, and an Adventure lobby then stages
// the Replay scene of the members who stay.
func TestPartyLeaveProductionWiring(t *testing.T) {
	client := newIsolatedValkeyClient(t)
	f := newHookWiringFixture(t, client)
	peer := createAdditionalTestCharacter(t, f)
	ctx := t.Context()
	name := questName("LeaveParty")
	created, err := f.cmbt.party.CreateParty(ctx, f.char.ID, party.CreatePartyRequest{Name: name, StageID: "stage-00", Speed: 18, MaxMembers: 4})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.cmbt.party.JoinParty(ctx, created.Party.ID, peer.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.cmbt.party.LeaveParty(ctx, created.Party.ID, f.char.ID); err != nil {
		t.Fatal(err)
	}
	rows, err := f.soc.placeLog.ReadAll(ctx, placelog.Place{Kind: placelog.KindQuestRoom, ID: created.Party.ID})
	if err != nil || len(rows) != 2 || rows[0].Name != "＠" || rows[0].Text != name+"のリーダーは"+peer.Name+"に引き継がれました。" ||
		rows[1].SpeakerCharacterID != f.char.ID || rows[1].Color != f.char.Color || rows[1].Text != "＠にげる" {
		t.Fatalf("rows %+v, %v", rows, err)
	}
	staged, err := replay.NewValkeyLobbySceneStore(client, timer.RoomIdle{}).Read(ctx, created.Party.ID)
	if err != nil || len(staged) != 1 {
		t.Fatalf("staged scenes %+v, %v, want one", staged, err)
	}
	var scene struct {
		Members  []struct{ Name string }
		Comments []struct{ Text string }
	}
	if err := json.Unmarshal([]byte(staged[0].SceneJSON), &scene); err != nil {
		t.Fatal(err)
	}
	if len(scene.Members) != 1 || scene.Members[0].Name != peer.Name || len(scene.Comments) != 2 || scene.Comments[1].Text != "＠にげる" {
		t.Fatalf("scene %s", staged[0].SceneJSON)
	}
}

// Challenge and Dungeon lobbies stage no scene.
func TestPartySceneRecorderSkipsOtherLobbies(t *testing.T) {
	for _, kind := range []string{party.KindChallenge, party.KindDungeon} {
		record := partySceneRecorder(func(context.Context, string) (party.PartyDetail, error) {
			return party.PartyDetail{Party: party.Party{ID: "p", Kind: kind}}, nil
		}, nil, nil, nil)
		if err := record(t.Context(), corecharacter.Character{ID: "c"}, "p", func(context.Context) ([]placelog.Entry, error) {
			t.Errorf("%s lobby read its log", kind)
			return nil, nil
		}); err != nil {
			t.Error(err)
		}
	}
}
