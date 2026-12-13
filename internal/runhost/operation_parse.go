package runhost

import (
	"regexp"
	"slices"
	"strings"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/core/skill"
)

// parsedOperation carries dispatch and the frozen player entries. The
// consumer binds any remaining Validate and Execute functions when building the step.
type parsedOperation struct {
	Kind   OperationKind
	First  parsedAction
	Second *parsedAction
	// FollowUp and FollowUpTarget are the submitted continuation as the log
	// shows it: a typed follow-up's label, or the `＠name` of legacy `>` text,
	// and its target.
	FollowUp, FollowUpTarget string
}

type parsedAction struct {
	Action, Name, TargetID, Input string
	corebattle.PlayerAction
	Arguments  []string
	Invocation corebattle.CallbackInvocation
	Custom     bool
}

const legacyOperationPattern = "＠(.+?)(?:(?:[ 　])?(?:&gt;|>)(.+?)[ 　]|[ 　])"

var (
	// The trailing group is `$3` (_battle.cgi:563), the darkness continuation target.
	legacyOperation       = regexp.MustCompile(legacyOperationPattern + "(.*)")
	legacyDoubleOperation = regexp.MustCompile(legacyOperationPattern + legacyOperationPattern)
)

// parseOperation binds a typed selection or legacy free text against the
// same ordered choices. It preserves omitted and wrong-side targets for the
// callback helpers. Neither parsing nor admission executes a callback.
func (r *State) parseOperation(cmd Command, ctx OperationContext, room []Choice) (parsedOperation, error) {
	ops, err := r.operations(cmd, ctx, room)
	if err != nil {
		return parsedOperation{}, err
	}
	return ops.parse(cmd)
}

func (ops *operations) parse(cmd Command) (parsedOperation, error) {
	if cmd.Action != "" && cmd.Action != "comment" {
		return ops.parseTyped(cmd)
	}

	input := cmd.Input + " "
	matches := legacyOperation.FindStringSubmatch(input)
	if ops.actor != nil && ops.actor.Extended == corebattle.ExtendedAdditional {
		if double := legacyDoubleOperation.FindStringSubmatch(input); double != nil {
			matches = double
		}
	}
	comment := parsedOperation{Kind: OperationComment, First: parsedAction{Action: "comment", Input: cmd.Input}}
	if len(matches) == 0 {
		return comment, nil
	}
	c, ok := ops.byKey[skill.OperationNameKey(matches[1])]
	if !ok || ops.banned(c) {
		return comment, nil
	}
	if f := ops.ctx.Fields; f != nil {
		f.SubmittedCommand, f.SubmittedTarget = matches[2], ops.continuationTarget(matches[3])
	}
	first, err := ops.bind(c, matches[2], "", true)
	if err != nil {
		return parsedOperation{}, err
	}
	result := parsedOperation{Kind: c.Kind, First: first}
	// `＠name` text in the `>` slot is a continuation whose target is `$3`;
	// the double pattern's `$3` is the second command instead (_battle.cgi:563).
	if name, ok := strings.CutPrefix(matches[2], "＠"); ok {
		result.FollowUp = name
		if len(matches) == 4 {
			result.FollowUpTarget = ops.continuationTarget(matches[3])
		}
	}
	if c.Kind == OperationBattle && len(matches) == 5 {
		secondKey := skill.OperationNameKey(matches[3])
		second, listed := ops.byKey[secondKey]
		if listed && second.Kind == OperationBattle {
			if err := ops.addSecond(&result, second, matches[4], true); err != nil {
				return parsedOperation{}, err
			}
		} else if skill.IsSecondOperationKey(secondKey) {
			if first.Whitelisted {
				return parsedOperation{}, ErrUnavailable
			}
			// The extended counter still sees a whitelisted name without an
			// eligible second callback (_battle.cgi:1084–1089).
			result.Second = &parsedAction{Name: matches[3], PlayerAction: corebattle.PlayerAction{Whitelisted: true}}
		}
	}
	return result, nil
}

