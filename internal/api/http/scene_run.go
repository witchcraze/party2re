package http

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/challenge"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
)

// RunSceneData is the owned run observation, including its masked roster,
// the viewer's own vitality and ledger, and the operations they may submit.
type RunSceneData struct {
	RunID        string               `json:"run_id"`
	Version      int                  `json:"version"`
	Round        int                  `json:"round"`
	LeaderID     string               `json:"leader_id"`
	Speed        int                  `json:"speed"`
	ReadyAt      time.Time            `json:"ready_at"`
	IdleAt       time.Time            `json:"idle_at"`
	ServerTime   time.Time            `json:"server_time"`
	Actors       []RunActorView       `json:"actors"`
	SelfVitality *RunVitalityView     `json:"self_vitality,omitempty"`
	Boxes        []RunBoxView         `json:"boxes"`
	Operations   []RunOperationView   `json:"operations"`
	Recipient    RunRecipientResponse `json:"recipient"`
	PvP          *MatchView           `json:"pvp,omitempty"`
	GvG          *MatchView           `json:"gvg,omitempty"`
	// Dungeon is the actor's room view: its own ちず, the floor and the round limit.
	Dungeon *dungeon.RoomObservation `json:"dungeon,omitempty"`

	title    string
	actorIDs []string
	// log is the viewer's room log, which the activity scene shows as place_log.
	log []PlaceLogEntry
}

// MatchView is a PvP or GvG match header and tally.
type MatchView struct {
	RoomName   string         `json:"room_name"`
	TargetWins int            `json:"target_wins"`
	Wins       map[string]int `json:"wins"`
}

func newMatchView(name string, targetWins int, wins map[string]int) *MatchView {
	if wins == nil {
		wins = map[string]int{}
	}
	return &MatchView{RoomName: name, TargetWins: targetWins, Wins: wins}
}

type RunActorView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	TeamID    string `json:"team_id"`
	Face      string `json:"face,omitempty"`
	HP        *int   `json:"hp,omitempty"`
	MaxHP     *int   `json:"max_hp,omitempty"`
	HPPercent int    `json:"hp_percent"`
	NPC       bool   `json:"npc"`
	Enemy     bool   `json:"enemy"`
	Leader    bool   `json:"leader"`
}

type RunVitalityView struct {
	HP    int  `json:"hp"`
	MaxHP int  `json:"max_hp"`
	MP    *int `json:"mp,omitempty"`
	MaxMP *int `json:"max_mp,omitempty"`
}

// RunBoxView names an unopened box's content only after someone opens it.
type RunBoxView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	OpenedBy string `json:"opened_by,omitempty"`
	ItemName string `json:"item_name,omitempty"`
	Defeated bool   `json:"defeated"`
}

func (b RunBoxView) unopened() bool {
	return b.OpenedBy == "" && !b.Defeated
}

type RunStoredTool struct {
	ItemID string `json:"item_id"`
	Name   string `json:"name"`
}

// RunOperationView is one discovered operation. Submittable ones run through
// run_operation or their own command; the rest stay visible but are gated in
// the current state or have no command yet.
type RunOperationView struct {
	Operation   string          `json:"operation"`
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	MPCost      int             `json:"mp_cost"`
	Submittable bool            `json:"submittable"`
	RecallJobs  []JobOption     `json:"recall_jobs,omitempty"`
	StoredTools []RunStoredTool `json:"stored_tools,omitzero"`
}

func runOperationView(o runhost.OperationChoice) RunOperationView {
	view := RunOperationView{Operation: o.Action, Name: o.Name, Kind: string(o.Kind), MPCost: o.MPCost,
		Submittable: o.Submittable, RecallJobs: jobOptions(o.RecallJobs)}
	if o.StoredToolIDs != nil {
		view.StoredTools = make([]RunStoredTool, len(o.StoredToolIDs))
		for i, id := range o.StoredToolIDs {
			view.StoredTools[i] = RunStoredTool{ItemID: id, Name: itemName(id)}
		}
	}
	return view
}

func (h *Handler) runActivityData(ctx context.Context, result playercontext.Result) (*RunSceneData, error) {
	obs := result.Run
	if obs == nil {
		if h.runs == nil {
			return nil, nil
		}
		c := result.Snapshot.Character
		var err error
		obs, err = h.runs.ObserveRun(ctx, c.PlayerID, c.ID)
		if err != nil || obs == nil {
			return nil, err
		}
	}
	data := &RunSceneData{RunID: obs.RunID, Version: obs.Version, Round: obs.Round, LeaderID: obs.LeaderID, Speed: obs.Speed,
		ReadyAt: obs.ReadyAt.UTC(), IdleAt: obs.IdleAt.UTC(), ServerTime: obs.Now.UTC(),
		Boxes: []RunBoxView{}, Operations: []RunOperationView{},
		Recipient: runRecipient(obs.Recipient), title: runTitle(obs.Room, obs.Round), log: runLogEntries(obs.Log)}
	viewerID := result.Snapshot.Character.ID
	if obs.Role == "spectator" {
		viewerID = ""
	}
	data.Actors, data.SelfVitality = runActorViews(obs.Actors, viewerID)
	switch room := obs.Room.(type) {
	case pvp.MatchObservation:
		data.PvP = newMatchView(room.Name, room.TargetWins, room.Wins)
	case gvg.MatchObservation:
		data.GvG = newMatchView(room.Name, room.TargetWins, room.Wins)
	case dungeon.RoomObservation:
		data.Dungeon = &room
	}
	for _, a := range obs.Actors {
		data.actorIDs = append(data.actorIDs, a.ID)
	}
	for _, b := range obs.Boxes {
		data.Boxes = append(data.Boxes, RunBoxView{ID: b.ID, Name: b.Name, OpenedBy: b.OpenedBy, ItemName: b.ItemName, Defeated: b.Defeated})
	}
	for _, o := range obs.Choices {
		data.Operations = append(data.Operations, runOperationView(o))
	}
	return data, nil
}

