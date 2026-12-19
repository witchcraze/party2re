package http

import (
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/challenge"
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
		{"gvgRunRejection already started", gvgRunRejection, gvg.ErrMatchAlreadyStarted, 422, "GVG_MATCH_ALREADY_STARTED", "ギルド戦はすでに始まっています"},
		{"gvgKickRejection already started", gvgKickRejection, gvg.ErrMatchAlreadyStarted, 422, "GVG_MATCH_ALREADY_STARTED", kickStartedMessage},
		{"gvgLeaveRejection room not found", gvgLeaveRejection, gvg.ErrRoomNotFound, 404, "GVG_ROOM_NOT_FOUND", "ギルド戦の部屋が見つかりません"},
		{"gvgEntryRejection room not found", gvgEntryRejection, gvg.ErrRoomNotFound, 404, "GVG_ROOM_NOT_FOUND", "参加しようとしたクエストは、解散してしまったようです"},
		{"partyLobbyRejection not leader", partyLobbyRejection, party.ErrNotPartyLeader, 403, "PARTY_NOT_LEADER", "この操作を行えるのはパーティーリーダーだけです"},
		{"partyKickRejection not leader", partyKickRejection, party.ErrNotPartyLeader, 403, "PARTY_NOT_LEADER", kickNotLeaderMessage},
		{"runRejection party not recruiting", runRejection, party.ErrPartyNotRecruiting, 409, "PARTY_NOT_RECRUITING", "このパーティーの募集は終了しています"},
		{"partyLobbyRejection not recruiting", partyLobbyRejection, party.ErrPartyNotRecruiting, 409, "PARTY_NOT_RECRUITING", "クエスト途中から参加することはできません"},
		{"partyKickRejection not recruiting", partyKickRejection, party.ErrPartyNotRecruiting, 409, "PARTY_NOT_RECRUITING", kickStartedMessage},
		{"pvpRunRejection already started", pvpRunRejection, pvp.ErrMatchAlreadyStarted, 422, "PVP_MATCH_ALREADY_STARTED", "対戦はすでに始まっています"},
		{"pvpKickRejection already started", pvpKickRejection, pvp.ErrMatchAlreadyStarted, 422, "PVP_MATCH_ALREADY_STARTED", kickStartedMessage},
		{"pvpLeaveRejection room not found", pvpLeaveRejection, pvp.ErrRoomNotFound, 404, "PVP_ROOM_NOT_FOUND", "闘技場の部屋が見つかりません"},
		{"pvpKickRejection room not found", pvpKickRejection, pvp.ErrRoomNotFound, 404, "PVP_ROOM_NOT_FOUND", "闘技場の部屋が見つかりません"},
		{"pvpEntryRejection room not found", pvpEntryRejection, pvp.ErrRoomNotFound, 404, "PVP_ROOM_NOT_FOUND", "参加しようとしたクエストは、解散してしまったようです"},
		{"runRejection forbidden", runRejection, runhost.ErrForbidden, 403, "RUN_FORBIDDEN", "This character cannot perform that run command."},
		{"runRejection adventure leader only", runRejection, adventure.ErrLeaderOnly, 403, "RUN_NOT_LEADER", "一番始めの ＠すすむ をすることができるのはリーダーのみです"},
		{"challengeRunRejection leader only", challengeRunRejection, challenge.ErrLeaderOnly, 403, "RUN_NOT_LEADER", "一番始めの ＠すすむ をすることができるのはリーダーのみです"},
		{"dungeonRunRejection leader only", dungeonRunRejection, dungeon.ErrLeaderOnly, 403, "RUN_NOT_LEADER", "一番始めの ＠すすむ をすることができるのはリーダーのみです"},
		{"challengeRunRejection enemies remain", challengeRunRejection, challenge.ErrEnemiesRemain, 422, "RUN_ENEMIES_REMAIN", "※敵を全て倒すまで、次のLv.に進むことはできません"},
		{"dungeonRunRejection combat active", dungeonRunRejection, dungeon.ErrCombatActive, 422, "RUN_ENEMIES_REMAIN", "※敵を全て倒すまで、先に進むことはできません"},
		{"runRejection job recall", runRejection, &runhost.JobRecallSelectionError{ActorName: "Hero"}, 422, "RUN_JOB_RECALL_UNAVAILABLE", "しかし、Heroは職業の記憶がなかった…"},
		{"runRejection unavailable", runRejection, runhost.ErrUnavailable, 422, "RUN_OPERATION_UNAVAILABLE", "That operation is not available now."},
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
