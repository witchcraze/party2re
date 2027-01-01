package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
)

// RunService is a run host's owned command, receipt and observation port.
type RunService interface {
	Command(context.Context, runhost.Command) (runhost.Receipt, error)
	GetRunReceipt(context.Context, runhost.Command) (*runhost.Receipt, error)
	ObserveRun(ctx context.Context, player, actor string) (*runhost.Observation, error)
	RecoverTimeout(ctx context.Context, player, actor, runID string) error
}

// NormalRunService enrolls normal adventures and lists their rooms.
type NormalRunService interface {
	QuestRunLister
	Enroll(ctx context.Context, player, key string, a runhost.Admission) (runhost.Receipt, error)
	ReplaySolo(context.Context, string, string, runhost.Admission) (*runhost.Receipt, error)
	EnterParty(ctx context.Context, player, actor, partyID string) (runhost.Receipt, error)
	ReplayParty(ctx context.Context, player, actor, partyID string) (*runhost.Receipt, error)
	CrawlModes(ctx context.Context, actor string) ([]string, error)
}

type runParams struct {
	RunID     string `json:"run_id"`
	Version   int    `json:"version"`
	CommandID string `json:"command_id"`
}

func (p runParams) commandID() string { return p.CommandID }

type runOperationParams struct {
	runParams
	Operation         string `json:"operation"`
	TargetID          string `json:"target_id"`
	Input             string `json:"input"`
	SecondOperation   string `json:"second_operation"`
	SecondTargetID    string `json:"second_target_id"`
	FollowUpOperation string `json:"follow_up_operation"`
	FollowUpTargetID  string `json:"follow_up_target_id"`
}

type runChestParams struct {
	runParams
	BoxID string `json:"box_id"`
}

type soloStartParams struct {
	Name            string `json:"name"`
	StageID         string `json:"stage_id"`
	Speed           int    `json:"speed"`
	CommandID       string `json:"command_id"`
	Password        string `json:"password"`
	AllowSpectators *bool  `json:"allow_spectators"`
}

func (p soloStartParams) commandID() string { return p.CommandID }

// admission is the solo room's admission; a one-member room keeps the form's
// password and 見学可, which gate only spectating.
func (p soloStartParams) admission(actor string) runhost.Admission {
	return runhost.Admission{
		ActorID:         actor,
		Name:            p.Name,
		StageID:         p.StageID,
		Speed:           p.Speed,
		AllowSpectators: allowsVisitors(p.AllowSpectators),
		Password:        p.Password,
	}
}

// adventureStartParams adds the Adventure form's モード (quest.cgi:311–316,356).
type adventureStartParams struct {
	soloStartParams
	Mode string `json:"mode"`
}

func (p adventureStartParams) admission(actor string) runhost.Admission {
	a := p.soloStartParams.admission(actor)
	a.Mode = p.Mode
	return a
}

// soloStart is a solo start command's params.
type soloStart interface {
	commandID() string
	admission(actor string) runhost.Admission
}

type partyStartParams struct {
	PartyID string `json:"party_id"`
}

// RunReceiptResponse is the executing actor's committed result, including
// after its exit; it never carries other members' ledgers.
type RunReceiptResponse struct {
	RunID           string                    `json:"run_id"`
	CommandID       string                    `json:"command_id"`
	Version         int                       `json:"version"`
	Round           int                       `json:"round"`
	Disposition     string                    `json:"disposition"`
	Box             *runhost.TreasureBox      `json:"box,omitempty"`
	Recipient       RunRecipientResponse      `json:"recipient"`
	Tames           []monsterTameResponse     `json:"monster_tames"`
	BlockedByStatus string                    `json:"blocked_by_status,omitempty"`
	DeliveryNotice  string                    `json:"delivery_notice,omitempty"`
	BattleSummary   *RunBattleSummaryResponse `json:"battle_summary,omitempty"`
	// Replay is whether the personal Replay an exit copied is readable yet.
	Replay string `json:"replay,omitempty"`
}

