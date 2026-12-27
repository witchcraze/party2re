package main

import (
	"context"
	"errors"
	"slices"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/character"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/runhost"
)

// partySceneRecorder stages a Replay scene for a waiting Adventure lobby; every
// other room has none.
func partySceneRecorder(getParty func(context.Context, string) (party.PartyDetail, error), stages *adventure.StageCatalog, archive *replay.ArchiveService, characters placelog.SpeakerLookup) placelog.LobbySceneRecorder {
	return func(ctx context.Context, actor corecharacter.Character, partyID string, readLog func(context.Context) ([]placelog.Entry, error)) error {
		detail, err := getParty(ctx, partyID)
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
		if st, err := stages.FindByID(detail.Party.StageID); err == nil {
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
				leader, err := characters.FindByID(ctx, leaderID)
				return leader.Color, err
			},
		})
		return archive.StageLobbyScene(ctx, partyID, facts)
	}
}

// activeCharacterNames hides soft-banned characters from recipient name lookups
// while leaving CharacterRepository.FindByName unfiltered for rename uniqueness.
type activeCharacterNames struct {
	characters interface {
		FindByName(ctx context.Context, name string) (corecharacter.Character, error)
	}
	players character.PlayerReader
}

// characterNames is the one lookup every command resolves an addressed character through.
func (c *coreServices) characterNames() activeCharacterNames {
	return activeCharacterNames{characters: c.charRepo, players: c.playerRepo}
}

func (a activeCharacterNames) FindByName(ctx context.Context, name string) (corecharacter.Character, error) {
	char, err := a.characters.FindByName(ctx, name)
	if err != nil {
		return corecharacter.Character{}, err
	}
	player, err := a.players.FindByID(ctx, char.PlayerID)
	if errors.Is(err, coreplayer.ErrPlayerNotFound) || (err == nil && player.IsBanned()) {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	if err != nil {
		return corecharacter.Character{}, err
	}
	return char, nil
}

func newSpeechService(core *coreServices, soc *socServices, cmbt *cmbtServices, misc *miscServices) (*placelog.SpeechService, error) {
	runHosts := cmbt.runHosts()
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
		Names:       core.characterNames(),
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
		RecordWaitingRoomScene: cmbt.recordPartyScene,
		Invites: map[placelog.InviteKind]placelog.InviteRoute{
			placelog.InviteParty: {
				Lobby:  placelog.QuestLobbyPlace,
				Admit:  admitActivity(cmbt.party, "party_invite", party.ErrCharacterNotInParty),
				Record: cmbt.recordPartyScene,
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
