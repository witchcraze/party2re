package http

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/challenge"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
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
	RunRoomFacts

	title           string
	background      string
	actorIDs        []string
	secondOperation bool
	// log is the viewer's room log, which the activity scene shows as place_log.
	log []PlaceLogEntry
}

// RunRoomFacts is what members and spectators alike read of a started room.
type RunRoomFacts struct {
	Mode  string        `json:"mode,omitempty"`
	Field *RunFieldView `json:"field,omitempty"`
	PvP   *MatchView    `json:"pvp,omitempty"`
	GvG   *MatchView    `json:"gvg,omitempty"`
	// Dungeon is the viewer's room view: its own ちず, the floor and the round limit.
	Dungeon *dungeon.RoomObservation `json:"dungeon,omitempty"`
}

// RunFieldView is the header's field; either part can stand alone.
type RunFieldView struct {
	ID        string `json:"id,omitempty"`
	Turns     int    `json:"turns,omitempty"`
	AntiTurns int    `json:"anti_turns,omitempty"`
}

func runRoomFacts(mode string, field runhost.ObservedField, room any) RunRoomFacts {
	facts := RunRoomFacts{Mode: mode}
	if field != (runhost.ObservedField{}) {
		facts.Field = new(RunFieldView(field))
	}
	switch room := room.(type) {
	case pvp.MatchObservation:
		facts.PvP = newMatchView(room.Name, room.TargetWins, room.Wins, pvp.TeamColorName)
	case gvg.MatchObservation:
		facts.GvG = newMatchView(room.Name, room.TargetWins, room.Wins, func(color string) string { return room.Guilds[color].Name })
	case dungeon.RoomObservation:
		facts.Dungeon = &room
	}
	return facts
}

// MatchView is a PvP or GvG match header and tally.
type MatchView struct {
	RoomName   string      `json:"room_name"`
	TargetWins int         `json:"target_wins"`
	Wins       []MatchWins `json:"wins"`
}

// MatchWins is one team's counted wins; a team without one is omitted.
type MatchWins struct {
	TeamID string `json:"team_id"`
	Name   string `json:"name"`
	Wins   int    `json:"wins"`
}

func newMatchView(name string, targetWins int, wins map[string]int, team func(color string) string) *MatchView {
	view := &MatchView{RoomName: name, TargetWins: targetWins, Wins: []MatchWins{}}
	for _, color := range slices.Sorted(maps.Keys(wins)) {
		view.Wins = append(view.Wins, MatchWins{TeamID: color, Name: team(color), Wins: wins[color]})
	}
	return view
}

type RunActorView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	TeamID string `json:"team_id"`
	Face   string `json:"face,omitempty"`
	// Icon is the asset ID of the present form; IconURL is a player's avatar, shown instead.
	Icon    string `json:"icon"`
	IconURL string `json:"icon_url"`
	// A curse is drawn in the aura's place.
	AuraEffect int  `json:"aura_effect,omitempty"`
	Curse      int  `json:"curse,omitempty"`
	HP         *int `json:"hp,omitempty"`
	MaxHP      *int `json:"max_hp,omitempty"`
	HPPercent  int  `json:"hp_percent"`
	NPC        bool `json:"npc"`
	Enemy      bool `json:"enemy"`
	Leader     bool `json:"leader"`
	Boss       bool `json:"boss,omitempty"`
	// The states above the member's HP, or else a raised tension.
	Status        string                     `json:"status,omitempty"`
	Temporary     corebattle.TemporaryEffect `json:"temporary,omitempty"`
	Extended      corebattle.ExtendedEffect  `json:"extended,omitempty"`
	ExtendedTurns int                        `json:"extended_turns,omitempty"`
	Tension       float64                    `json:"tension,omitempty"`
}

// RunVitalityView is the viewer's own battle header.
type RunVitalityView struct {
	HP       int      `json:"hp"`
	MaxHP    int      `json:"max_hp"`
	MP       int      `json:"mp"`
	MaxMP    int      `json:"max_mp"`
	CMP      int      `json:"cmp"`
	MaxCMP   int      `json:"max_cmp"`
	CMPTurns *int     `json:"cmp_turns,omitempty"`
	Attack   int      `json:"attack"`
	Defense  int      `json:"defense"`
	Agility  int      `json:"agility"`
	Gems     []string `json:"gems"`
}