// RunBattleSummaryResponse is the exiting member's legacy battle result summary
// for adventure, dungeon and challenge runs.
type RunBattleSummaryResponse struct {
	TotalDamage      int                       `json:"total_damage"`
	MaxDamage        int                       `json:"max_damage"`
	KOCount          int                       `json:"ko_count"`
	DefeatedMonsters []runhost.DefeatedMonster `json:"defeated_monsters"`
	Experience       int                       `json:"experience"`
	Gold             int                       `json:"gold"`
	Crystals         int                       `json:"crystals"`
	DurationSeconds  int                       `json:"duration_seconds"`
}

// RunRecipientResponse is the actor's own earnings ledger.
type RunRecipientResponse struct {
	Pending      runhost.Earnings `json:"pending"`
	Conditional  runhost.Earnings `json:"conditional"`
	Applied      runhost.Earnings `json:"applied"`
	Inspected    int              `json:"inspected"`
	PenaltyUntil *time.Time       `json:"penalty_until,omitempty"`
}

var errInvalidRunParams = errors.New("invalid run command parameters")

type soloStartService interface {
	Enroll(ctx context.Context, player, key string, a runhost.Admission) (runhost.Receipt, error)
	ReplaySolo(context.Context, string, string, runhost.Admission) (*runhost.Receipt, error)
}

type partyStartService interface {
	ReplayParty(ctx context.Context, player, actor, partyID string) (*runhost.Receipt, error)
}

// validCommandID matches runhost's non-blank, <=128-byte command identity bound.
func validCommandID(key string) bool {
	return strings.TrimSpace(key) != "" && len(key) <= 128
}

type soloStartResult struct {
	RunReceiptResponse
	commandEcho
}

func registerSoloStartCommand[P soloStart](h *Handler, id string, svc soloStartService, reject func(error) (int, ErrorDetail)) {
	if reject == nil {
		reject = runRejection
	}
	registerRunCommandWithRejection(h, id, func(ctx context.Context, player, actor string, p P) (any, error) {
		receipt, err := svc.Enroll(ctx, player, p.commandID(), p.admission(actor))
		if err != nil {
			return nil, err
		}
		res := toRunReceipt(receipt)
		if a := receipt.SoloAnnouncement; a != nil && a.Name != "" && a.StageName != "" {
			echo := questCreationEcho(a.Name, "＠冒険場所>"+a.StageName, 1, a.Speed, a.HasPassword, "合言葉")
			return soloStartResult{res, echo}, nil
		}
		return res, nil
	}, soloStartReplay[P](svc), reject)
}

// WithNormalRuns connects normal-adventure enrollment and the run commands,
// which go through WithRunHosts' router.
func WithNormalRuns(runs NormalRunService) Option {
	return func(h *Handler) {
		h.normalRuns = runs
		registerSoloStartCommand[adventureStartParams](h, "adventure_start", runs, runRejection)
		registerRunCommand(h, "party_start", func(ctx context.Context, player, actor string, p partyStartParams) (any, error) {
			receipt, err := runs.EnterParty(ctx, player, actor, p.PartyID)
			return toRunReceipt(receipt), err
		}, partyStartReplay(runs, "party_id"))
		registerInRunCommand(h, "run_operation", func(player, actor string, p runOperationParams) (runhost.Command, bool) {
			// These have their own strict commands.
			if p.Operation == "" || slices.Contains([]string{"chest", "exit", "invite", "comment", "whisper", "screenshot", "cleanup", "enroll", "join"}, p.Operation) {
				return runhost.Command{}, false
			}
			// The scene's actors replace legacy's member list (_skill.cgi:803–809).
			if p.Operation == "kick" && p.TargetID == "" {
				return runhost.Command{}, false
			}
			cmd := p.command(player, actor, p.Operation, p.TargetID)
			cmd.Input, cmd.SecondAction, cmd.SecondTargetID, cmd.FollowUpAction, cmd.FollowUpTargetID = p.Input, p.SecondOperation, p.SecondTargetID, p.FollowUpOperation, p.FollowUpTargetID
			return cmd, true
		})
		registerInRunCommand(h, "run_chest", func(player, actor string, p runChestParams) (runhost.Command, bool) {
			return p.command(player, actor, "chest", p.BoxID), true
		})
		registerInRunCommand(h, "run_exit", func(player, actor string, p runParams) (runhost.Command, bool) {
			return p.command(player, actor, "exit", ""), true
		})
		registerInRunCommand(h, "run_recover", func(player, actor string, p runParams) (runhost.Command, bool) {
			return p.command(player, actor, "cleanup", ""), true
		})
	}
}

