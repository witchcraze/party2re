package runhost

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/progression"
	"github.com/witchcraze/party2re/internal/core/skill"
)

type OperationKind string

const (
	OperationBattle     OperationKind = "battle"
	OperationRoom       OperationKind = "room"
	OperationComment    OperationKind = "comment"
	OperationWhisper    OperationKind = "whisper"
	OperationScreenshot OperationKind = "screenshot"
)

// OperationChoice describes eligibility in the supplied input and port
// context. A gated choice may be shown but cannot be submitted as executable.
type OperationChoice struct {
	Action, Name string
	Kind         OperationKind
	MPCost       int
	Gated        bool
	// Inputs are the values the operation's input is limited to, if any.
	Inputs []InputChoice
	// StoredTools are the depot tools the operation takes as its target; nil
	// for an operation that takes a participant.
	StoredTools []StoredToolChoice
	// NoTarget marks an operation that takes no target, and no input beside Inputs.
	NoTarget bool
	// TypedTarget marks an operation whose target may also be typed text.
	TypedTarget bool
	// FollowUp marks the operation that may name another one to continue with.
	FollowUp bool
	// Submittable marks an ungated choice that Command, talk (Kind.Talk) or
	// run_invite executes; the observation sets it.
	Submittable bool
}

// OperationContext supplies operation-local battle ports. The requester
// is read separately from the temporary battle actor for stock and appearance.
type OperationContext struct {
	Definitions skill.BattleDefinitions
	Callback    corebattle.CallbackContext
	Requester   *corecharacter.Character
	Jobs        job.DefinitionProvider
	// Arithmetic and Fields receive the submitted text and the discovered
	// names that job72 selectors and the darkness continuation look up
	// (_skill.cgi:35–104,260–309).
	Arithmetic *corebattle.ArithmeticContext
	Fields     *corebattle.NamedFieldContext
	// ToolInputs is the room's RoomCombat.ToolInputs.
	ToolInputs func(tool string) ([]InputChoice, error)
}

type candidate struct {
	OperationChoice
	check    func(string) error
	binding  corebattle.CallbackBinding
	key      string
	heldTool string
	custom   bool
	fallen   bool
}

type operations struct {
	run      *State
	state    corebattle.LifetimeState
	actor    *corebattle.LifetimeActor
	ctx      OperationContext
	order    []string
	byKey    map[string]candidate
	treasure bool
}

var separatorKey = skill.OperationNameKey("br")

func isChoiceRejection(err error) bool {
	return errors.Is(err, ErrUnavailable) ||
		errors.Is(err, ErrInvalidAction) ||
		errors.Is(err, ErrConflict) ||
		errors.Is(err, ErrActorUnconscious) ||
		errors.Is(err, ErrNoUnopenedTreasure) ||
		errors.Is(err, ErrTreasureLimitReached) ||
		errors.Is(err, ErrNotParticipant) ||
		errors.Is(err, corebattle.ErrChoiceUnavailable) ||
		errors.Is(err, skill.ErrUnavailable)
}

// DiscoverOperations uses saved encounter membership and the same
// argument-dependent admission as parsing; room holds the room library's
// add_battle_action entries. Authorization belongs to the caller.
func (r *State) DiscoverOperations(cmd Command, ctx OperationContext, room []Choice) ([]OperationChoice, error) {
	ops, err := r.operations(cmd, ctx, room)
	if err != nil {
		return nil, err
	}
	choices := make([]OperationChoice, 0, len(ops.order))
	checked := make(map[string]OperationChoice, len(ops.byKey))
	for _, key := range ops.order {
		if key == separatorKey {
			continue
		}
		choice, exists := checked[key]
		if !exists {
			candidate := ops.byKey[key]
			choice = candidate.OperationChoice
			// Without a book ネレス returns before it asks for anyone (_skill.cgi:6871–6874).
			idle := choice.Action == "job-86-entry-5" && !ops.state.BookSkillRuns(ops.actor.ID, choice.Action, ops.ctx.Callback.Assets)
			choice.FollowUp, choice.NoTarget, choice.TypedTarget = choice.Action == darknessAction, idle || toolSelector(candidate.heldTool), choice.Action == "job-78-entry-1"
			if !idle {
				choice.Inputs, err = ops.inputChoices(candidate, candidate.heldTool, "")
				if err != nil {
					return nil, err
				}
			}
			// Unless the caller names one, an operation that needs an input is gated only while it admits none.
			_, err := ops.bind(candidate, cmd.TargetID, cmd.Input)
			if err != nil && !isChoiceRejection(err) {
				return nil, err
			}
			choice.Gated = err != nil && (cmd.TargetID != "" || cmd.Input != "" || len(choice.Inputs) == 0)
			if !choice.Gated {
				choice.StoredTools, err = ops.storedToolChoices(candidate)
				if err != nil {
					return nil, err
				}
			}
			checked[key] = choice
		}
		choices = append(choices, choice)
	}
	return append(choices, OperationChoice{Action: "comment", Name: commentLabel, Kind: OperationComment}), nil
}

