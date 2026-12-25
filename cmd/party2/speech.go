package main

import (
	"context"
	"errors"
	"slices"

	"github.com/witchcraze/party2re/internal/casino"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/runhost"
)

func newSpeechService(core *coreServices, soc *socServices, cmbt *cmbtServices, misc *miscServices) (*placelog.SpeechService, error) {
	runHosts := cmbt.runHosts()
	recordPartyScene := func(ctx context.Context, actor corecharacter.Character, partyID string, readLog func(context.Context) ([]placelog.Entry, error)) error {
		detail, err := cmbt.party.GetParty(ctx, partyID)
		if errors.Is(err, party.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if detail.Party.Kind != "" {
			return nil
		}
		logRows, err := readLog(ctx)
		if err != nil {
			return err
		}
		stageName := ""
		if st, err := cmbt.stages.FindByID(detail.Party.StageID); err == nil {
			stageName = st.Name
		}
		members := make([]corebattle.LifetimeActor, 0, len(detail.Members))
		for _, m := range detail.Members {
			members = append(members, m.BattleActor)
		}
		facts := replay.BuildLobbySceneFacts(ctx, replay.LobbySceneInput{
			PartyID:    partyID,
			ActorID:    actor.ID,
			ActorColor: actor.Color,
			LeaderID:   detail.Party.LeaderCharacterID,
			StageID:    detail.Party.StageID,
			StageName:  stageName,
			Season:     detail.Party.Season,
			Members:    members,
			Log:        logRows,
			LeaderColor: func(ctx context.Context, leaderID string) (string, error) {
				leader, err := core.charRepo.FindByID(ctx, leaderID)
				return leader.Color, err
			},
		})
		_, err = cmbt.replay.StageLobbyScene(ctx, partyID, facts)
		return err
	}
	admitActivity := func(source playercontext.ActivitySource, action string, denied error) placelog.InviteAdmission {
		return func(ctx context.Context, playerID, characterID, roomID string) error {
			act, err := source.ReadActivity(ctx, playerID, characterID)
			if err != nil {
				return err
			}
			if act == nil || act.ID != roomID || !slices.Contains(act.Actions, action) {
				return denied
			}
			return nil
		}
	}
	return placelog.NewSpeechService(placelog.SpeechConfig{
		Log:         soc.placeLog,
		Members:     soc.placeMembers,
		Speakers:    core.charRepo,
		Names:       core.charRepo,
		CasinoRenew: misc.casino.RenewRoom,
		WaitingRooms: []placelog.WaitingRoom{
			{Renew: cmbt.party.RenewLobby, NotFound: party.ErrNotFound},
			{Renew: cmbt.pvp.RenewRoom, NotFound: pvp.ErrRoomNotFound},
			{Renew: cmbt.gvg.RenewRoom, NotFound: gvg.ErrRoomNotFound},
		},
		RunSpeak: func(ctx context.Context, speech placelog.RunSpeech) error {
			return runHosts.Speak(ctx, runhost.Speech{
				PlayerID: speech.PlayerID, ActorID: speech.ActorID, RoomID: speech.RoomID, Text: speech.Text, RecipientID: speech.RecipientID,
			})
		},
		RecordWaitingRoomScene: recordPartyScene,
		Invites: map[placelog.InviteKind]placelog.InviteRoute{
			placelog.InviteParty: {
				Lobby:  placelog.QuestLobbyPlace,
				Admit:  admitActivity(cmbt.party, "party_invite", party.ErrCharacterNotInParty),
				Record: recordPartyScene,
			},
			placelog.InvitePvP: {
				Lobby: placelog.QuestLobbyPlace,
				Admit: admitActivity(cmbt.pvp, "pvp_invite", pvp.ErrCharacterNotInRoom),
			},
			placelog.InviteGvG: {
				Lobby: placelog.QuestLobbyPlace,
				Admit: admitActivity(cmbt.gvg, "gvg_invite", gvg.ErrCharacterNotInRoom),
			},
			placelog.InviteRun: {
				Lobby: placelog.QuestLobbyPlace,
				Admit: func(ctx context.Context, playerID, characterID, roomID string) error {
					obs, err := runHosts.ObserveRun(ctx, playerID, characterID)
					if err != nil {
						return err
					}
					if obs == nil || obs.RunID != roomID || !slices.Contains(playercontext.RunActivity(obs).Actions, "run_invite") {
						return runhost.ErrNotParticipant
					}
					return nil
				},
				Record: func(ctx context.Context, actor corecharacter.Character, roomID string, readLog func(context.Context) ([]placelog.Entry, error)) error {
					lobby, err := readLog(ctx)
					if err != nil {
						return err
					}
					return runHosts.RecordInvite(ctx, runhost.Invite{
						PlayerID: actor.PlayerID, ActorID: actor.ID, RunID: roomID, Lobby: lobby,
					})
				},
			},
			placelog.InviteCasino: {
				Lobby: placelog.CasinoLobbyPlace,
				Admit: admitActivity(misc.casino, "casino_room_invite", casino.ErrMemberNotFound),
			},
		},
	})
}