// parseTyped binds a typed selection: the first step, the darkness field's
// named follow-up and, under the same gate as the legacy text, an additional
// battle submission.
func (ops *operations) parseTyped(cmd Command) (parsedOperation, error) {
	c, ok := ops.typed(cmd.Action)
	if !ok {
		return parsedOperation{}, ErrUnavailable
	}
	var followUp string
	if cmd.FollowUpAction != "" {
		var err error
		if followUp, err = ops.followUp(c, cmd); err != nil {
			return parsedOperation{}, err
		}
	} else if cmd.FollowUpTargetID != "" {
		return parsedOperation{}, ErrConflict
	}
	result, err := ops.parseFirst(c, cmd.TargetID, cmd.Input)
	result.FollowUp, result.FollowUpTarget = followUp, cmd.FollowUpTargetID
	if err != nil || cmd.SecondAction == "" {
		if err == nil && cmd.SecondTargetID != "" {
			err = ErrConflict
		}
		return result, err
	}
	second, ok := ops.typed(cmd.SecondAction)
	if !ok || c.Kind != OperationBattle || second.Kind != OperationBattle || ops.actor == nil || ops.actor.Extended != corebattle.ExtendedAdditional {
		return parsedOperation{}, ErrUnavailable
	}
	return result, ops.addSecond(&result, second, cmd.SecondTargetID, false)
}

// followUp freezes the darkness continuation before the field is admitted
// (_skill.cgi:2208–2222). With an additional submission the legacy double
// pattern hands the continuation the second command's name as `$3`, text that
// names no participant; the second action's ID stands in for it.
func (ops *operations) followUp(c candidate, cmd Command) (string, error) {
	f := ops.ctx.Fields
	if c.Action != "job-22-entry-5" || f == nil {
		return "", ErrUnavailable
	}
	follow, ok := ops.typed(cmd.FollowUpAction)
	if !ok {
		return "", ErrUnavailable
	}
	target := cmd.FollowUpTargetID
	if cmd.SecondAction != "" {
		if target != "" {
			return "", ErrConflict
		}
		target = cmd.SecondAction
	} else if target != "" && ops.participantID(target, false) == "" {
		return "", ErrConflict
	}
	key, names := follow.key, f.NameKey
	f.SubmittedCommand, f.SubmittedTarget, f.SubmittedName = "＠"+key, target, follow.Name
	// The follow-up arrives as its discovered key, not as a submitted name.
	f.NameKey = func(name string) string {
		if name == key || names == nil {
			return name
		}
		return names(name)
	}
	return follow.Name, nil
}

// typed finds the first candidate listed under action, or else the custom
// loadout named action.
func (ops *operations) typed(action string) (candidate, bool) {
	var namedCustom *candidate
	for _, key := range ops.order {
		c := ops.byKey[key]
		if c.Action == action && c.Action != "br" {
			return c, true
		}
		if c.custom && c.Name == action {
			namedCustom = &c
		}
	}
	if namedCustom != nil {
		return *namedCustom, true
	}
	return candidate{}, false
}

// addSecond binds an additional battle submission. Two whitelisted names
// certify the second's reachable closure before any execution.
func (ops *operations) addSecond(result *parsedOperation, second candidate, target string, legacy bool) error {
	action, err := ops.parseEntry(second, target, "", legacy)
	if err != nil {
		return err
	}
	if action.Whitelisted && result.First.Whitelisted {
		if !ops.registered(second) {
			return ErrUnavailable
		}
		frame := ops.ctx.Callback
		frame.Arguments = slices.Clone(action.Arguments)
		frame.Command = action.EntryID
		if err := ops.state.CertifyInvocations(&frame, ops.ctx.Definitions.Invocations, []corebattle.CallbackInvocation{action.Invocation}, random.Default()); err != nil {
			return err
		}
	}
	action.Cost = second.binding.MPCost
	result.Second = &action
	return nil
}

func (o *operations) parseFirst(c candidate, target, input string) (parsedOperation, error) {
	first, err := o.bind(c, target, input, false)
	if err != nil {
		return parsedOperation{}, err
	}
	return parsedOperation{Kind: c.Kind, First: first}, nil
}