func (r *State) operations(cmd Command, ctx OperationContext, room []Choice) (*operations, error) {
	actorID := cmd.ActorID
	if r == nil || actorID == "" || r.TimedOut {
		return nil, ErrConflict
	}
	ops := &operations{run: r, actor: r.Actor(actorID), ctx: ctx, byKey: make(map[string]candidate)}
	if !slices.Contains(r.Roster, actorID) {
		if ops.actor != nil && !r.HoldsPlace(actorID) {
			return nil, ErrForbidden
		}
		ops.addShared()
		return ops, nil
	}
	a := ops.actor
	if a == nil || a.NPC {
		return nil, ErrForbidden
	}

	state, frame, inspection, err := r.ProjectCombat(actorID)
	if err != nil {
		return nil, err
	}
	ops.state = state
	ops.actor = findActor(ops.state.Actors, actorID)
	a = ops.actor
	ops.ctx.Callback.TargetContext = frame
	if len(ops.ctx.Callback.Inspection) == 0 {
		ops.ctx.Callback.Inspection = inspection
	} else {
		merged := maps.Clone(inspection)
		for id, content := range ops.ctx.Callback.Inspection {
			merged[id] = content
		}
		ops.ctx.Callback.Inspection = merged
	}

	cursed := slices.Contains(a.Abilities, "cursed")
	ops.treasure = slices.ContainsFunc(r.Boxes, TreasureBox.IsUnopened)
	enemies := len(frame.EnemyIDs) > 0
	combat := r.Round > 0 && enemies
	jobs := a.Jobs
	if combat {
		if !cursed {
			ops.addJob(jobs.JobID, jobs.SP, false)
			ops.addJob(jobs.OldJobID, jobs.OldSP, true)
			if jobs.SP != 0 || jobs.OldSP != 0 {
				ops.addBattle("br", "br", "br")
			}
		}
		ops.addBattle("attack", "こうげき", "")
		ops.addBattle("defend", "ぼうぎょ", "job-0-entry-4")
		ops.addBattle("tension", "てんしょん", "job-0-entry-3")
		ops.addGear()
	}
	if err := ops.addHeldTool(); err != nil {
		return nil, err
	}
	if len(frame.PartyIDs) > 1 {
		ops.addBattle("front", "まえ", "front")
		ops.addBattle("back", "うしろ", "back")
	}
	ops.addShared()
	if r.Round == 0 {
		ops.addSpecial("invite", "さそう", OperationRoom)
		if r.kickable(actorID) {
			ops.addSpecial("kick", kickLabel, OperationRoom)
		}
	}
	if !cursed {
		ops.addBetweenEncounter()
		if enemies && a.Gear != nil && a.Gear.WeaponID != "" {
			for i, entry := range corebattle.WeaponSealEntries() {
				if a.WeaponSeal == i+7 {
					ops.addListed(entry, jobs.OldSP)
				}
			}
		}
	}
	for _, c := range room {
		ops.addSpecial(c.Action, c.Source, OperationRoom)
		listed := ops.byKey[skill.OperationNameKey(c.Source)]
		listed.check, listed.fallen = c.Check, c.Fallen
		ops.byKey[skill.OperationNameKey(c.Source)] = listed
	}
	if enemies && !cursed {
		ops.addCustom()
	}
	if p := ctx.Requester; p != nil && !enemies {
		if exp, err := progression.ExperienceForNextLevelWithMax(p.Level, progression.MaxLevelForCharacter(p)); err == nil && p.Experience >= exp {
			ops.addBattle(StockLevelAction, stockLabel, StockLevelAction)
		}
	}
	// Names are source keys; a repeated key resolves to its last candidate.
	discovered := make([]corebattle.CallbackEntry, 0, len(ops.order))
	for _, key := range ops.order {
		discovered = append(discovered, corebattle.CallbackEntry{ID: ops.byKey[key].binding.ID, Name: key})
	}
	if c := ctx.Arithmetic; c != nil {
		c.SubmittedText, c.Discovered = cmd.Input+" ", discovered
	}
	if c := ctx.Fields; c != nil {
		c.Discovered, c.CustomName = discovered, ""
		if a.Custom != nil {
			if cn, ok := strings.CutPrefix(a.Custom.Name, "＠"); ok {
				c.CustomName = "＠" + skill.OperationNameKey(cn)
			} else {
				c.CustomName = a.Custom.Name
			}
		}
	}
	return ops, nil
}

