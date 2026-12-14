package runhost

import (
	"maps"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/placelog"
)

// Labels of the host's own operations, as discovery lists them.
const (
	exitLabel  = "にげる"
	kickLabel  = "きっく"
	stockLabel = "すとっく"
)

// KickLogRow builds the presentation-neutral public row for a recovered
// waiting-room ＠きっく handed into a run before its first かいし (_skill.cgi:816).
func KickLogRow(occurredAt time.Time, leaderID, leaderName, leaderColor, targetName string) LogRow {
	return LogRow{
		Entry: placelog.Entry{
			OccurredAt:         occurredAt.UTC(),
			SpeakerKind:        placelog.SpeakerCharacter,
			SpeakerCharacterID: leaderID,
			Name:               leaderName,
			Color:              leaderColor,
		},
		Operation: &LoggedOperation{
			First: LoggedStep{
				Name:   kickLabel,
				Target: &LoggedName{Name: targetName},
			},
		},
		Kicked: targetName,
	}
}

// LogRow is one quest-room log row (write_comment, system.cgi:660–677). The
// embedded Entry holds the speaker snapshot, time and private recipient; its
// Text is what a character said, empty on rows whose facts HTTP renders. An NPC
// row's Name is the responding NPC, or empty for the default speaker.
type LogRow struct {
	placelog.Entry
	Operation *LoggedOperation `json:"operation,omitempty"`
	// Narration follows the operation line, in execution order.
	Narration []LoggedNarration `json:"narration,omitempty"`
	// WallBump is the face a Dungeon wall gave the speaker.
	WallBump string `json:"wall_bump,omitempty"`
	// Kicked is the member the speaker's ＠きっく removed (_skill.cgi:816).
	Kicked   string          `json:"kicked,omitempty"`
	Treasure *TreasureResult `json:"treasure,omitempty"`
	Leader   *LeaderChange   `json:"leader,omitempty"`
	Round    *RoundResult    `json:"round,omitempty"`
}

// LoggedOperation is an actor row's submitted operation: the first step, the
// darkness field's named follow-up and an additional submission.
type LoggedOperation struct {
	First    LoggedStep  `json:"first"`
	FollowUp *LoggedStep `json:"follow_up,omitempty"`
	Second   *LoggedStep `json:"second,omitempty"`
}

// LoggedStep is one operation's display label and its target and input as
// they were named when the command ran.
type LoggedStep struct {
	Name   string      `json:"name"`
	Target *LoggedName `json:"target,omitempty"`
	Input  *LoggedName `json:"input,omitempty"`
}

// LoggedName is a participant, box or item name, or text the actor typed. NPC
// marks a room NPC or box, whose legacy names carry `@`.
type LoggedName struct {
	Name string `json:"name"`
	NPC  bool   `json:"npc,omitempty"`
}

// LoggedNarration is one battle narration fact with its participant and item
// names as the room showed them when the effect ran.
type LoggedNarration struct {
	Kind     corebattle.NarrationKind    `json:"kind"`
	Actor    *LoggedName                 `json:"actor,omitempty"`
	Target   *LoggedName                 `json:"target,omitempty"`
	Amount   int                         `json:"amount,omitempty"`
	Item     string                      `json:"item,omitempty"`
	Stat     corebattle.BattleStat       `json:"stat,omitempty"`
	Category corebattle.CallbackCategory `json:"category,omitempty"`
	Status   string                      `json:"status,omitempty"`
	// Name is a job's or place's display name.
	Name  string                     `json:"name,omitempty"`
	Field string                     `json:"field,omitempty"`
	Stats *corebattle.InspectedStats `json:"stats,omitempty"`
	// Reward is an earnings fact's amounts.
	Reward *corebattle.Reward `json:"reward,omitempty"`
}

// roomNames are the members' names as the room showed them before an
// operation: dismissal moves a summoned helper to the NPC side mid-operation,
// but the room showed it as its summoner's.
func roomNames(state *corebattle.LifetimeState) map[string]LoggedName {
	names := make(map[string]LoggedName, len(state.Actors))
	for _, a := range state.Actors {
		names[a.ID] = LoggedName{Name: a.Name, NPC: a.NPC}
	}
	return names
}

