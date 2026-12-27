package battle

import "github.com/witchcraze/party2re/internal/core/random"

type ResourceEntry struct {
	CallbackEntry
	SourceID    int
	TargetScope string
}

// ResourceEntries contains intrinsic bodies; full job tables and late custom
// charging remain the invoking consumer's responsibility.
func ResourceEntries() []ResourceEntry {
	return []ResourceEntry{
		{CallbackEntry: CallbackEntry{ID: "gem_mp_heal_sky_1", Name: "ally-mp-50"}, SourceID: 24, TargetScope: TargetScopeSingleAlly},
		{CallbackEntry: CallbackEntry{ID: "gem_mp_heal_sky_2", Name: "self-mp-100"}, SourceID: 25, TargetScope: TargetScopeSelf},
		{CallbackEntry: CallbackEntry{ID: "gem_drain_mp_sky", Name: "mp-drain"}, SourceID: 27, TargetScope: TargetScopeSingleEnemy},
		{CallbackEntry: CallbackEntry{ID: "gem_debuff_mp", Name: "area-mp-down"}, SourceID: 97, TargetScope: TargetScopeAllEnemies},
		{CallbackEntry: MustJobEntry("job-50-entry-5"), TargetScope: TargetScopeSingleAlly},
	}
}

func resourceEntry(id string) (ResourceEntry, bool) {
	for _, e := range ResourceEntries() {
		if e.ID == id {
			return e, true
		}
	}
	return ResourceEntry{}, false
}

// ValidateResource checks the entry and its target context only.
func (s *LifetimeState) ValidateResource(c *DamageContext, id string, rng random.Generator) error {
	if s == nil || c == nil {
		return ErrInvalidRequest
	}
	if _, ok := resourceEntry(id); !ok {
		return ErrInternal
	}
	return s.validateTargetContext(c.TargetContext, rng)
}

func (s *LifetimeState) ApplyResource(c *DamageContext, id, targetID string, rng random.Generator) ([]EffectApplication, error) {
	if err := s.ValidateResource(c, id, rng); err != nil {
		return nil, err
	}
	entry, _ := resourceEntry(id)
	if c.Custom && s.actor(targetID) == nil {
		targetID = c.ActorID
	}
	defer s.ownTargetResources(&c.EffectContext)()
	e := controlEffect(targetID, 50, CategoryMagic)
	switch entry.SourceID {
	case 0, 24, 25:
		if entry.SourceID == 25 {
			e.TargetID = c.ActorID
			e.Payload.Number = 100
		}
		r, err := s.ApplyMPHealing(&c.EffectContext, e, rng)
		return []EffectApplication{r}, err
	case 27:
		e.Payload.Number = .2
		r, err := s.ApplyStatDown(&c.EffectContext, e, StatMP, rng)
		results := []EffectApplication{r}
		if err != nil || !r.Returned {
			return results, err
		}
		tail, err := s.ApplyMPHealing(&c.EffectContext, controlEffect(c.ActorID, float64(r.Amount), CategoryMagic), rng)
		return append(results, tail), err
	case 97:
		return s.ApplyPartyStat(&c.EffectContext, .2, CategoryMagic, StatMP, true, rng)
	}
	return nil, ErrInternal
}
