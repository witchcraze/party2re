package battle

import (
	"cmp"
	"strings"

	"github.com/witchcraze/party2re/internal/core/random"
)

// NamedFieldContext holds submitted, frozen command facts and the existing
// operation owners. Catalog is rebuilt after reload, never serialized.
// SubmittedCommand is the raw `>` text and SubmittedTarget the parsed
// continuation target; SubmittedName is the display name of a typed
// continuation, whose SubmittedCommand carries its key. NameKey and EntryKey map a submitted name and a native
// entry ID into Discovered's name space; nil compares native names directly.
type NamedFieldContext struct {
	DamageContext
	Arguments
	Death                                         *DefeatContext
	Roster                                        *RosterContext
	Catalog                                       CallbackCatalog
	Discovered                                    []CallbackEntry
	NameKey, EntryKey                             func(string) string
	SubmittedCommand, SubmittedTarget, CustomName string
	SubmittedName                                 string
	RequesterGender, RequesterIcon                string
	ResponseSuppressed                            bool
}

// NamedFieldEntries certifies positions, independently of complete job tables.
func NamedFieldEntries() []CallbackEntry {
	return []CallbackEntry{
		MustJobEntry("job-22-entry-5"),
		MustJobEntry("job-29-entry-7"),
		MustJobEntry("job-53-entry-6"),
		MustJobEntry("job-55-entry-7"),
		MustJobEntry("job-56-entry-3"),
		MustJobEntry("job-64-grave"),
		MustJobEntry("job-84-entry-4"),
		MustJobEntry("job-86-entry-1"),
	}
}

func namedFieldSpec(id string) (string, int, int) {
	switch id {
	case "job-22-entry-5":
		return "darkness", 5, 5
	case "job-29-entry-7":
		return "cosmic", 5, 3
	case "job-53-entry-6":
		return "antlion", 6, 5
	case "job-64-grave":
		return "grave", 6, 3
	case "job-84-entry-4":
		return "burn", 5, 0
	case "job-86-entry-1":
		return "library", 11, 6
	}
	return "", 0, 0
}

// Only an exact `＠` + job22 command name continues (_skill.cgi:2208–2222).
// The last discovered name wins, just as the submitted actions map does; a
// listed name missing from it (unaffordable) aborts the original request.
func (c *NamedFieldContext) darknessContinuation() (string, string, error) {
	name, ok := strings.CutPrefix(c.SubmittedCommand, "＠")
	// Perl's list-operator precedence feeds the custom-name filtered list into
	// the outer grep, excluding a matching custom command before map lookup.
	if !ok || c.SubmittedCommand == c.CustomName {
		return "", "", nil
	}
	if c.NameKey != nil {
		name = c.NameKey(name)
	}
	allowed := false
	for _, entry := range JobEntries(22)[:5] {
		key := entry.Name
		if c.EntryKey != nil {
			key = c.EntryKey(entry.ID)
		}
		allowed = allowed || name == key
	}
	if !allowed {
		return "", "", nil
	}
	id := ""
	for _, entry := range c.Discovered {
		if entry.Name == name {
			id = entry.ID
		}
	}
	if id == "" {
		return "", "", ErrUnsupportedEffect
	}
	return id, c.SubmittedTarget, nil
}

func (s *LifetimeState) createDarkness(c *NamedFieldContext) {
	for _, id := range c.EnemyIDs {
		a := s.actor(id)
		a.Attack, a.Defense, a.Agility = a.BaseStats.Attack, a.BaseStats.Defense, a.BaseStats.Agility
	}
	a := s.actor(c.ActorID)
	cap := 999
	if a.OverLevel {
		cap = max(999, min(1998, a.BaseStats.Attack*3))
	}
	raise := int(float64(a.BaseStats.Attack) * .5)
	a.Attack = min(cap, a.Attack+raise)
	s.Narrate(Narration{Kind: NarrateDarkness}, Narration{Kind: NarrateStatUp, Target: a.ID, Stat: StatAttack, Amount: raise})
}

// strikeAsNobody is a possession without a target: two attacks by a blank name
// that has no power, so only the reactions of the struck members show.
func (s *LifetimeState) strikeAsNobody(c TargetContext, rng random.Generator) error {
	confused := false
	for range 2 {
		if len(c.EnemyIDs) == 0 {
			return nil
		}
		id := randomRoster(c.EnemyIDs, rng)
		if c.Item195Activated && !confused && rng.Float64() < .2 {
			confused = true
			s.Narrate(Narration{Kind: NarrateConfusionOnset})
		}
		if confused {
			s.randomMember(rng) // Rerolled twice, as for any confused attacker.
			id = s.randomMember(rng)
		} else if s.actor(id).HP <= 0 {
			continue
		}
		reaction, err := s.ResolveTemporary(c, controlEffect(id, 0, CategoryPhysical), rng)
		if err != nil {
			return err
		}
		s.Narrate(reaction.Narration...)
	}
	return nil
}

