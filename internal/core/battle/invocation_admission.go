package battle

import "github.com/witchcraze/party2re/internal/core/random"

// ValidateInvocations is the shared discovery/submission gate. It traverses the
// original graph (including cycles and generated, tool/book/helper descendants)
// without selecting a random child or changing resources, arguments or counters.
func (s *LifetimeState) ValidateInvocations(c *CallbackContext, d CallbackCatalog, ops []CallbackInvocation, rng random.Generator) error {
	return s.admitInvocations(c, d, ops, true, rng)
}

// CertifyInvocations verifies registration of every reachable callback in ops
// and its descendants without running state-dependent validators.
func (s *LifetimeState) CertifyInvocations(c *CallbackContext, d CallbackCatalog, ops []CallbackInvocation, rng random.Generator) error {
	return s.admitInvocations(c, d, ops, false, rng)
}

func (s *LifetimeState) admitInvocations(c *CallbackContext, d CallbackCatalog, ops []CallbackInvocation, known bool, rng random.Generator) error {
	if c == nil {
		return ErrInvalidRequest
	}
	arguments := make([][]string, len(ops))
	for i := range arguments {
		arguments[i] = c.Arguments
	}
	return s.admitSequence(c, d, ops, arguments, known, rng)
}

// validateSequence is ValidateInvocations with each slot's own arguments.
func (s *LifetimeState) validateSequence(c *CallbackContext, d CallbackCatalog, ops []CallbackInvocation, arguments [][]string, rng random.Generator) error {
	return s.admitSequence(c, d, ops, arguments, true, rng)
}

// admitSequence validates the first slot against the current state. Every later
// slot follows an effect, so only its registration is checked here; the executor
// validates it against the actual state and rolls back on rejection.
func (s *LifetimeState) admitSequence(c *CallbackContext, d CallbackCatalog, ops []CallbackInvocation, arguments [][]string, known bool, rng random.Generator) error {
	if s == nil || c == nil || len(ops) == 0 || len(arguments) != len(ops) {
		return ErrInvalidRequest
	}
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	state := s.callbackCopy()
	context := cloneCallbackContext(*c)
	remaining := maxInvocationContinuations
	context.admissionBudget = &remaining
	p := callbackAdmission{s: &state, c: &context, d: d, cache: c.AdmissionCache}
	var pending []pendingAdmission
	for i, op := range ops {
		p.seen = map[callbackVisit]bool{}
		p.pending = nil
		p.cycleHit = false
		p.c.Arguments = append([]string(nil), arguments[i]...)
		before := remaining
		if err := p.visit(op, !known || i > 0); err != nil {
			if p.cacheHit {
				// A cache hit skips populating p.seen for descendants and may
				// double-count continuation budget on shared DAGs; confirm uncached.
				uncached := *c
				uncached.AdmissionCache = nil
				return s.admitSequence(&uncached, d, ops, arguments, known, rng)
			}
			return err
		}
		if p.cache != nil && len(p.pending) > 0 {
			totalUsed := before - remaining
			for _, entry := range p.pending {
				if p.cycleHit {
					entry.cost = totalUsed
				}
				pending = append(pending, entry)
			}
		}
	}
	if p.cache != nil {
		if p.cache.admitted == nil {
			p.cache.admitted = make(map[admissionCacheKey]int)
		}
		for _, entry := range pending {
			if prev, ok := p.cache.admitted[entry.key]; !ok || entry.cost < prev {
				p.cache.admitted[entry.key] = entry.cost
			}
		}
	}
	return nil
}

// AdmissionCache shares already-admitted invocation keys across read-only
// discovery checks against the same immutable state and catalog. It must not be
// reused after state, catalog, or port bindings change, nor for submitted
// command admission.
type AdmissionCache struct {
	admitted map[admissionCacheKey]int
}

func NewAdmissionCache() *AdmissionCache {
	return &AdmissionCache{admitted: make(map[admissionCacheKey]int)}
}

type admissionCacheKey struct {
	callbackVisit
	actorID    string
	custom     bool
	storedTool bool
	magicSword bool
	divisor    int
	argCount   int
	arg0       string
}

type pendingAdmission struct {
	key  admissionCacheKey
	cost int
}

type callbackVisit struct {
	CallbackInvocation
	afterEffects   bool
	explicitTarget bool
}

type callbackAdmission struct {
	s              *LifetimeState
	c              *CallbackContext
	d              CallbackCatalog
	seen           map[callbackVisit]bool
	explicitTarget bool
	cache          *AdmissionCache
	pending        []pendingAdmission
	cycleHit       bool
	cacheHit       bool
}