// WithRunHosts routes the run commands and the active run scene to every run
// kind's host.
func WithRunHosts(runs RunService) Option {
	return func(h *Handler) { h.runs = runs }
}

func (p runParams) command(player, actor, action, target string) runhost.Command {
	return runhost.Command{PlayerID: player, ActorID: actor, RunID: p.RunID, ID: p.CommandID, Version: p.Version, Action: action, TargetID: target}
}

// validInRunCommand checks a run command's identity; join carries no
// version because its actor is not yet a member.
func validInRunCommand(cmd runhost.Command) bool {
	versioned := cmd.Version >= 1
	if cmd.Action == "join" {
		versioned = cmd.Version == 0
	}
	return cmd.RunID != "" && validCommandID(cmd.ID) && versioned
}

func registerInRunCommand[P any](h *Handler, id string, build func(string, string, P) (runhost.Command, bool)) {
	registerRunCommand(h, id, func(ctx context.Context, player, actor string, p P) (any, error) {
		cmd, ok := build(player, actor, p)
		if !ok || !validInRunCommand(cmd) {
			return nil, errInvalidRunParams
		}
		if cmd.Action == "cleanup" {
			obs, err := h.runs.ObserveRun(ctx, player, actor)
			if err != nil {
				return nil, err
			}
			// A committed cleanup whose penalty projection failed resumes it.
			if obs != nil && obs.RunID == cmd.RunID && obs.Recipient.TimerPending {
				return nil, h.runs.RecoverTimeout(ctx, player, actor, cmd.RunID)
			}
		}
		receipt, err := h.runs.Command(ctx, cmd)
		if err != nil {
			return nil, err
		}
		return toRunReceipt(receipt), nil
	}, runReceiptReplay(h, build))
}

// runReceiptReplay recovers a committed in-run receipt for the exact original
// command, even during a later action wait or after exit, resuming any pending
// timeout penalty projection for cleanup receipts.
func runReceiptReplay[P any](h *Handler, build func(string, string, P) (runhost.Command, bool)) actionReplay {
	return func(ctx context.Context, player, actor string, raw json.RawMessage) (any, error) {
		var p P
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		cmd, ok := build(player, actor, p)
		if !ok || !validInRunCommand(cmd) {
			return nil, nil
		}
		receipt, err := h.runs.GetRunReceipt(ctx, cmd)
		if errors.Is(err, runhost.ErrForbidden) && !errors.Is(err, runhost.ErrRecovery) {
			return nil, nil
		}
		if err != nil || receipt == nil {
			return nil, err
		}
		if cmd.Action == "cleanup" {
			if err := h.runs.RecoverTimeout(ctx, player, actor, cmd.RunID); err != nil {
				return nil, err
			}
		}
		return toRunReceipt(*receipt), nil
	}
}

func partyStartReplay(svc partyStartService, field string) actionReplay {
	return func(ctx context.Context, player, actor string, raw json.RawMessage) (any, error) {
		var params map[string]string
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, err
		}
		receipt, err := svc.ReplayParty(ctx, player, actor, params[field])
		if errors.Is(err, runhost.ErrForbidden) && !errors.Is(err, runhost.ErrRecovery) {
			return nil, nil
		}
		if err != nil || receipt == nil {
			return nil, err
		}
		return toRunReceipt(*receipt), nil
	}
}

func soloStartReplay[P soloStart](svc soloStartService) actionReplay {
	return func(ctx context.Context, player, actor string, raw json.RawMessage) (any, error) {
		var p P
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		if !validCommandID(p.commandID()) {
			return nil, nil
		}
		receipt, err := svc.ReplaySolo(ctx, player, p.commandID(), p.admission(actor))
		if err != nil || receipt == nil {
			return nil, err
		}
		return toRunReceipt(*receipt), nil
	}
}

func registerRunCommand[P any](h *Handler, id string, execute func(context.Context, string, string, P) (any, error), replay actionReplay) {
	registerRunCommandWithRejection(h, id, execute, replay, runRejection)
}