// ApplyNamedField runs the complete intrinsic body; ordinary listed costs and
// random/delegated restoration remain with the existing invocation owner.
func (s *LifetimeState) ApplyNamedField(c *NamedFieldContext, id string, rng random.Generator) error {
	if err := s.ValidateNamedField(c, id, rng); err != nil {
		return err
	}
	defer s.ownTargetResources(&c.EffectContext)()
	if id == "job-56-entry-3" {
		s.applyFiniteChaos(rng)
		return nil
	}
	if id == "job-55-entry-7" {
		return s.applyRainbow(c, int(rng.Float64()*7), rng)
	}
	if id == "job-64-grave" {
		h := s.actor(s.FindCallingHelper(c.TargetContext, 64))
		if h == nil || h.HP <= 0 {
			return nil
		}
	}
	name, base, width := namedFieldSpec(id)
	turns := base
	if width > 0 {
		turns += int(rng.Float64() * float64(width))
	}
	if !s.Fields.Create(name, turns) {
		return nil
	}
	switch name {
	case "darkness":
		s.createDarkness(c)
		child, target, err := c.darknessContinuation()
		if err != nil {
			return err
		}
		if child != "" {
			c.GuaranteedHit = true
			s.Narrate(Narration{Kind: NarrateFollowThrough, Actor: c.ActorID, Name: cmp.Or(c.SubmittedName, strings.TrimPrefix(c.SubmittedCommand, "＠"))})
			frame := CallbackContext{TargetContext: c.TargetContext, Arguments: []string{target}, Damage: &c.DamageContext}
			if err := s.ApplyInvocations(&frame, c.Catalog, []CallbackInvocation{{Kind: "entry", EntryID: child}}, rng); err != nil {
				return err
			}
			c.TargetContext = frame.TargetContext
			a := s.actor(c.ActorID)
			risk := a.HP / 2
			a.HP = max(1, a.HP-risk)
			s.Narrate(Narration{Kind: NarrateStatLowered, Target: a.ID, Stat: StatHP, Amount: risk})
		}
	case "cosmic":
		s.Narrate(Narration{Kind: NarrateCosmic})
		if _, err := s.ApplyMPHealing(&c.EffectContext, controlEffect(c.ActorID, float64(s.actor(c.ActorID).MaxMP)*.075, CategoryMagic), rng); err != nil {
			return err
		}
		team := s.actor(c.ActorID).TeamID
		if s.RecordFirstUse(team, "job-29-entry-7") {
			c.ResponseSuppressed = true
			s.Narrate(Narration{Kind: NarrateTimeFlowed})
		}
	case "antlion", "grave":
		if name == "antlion" {
			s.Narrate(Narration{Kind: NarrateAntlion})
		} else {
			s.Narrate(Narration{Kind: NarrateGhostFlood})
		}
		if rng.Float64()*2 < 1 {
			symbol := "antlion"
			if name == "grave" {
				symbol = "possession"
			}
			r, err := s.ResolveEnemyTarget(c.TargetContext, controlSymbol(c.shift(), symbol, CategoryUntyped), rng)
			if err != nil {
				return err
			}
			c.targetResources(r)
			if name == "antlion" {
				s.record(r.TargetID).Status = StatusDofuu
				s.Narrate(Narration{Kind: NarrateStatus, Target: r.TargetID, Status: StatusDofuu})
				return nil
			}
			original := c.TargetContext
			originalNPC := c.ActorNPC
			defer func() {
				c.TargetContext, c.ActorNPC = original, originalNPC
				if c.Death != nil {
					c.Death.TargetContext = original
				}
			}()
			s.Narrate(Narration{Kind: NarrateHaunted, Actor: s.FindCallingHelper(original, 64), Target: r.TargetID})
			if !r.Resolved {
				if err := s.strikeAsNobody(original, rng); err != nil {
					return err
				}
				s.Narrate(Narration{Kind: NarrateStatus, Status: StatusConfusion})
				return nil
			}
			c.TargetContext = possessionContext(original, r.TargetID)
			c.ActorNPC = s.actor(r.TargetID).NPC
			defer bindDamageDefeat(&c.DamageContext, c.Death)()
			for range 2 {
				if _, err := s.applyNormalStrike(&c.DamageContext, "", rng); err != nil {
					return err
				}
			}
			s.actor(r.TargetID).Status = StatusConfusion
			s.Narrate(Narration{Kind: NarrateStatus, Target: r.TargetID, Status: StatusConfusion})
		}
	case "library":
		s.Narrate(Narration{Kind: NarrateLibrary})
	case "burn":
		reset := c.Death.EquipmentResetContext
		reset.TargetContext = c.TargetContext
		if c.Cursor != (TargetCursor{}) {
			reset.Cursor = c.Cursor
		}
		for _, memberID := range s.appendMemberIDs(nil) {
			if err := s.ApplyEquipmentReset(&reset, memberID, rng); err != nil {
				return err
			}
		}
		c.Cursor, c.Death.Cursor = reset.Cursor, reset.Cursor
		s.Narrate(Narration{Kind: NarrateBurnAll})
		for _, id := range c.PartyIDs {
			a := s.actor(id)
			if id != c.ActorID && a.HP > 0 {
				a.HP = max(1, a.HP-300)
				s.Narrate(Narration{Kind: NarrateDamage, Target: id, Amount: 300})
			}
		}
		damage := c.DamageContext
		restore := bindDamageDefeat(&damage, c.Death)
		if _, err := s.ApplyAreaDamage(&damage, 300, CategoryBreath, true, rng); err != nil {
			return err
		}
		restore()
		c.DamageContext = damage
		a := s.actor(c.ActorID)
		if a.Jobs.JobID == "job-84" && a.Icon == c.RequesterIcon {
			a.Icon = nativeFormIcon("job-84-ex", c.RequesterGender)
		}
		return s.statTension(&c.EffectContext, a, false, rng)
	}
	return nil
}