// runTitle is get_header_data's title for the room's mode, or empty when the
// room states none.
func runTitle(room any, round int) string {
	switch room := room.(type) {
	case adventure.StageObservation: // vs_monster.cgi:32
		return fmt.Sprintf("%s %d階", room.StageName, round)
	case challenge.StageObservation:
		return fmt.Sprintf("%s Lv.%d", room.StageName, round)
	case pvp.MatchObservation:
		return matchTitle(room.Name, room.TargetWins, round)
	case gvg.MatchObservation:
		return matchTitle(room.Name, room.TargetWins, round)
	case boss.RoomObservation:
		return room.Name
	case dungeon.RoomObservation:
		if room.FloorName != "" { // vs_dungeon.cgi:27
			return fmt.Sprintf("%s 限界ターン %d/%d", room.FloorName, room.Round, room.RoundLimit)
		}
	case party.WaitingRoomHeader:
		if room.StageName == "" {
			return ""
		}
		switch room.Kind {
		case party.KindChallenge:
			return fmt.Sprintf("%s Lv.%d", room.StageName, round)
		case party.KindDungeon:
			if room.RoundLimit > 0 {
				return fmt.Sprintf("%s 限界ターン %d/%d", room.StageName, round, room.RoundLimit)
			}
		default:
			return fmt.Sprintf("%s %d階", room.StageName, round)
		}
	}
	return ""
}

func runActorViews(actors []runhost.ObservedActor, viewerID string) ([]RunActorView, *RunVitalityView) {
	var self *RunVitalityView
	var team string
	if i := slices.IndexFunc(actors, func(a runhost.ObservedActor) bool { return viewerID != "" && a.ID == viewerID }); i >= 0 {
		viewer := actors[i]
		team = viewer.TeamID
		self = &RunVitalityView{HP: viewer.HP, MaxHP: viewer.MaxHP, MP: viewer.MP, MaxMP: viewer.MaxMP}
	}
	views := make([]RunActorView, 0, len(actors))
	for _, a := range actors {
		hp, maxHP, percent, visible := a.MemberHP(self != nil && team != "" && a.TeamID == team)
		if visible {
			views = append(views, RunActorView{ID: a.ID, Name: a.Name, TeamID: a.TeamID, Face: a.Face, HP: hp, MaxHP: maxHP,
				HPPercent: percent, NPC: a.NPC, Enemy: a.Enemy, Leader: a.Leader})
		}
	}
	return views, self
}

// narrowInputs limits the offered run command inputs to the observed
// choices and encounter. Execution revalidates them against the locked run.
func (d *RunSceneData) narrowInputs(action ContextAction) (ContextAction, error) {
	if d == nil {
		return action, nil
	}
	var operations, boxes, targets, tools []string
	var storedOperation string
	for _, o := range d.Operations {
		// chest, exit, invite and talk have their own commands.
		if o.Submittable && !runhost.OperationKind(o.Kind).Talk() && !slices.Contains([]string{"chest", "exit", "invite"}, o.Operation) && !slices.Contains(operations, o.Operation) {
			operations = append(operations, o.Operation)
			if o.StoredTools != nil {
				storedOperation = o.Operation
				for _, tool := range o.StoredTools {
					tools = append(tools, tool.ItemID)
				}
			}
		}
	}
	targets = append(targets, d.actorIDs...)
	for _, b := range d.Boxes {
		if b.unopened() {
			boxes = append(boxes, b.ID)
			targets = append(targets, b.ID)
		}
	}
	var enums map[string][]string
	switch action.Action {
	case "run_operation":
		enums = map[string][]string{"operation": operations, "second_operation": operations, "follow_up_operation": operations,
			"target_id": slices.Concat(targets, tools), "second_target_id": targets, "follow_up_target_id": targets}
	case "run_chest":
		enums = map[string][]string{"box_id": boxes}
	default:
		return action, nil
	}
	var schema map[string]any
	if err := json.Unmarshal(action.ParamsSchema, &schema); err != nil {
		return action, err
	}
	if action.Action == "run_operation" && storedOperation != "" {
		restrict := func(field string, values ...string) any {
			return map[string]any{"properties": map[string]any{field: map[string]any{"enum": append([]string{}, values...)}}}
		}
		schema["if"] = restrict("operation", storedOperation)
		schema["then"] = restrict("target_id", tools...)
		schema["else"] = restrict("target_id", targets...)
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		return action, fmt.Errorf("missing properties in %s schema", action.Action)
	}
	for name, values := range enums {
		if property, ok := properties[name].(map[string]any); ok {
			property["enum"] = append([]string{}, values...)
		}
	}
	var err error
	action.ParamsSchema, err = json.Marshal(schema)
	return action, err
}

func runRecipient(p runhost.Recipient) RunRecipientResponse {
	return RunRecipientResponse{Pending: p.Pending, Conditional: p.Conditional, Applied: p.Applied, Inspected: p.Inspected}
}