func registerRunCommandWithRejection[P any](h *Handler, id string, execute func(context.Context, string, string, P) (any, error), replay actionReplay, reject func(error) (int, ErrorDetail)) {
	def, known := actionDefinition(id)
	if !known {
		panic("action command is not in the catalog: " + id)
	}
	h.actionCommands[id] = actionCommand{reject: reject, replay: replay, prepare: func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
		var params P
		if err := decodeActionParams(raw, def.RequiredParams, &params); err != nil {
			return nil, err
		}
		if key, ok := any(params).(interface{ commandID() string }); ok && !validCommandID(key.commandID()) {
			return nil, errInvalidRunParams
		}
		return func(ctx context.Context, player, actor string, _ playercontext.Result) (any, error) {
			return execute(ctx, player, actor, params)
		}, nil
	}}
}

func toRunReceipt(r runhost.Receipt) RunReceiptResponse {
	out := RunReceiptResponse{RunID: r.Command.RunID, CommandID: r.Command.ID, Version: r.Version, Round: r.Round, Disposition: r.Disposition, Box: r.Box,
		Recipient: runRecipient(r.Recipient),
		Tames:     toMonsterTames(map[string][]battle.MonsterTameResult{r.Command.ActorID: r.MonsterTames})[r.Command.ActorID], BlockedByStatus: r.BlockedByStatus}
	if !r.Recipient.PenaltyUntil.IsZero() {
		until := r.Recipient.PenaltyUntil.UTC()
		out.Recipient.PenaltyUntil = &until
	}
	if r.Delivery != nil {
		out.DeliveryNotice = deliveryNoticeText(r.Delivery.ItemName, r.Delivery.Paid)
	}
	if r.BattleSummary != nil {
		monsters := slices.Clone(r.BattleSummary.DefeatedMonsters)
		if monsters == nil {
			monsters = []runhost.DefeatedMonster{}
		}
		out.BattleSummary = &RunBattleSummaryResponse{
			TotalDamage:      r.BattleSummary.TotalDamage,
			MaxDamage:        r.BattleSummary.MaxDamage,
			KOCount:          r.BattleSummary.KOCount,
			DefeatedMonsters: monsters,
			Experience:       r.BattleSummary.Experience,
			Gold:             r.BattleSummary.Gold,
			Crystals:         r.BattleSummary.Crystals,
			DurationSeconds:  r.BattleSummary.DurationSeconds,
		}
	}
	if r.ReplayCopy != "" {
		if r.ReplayPending {
			out.Replay = "pending"
		} else {
			out.Replay = "saved"
		}
	}
	return out
}

const runBusyCode = "RUN_BUSY"

// Every mode refuses a nonleader's first advance alike (vs_monster.cgi:62, vs_challenge.cgi:43, vs_dungeon.cgi:59).
const firstAdvanceMessage = "Only the party leader can advance first."

