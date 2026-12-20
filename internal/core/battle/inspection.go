package battle

import (
	"slices"
	"strings"

	"github.com/witchcraze/party2re/internal/core/random"
)

const emptyChestSearchTarget = "からっぽ"

// InspectionContent freezes the encounter owner's resolved reward definition
// and source treasure predicate.
// Empty is independent of treasure status; ordinary enemies also have rewards.
type InspectionContent struct {
	Treasure     bool   `json:"treasure"`
	Empty        bool   `json:"empty"`
	DefinitionID string `json:"definition_id,omitempty"`
	Price        int    `json:"price"`
}

// InspectionEntries contributes positional metadata without inventing partial
// job tables. The full ordered tables belong to the job-table assembly owner.
func InspectionEntries() []CallbackEntry {
	return []CallbackEntry{
		{ID: "job-7-entry-4", Name: "member-content-inspection", RequiredSP: 20},
		{ID: "job-9-entry-4", Name: "member-content-inspection", RequiredSP: 20},
		{ID: "job-9-entry-6", Name: "member-stat-inspection", RequiredSP: 50, MPCost: 1},
		{ID: "job-16-entry-1", Name: "member-stat-inspection", RequiredSP: 10, MPCost: 2},
		{ID: "job-78-entry-1", Name: "reward-valuation-inspection", RequiredSP: 15},
		{ID: "job-81-entry-1", Name: "member-content-inspection", RequiredSP: 30},
	}
}

func inspectionEntry(id string) bool {
	for _, entry := range InspectionEntries() {
		if entry.ID == id {
			return true
		}
	}
	return false
}

func (s *LifetimeState) validateInspection(c *OrdinaryToolContext, id string) error {
	if id == "job-78-entry-1" && len(c.Arguments) > 0 {
		target := c.Arguments[0]
		if strings.TrimSpace(target) != "" && !slices.Contains(c.PartyIDs, target) && !c.Inspection[target].Treasure {
			for _, enemy := range c.EnemyIDs {
				if err := c.validateInspectionContent(enemy); err != nil {
					return err
				}
			}
		}
	}
	if len(c.Arguments) > 0 && s.actor(c.Arguments[0]) != nil {
		if err := c.validateInspectionContent(c.Arguments[0]); err != nil {
			return err
		}
	}
	for _, memberID := range s.appendMemberIDs(nil) {
		if err := c.validateInspectionContent(memberID); err != nil {
			return err
		}
	}
	return nil
}

func (c *OrdinaryToolContext) validateInspectionContent(target string) error {
	content, ok := c.Inspection[target]
	if !ok || content.Price < 0 || (!content.Empty && content.DefinitionID == "") {
		return ErrUnsupportedEffect
	}
	return nil
}

func inspectionBand(price int) int {
	band := 0
	for _, threshold := range []int{1000, 5000, 10000, 15000, 20000} {
		if price >= threshold {
			band++
		}
	}
	return band
}

// inspectMember narrates a chest's content as the given chest kind, or any
// other member as the other kind with its random wording.
func (s *LifetimeState) inspectMember(c *OrdinaryToolContext, target string, chest, other NarrationKind, rng random.Generator) {
	if s.actor(target) == nil {
		target = s.randomMember(rng)
	}
	content := c.Inspection[target]
	n := Narration{Kind: chest, Target: target}
	switch {
	case !content.Treasure:
		n.Kind, n.Amount = other, int(rng.Float64()*8)
	case content.Empty:
	case chest == NarrateInspectValue:
		n.Amount = inspectionBand(content.Price)
	default:
		n.Item = content.DefinitionID
	}
	s.Narrate(n)
}

// ApplyInspection reports content, wording and stats without transferring
// assets. Job78 tests treasure first, then nonparty search, then member fallback.
func (s *LifetimeState) ApplyInspection(c *OrdinaryToolContext, id string, rng random.Generator) error {
	if !inspectionEntry(id) {
		return ErrUnsupportedEffect
	}
	if err := s.ValidateOrdinaryTool(c, id, rng); err != nil {
		return err
	}
	target := c.shift()
	switch id {
	case "job-9-entry-6", "job-16-entry-1":
		if s.actor(target) == nil {
			target = s.randomMember(rng)
		}
		a := s.actor(target)
		s.Narrate(Narration{Kind: NarrateInspectStats, Target: target, Stats: &InspectedStats{HP: a.HP, MaxHP: a.MaxHP, MP: a.MP, MaxMP: a.MaxMP, Base: a.BaseStats}})
	case "job-78-entry-1":
		if c.Inspection[target].Treasure || slices.Contains(c.PartyIDs, target) || strings.TrimSpace(target) == "" {
			s.inspectMember(c, target, NarrateInspectValue, NarrateInspectCharacter, rng)
			return nil
		}
		n := Narration{Kind: NarrateSearchMissing, Item: target}
		if s.actor(target) != nil {
			n.Target, n.Item = target, ""
		}
		for _, enemy := range c.EnemyIDs {
			if content := c.Inspection[enemy]; (content.Empty && target == emptyChestSearchTarget) || (!content.Empty && content.DefinitionID == target) {
				n.Kind = NarrateSearchFound
				break
			}
		}
		s.Narrate(n)
	default:
		s.inspectMember(c, target, NarrateInspectContent, NarrateInspectScent, rng)
	}
	return nil
}
