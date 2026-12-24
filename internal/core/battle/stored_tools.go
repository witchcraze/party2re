package battle

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/random"
)

// StoredTool is one ordered tool row of the requesting player's depot.
type StoredTool struct {
	InstanceID   string
	DefinitionID string
	Category     item.UsageCategory
}

type StoredToolResult string

const (
	StoredToolNoMatch   StoredToolResult = "no_match"  // Selection error; the source also resets the interval to0.
	StoredToolRetained  StoredToolResult = "retained"  // A child selection error keeps the row and the history.
	StoredToolConsumed  StoredToolResult = "consumed"  // Category1 child returned normally, including no-effect.
	StoredToolExchanged StoredToolResult = "exchanged" // Other categories swap the row with the durable hand.
)

// StoredToolOutcome is applied by the asset owner in order; no-match has no row.
type StoredToolOutcome struct {
	InstanceID string
	Result     StoredToolResult
}

// StoredToolTravel is Adventure's operation-local travel port. Validate returns
// ok=false when tool is not a travel tool; non-nil errors for ok=true are source
// selection errors unless they are internal/request/participant defects. Apply
// never consumes the stored instance; the outcome does.
type StoredToolTravel struct {
	Validate func(tool, target string) (ok bool, err error)
	Apply    func(s *LifetimeState, tool, target string, frame TargetContext) (TargetContext, error)
}

// storedToolEntry maps a tool definition to its catalog callback identity.
func storedToolEntry(definitionID string) string {
	n, err := strconv.Atoi(strings.TrimPrefix(definitionID, "item-"))
	if err != nil || !strings.HasPrefix(definitionID, "item-") {
		return ""
	}
	return fmt.Sprintf("tool-%d", n)
}

// storedToolTarget trims whitespace, then one leading separator before text.
func storedToolTarget(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > 1 && text[0] == '>' {
		return text[1:]
	}
	return text
}

// storedTool selects the first matching row whose definition this color has not
// used. History excludes every copy, so a nested job50 never reselects it.
func (s *LifetimeState) storedTool(actorID string, a *JobAssets) (StoredTool, bool) {
	used := s.StoredToolHistory[s.actor(actorID).TeamID]
	for _, row := range a.StoredTools {
		if row.DefinitionID == a.StoredItem && !used[row.DefinitionID] {
			return row, true
		}
	}
	return StoredTool{}, false
}

// SelectableStoredTools is the first row of each stored definition that entry id
// can take: an unused tool for job50, a book for job86's withdrawals. It is nil
// for an entry that takes none.
func (s *LifetimeState) SelectableStoredTools(actorID, id string, a *JobAssets) []StoredTool {
	var takes func(definitionID string) bool
	switch id {
	case "job-50-entry-7":
		used := s.StoredToolHistory[s.actor(actorID).TeamID]
		takes = func(definitionID string) bool { return !used[definitionID] }
	case "job-86-entry-0", "job-86-entry-3":
		runs := s.BookSkillRuns(actorID, id, a)
		takes = func(definitionID string) bool { return runs && heldBookKind(definitionID) != "none" }
	default:
		return nil
	}
	rows := []StoredTool{}
	for _, row := range a.StoredTools {
		if takes(row.DefinitionID) && !slices.ContainsFunc(rows, func(r StoredTool) bool { return r.DefinitionID == row.DefinitionID }) {
			rows = append(rows, row)
		}
	}
	return rows
}

func (s *LifetimeState) recordStoredTool(color, definitionID string) {
	s.StoredToolHistory = maps.Clone(s.StoredToolHistory)
	if s.StoredToolHistory == nil {
		s.StoredToolHistory = make(map[string]map[string]bool)
	}
	inner := maps.Clone(s.StoredToolHistory[color])
	if inner == nil {
		inner = make(map[string]bool)
	}
	inner[definitionID] = true
	s.StoredToolHistory[color] = inner
}