func (o *operations) add(c candidate) {
	o.order = append(o.order, c.key)
	o.byKey[c.key] = c
}

// addShared lists the commands spectators get too (_skill.cgi:26–29,155–160).
func (o *operations) addShared() {
	o.addSpecial("whisper", "ささやき", OperationWhisper)
	o.addSpecial("exit", exitLabel, OperationRoom)
	o.addSpecial("screenshot", "すくしょ", OperationScreenshot)
}

func (o *operations) addSpecial(action, source string, kind OperationKind) {
	o.add(candidate{OperationChoice: OperationChoice{Action: action, Name: source, Kind: kind}, key: skill.OperationNameKey(source)})
}

func (o *operations) addBattle(action, source, entry string) {
	c := candidate{OperationChoice: OperationChoice{Action: action, Name: source, Kind: OperationBattle}, key: skill.OperationNameKey(source)}
	if entry != "" {
		c.binding.Invocation = corebattle.CallbackInvocation{Kind: "entry", EntryID: entry}
	}
	o.add(c)
}

func (o *operations) addJob(id string, sp int, previous bool) {
	if sp == 0 {
		return
	}
	entries, err := jobEntries(o.ctx.Definitions, &o.state, &o.ctx.Callback, o.actor, id, previous)
	if err != nil {
		// An unavailable table must be visible even while its metadata cannot
		// be constructed. It is neither an executable choice nor a random pool.
		o.addBattle(id, id, id)
		return
	}
	for _, entry := range entries {
		o.addBinding(entry, sp)
	}
}

// jobEntries is skill_N's list for a in its current or previous job slot.
func jobEntries(defs skill.BattleDefinitions, s *corebattle.LifetimeState, c *corebattle.CallbackContext, a *corebattle.LifetimeActor, id string, previous bool) ([]corebattle.CallbackBinding, error) {
	table, err := defs.PlayerCallbackTable(s, c, id)
	if err != nil {
		return nil, err
	}
	var entries []corebattle.CallbackBinding
	for _, entry := range table {
		if entry.ID == "job-73-gear-current" && previous || entry.ID == "job-73-gear-previous" && !previous || entry.Extended && !extendedJob(a, id) {
			continue
		}
		entries = append(entries, entry.CallbackBinding)
	}
	return entries, nil
}

func extendedJob(a *corebattle.LifetimeActor, id string) bool {
	if id == "job-73" {
		return false
	}
	if a.HasExtendedSkillAmulet() {
		return true
	}
	switch id {
	case "job-06", "job-15", "job-16", "job-19", "job-29", "job-30", "job-31", "job-51":
		return slices.Contains(a.ItemDefinitionIDs, "item-249")
	case "job-01", "job-21", "job-47", "job-52":
		return slices.Contains(a.ItemDefinitionIDs, "item-181")
	case "job-26":
		return slices.Contains(a.ItemDefinitionIDs, "item-248")
	}
	return false
}

func (o *operations) addListed(entry corebattle.CallbackEntry, sp int) {
	o.addBinding(corebattle.CallbackBinding{
		CallbackEntry: entry,
		Invocation:    corebattle.CallbackInvocation{Kind: "entry", EntryID: entry.ID},
	}, sp)
}