// One shared budget bounds the intra-callback outcomes validators enumerate.
const maxInvocationContinuations = 16384

func (p *callbackAdmission) cacheKey(v callbackVisit) (admissionCacheKey, bool) {
	if p.cache == nil || len(p.c.Arguments) > 1 {
		return admissionCacheKey{}, false
	}
	if v.Kind == "entry" && v.EntryID == "job-50-entry-7" {
		return admissionCacheKey{}, false
	}
	k := admissionCacheKey{
		callbackVisit: v,
		actorID:       p.c.ActorID,
		custom:        p.c.Custom,
		storedTool:    p.c.StoredTool,
		magicSword:    magicSwordCommand(p.c.Command),
		divisor:       p.c.ArithmeticDivisor,
		argCount:      len(p.c.Arguments),
	}
	if len(p.c.Arguments) == 1 {
		k.arg0 = p.c.Arguments[0]
	}
	return k, true
}

func (p *callbackAdmission) visit(op CallbackInvocation, afterEffects bool) error {
	key := callbackVisit{op, afterEffects, p.explicitTarget}
	if p.seen[key] {
		p.cycleHit = true
		return nil
	}
	cacheKey, cacheable := p.cacheKey(key)
	if cacheable {
		if cost, ok := p.cache.admitted[cacheKey]; ok && *p.c.admissionBudget >= cost {
			*p.c.admissionBudget -= cost
			p.seen[key] = true
			p.cacheHit = true
			return nil
		}
	}
	p.seen[key] = true
	before := *p.c.admissionBudget
	if err := p.visitUncached(op, afterEffects); err != nil {
		return err
	}
	if cacheable {
		p.pending = append(p.pending, pendingAdmission{key: cacheKey, cost: before - *p.c.admissionBudget})
	}
	return nil
}

func (p *callbackAdmission) visitUncached(op CallbackInvocation, afterEffects bool) error {
	switch op.Kind {
	case "entry":
		def, ok := p.d.Entries[op.EntryID]
		if !ok {
			return ErrUnsupportedEffect
		}
		if op.GeneratedChildID != "" {
			if def.Invocation.Kind != "job-82-generated" || op.GeneratedChildMP < 0 {
				return ErrUnsupportedEffect
			}
		}
		c := *p.c
		// After an earlier effect only registration is checked here; the
		// executor validates each callback against the actual state.
		if def.Validate != nil && !afterEffects {
			if err := def.Validate(p.s, &c); err != nil {
				return err
			}
		}
		if def.Invocation.Kind != "" {
			if def.Execute != nil || def.Invocation.Kind == "entry" {
				return ErrUnsupportedEffect
			}
			child := def.Invocation
			if op.GeneratedChildID != "" {
				if !afterEffects && op.GeneratedChildMP > p.s.actor(p.c.ActorID).MP {
					return nil // The captured source guard skips the entire child.
				}
				child = CallbackInvocation{Kind: "entry", EntryID: op.GeneratedChildID}
			}
			if err := p.visit(child, afterEffects); err != nil {
				return err
			}
		} else if def.Execute == nil || def.Validate == nil {
			return ErrUnsupportedEffect
		}
		for _, child := range def.Children {
			if err := p.visit(child, true); err != nil {
				return err
			}
		}
		if def.Delegates != nil {
			for _, child := range def.Delegates(p.s, &c) {
				if err := p.visit(child, afterEffects); err != nil {
					return err
				}
			}
		}
		return nil
	case "job-79-random":
		if err := p.visit(CallbackInvocation{Kind: "random"}, afterEffects); err != nil {
			return err
		}
		return p.visit(CallbackInvocation{Kind: "random"}, true)
	case "random":
		for job := 1; job <= 87; job++ {
			if job == 73 {
				continue // Every possible proxy table is already in1..72.
			}
			if err := p.table(job, "random", afterEffects); err != nil {
				return err
			}
		}
		return nil
	case "job-82-generated":
		for job := 1; job < 87; job++ {
			if job == 73 || job == 82 {
				continue
			}
			if err := p.table(job, "generated", afterEffects); err != nil {
				return err
			}
		}
		return nil
	case "tool-84":
		if afterEffects {
			return p.allTables("tool-84")
		}
		return p.table(callbackJob(p.s.actor(p.c.ActorID).Jobs.JobID), "tool-84", false)
	case "gem_secret_art_sky":
		if afterEffects {
			return p.allTables("gem_secret_art_sky")
		}
		a := p.s.actor(p.c.ActorID)
		for _, job := range []struct {
			id string
			sp int
		}{{a.Jobs.JobID, a.Jobs.SP}, {a.Jobs.OldJobID, a.Jobs.OldSP}} {
			if job.id == "" {
				continue
			}
			id := callbackJob(job.id)
			if id == 73 {
				return nil // MP0 is handled, too; no table/equipment/SP is needed.
			}
			entries, err := p.s.callbackTable(p.c, p.d, id)
			if err != nil {
				return err
			}
			if len(entries) == 0 || !entries[len(entries)-1].Extended {
				continue
			}
			entry := entries[len(entries)-1]
			if entry.MPCost < 0 || entry.RequiredSP < 0 {
				return ErrUnsupportedEffect
			}
			if entry.MPCost > a.MP || entry.RequiredSP > job.sp {
				return nil // Handled without executing: no fallback/child context.
			}
			return p.table(id, "gem_secret_art_sky", false)
		}
		return nil
	default:
		if _, ok := callingCommand(op.Kind); !ok {
			return ErrUnsupportedEffect
		}
		if afterEffects {
			for job := 1; job <= 87; job++ {
				if isCallingJob(job) {
					if err := p.table(job, op.Kind, true); err != nil {
						return err
					}
				}
			}
			return nil
		}
		job := callingJob(p.s.actor(p.c.ActorID).Jobs)
		if job == 0 {
			return nil
		}
		return p.table(job, op.Kind, false)
	}
}