func (o *operations) bind(c candidate, target, input string, legacy bool) (parsedAction, error) {
	action, err := o.parseEntry(c, target, input, legacy)
	if err != nil {
		return parsedAction{}, err
	}
	if o.actor != nil && o.actor.HP <= 0 && !action.FallenSelf && !c.fallen && c.Action != "exit" && c.Kind != OperationWhisper && c.Kind != OperationScreenshot {
		return parsedAction{}, ErrActorUnconscious
	}
	if c.Kind != OperationBattle {
		if c.Action == "chest" && action.TargetID == "" {
			return parsedAction{}, ErrNoUnopenedTreasure
		}
		if c.check != nil {
			if err := c.check(action.TargetID); err != nil {
				return parsedAction{}, err
			}
		}
		return action, nil
	}
	if o.banned(c) {
		return parsedAction{}, ErrUnavailable
	}
	if action.EntryID == StockLevelAction {
		return action, nil
	}
	frame := o.ctx.Callback
	frame.Arguments = slices.Clone(action.Arguments)
	frame.Command, frame.Custom = action.EntryID, c.custom
	if frame.Assets != nil && action.EntryID == "job-50-entry-7" {
		assets := *frame.Assets
		assets.StoredItem, assets.StoredTarget = action.TargetID, action.Input
		frame.Assets = &assets
	}
	state := &o.state
	rng := random.Default()
	switch {
	case c.custom:
		_, _, err = o.ctx.Definitions.PlayerCustomAction(state, &frame, nil, rng)
	case c.Action == "attack":
		if frame.Damage == nil {
			return parsedAction{}, ErrUnavailable
		}
		damage := *frame.Damage
		damage.TargetContext = frame.TargetContext
		err = state.ValidateNormalAttack(&damage, action.TargetID, rng)
	default:
		if !o.registered(c) {
			return parsedAction{}, ErrUnavailable
		}
		err = state.ValidateInvocations(&frame, o.ctx.Definitions.Invocations, []corebattle.CallbackInvocation{action.Invocation}, rng)
	}
	if err != nil {
		return parsedAction{}, err
	}
	switch action.EntryID {
	case "front", "back", "between-encounter-survival", "br", "job-66-revive":
		bindOrdinaryPlayerAction(&action, frame, o.ctx.Definitions.Invocations)
	}
	return action, nil
}

type targetResolution uint8

const (
	targetRaw targetResolution = iota
	targetParticipant
	targetParticipantOrItem
	targetChest
)

type inputResolution uint8

const (
	inputParticipant inputResolution = iota + 1
	inputParticipantUnlessSelectorTool
)

type entryTargetRule struct {
	heldSelectorTool     bool
	target               targetResolution
	input                inputResolution
	exclusiveTargetInput bool
	singleInputArg       bool
}

func entryTargetRules(c candidate, entry string) entryTargetRule {
	if toolSelector(c.heldTool) {
		return entryTargetRule{
			heldSelectorTool: true,
			target:           targetRaw,
			singleInputArg:   true,
		}
	}
	if c.Action == "chest" {
		return entryTargetRule{target: targetChest}
	}
	switch entry {
	case "job-50-entry-7":
		return entryTargetRule{
			target: targetRaw,
			input:  inputParticipantUnlessSelectorTool,
		}
	case "job-86-entry-0", "job-86-entry-3":
		return entryTargetRule{
			target:               targetRaw,
			exclusiveTargetInput: true,
			singleInputArg:       true,
		}
	case "job-86-entry-5":
		return entryTargetRule{
			target: targetParticipant,
			input:  inputParticipant,
		}
	case "job-78-entry-1":
		return entryTargetRule{target: targetParticipantOrItem}
	case "job-22-entry-5":
		// job22's darkness keeps its raw `>` text as the continuation command.
		return entryTargetRule{target: targetRaw}
	}
	if c.Kind == OperationBattle {
		return entryTargetRule{target: targetParticipant}
	}
	return entryTargetRule{target: targetRaw}
}

