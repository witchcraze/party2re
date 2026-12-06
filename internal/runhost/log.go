package runhost

import (
	"maps"
	"slices"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/placelog"
)

// Labels of the host's own operations, as discovery lists them.
const (
	exitLabel  = "にげる"
	stockLabel = "すとっく"
)

// LogRow is one quest-room log row (write_comment, system.cgi:660–677). The
// embedded Entry holds the speaker snapshot, time and private recipient; its
// Text stays empty because HTTP renders the facts. An NPC row's Name is the
// responding NPC, or empty for the default speaker.
type LogRow struct {
	placelog.Entry
	Operation *LoggedOperation `json:"operation,omitempty"`
	Treasure  *TreasureResult  `json:"treasure,omitempty"`
	Leader    *LeaderChange    `json:"leader,omitempty"`
	Round     *RoundResult     `json:"round,omitempty"`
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

// writeLog appends one accepted operation's rows, the actor row then at most
// one NPC row, keeping the newest $max_log rows, private ones included.
func (r *State) writeLog(rows ...LogRow) {
	r.Log = append(r.Log, rows...)
	if over := len(r.Log) - placelog.DefaultLimit; over > 0 {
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
// an NPC's response, a team room's round, a box's content or nigeru's leader
// handover.
func (r *State) logCommand(now time.Time, actor corecharacter.Character, op *LoggedOperation, fx Effects, box *TreasureBox, leaderChanged bool) {
	rows := []LogRow{{Entry: placelog.Entry{OccurredAt: now, SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: actor.ID, Name: actor.Name, Color: actor.Color}, Operation: op}}
	npc := LogRow{Entry: placelog.Entry{OccurredAt: now, SpeakerKind: placelog.SpeakerNPC, Name: fx.Responder}, Round: fx.Round}
	if box != nil {
		npc.Treasure = &TreasureResult{Opener: actor.Name, Item: box.ItemName, DeliveredTo: box.DeliveredTo}
	}
	if leaderChanged {
		npc.Leader = &LeaderChange{Room: r.Admission.Name}
		if a := r.Actor(r.LeaderID); a != nil {
			npc.Leader.Leader = a.Name
		}
	}
	if npc.Name != "" || npc.Round != nil || npc.Treasure != nil || npc.Leader != nil {
		rows = append(rows, npc)
	}
	r.writeLog(rows...)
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
	if catalog, err := item.DefaultCatalog(); err == nil {
		if def, err := catalog.FindByID(value); err == nil {
			return &LoggedName{Name: def.Name}
		}
	}
	return &LoggedName{Name: value}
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