func runRejection(err error) (int, ErrorDetail) {
	if status, detail := adventureActionRejection(err); status != 0 {
		return status, detail
	}
	if status, detail := pvpRunRejection(err); status != 0 {
		return status, detail
	}
	if status, detail := gvgRunRejection(err); status != 0 {
		return status, detail
	}
	if status, detail := challengeRunRejection(err); status != 0 {
		return status, detail
	}
	if status, detail := sealingRunRejection(err); status != 0 {
		return status, detail
	}
	if status, detail := dungeonRunRejection(err); status != 0 {
		return status, detail
	}
	conflict := func(code, message string) (int, ErrorDetail) {
		return http.StatusConflict, ErrorDetail{Code: code, Message: message}
	}
	unprocessable := func(code, message string) (int, ErrorDetail) {
		return http.StatusUnprocessableEntity, ErrorDetail{Code: code, Message: message}
	}
	var recall *runhost.JobRecallSelectionError
	switch {
	case errors.Is(err, runhost.ErrRecovery):
		// Unknown commits join ErrRecovery; never present them as rejections.
		return 0, ErrorDetail{}
	case errors.Is(err, errInvalidRunParams), errors.Is(err, runhost.ErrPasswordTooLong):
		return http.StatusBadRequest, ErrorDetail{Code: "INVALID_ACTION_PARAMS", Message: "Invalid action parameters."}
	case errors.Is(err, runhost.ErrConflict):
		return conflict("RUN_CONFLICT", "The run changed or the command identity was reused with other input. Observe again.")
	case errors.Is(err, runhost.ErrNameTaken):
		return questNameTakenRejection()
	case errors.Is(err, runhost.ErrCooldown):
		return conflict("RUN_COOLDOWN", "Wait before performing another action.")
	case errors.Is(err, runhost.ErrBusy), errors.Is(err, party.ErrMemberBusy), errors.Is(err, party.ErrAlreadyInParty):
		return conflict(runBusyCode, "A participant has unfinished work.")
	case errors.Is(err, adventure.ErrLeaderOnly):
		return http.StatusForbidden, ErrorDetail{Code: "RUN_NOT_LEADER", Message: firstAdvanceMessage}
	case errors.Is(err, runhost.ErrForbidden), errors.Is(err, runhost.ErrNotParticipant), errors.Is(err, party.ErrNotPartyLeader), errors.Is(err, party.ErrCharacterNotInParty):
		return http.StatusForbidden, ErrorDetail{Code: "RUN_FORBIDDEN", Message: "This character cannot perform that run command."}
	case errors.Is(err, runhost.ErrNotFound), errors.Is(err, party.ErrNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "RUN_NOT_FOUND", Message: "Run not found."}
	case errors.Is(err, party.ErrPartyNotRecruiting):
		return conflict("PARTY_NOT_RECRUITING", "The party is no longer recruiting.")
	case errors.Is(err, runhost.ErrCharacterUnconscious), errors.Is(err, runhost.ErrActorUnconscious), errors.Is(err, adventure.ErrUnconsciousCharacter), errors.Is(err, party.ErrCharacterUnconscious):
		return unprocessable("RUN_UNCONSCIOUS", "A fallen character cannot do that.")
	case errors.Is(err, runhost.ErrCharacterExhausted), errors.Is(err, party.ErrCharacterExhausted):
		return unprocessable("RUN_EXHAUSTED", "Character must rest before adventuring.")
	case errors.Is(err, runhost.ErrPlaceHeld):
		return conflict("RUN_PLACE_HELD", "Your name is still in this room. Watch the room, then go back to leave it.")
	case errors.Is(err, runhost.ErrKickSelf):
		return unprocessable("RUN_CANNOT_KICK_SELF", kickSelfMessage)
	case errors.Is(err, runhost.ErrNoUnopenedTreasure):
		return unprocessable("RUN_NO_TREASURE", "No unopened treasure box remains.")
	case errors.Is(err, runhost.ErrTreasureLimitReached):
		return unprocessable("RUN_TREASURE_LIMIT", "This character cannot open another box.")
	case errors.As(err, &recall):
		message := recall.ActorName + " has no recorded jobs to recall."
		if recall.HasHistory {
			message = "Choose a recorded job to recall."
			if len(recall.RecordedJobs) != 0 {
				message += "\n" + strings.Join(recall.RecordedJobs, " / ")
			}
		}
		return unprocessable("RUN_JOB_RECALL_UNAVAILABLE", message)
	case errors.Is(err, runhost.ErrNoParticipants), errors.Is(err, runhost.ErrRoomFull):
		return unprocessable("RUN_ROSTER_INVALID", "The run roster is not admissible.")
	case errors.Is(err, adventure.ErrQuestFinished):
		return unprocessable("RUN_FINISHED", "The quest is over. Use Flee to leave the room.")
	case errors.Is(err, runhost.ErrUnavailable), errors.Is(err, runhost.ErrInvalidAction), errors.Is(err, adventure.ErrInvalidFloorAction), errors.Is(err, corebattle.ErrChoiceUnavailable), errors.Is(err, party.ErrStageNotFound), errors.Is(err, party.ErrLobbyKind):
		return unprocessable("RUN_OPERATION_UNAVAILABLE", "That operation is not available now.")
	case errors.Is(err, adventure.ErrInvalidCrawlMode):
		// A start's unknown mode; in-run travel joins ErrChoiceUnavailable and is answered above.
		return http.StatusBadRequest, ErrorDetail{Code: "INVALID_ACTION_PARAMS", Message: "Invalid action parameters."}
	default:
		return 0, ErrorDetail{}
	}
}