func runVitalityView(a runhost.ObservedActor) *RunVitalityView {
	h := a.Header
	view := &RunVitalityView{HP: a.HP, MaxHP: a.MaxHP, MP: a.MP, MaxMP: a.MaxMP, CMP: h.CMP, MaxCMP: h.MaxCMP, CMPTurns: h.CMPTurns,
		Attack: h.Attack, Defense: h.Defense, Agility: h.Agility, Gems: []string{}}
	for _, id := range h.GemIDs {
		view.Gems = append(view.Gems, gemName(id))
	}
	return view
}

// RunBoxView names an unopened box's content only after someone opens it.
type RunBoxView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	OpenedBy string `json:"opened_by,omitempty"`
	ItemName string `json:"item_name,omitempty"`
	Defeated bool   `json:"defeated"`
}

func runBoxViews(boxes []runhost.ObservedBox) []RunBoxView {
	views := make([]RunBoxView, 0, len(boxes))
	for _, b := range boxes {
		views = append(views, RunBoxView{ID: b.ID, Name: b.Name, Icon: b.Icon, OpenedBy: b.OpenedBy, ItemName: b.ItemName, Defeated: b.Defeated})
	}
	return views
}

func (b RunBoxView) unopened() bool {
	return b.OpenedBy == "" && !b.Defeated
}

// RunInputChoice is one value an operation's input takes.
type RunInputChoice struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

func runInputChoices(inputs []runhost.InputChoice) []RunInputChoice {
	choices := make([]RunInputChoice, len(inputs))
	for i, input := range inputs {
		choices[i] = RunInputChoice{Value: input.Value, Name: cmp.Or(input.Name, input.Value+"階")} // Only a floor has no name.
	}
	return choices
}

type RunStoredTool struct {
	ItemID string           `json:"item_id"`
	Name   string           `json:"name"`
	Inputs []RunInputChoice `json:"inputs,omitempty"`
}

// RunOperationView is one discovered operation. Submittable ones run through
// run_operation or their own command; the rest stay visible but are gated in
// the current state or have no command yet.
type RunOperationView struct {
	Operation   string           `json:"operation"`
	Name        string           `json:"name"`
	Kind        string           `json:"kind"`
	MPCost      int              `json:"mp_cost"`
	Submittable bool             `json:"submittable"`
	Inputs      []RunInputChoice `json:"inputs,omitempty"`
	StoredTools []RunStoredTool  `json:"stored_tools,omitzero"`

	followUp, noTarget, typedTarget bool
}

func runOperationView(o runhost.OperationChoice) RunOperationView {
	view := RunOperationView{Operation: o.Action, Name: o.Name, Kind: string(o.Kind), MPCost: o.MPCost,
		Submittable: o.Submittable, Inputs: runInputChoices(o.Inputs), followUp: o.FollowUp, noTarget: o.NoTarget, typedTarget: o.TypedTarget}
	if o.StoredTools != nil {
		view.StoredTools = make([]RunStoredTool, len(o.StoredTools))
		for i, tool := range o.StoredTools {
			view.StoredTools[i] = RunStoredTool{ItemID: tool.ID, Name: itemName(tool.ID), Inputs: runInputChoices(tool.Inputs)}
		}
	}
	return view
}

