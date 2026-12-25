package http

import (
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
		{"gvgRunRejection already started", gvgRunRejection, gvg.ErrMatchAlreadyStarted, 422, "GVG_MATCH_ALREADY_STARTED", "ギルド戦はすでに始まっています"},
		{"gvgKickRejection already started", gvgKickRejection, gvg.ErrMatchAlreadyStarted, 422, "GVG_MATCH_ALREADY_STARTED", kickStartedMessage},
		{"gvgLeaveRejection room not found", gvgLeaveRejection, gvg.ErrRoomNotFound, 404, "GVG_ROOM_NOT_FOUND", "ギルド戦の部屋が見つかりません"},
		{"gvgEntryRejection room not found", gvgEntryRejection, gvg.ErrRoomNotFound, 404, "GVG_ROOM_NOT_FOUND", "参加先のクエストはすでに解散しています。一覧を読み直してください。"},
		{"partyLobbyRejection not leader", partyLobbyRejection, party.ErrNotPartyLeader, 403, "PARTY_NOT_LEADER", "この操作を行えるのはパーティーリーダーだけです"},
		{"partyKickRejection not leader", partyKickRejection, party.ErrNotPartyLeader, 403, "PARTY_NOT_LEADER", kickNotLeaderMessage},
		{"runRejection party not recruiting", runRejection, party.ErrPartyNotRecruiting, 409, "PARTY_NOT_RECRUITING", "このパーティーの募集は終了しています"},
		{"partyLobbyRejection not recruiting", partyLobbyRejection, party.ErrPartyNotRecruiting, 409, "PARTY_NOT_RECRUITING", "すでに進行中のため、途中からは参加できません。"},
		{"partyKickRejection not recruiting", partyKickRejection, party.ErrPartyNotRecruiting, 409, "PARTY_NOT_RECRUITING", kickStartedMessage},
		{"pvpRunRejection already started", pvpRunRejection, pvp.ErrMatchAlreadyStarted, 422, "PVP_MATCH_ALREADY_STARTED", "対戦はすでに始まっています"},
		{"pvpKickRejection already started", pvpKickRejection, pvp.ErrMatchAlreadyStarted, 422, "PVP_MATCH_ALREADY_STARTED", kickStartedMessage},
		{"pvpLeaveRejection room not found", pvpLeaveRejection, pvp.ErrRoomNotFound, 404, "PVP_ROOM_NOT_FOUND", "闘技場の部屋が見つかりません"},
		{"pvpKickRejection room not found", pvpKickRejection, pvp.ErrRoomNotFound, 404, "PVP_ROOM_NOT_FOUND", "闘技場の部屋が見つかりません"},
		{"pvpEntryRejection room not found", pvpEntryRejection, pvp.ErrRoomNotFound, 404, "PVP_ROOM_NOT_FOUND", "参加先のクエストはすでに解散しています。一覧を読み直してください。"},
		{"runRejection forbidden", runRejection, runhost.ErrForbidden, 403, "RUN_FORBIDDEN", "This character cannot perform that run command."},
		{"runRejection adventure leader only", runRejection, adventure.ErrLeaderOnly, 403, "RUN_NOT_LEADER", "最初の「＠すすむ」を実行できるのはリーダーだけです。"},
		{"challengeRunRejection leader only", challengeRunRejection, challenge.ErrLeaderOnly, 403, "RUN_NOT_LEADER", "最初の「＠すすむ」を実行できるのはリーダーだけです。"},
		{"dungeonRunRejection leader only", dungeonRunRejection, dungeon.ErrLeaderOnly, 403, "RUN_NOT_LEADER", "最初の「＠すすむ」を実行できるのはリーダーだけです。"},
		{"challengeRunRejection enemies remain", challengeRunRejection, challenge.ErrEnemiesRemain, 422, "RUN_ENEMIES_REMAIN", "残っている敵を倒してから、次のLv.へ進んでください。"},
		{"dungeonRunRejection combat active", dungeonRunRejection, dungeon.ErrCombatActive, 422, "RUN_ENEMIES_REMAIN", "残っている敵を倒してから先へ進んでください。"},
		{"dungeonRunRejection exhausted", dungeonRunRejection, dungeon.ErrMovementExhausted, 422, "DUNGEON_ROUND_LIMIT", "行動できる上限に達したため、これ以上は進めません。「＠にげる」で退室してください。"},
		{"challengeCreateRejection stocked level-up", challengeCreateRejection, challenge.ErrPendingLevelUp, 422, "PARTY_LEVEL_UP_STOCKED", "未処理のレベルアップが残っているため挑戦できません。先にレベルアップを済ませてください。"},
		{"sealingJoinRejection sealed", sealingJoinRejection, boss.ErrSealed, 422, "SEALING_ROOM_SEALED", "すでに進行中のため、途中からは参加できません。"},
		{"sealingRunRejection enemies remain", sealingRunRejection, boss.ErrEnemiesRemain, 422, "SEALING_ENEMIES_REMAIN", "残っている敵をすべて倒してから封印してください。"},
		{"sealingRunRejection sealed", sealingRunRejection, boss.ErrSealed, 422, "SEALING_ROOM_SEALED", "封印は終わっています。「＠にげる」で退室してください。"},
		{"spectateRejection not found", spectateRejection, runhost.ErrNotFound, 404, "SPECTATE_ROOM_NOT_FOUND", "見学先のクエストはすでに解散しています。一覧を読み直してください。"},
		{"spectateRejection not allowed", spectateRejection, runhost.ErrSpectatorsNotAllowed, 403, "SPECTATE_NOT_ALLOWED", "このクエストは見学を受け付けていません。"},
		{"spectateRejection password mismatch", spectateRejection, runhost.ErrInvalidPassword, 403, "SPECTATE_PASSWORD_MISMATCH", "合言葉が一致しないため、見学できません。入力を確認してください。"},
		{"runRejection job recall", runRejection, &runhost.JobRecallSelectionError{ActorName: "Hero"}, 422, "RUN_JOB_RECALL_UNAVAILABLE", "Heroには思い出せる職業の記憶がありません。"},
		{"runRejection unavailable", runRejection, runhost.ErrUnavailable, 422, "RUN_OPERATION_UNAVAILABLE", "That operation is not available now."},
		{"runRejection choice unavailable", runRejection, corebattle.ErrChoiceUnavailable, 422, "RUN_OPERATION_UNAVAILABLE", "That operation is not available now."},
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