// loggedNarration takes the facts state recorded and names them from before,
// then from state for members the operation added; state still holds members
// the effects removed from the room.
func loggedNarration(state *corebattle.LifetimeState, before map[string]LoggedName, jobs job.DefinitionProvider) []LoggedNarration {
	facts := state.TakeNarration()
	if len(facts) == 0 {
		return nil
	}
	name := func(id string) *LoggedName {
		if n, ok := before[id]; ok {
			return &n
		}
		for _, a := range state.Actors {
			if a.ID == id {
				return &LoggedName{Name: a.Name, NPC: a.NPC}
			}
		}
		return nil
	}
	out := make([]LoggedNarration, len(facts))
	for i, f := range facts {
		out[i] = LoggedNarration{Kind: f.Kind, Actor: name(f.Actor), Target: name(f.Target), Amount: f.Amount, Stat: f.Stat, Category: f.Category, Status: f.Status, Name: f.Name, Field: f.Field, Stats: f.Stats, Reward: f.Reward}
		if f.Item != "" {
			out[i].Item = itemName(f.Item)
		}
		if f.Job != "" {
			out[i].Name = f.Job
			if jobs != nil {
				if def, err := jobs.FindByID(f.Job); err == nil {
					out[i].Name = def.Name
				}
			}
		}
	}
	return out
}

// narrate files an operation's facts on the row legacy writes them to. The room
// itself warps, advances and is resealed ($p_name).
func (fx *Effects) narrate(r *State, state *corebattle.LifetimeState, before map[string]LoggedName, jobs job.DefinitionProvider) {
	for _, f := range loggedNarration(state, before, jobs) {
		switch f.Kind {
		case corebattle.NarrateWarped, corebattle.NarrateStageAdvanced, corebattle.NarrateChallengeStarted, corebattle.NarrateResealed:
			f.Actor = &LoggedName{Name: r.Admission.Name}
		}
		if f.Kind.NPCRow() {
			fx.ResponseNarration = append(fx.ResponseNarration, f)
		} else {
			fx.Narration = append(fx.Narration, f)
		}
	}
}

// concludeTames follows each risen monster with where settlement sent it. A
// response's own facts replace them all, as npc_turn replaces $npc_com.
func concludeTames(facts []LoggedNarration, tames []battle.MonsterTameResult) []LoggedNarration {
	var out []LoggedNarration
	for _, f := range facts {
		out = append(out, f)
		if f.Kind != corebattle.NarrateMonsterRose || len(tames) == 0 {
			continue
		}
		f.Kind = corebattle.NarrateMonsterJoined
		if tames[0].BoxFull {
			f.Kind = corebattle.NarrateMonsterTurnedAway
		}
		out, tames = append(out, f), tames[1:]
	}
	return out
}

// nameRequesterAccessory names the accessory in an NPC's absorption line:
// legacy writes the requester's ($m{ite}, _npc_action.cgi:367), なし without one.
func nameRequesterAccessory(facts []LoggedNarration, requester *corebattle.LifetimeActor) []LoggedNarration {
	for i, f := range facts {
		if f.Kind == corebattle.NarrateAbsorbed && f.Item == "" {
			facts[i].Item = "なし"
			if requester != nil && requester.Gear != nil && requester.Gear.AccessoryID != "" {
				facts[i].Item = itemName(requester.Gear.AccessoryID)
			}
		}
	}
	return facts
}

func itemName(id string) string {
	if catalog, err := item.DefaultCatalog(); err == nil {
		if def, err := catalog.FindByID(id); err == nil {
			return def.Name
		}
	}
	return id
}

// TreasureResult is shiraberu's result (_npc_action.cgi:60–82). Item is empty
// for an empty box; DeliveredTo is TreasureBox.DeliveredTo.
type TreasureResult struct {
	Opener      string `json:"opener"`
	Item        string `json:"item,omitempty"`
	DeliveredTo string `json:"delivered_to,omitempty"`
}

// LeaderChange is nigeru's leader handover (_battle.cgi:1340–1343).
type LeaderChange struct {
	Room   string `json:"room"`
	Leader string `json:"leader"`
}

// RoundResult is a team room's かいし (vs_player.cgi:119–216,
// vs_guild.cgi:83–194): the judged round's outcome, then the round it starts.
type RoundResult struct {
	Round int  `json:"round"`
	Draw  bool `json:"draw,omitempty"`
	// Tally is the standing after a won round that did not end the match.
	Tally     []TeamWins `json:"tally,omitempty"`
	Payout    *Payout    `json:"payout,omitempty"`
	Champions *Champions `json:"champions,omitempty"`
	// Started is the round this かいし starts; zero when the match ended.
	Started int `json:"started,omitempty"`
}

// TeamWins is one team's label as written and its wins.
type TeamWins struct {
	Team string `json:"team"`
	Wins int    `json:"wins"`
}

// Tally lists each team's wins under its label as written, in color order.
func Tally(wins map[string]int, label func(color string) string) []TeamWins {
	tally := make([]TeamWins, 0, len(wins))
	for _, color := range slices.Sorted(maps.Keys(wins)) {
		tally = append(tally, TeamWins{Team: label(color), Wins: wins[color]})
	}
	return tally
}

