package http

import (
	"context"
	"errors"
	"net/http"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/runhost"
)

// DungeonService is the Dungeon run host's entry port and the ＠ダンジョン
// map list; once entered, the room is played through the run commands.
type DungeonService interface {
	Enroll(ctx context.Context, player, key string, a runhost.Admission) (runhost.Receipt, error)
	ReplaySolo(context.Context, string, string, runhost.Admission) (*runhost.Receipt, error)
	EnterParty(ctx context.Context, player, actor, partyID string) (runhost.Receipt, error)
	ReplayParty(ctx context.Context, player, actor, partyID string) (*runhost.Receipt, error)
	ListDungeons(ctx context.Context, viewer corecharacter.Character) ([]dungeon.Dungeon, error)
}

// WithDungeon connects Dungeon entry (solo and from a Dungeon lobby) and the
// map list. Run commands go through WithRunHosts, which must route the
// Dungeon kind.
func WithDungeon(d DungeonService) Option {
	return func(h *Handler) {
		h.dungeons = d
		registerRunCommand(h, "dungeon_start", func(ctx context.Context, player, actor string, p soloStartParams) (any, error) {
			if p.CommandID == "" {
				return nil, errInvalidRunParams
			}
			receipt, err := d.Enroll(ctx, player, p.CommandID, p.admission(actor, ""))
			return toRunReceipt(receipt), err
		}, soloStartReplay(d.ReplaySolo, ""))
		registerRunCommand(h, "dungeon_party_start", func(ctx context.Context, player, actor string, p partyStartParams) (any, error) {
			receipt, err := d.EnterParty(ctx, player, actor, p.PartyID)
			return toRunReceipt(receipt), err
		}, partyStartReplay(d.ReplayParty, "party_id"))
	}
}

type dungeonListResponse struct {
	Dungeons []dungeon.Dungeon `json:"dungeons"`
}

func (h *Handler) handleListDungeons(w http.ResponseWriter, r *http.Request) {
	if h.dungeons == nil {
		writeError(w, http.StatusNotImplemented, errors.New("dungeon service not configured"))
		return
	}
	h.withAuthenticatedCharacter(w, r, r.PathValue("id"), func(_ coreplayer.Player, char corecharacter.Character) {
		ds, err := h.dungeons.ListDungeons(r.Context(), char)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, dungeonListResponse{Dungeons: ds})
	})
}

// dungeonRunRejection maps the Dungeon room's entry and command errors with
// the legacy messages (quest.cgi:536–541, vs_dungeon.cgi:57–90).
func dungeonRunRejection(err error) (int, ErrorDetail) {
	unprocessable := func(code, message string) (int, ErrorDetail) {
		return http.StatusUnprocessableEntity, ErrorDetail{Code: code, Message: message}
	}
	switch {
	case errors.Is(err, dungeon.ErrInvalidQuestName):
		return http.StatusBadRequest, ErrorDetail{Code: "DUNGEON_INVALID_NAME", Message: "Room name must be 1 to 50 characters without whitespace or prohibited characters."}
	case errors.Is(err, dungeon.ErrDungeonNotFound), errors.Is(err, dungeon.ErrJobLevelRequired):
		return unprocessable("DUNGEON_STAGE_UNAVAILABLE", "冒険場所が異常です")
	case errors.Is(err, dungeon.ErrOnceQuotaUsed):
		return unprocessable("DUNGEON_ONCE_USED", "本日の限定ダンジョン探索はすでに終えています。自宅で睡眠をとると再度挑戦できます")
	case errors.Is(err, dungeon.ErrLeaderOnly):
		return http.StatusForbidden, ErrorDetail{Code: "RUN_FORBIDDEN", Message: "一番始めの ＠すすむ をすることができるのはリーダーのみです"}
	case errors.Is(err, dungeon.ErrActorFallen):
		return unprocessable("RUN_UNCONSCIOUS", "A fallen character cannot do that.")
	case errors.Is(err, dungeon.ErrCombatActive):
		return unprocessable("RUN_OPERATION_UNAVAILABLE", "※敵を全て倒すまで、先に進むことはできません")
	case errors.Is(err, dungeon.ErrMovementExhausted):
		return unprocessable("DUNGEON_ROUND_LIMIT", "※行動限界値を超えました。これ以上は動けません。＠にげるで解散してください")
	case errors.Is(err, dungeon.ErrImpassableWall):
		return unprocessable("DUNGEON_WALL", "壁にぶつかった！")
	case errors.Is(err, dungeon.ErrNotStarted), errors.Is(err, dungeon.ErrAlreadyAdvanced), errors.Is(err, dungeon.ErrNoMiningSite):
		return unprocessable("RUN_OPERATION_UNAVAILABLE", "That operation is not available now.")
	default:
		return 0, ErrorDetail{}
	}
}