// A nested current-job operation may follow copying, form switching or a helper
// actor switch. Cover every certified context plus the full player/form domain.
func (p *callbackAdmission) allTables(kind string) error {
	for job := 1; job <= 87; job++ {
		if job != 73 {
			if err := p.table(job, kind, true); err != nil {
				return err
			}
		}
	}
	if err := p.table(300, kind, true); err != nil {
		return err
	}
	for job := range p.d.JobTables {
		if job > 87 && job != 300 || job == 0 {
			if err := p.table(job, kind, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *callbackAdmission) table(job int, kind string, afterEffects bool) error {
	if _, calling := callingCommand(kind); calling || kind == "gem_secret_art_sky" {
		child := explicitCallbackTarget(p.c)
		origC, origExplicit := p.c, p.explicitTarget
		p.c, p.explicitTarget = &child, true
		defer func() { p.c, p.explicitTarget = origC, origExplicit }()
	}
	if job == 73 {
		a := p.s.actor(p.c.ActorID)
		job = (a.Attack + a.Defense + a.Agility) % 73
		if job <= 0 {
			job = 8
		}
	}
	table, ok := p.d.JobTables[job]
	if !ok || len(table.Variants) == 0 || len(table.Variants) > 1 && table.Select == nil {
		return ErrUnsupportedEffect
	}
	if table.Select != nil {
		variant := table.Select(p.s, p.c)
		if variant < 0 || variant >= len(table.Variants) {
			return ErrUnsupportedEffect
		}
	}
	for _, entries := range table.Variants {
		ordinary := false
		for _, entry := range entries {
			ordinary = ordinary || !entry.Extended
		}
		if kind == "random" && len(entries) > 0 && !ordinary || (kind == "tool-84" || kind == "generated") && len(entries) == 0 {
			return ErrUnsupportedEffect
		}
		if kind == "gem_secret_art_sky" {
			if len(entries) == 0 || !entries[len(entries)-1].Extended {
				continue
			}
			entries = entries[len(entries)-1:]
		} else if name, calling := callingCommand(kind); calling {
			var first []CallbackEntry
			for _, entry := range entries {
				if callingMatch(entry, name) {
					first = []CallbackEntry{entry}
					break
				}
			}
			entries = first
		}
		for position, entry := range entries {
			if kind == "random" && entry.Extended {
				continue
			}
			if kind == "generated" && !generatedPositionReachable(job, position, len(entries)) {
				continue
			}
			if entry.ID == "" || entry.RequiredSP < 0 || entry.MPCost < 0 {
				return ErrUnsupportedEffect
			}
			if p.d.Entries[entry.ID].Invocation.Kind == "job-82-generated" && job != 82 {
				return ErrUnsupportedEffect
			}
			if err := p.visit(CallbackInvocation{Kind: "entry", EntryID: entry.ID}, afterEffects); err != nil {
				return err
			}
		}
	}
	return nil
}