func (o *operations) addBinding(binding corebattle.CallbackBinding, sp int) {
	entry := binding.CallbackEntry
	if entry.RequiredSP > sp {
		return
	}
	burn := o.ctx.Requester != nil && o.actor.LateBreathSongBurn(o.run.Battle.Fields.Current(), string(o.ctx.Requester.Gender))
	key, label := skill.BindingSourceKey(binding, burn), skill.BindingLabel(binding, burn)
	if key == "" {
		key, label = "unavailable:"+entry.ID, entry.ID
	}
	cost := entry.MPCost
	if slices.Contains(o.actor.ItemDefinitionIDs, "item-249") {
		if skill.IsMagicianOperationKey(key) {
			cost /= 2
		} else {
			cost *= 2
		}
	}
	if cost > o.actor.MP {
		return
	}
	c := candidate{
		OperationChoice: OperationChoice{Action: entry.ID, Name: label, Kind: OperationBattle, MPCost: cost},
		binding:         binding,
		key:             key,
	}
	if skill.IsCallOperationKey(key) && slices.Contains(o.actor.ItemDefinitionIDs, "item-165") {
		c.MPCost = 0
	}
	o.add(c)
}

func (o *operations) addGear() {
	a := o.actor
	for _, id := range a.ItemDefinitionIDs {
		if gear, ok := skill.OperationGear(id); ok {
			o.addListed(corebattle.CallbackEntry{ID: gear.ID, Name: gear.ID, MPCost: gear.MP}, a.Jobs.OldSP)
		}
	}
}

func (o *operations) addHeldTool() error {
	var held *string
	if assets := o.ctx.Callback.Assets; assets != nil {
		held = assets.HeldToolID
	}
	if held == nil {
		held = o.actor.HeldToolID
	}
	if held == nil || *held == "" {
		return nil
	}
	catalog, err := item.DefaultCatalog()
	if err != nil {
		return err
	}
	def, err := catalog.FindByID(*held)
	if errors.Is(err, item.ErrDefinitionNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !def.UsageCategory.IsUsableInCombatCommand() {
		return nil
	}
	n, err := strconv.Atoi(strings.TrimPrefix(*held, "item-"))
	if err != nil {
		return err
	}
	key := skill.OperationNameKey("どうぐ")
	o.addBattle("tool", "どうぐ", "tool-"+strconv.Itoa(n))
	candidate := o.byKey[key]
	candidate.heldTool = *held
	o.byKey[key] = candidate
	return nil
}

func (o *operations) addBetweenEncounter() {
	if len(o.ctx.Callback.EnemyIDs) != 0 || o.treasure {
		return
	}
	a := o.actor
	j := a.Jobs
	if o.run.Round > 0 && (j.JobID == "job-78" && j.SP >= 55 || j.OldJobID == "job-78" && j.OldSP >= 55) {
		o.addListed(corebattle.CallbackEntry{ID: "between-encounter-survival", Name: "survival", MPCost: 10}, j.OldSP)
	}
	if form, ok := a.BetweenEncounterForm(o.run.Round, 0); ok {
		// BetweenEncounterForm has already checked SP against the matching job slot.
		form.RequiredSP = 0
		o.addListed(form, j.OldSP)
	}
	if !slices.Contains(a.ItemDefinitionIDs, "item-165") {
		return
	}
	var entries []skill.PlayerCallback
	for _, id := range []string{j.JobID, j.OldJobID} {
		n, ok := corecharacter.ParseJobNumber(id)
		if !ok || !corebattle.IsCallingJob(n) {
			continue
		}
		table, err := o.ctx.Definitions.PlayerCallbackTable(&o.state, &o.ctx.Callback, id)
		if err != nil || len(table) < 2 {
			o.addBattle(id, id, id)
			continue
		}
		entries = append(entries, table[:2]...)
	}
	for _, entry := range entries {
		o.addBinding(entry.CallbackBinding, j.OldSP)
	}
}

func (o *operations) addCustom() {
	a := o.actor
	if a.Custom == nil || a.Custom.Name == "" || a.CMP < a.Custom.Cost || a.Custom.Gems == [3]string{} {
		return
	}
	name := a.Custom.Name
	key := skill.OperationNameKey(name)
	if _, exists := o.byKey[key]; exists {
		return
	}
	o.add(candidate{OperationChoice: OperationChoice{Action: "custom", Name: name, Kind: OperationBattle}, key: key, custom: true})
}