func (h *Handler) runActivityData(ctx context.Context, result playercontext.Result) (*RunSceneData, error) {
	obs := result.Run
	if obs == nil {
		c := result.Snapshot.Character
		var err error
		obs, err = h.runs.ObserveRun(ctx, c.PlayerID, c.ID)
		if err != nil || obs == nil {
			return nil, err
		}
	}
	data := &RunSceneData{RunID: obs.RunID, Version: obs.Version, Round: obs.Round, LeaderID: obs.LeaderID, Speed: obs.Speed,
		ReadyAt: obs.ReadyAt.UTC(), IdleAt: obs.IdleAt.UTC(), ServerTime: obs.Now.UTC(),
		Boxes: runBoxViews(obs.Boxes), Operations: []RunOperationView{},
		Recipient: runRecipient(obs.Recipient), title: runTitle(obs.Room, obs.Round), background: runBackground(obs.Room, obs.Field), log: runLogEntries(obs.Log),
		RunRoomFacts: runRoomFacts(obs.Mode, obs.Field, obs.Room), secondOperation: obs.SecondOperation}
	viewerID := result.Snapshot.Character.ID
	if obs.Role == runhost.RoleSpectator {
		viewerID = ""
	}
	var err error
	if data.Actors, data.SelfVitality, err = h.runActorViews(ctx, obs.Actors, viewerID); err != nil {
		return nil, err
	}
	switch obs.Room.(type) {
	case pvp.MatchObservation, gvg.MatchObservation: // the run lists no enemies: a member's are the other teams
		if i := slices.IndexFunc(data.Actors, func(a RunActorView) bool { return a.ID == viewerID }); i >= 0 {
			for j := range data.Actors {
				data.Actors[j].Enemy = data.Actors[j].TeamID != data.Actors[i].TeamID
			}
		}
	}
	for _, a := range obs.Actors {
		data.actorIDs = append(data.actorIDs, a.ID)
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

// runBackground is the asset ID of the room's picture, which a field in effect
// replaces (_battle.cgi:410).
func runBackground(room any, field runhost.ObservedField) string {
	if field.ID != "" {
		return "bg_" + field.ID
	}
	switch room := room.(type) {
	case adventure.StageObservation:
		return room.Background
	case challenge.StageObservation:
		return room.Background
	case pvp.MatchObservation:
		return room.Background
	case gvg.MatchObservation:
		return room.Background
	case boss.RoomObservation:
		return room.Background
	case dungeon.RoomObservation:
		return room.Background
	case party.WaitingRoomHeader:
		return room.Background
	}
	return ""
}

func (h *Handler) runActorViews(ctx context.Context, actors []runhost.ObservedActor, viewerID string) ([]RunActorView, *RunVitalityView, error) {
	var self *RunVitalityView
	var team string
	if i := slices.IndexFunc(actors, func(a runhost.ObservedActor) bool { return viewerID != "" && a.ID == viewerID }); i >= 0 {
		viewer := actors[i]
		team = viewer.TeamID
		self = runVitalityView(viewer)
	}
	var players []string
	for _, a := range actors {
		if !a.NPC && a.HP > 0 { // the fallen all look the same
			players = append(players, a.ID)
		}
	}
	looks, err := h.characters.GetPresentations(ctx, players)
	if err != nil {
		return nil, nil, err
	}
	views := make([]RunActorView, 0, len(actors))
	for _, a := range actors {
		hp, maxHP, percent, visible := a.MemberHP(self != nil && team != "" && a.TeamID == team)
		if visible {
			views = append(views, RunActorView{ID: a.ID, Name: a.Name, TeamID: a.TeamID, Face: a.Face, Icon: a.Icon, IconURL: looks[a.ID].AvatarURL, AuraEffect: looks[a.ID].AuraEffect, Curse: a.Curse, HP: hp, MaxHP: maxHP,
				HPPercent: percent, NPC: a.NPC, Enemy: a.Enemy, Leader: a.Leader, Boss: a.Boss,
				Status: a.Status, Temporary: a.Temporary, Extended: a.Extended, ExtendedTurns: a.ExtendedTurns, Tension: a.Tension})
		}
	}
	return views, self, nil
}

// narrowInputs limits the offered run command inputs to the observed
// choices and encounter, and drops those the observed state does not take.
// Execution revalidates them against the locked run.
func (d *RunSceneData) narrowInputs(action ContextAction) (ContextAction, error) {
	if d == nil || action.Action != "run_operation" && action.Action != "run_chest" {
		return action, nil
	}
	targets, boxes := slices.Clone(d.actorIDs), []string{}
	for _, b := range d.Boxes {
		if b.unopened() {
			boxes = append(boxes, b.ID)
			targets = append(targets, b.ID)
		}
	}
	var schema map[string]any
	if err := json.Unmarshal(action.ParamsSchema, &schema); err != nil {
		return action, err
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		return action, fmt.Errorf("missing properties in %s schema", action.Action)
	}
	if action.Action == "run_chest" {
		restrictInputs(properties, map[string][]string{"box_id": boxes})
	} else if conditions := d.narrowOperation(properties, targets); len(conditions) > 0 {
		schema["allOf"] = conditions
	}
	var err error
	action.ParamsSchema, err = json.Marshal(schema)
	return action, err
}

// narrowOperation narrows run_operation's inputs and returns the conditions
// under which an operation takes other values or none.
func (d *RunSceneData) narrowOperation(properties map[string]any, targets []string) []any {
	var operations, battles, storing, tools, listed, typedTargets []string
	var conditions []any
	whenever := func(tested, then, otherwise map[string]any) {
		condition := map[string]any{"if": tested}
		if then != nil {
			condition["then"] = map[string]any{"properties": then}
		}
		if otherwise != nil {
			condition["else"] = map[string]any{"properties": otherwise}
		}
		conditions = append(conditions, condition)
	}
	when := func(then, otherwise map[string]any, operations ...string) {
		whenever(map[string]any{"properties": map[string]any{"operation": enumOf(operations...)}}, then, otherwise)
	}
	// limited offers the listed values alone, or no input.
	limited := func(inputs []RunInputChoice) any {
		if len(inputs) == 0 {
			return false
		}
		values := make([]string, len(inputs))
		for i, input := range inputs {
			values[i] = input.Value
		}
		return enumOf(values...)
	}
	followUp := false
	for _, o := range d.Operations {
		// chest, exit, invite and talk have their own commands.
		if !o.Submittable || runhost.OperationKind(o.Kind).Talk() || slices.Contains([]string{"chest", "exit", "invite"}, o.Operation) || slices.Contains(operations, o.Operation) {
			continue
		}
		operations = append(operations, o.Operation)
		if o.Kind == string(runhost.OperationBattle) {
			battles = append(battles, o.Operation)
		}
		if o.StoredTools != nil {
			var own []string
			for _, tool := range o.StoredTools {
				own = append(own, tool.ItemID)
				whenever(map[string]any{"properties": map[string]any{"operation": enumOf(o.Operation), "target_id": enumOf(tool.ItemID)}, "required": []string{"target_id"}},
					map[string]any{"input": limited(tool.Inputs)}, nil)
			}
			whenever(map[string]any{"properties": map[string]any{"operation": enumOf(o.Operation), "target_id": false}}, map[string]any{"input": false}, nil)
			when(map[string]any{"target_id": enumOf(own...)}, nil, o.Operation)
			storing = append(storing, o.Operation)
			for _, id := range own {
				if !slices.Contains(tools, id) {
					tools = append(tools, id)
				}
			}
		}
		if o.noTarget {
			when(map[string]any{"input": limited(o.Inputs), "target_id": false}, nil, o.Operation)
		} else if len(o.Inputs) > 0 {
			when(map[string]any{"input": limited(o.Inputs)}, nil, o.Operation)
		}
		if o.typedTarget {
			typedTargets = append(typedTargets, o.Operation)
		}
		if o.noTarget || len(o.Inputs) > 0 || o.StoredTools != nil {
			listed = append(listed, o.Operation)
		}
		if o.followUp {
			followUp = true
			when(nil, map[string]any{"follow_up_operation": false, "follow_up_target_id": false}, o.Operation)
		}
	}
	if len(storing) > 0 || len(typedTargets) > 0 {
		when(nil, map[string]any{"target_id": enumOf(targets...)}, slices.Concat(storing, typedTargets)...)
	}
	if len(listed) > 0 { // The listed values are no samples for another operation's own words.
		when(nil, map[string]any{"input": map[string]any{"x-source": "player"}}, listed...)
	}
	enums := map[string][]string{"operation": operations, "second_operation": battles, "follow_up_operation": operations,
		"second_target_id": targets, "follow_up_target_id": targets}
	if len(typedTargets) == 0 {
		enums["target_id"] = slices.Concat(targets, tools)
	}
	restrictInputs(properties, enums)
	if !d.secondOperation || len(battles) == 0 {
		delete(properties, "second_operation")
		delete(properties, "second_target_id")
	} else if len(battles) < len(operations) {
		// Only a battle operation carries a second one.
		when(nil, map[string]any{"second_operation": false, "second_target_id": false}, battles...)
	}
	if !followUp {
		delete(properties, "follow_up_operation")
		delete(properties, "follow_up_target_id")
	}
	return conditions
}

func enumOf(values ...string) map[string]any {
	return map[string]any{"enum": append([]string{}, values...)}
}

func restrictInputs(properties map[string]any, enums map[string][]string) {
	for name, values := range enums {
		if property, ok := properties[name].(map[string]any); ok {
			property["enum"] = append([]string{}, values...)
		}
	}
}

func runRecipient(p runhost.Recipient) RunRecipientResponse {
	return RunRecipientResponse{Pending: p.Pending, Conditional: p.Conditional, Applied: p.Applied, Inspected: p.Inspected}
}