// Payout is a PvP prize: each winner's name and share.
type Payout struct {
	Names []string `json:"names,omitempty"`
	Share int      `json:"share"`
}

// Champions is a GvG match's winning members and guild.
type Champions struct {
	Names []string `json:"names"`
	Guild string   `json:"guild"`
}

func (s *Service[R, P]) logLimit() int {
	if s.cfg.LogLimit > 0 {
		return s.cfg.LogLimit
	}
	return placelog.DefaultLimit
}

// writeLog appends one accepted operation's rows, the actor row then at most
// one NPC row, keeping the newest $max_log rows, private ones included.
func (r *State) writeLog(limit int, rows ...LogRow) {
	if limit <= 0 {
		limit = placelog.DefaultLimit
	}
	r.Log = append(r.Log, rows...)
	if over := len(r.Log) - limit; over > 0 {
		r.Log = slices.Delete(r.Log, 0, over)
	}
}

// visibleLog is viewer's part of the log, newest first (system.cgi:618–633).
func (r *State) visibleLog(viewer string) []LogRow {
	var rows []LogRow
	for i := len(r.Log) - 1; i >= 0; i-- {
		if r.Log[i].VisibleTo(viewer) {
			rows = append(rows, r.Log[i])
		}
	}
	return rows
}

// logCommand writes an accepted command's actor row, with the actor's name
// and colour as they are now, then the NPC row when the command produced one:
// an NPC's response, a warp, a team room's round, a box's content or nigeru's
// leader handover.
func (r *State) logCommand(limit int, now time.Time, actor corecharacter.Character, op *LoggedOperation, fx Effects, box *TreasureBox, leaderChanged bool) {
	rows := []LogRow{{Entry: placelog.Entry{OccurredAt: now, SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: actor.ID, Name: actor.Name, Color: actor.Color}, Operation: op, Narration: fx.Narration, WallBump: fx.WallBump, Kicked: fx.Kicked}}
	npc := LogRow{Entry: placelog.Entry{OccurredAt: now, SpeakerKind: placelog.SpeakerNPC, Name: fx.Responder}, Operation: fx.Response, Narration: fx.ResponseNarration, Round: fx.Round}
	if box != nil {
		npc.Treasure = &TreasureResult{Opener: actor.Name, Item: box.ItemName, DeliveredTo: box.DeliveredTo}
	}
	if leaderChanged {
		npc.Leader = &LeaderChange{Room: r.Admission.Name}
		if a := r.Actor(r.LeaderID); a != nil {
			npc.Leader.Leader = a.Name
		}
	}
	if npc.Name != "" || len(npc.Narration) > 0 || npc.Round != nil || npc.Treasure != nil || npc.Leader != nil {
		rows = append(rows, npc)
	}
	r.writeLog(limit, rows...)
}

// loggedName names a submitted target or input as the room shows it now:
// a participant, a box, a catalog item, or the typed text itself.
func (r *State) loggedName(value string) *LoggedName {
	if value == "" {
		return nil
	}
	if a := r.Actor(value); a != nil {
		return &LoggedName{Name: a.Name, NPC: a.NPC}
	}
	for _, b := range r.Boxes {
		if b.ID == value {
			return &LoggedName{Name: b.Name, NPC: true}
		}
	}
	return &LoggedName{Name: itemName(value)}
}

func (r *State) loggedStep(name, target, input string) LoggedStep {
	return LoggedStep{Name: name, Target: r.loggedName(target), Input: r.loggedName(input)}
}

// loggedOperation is a parsed combat submission's actor-row facts, alike for
// typed and legacy text submissions.
func (r *State) loggedOperation(p parsedOperation) *LoggedOperation {
	op := &LoggedOperation{First: r.loggedStep(p.First.Name, p.First.TargetID, p.First.Input)}
	if p.FollowUp != "" {
		// The continuation fills the first step's `>` slot.
		op.First.Target = nil
		step := r.loggedStep(p.FollowUp, p.FollowUpTarget, "")
		op.FollowUp = &step
	}
	if p.Second != nil && p.Second.Name != "" {
		step := r.loggedStep(p.Second.Name, p.Second.TargetID, p.Second.Input)
		op.Second = &step
	}
	return op
}

// roomLabel is the label of a host or room operation that Command runs
// without combat parsing.
func (s *Service[R, P]) roomLabel(run *R, actor, action string) string {
	switch action {
	case "exit":
		return exitLabel
	case "kick":
		return kickLabel
	case StockLevelAction:
		return stockLabel
	}
	if s.cfg.CombatRoom != nil {
		for _, c := range s.cfg.CombatRoom.Choices(run, actor) {
			if c.Action == action {
				return c.Source
			}
		}
	}
	return action
}