func (o *operations) parseEntry(c candidate, target, input string, legacy bool) (parsedAction, error) {
	entry := c.binding.Invocation.EntryID
	if entry == "" {
		entry = c.Action
	}
	if c.custom {
		entry = "custom"
	}
	rule := entryTargetRules(c, entry)
	if rule.heldSelectorTool {
		if legacy {
			input, target = target, ""
		} else if target != "" {
			return parsedAction{}, ErrConflict
		}
	}
	switch rule.target {
	case targetChest:
		target = o.chestTargetID(target, legacy)
	case targetParticipant, targetParticipantOrItem:
		if target != "" {
			resolved := o.participantID(target, legacy)
			if resolved == "" && rule.target == targetParticipantOrItem {
				resolved = o.catalogItemID(target, legacy)
			}
			if resolved == "" {
				return parsedAction{}, ErrConflict
			}
			target = resolved
		}
	}
	if input != "" && (rule.input == inputParticipant || rule.input == inputParticipantUnlessSelectorTool && !toolSelector(target)) {
		input = o.participantID(input, legacy)
		if input == "" {
			return parsedAction{}, ErrConflict
		}
	}
	if rule.exclusiveTargetInput && input != "" && target != "" {
		return parsedAction{}, ErrConflict
	}
	if entry == "job-50-entry-7" && target == jobRecallItem && input != "" {
		trimmed := strings.TrimSpace(input)
		if len(trimmed) > 1 && trimmed[0] == '>' {
			trimmed = trimmed[1:]
		}
		input = o.jobRecallID(trimmed)
	}
	var args []string
	if rule.singleInputArg && input != "" {
		args = []string{input}
		if c.heldTool == jobRecallItem {
			args[0] = o.jobRecallID(input)
		}
	} else if target != "" || input != "" {
		args = []string{target}
		if input != "" {
			args = append(args, input)
		}
	}
	return parsedAction{
		Action: c.Action, Name: c.Name, TargetID: target, Input: input, Arguments: args, Invocation: c.binding.Invocation, Custom: c.custom,
		PlayerAction: corebattle.PlayerAction{
			EntryID: entry, Cost: c.MPCost, FallenSelf: entry == "job-66-revive",
			Whitelisted: !c.custom && skill.IsSecondOperationKey(c.key),
			Bow:         !c.custom && skill.IsBowOperationKey(c.key),
			MirrorShare: entry == "extension-163",
		},
	}, nil
}

func (o *operations) participantID(target string, legacy bool) string {
	if findActor(o.state.Actors, target) != nil {
		return target
	}
	if legacy {
		for _, a := range o.state.Actors {
			if a.Name == target || (a.NPC && "@"+a.Name == target) {
				return a.ID
			}
		}
	}
	return ""
}

// continuationTarget trims Perl `\s` and one leading `>` from `$3`
// (_skill.cgi:2217–2218); a name naming no participant stays for the
// callback's random fallback.
func (o *operations) continuationTarget(rest string) string {
	rest = strings.Trim(rest, " \t\n\v\f\r")
	for _, gt := range []string{"&gt;", ">"} {
		if t, ok := strings.CutPrefix(rest, gt); ok && t != "" {
			rest = t
			break
		}
	}
	if id := o.participantID(rest, true); id != "" {
		return id
	}
	return rest
}

func (o *operations) chestTargetID(target string, legacy bool) string {
	if target == "" {
		return ""
	}
	for _, box := range o.run.Boxes {
		if !box.IsUnopened() {
			continue
		}
		if box.ID == target {
			return box.ID
		}
		if legacy && (box.Name == target || "@"+box.Name == target) {
			return box.ID
		}
	}
	return ""
}

func (o *operations) catalogItemID(target string, legacy bool) string {
	catalog, err := item.DefaultCatalog()
	if err != nil {
		return ""
	}
	var def item.Definition
	if legacy {
		def, err = catalog.FindByName(target)
	} else {
		def, err = catalog.FindByID(target)
	}
	if err != nil {
		return ""
	}
	return def.ID
}

func (o *operations) registered(c candidate) bool {
	entry, ok := o.ctx.Definitions.Invocations.Entries[c.binding.Invocation.EntryID]
	return ok && (entry.Invocation.Kind != "" || entry.Validate != nil && entry.Execute != nil)
}

func (o *operations) banned(c candidate) bool {
	return c.Kind == OperationBattle && o.run.Battle.SkillBans[c.binding.Invocation.EntryID] > 0
}

func toolSelector(id string) bool {
	switch id {
	case "item-066", "item-067", "item-068", "item-069", "item-070", "item-071", "item-083", "item-104", "item-107", "item-150", jobRecallItem, "item-184":
		return true
	}
	return false
}