// storedChild binds the outer submitted target, not the forwarded argument.
// Travel ports take precedence over shared catalog fallbacks when present.
func storedChild(c *JobAssetContext, definitionID, target string) (*CallbackContext, []CallbackInvocation) {
	entry := storedToolEntry(definitionID)
	if _, ok := c.Catalog.Entries[entry]; !ok || c.Frame == nil {
		return nil, nil
	}
	child := *c.Frame
	child.StoredTool = true
	child.TargetContext, child.Arguments = c.TargetContext, []string{target}
	return &child, []CallbackInvocation{{Kind: "entry", EntryID: entry}}
}

func isInternalBattleError(err error) bool {
	return errors.Is(err, ErrInternal) || errors.Is(err, ErrInvalidRequest) || errors.Is(err, ErrInvalidParticipant)
}

func (s *LifetimeState) validateStoredTool(c *JobAssetContext, rng random.Generator) error {
	p := s.callbackCopy()
	if p.actor(c.ActorID).NPC {
		return nil
	}
	if c.Assets.StoredTools == nil {
		return ErrInternal
	}
	row, ok := p.storedTool(c.ActorID, c.Assets)
	if !ok {
		return nil
	}
	if row.Category != item.UsageCategoryCombatOnly {
		if c.Assets.HeldToolID == nil {
			return ErrInternal
		}
		return nil
	}
	p.recordStoredTool(p.actor(c.ActorID).TeamID, row.DefinitionID)
	target := storedToolTarget(c.Assets.StoredTarget)
	if c.Travel != nil {
		if handled, err := c.Travel.Validate(row.DefinitionID, target); handled {
			if isInternalBattleError(err) {
				return err
			}
			return nil
		}
	}
	if c.Frame == nil {
		return ErrInternal
	}
	if frame, ops := storedChild(c, row.DefinitionID, target); frame != nil {
		return p.ValidateInvocations(frame, c.Catalog, ops, rng)
	}
	return ErrChoiceUnavailable
}

// applyStoredTool is job50's extended body. History is written before the child,
// and a child selection error retains both the history and the row.
func (s *LifetimeState) applyStoredTool(c *JobAssetContext, rng random.Generator) error {
	a := s.actor(c.ActorID)
	if a.NPC {
		_, err := s.ApplyHealing(&c.EffectContext, controlEffect(c.shift(), 500, CategoryMagic), rng)
		return err
	}
	assets := c.Assets
	row, ok := s.storedTool(c.ActorID, assets)
	if !ok {
		assets.SelectionError = true
		assets.StoredOutcomes = append(assets.StoredOutcomes, StoredToolOutcome{Result: StoredToolNoMatch})
		return nil
	}
	s.recordStoredTool(a.TeamID, row.DefinitionID)
	outcome := StoredToolOutcome{InstanceID: row.InstanceID, Result: StoredToolExchanged}
	if row.Category != item.UsageCategoryCombatOnly {
		held := row.DefinitionID
		a.SetHeldTool(held)
		*assets.HeldToolID = held
		s.Narrate(Narration{Kind: NarrateToolDrawn, Item: held})
		assets.StoredOutcomes = append(assets.StoredOutcomes, outcome)
		return nil
	}
	target := storedToolTarget(assets.StoredTarget)
	s.Narrate(Narration{Kind: NarrateToolUsed, Item: row.DefinitionID})
	handled := false
	if c.Travel != nil {
		if ok, err := c.Travel.Validate(row.DefinitionID, target); ok {
			if isInternalBattleError(err) {
				return err
			}
			handled = true
			if err != nil {
				assets.SelectionError = true
			} else if c.TargetContext, err = c.Travel.Apply(s, row.DefinitionID, target, c.TargetContext); err != nil {
				return err
			}
		}
	}
	if !handled {
		if c.Frame == nil {
			return ErrInternal
		}
		frame, ops := storedChild(c, row.DefinitionID, target)
		if frame == nil {
			return ErrChoiceUnavailable
		}
		if err := s.ApplyInvocations(frame, c.Catalog, ops, rng); err != nil {
			return err
		}
		c.adoptFrame(frame)
	}
	// The source checks the operation-wide selection message, not only this child's.
	outcome.Result = StoredToolConsumed
	if assets.SelectionError {
		outcome.Result = StoredToolRetained
	}
	assets.StoredOutcomes = append(assets.StoredOutcomes, outcome)
	return nil
}
