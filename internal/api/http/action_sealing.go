package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/runhost"
)

// SealingRoomService is the sealing room library's join and quest-list port;
// once joined, the room is played through the run commands.
type SealingRoomService interface {
	Join(ctx context.Context, player, actor, runID, key string) (runhost.Receipt, error)
	QuestRooms(context.Context) ([]boss.QuestRoom, error)
}

// RunJoinResult is the joining actor's committed admission into a running room.
type RunJoinResult struct {
	RunID     string               `json:"run_id"`
	CommandID string               `json:"command_id"`
	Version   int                  `json:"version"`
	Round     int                  `json:"round"`
	Recipient RunRecipientResponse `json:"recipient"`
}

type sealingJoinResult struct {
	RunJoinResult
	commandEcho
}

func toRunJoin(r RunReceiptResponse) RunJoinResult {
	return RunJoinResult{RunID: r.RunID, CommandID: r.CommandID, Version: r.Version, Round: r.Round, Recipient: r.Recipient}
}

type sealingJoinParams struct {
	RunID     string `json:"run_id"`
	CommandID string `json:"command_id"`
}

func (p sealingJoinParams) commandID() string { return p.CommandID }

func (p sealingJoinParams) command(player, actor string) runhost.Command {
	return runhost.Command{PlayerID: player, ActorID: actor, RunID: p.RunID, ID: p.CommandID, Action: "join"}
}

// WithSealingRooms connects ＠さんか into a sealing room (quest.cgi add_member,
// type 6) and lists the rooms in the quest scene. Replay reads the receipt
// through the run hosts, so WithRunHosts must route the sealing kind.
func WithSealingRooms(rooms SealingRoomService) Option {
	return func(h *Handler) {
		h.sealingRooms = rooms
		replay := runReceiptReplay(h, func(player, actor string, p sealingJoinParams) (runhost.Command, bool) {
			return p.command(player, actor), true
		})
		registerRunCommandWithRejection(h, "sealing_join", func(ctx context.Context, player, actor string, p sealingJoinParams) (any, error) {
			if !validInRunCommand(p.command(player, actor)) {
				return nil, errInvalidRunParams
			}
			receipt, err := rooms.Join(ctx, player, actor, p.RunID, p.CommandID)
			if err != nil {
				return nil, err
			}
			result := toRunJoin(toRunReceipt(receipt))
			if receipt.JoinedRoomName != "" {
				return sealingJoinResult{result, commandEcho{target: receipt.JoinedRoomName}}, nil
			}
			return result, nil
		}, func(ctx context.Context, player, actor string, raw json.RawMessage) (any, error) {
			out, err := replay(ctx, player, actor, raw)
			if r, ok := out.(RunReceiptResponse); ok {
				return toRunJoin(r), err
			}
			return out, err
		}, sealingJoinRejection)
	}
}

// sealingJoinRejection is add_member's refusal of a sealed room (quest.cgi:943–944).
func sealingJoinRejection(err error) (int, ErrorDetail) {
	if errors.Is(err, boss.ErrSealed) {
		return http.StatusUnprocessableEntity, ErrorDetail{Code: "SEALING_ROOM_SEALED", Message: "This sealing room is already sealed."}
	}
	return runRejection(err)
}

// sealingRunRejection maps the sealing room's join and ＠ふういん errors
// (quest.cgi:946–959, vs_king.cgi:45–53).
func sealingRunRejection(err error) (int, ErrorDetail) {
	unprocessable := func(code, message string) (int, ErrorDetail) {
		return http.StatusUnprocessableEntity, ErrorDetail{Code: code, Message: message}
	}
	switch {
	case errors.Is(err, boss.ErrNeedJoinNotMet):
		return unprocessable("SEALING_JOIN_CONDITION", "You do not meet the join condition.")
	case errors.Is(err, boss.ErrEnemiesRemain):
		return unprocessable("SEALING_ENEMIES_REMAIN", "Defeat all enemies before sealing.")
	case errors.Is(err, boss.ErrSealed):
		return unprocessable("SEALING_ROOM_SEALED", "The seal is complete. Use Flee to leave the room.")
	}
	return 0, ErrorDetail{}
}
