package http

import (
	"fmt"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/challenge"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
)

func TestRejectionSitesUseConsistentMessageLanguage(t *testing.T) {
	cases := []struct {
		name    string
		fn      func(error) (int, ErrorDetail)
		err     error
		status  int
		code    string
		message string
	}{
		{"gvgRunRejection already started", gvgRunRejection, gvg.ErrMatchAlreadyStarted, 422, "GVG_MATCH_ALREADY_STARTED", "The guild battle has already started."},
		{"gvgKickRejection already started", gvgKickRejection, gvg.ErrMatchAlreadyStarted, 422, "GVG_MATCH_ALREADY_STARTED", kickStartedMessage},
		{"gvgLeaveRejection room not found", gvgLeaveRejection, gvg.ErrRoomNotFound, 404, "GVG_ROOM_NOT_FOUND", "GvG room not found."},
		{"gvgEntryRejection room not found", gvgEntryRejection, gvg.ErrRoomNotFound, 404, "GVG_ROOM_NOT_FOUND", "That guild battle room has already disbanded. Reload the list."},
		{"partyLobbyRejection not leader", partyLobbyRejection, party.ErrNotPartyLeader, 403, "PARTY_NOT_LEADER", "Only the party leader can do that."},
		{"partyKickRejection not leader", partyKickRejection, party.ErrNotPartyLeader, 403, "PARTY_NOT_LEADER", kickNotLeaderMessage},
		{"runRejection party not recruiting", runRejection, party.ErrPartyNotRecruiting, 409, "PARTY_NOT_RECRUITING", "The party is no longer recruiting."},
		{"partyLobbyRejection not recruiting", partyLobbyRejection, party.ErrPartyNotRecruiting, 409, "PARTY_NOT_RECRUITING", "You cannot join a party already in progress."},
		{"partyKickRejection not recruiting", partyKickRejection, party.ErrPartyNotRecruiting, 409, "PARTY_NOT_RECRUITING", kickStartedMessage},
		{"pvpRunRejection already started", pvpRunRejection, pvp.ErrMatchAlreadyStarted, 422, "PVP_MATCH_ALREADY_STARTED", "The arena battle has already started."},
		{"pvpKickRejection already started", pvpKickRejection, pvp.ErrMatchAlreadyStarted, 422, "PVP_MATCH_ALREADY_STARTED", kickStartedMessage},
		{"pvpLeaveRejection room not found", pvpLeaveRejection, pvp.ErrRoomNotFound, 404, "PVP_ROOM_NOT_FOUND", "PvP room not found."},
		{"pvpKickRejection room not found", pvpKickRejection, pvp.ErrRoomNotFound, 404, "PVP_ROOM_NOT_FOUND", "PvP room not found."},
		{"pvpEntryRejection room not found", pvpEntryRejection, pvp.ErrRoomNotFound, 404, "PVP_ROOM_NOT_FOUND", "That arena room has already disbanded. Reload the list."},
		{"runRejection forbidden", runRejection, runhost.ErrForbidden, 403, "RUN_FORBIDDEN", "This character cannot perform that run command."},
		{"runRejection adventure leader only", runRejection, adventure.ErrLeaderOnly, 403, "RUN_NOT_LEADER", "Only the party leader can advance first."},
		{"challengeRunRejection leader only", challengeRunRejection, challenge.ErrLeaderOnly, 403, "RUN_NOT_LEADER", "Only the party leader can advance first."},
		{"dungeonRunRejection leader only", dungeonRunRejection, dungeon.ErrLeaderOnly, 403, "RUN_NOT_LEADER", "Only the party leader can advance first."},
		{"challengeRunRejection enemies remain", challengeRunRejection, challenge.ErrEnemiesRemain, 422, "RUN_ENEMIES_REMAIN", "Defeat all enemies before advancing to the next level."},
		{"dungeonRunRejection combat active", dungeonRunRejection, dungeon.ErrCombatActive, 422, "RUN_ENEMIES_REMAIN", "Defeat all enemies before advancing."},
		{"dungeonRunRejection exhausted", dungeonRunRejection, dungeon.ErrMovementExhausted, 422, "DUNGEON_ROUND_LIMIT", "You reached the action limit. Use Flee to leave the room."},
		{"challengeCreateRejection stocked level-up", challengeCreateRejection, challenge.ErrPendingLevelUp, 422, "PARTY_LEVEL_UP_STOCKED", "You cannot take a challenge while a level-up is pending. Finish leveling up first."},
		{"sealingJoinRejection sealed", sealingJoinRejection, boss.ErrSealed, 422, "SEALING_ROOM_SEALED", "This sealing room is already sealed."},
		{"sealingRunRejection enemies remain", sealingRunRejection, boss.ErrEnemiesRemain, 422, "SEALING_ENEMIES_REMAIN", "Defeat all enemies before sealing."},
		{"sealingRunRejection sealed", sealingRunRejection, boss.ErrSealed, 422, "SEALING_ROOM_SEALED", "The seal is complete. Use Flee to leave the room."},
		{"spectateRejection not found", spectateRejection, runhost.ErrNotFound, 404, "SPECTATE_ROOM_NOT_FOUND", "The quest you tried to watch has already disbanded. Reload the list."},
		{"spectateRejection not allowed", spectateRejection, runhost.ErrSpectatorsNotAllowed, 403, "SPECTATE_NOT_ALLOWED", "Spectators are not allowed in this quest."},
		{"spectateRejection password mismatch", spectateRejection, runhost.ErrInvalidPassword, 403, "SPECTATE_PASSWORD_MISMATCH", "The spectator password is incorrect."},
		{"runRejection job recall", runRejection, &runhost.JobRecallSelectionError{ActorName: "Hero"}, 422, "RUN_JOB_RECALL_UNAVAILABLE", "Hero has no recorded jobs to recall."},
		{"runRejection quest finished", runRejection, adventure.ErrQuestFinished, 422, "RUN_FINISHED", "The quest is over. Use Flee to leave the room."},
		{"runRejection invalid floor action", runRejection, adventure.ErrInvalidFloorAction, 422, "RUN_OPERATION_UNAVAILABLE", "That operation is not available now."},
		{"runRejection unavailable", runRejection, runhost.ErrUnavailable, 422, "RUN_OPERATION_UNAVAILABLE", "That operation is not available now."},
		{"runRejection choice unavailable", runRejection, corebattle.ErrChoiceUnavailable, 422, "RUN_OPERATION_UNAVAILABLE", "That operation is not available now."},
		{"runRejection travel in an unknown mode", runRejection, fmt.Errorf("%w: %w", corebattle.ErrChoiceUnavailable, adventure.ErrInvalidCrawlMode), 422, "RUN_OPERATION_UNAVAILABLE", "That operation is not available now."},
		{"runRejection no battle target", runRejection, corebattle.ErrNoBattleTarget, 422, "RUN_OPERATION_UNAVAILABLE", "That operation is not available now."},
		{"runRejection internal unmapped", runRejection, corebattle.ErrInternal, 0, "", ""},
		{"runRejection missing dependency unmapped", runRejection, runhost.ErrMissingDependency, 0, "", ""},
		{"dungeonRunRejection unavailable", dungeonRunRejection, dungeon.ErrNotStarted, 422, "RUN_OPERATION_UNAVAILABLE", "That operation is not available now."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, detail := tc.fn(tc.err)
			if status != tc.status || detail.Code != tc.code || detail.Message != tc.message {
				t.Fatalf("got (%d, %q, %q), want (%d, %q, %q)", status, detail.Code, detail.Message, tc.status, tc.code, tc.message)
			}
		})
	}
}
