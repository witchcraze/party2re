package battle

import (
	"slices"
	"strconv"
	"strings"

	"github.com/witchcraze/party2re/internal/core/random"
)

// CallbackContext retains the actual actor and remaining arguments. Naked
// invocation shares Arguments, including a child's consumed arguments. Command
// stays the outer command.
type CallbackContext struct {
	TargetContext
	Arguments []string
	// Inspection supplies encounter-local inspection metadata when rebuilt per
	// operation without mutating shared port defaults.
	Inspection map[string]InspectionContent
	// Damage supplies an enclosing intrinsic operation's counters and hit facts.
	// Definitions that accept it write back only during execution.
	Damage *DamageContext
	// Status and Defeat retain operation counters and the native reset cursor
	// across mixed status/revival callbacks. Consumers rebuild their ports.
	Status *StatusContext
	Defeat *DefeatContext
	Assets *JobAssets
	// StoredTool marks a depot child. Assets.StoredItem also carries ordinary command targets.
	StoredTool bool
	// AdmissionCache shares admitted invocation keys across read-only discovery
	// checks on the same state and catalog. Leave nil for submitted commands.
	AdmissionCache *AdmissionCache
	// ArithmeticDivisor is shared by nested callbacks and the same command's
	// NPC response; it is never saved.
	ArithmeticDivisor int
	// Invoke executes a declared child in the current argument/actor frame. It
	// is supplied only during Execute, after the enclosing closure was admitted.
	Invoke    func(CallbackInvocation) error
	rollbacks *[]func()
	bound     callbackBinding
}

type callbackBinding struct {
	counters *EffectContext
	damage   *DamageContext
	risks    int
	cursor   TargetCursor
}

func (e *EffectContext) effectCounters() *EffectContext { return e }
func (d *DamageContext) damageContext() *DamageContext  { return d }

// BindCounters continues the operation's counters and hit facts on the first bound owner.
func (c *CallbackContext) BindCounters(owner any) {
	o, ok := owner.(interface{ effectCounters() *EffectContext })
	if c == nil || c.Damage == nil || c.bound.counters != nil || !ok {
		return
	}
	c.bound.counters = o.effectCounters()
	if d, ok := owner.(interface{ damageContext() *DamageContext }); ok && d.damageContext() != c.Damage {
		c.bound.damage = d.damageContext()
	}
	c.seedCounters()
}

func (c *CallbackContext) seedCounters() {
	if c.bound.counters == nil || c.Damage == nil {
		return
	}
	copyCounters(c.bound.counters, &c.Damage.EffectContext)
	if d := c.bound.damage; d != nil {
		d.End, d.GuaranteedHit, d.Cursor = c.Damage.End, c.Damage.GuaranteedHit, c.Damage.Cursor
		c.bound.risks = d.End.ImmediateRiskCalls
		c.bound.cursor = d.Cursor
	}
}

func (c *CallbackContext) flushCounters() {
	if c.bound.counters == nil || c.Damage == nil {
		return
	}
	copyCounters(&c.Damage.EffectContext, c.bound.counters)
	if d := c.bound.damage; d != nil {
		if c.Damage.End.DarknessDebit == nil {
			c.Damage.End.DarknessDebit = d.End.DarknessDebit
		}
		c.Damage.End.ImmediateRiskCalls += d.End.ImmediateRiskCalls - c.bound.risks
		c.Damage.GuaranteedHit = c.Damage.GuaranteedHit || d.GuaranteedHit
		// EffectContext.Damage may have advanced the shared cursor directly.
		if d.Cursor != c.bound.cursor && d.Cursor != (TargetCursor{}) {
			c.Damage.Cursor = d.Cursor
		}
	}
}

func copyCounters(dst, src *EffectContext) {
	dst.DamageCalls, dst.AreaDamageCalls = src.DamageCalls, src.AreaDamageCalls
	dst.HealCalls, dst.PartyHealCalls, dst.TensionCalls = src.HealCalls, src.PartyHealCalls, src.TensionCalls
}

// OnRollback registers fn to restore a caller-bound context if the enclosing
// execution rejects after this callback mutates it.
func (c *CallbackContext) OnRollback(fn func()) {
	if c != nil && c.rollbacks != nil && fn != nil {
		*c.rollbacks = append(*c.rollbacks, fn)
	}
}

// CallbackInvocation describes an invocation boundary, not a scalar attack kind.
// Kinds are random, tool-84, the gem_secret_art_sky/calling-order gems, job-79-random, job-82-generated,
// and entry (by native ID). job-79-random retains its two calls and death guard.
type CallbackInvocation struct {
	Kind, EntryID string
	// Server-owned frozen job82 construction facts; never client effect input.
	GeneratedChildID string
	GeneratedChildMP int
}

type CallbackEntry struct {
	ID, Name           string
	RequiredSP, MPCost int
	Extended           bool
}

// CallbackTable contains complete ordered tables, including every context
// variant. Select is pure and chooses a variant against the current actor;
// admission checks them all. A present empty variant differs from a missing job.
type CallbackTable struct {
	Variants [][]CallbackEntry
	Select   func(*LifetimeState, *CallbackContext) int
}

// CallbackDefinition certifies the entire callback and its transitive helper,
// book and tool edges. Validate must be pure; the executor also runs it against
// the actual state immediately before Execute. Invocation supplies a native invoking body instead
// of Execute; neither a kind nor an entry's presence certifies a legacy table.
type CallbackDefinition struct {
	Invocation CallbackInvocation
	Children   []CallbackInvocation
	// Delegates declares alternative calls reached before any intrinsic effect.
	// It is pure; conditional recursion retains the current admission frame.
	Delegates func(*LifetimeState, *CallbackContext) []CallbackInvocation
	Validate  func(*LifetimeState, *CallbackContext) error
	Execute   func(*LifetimeState, *CallbackContext, random.Generator) error
}

// CallbackCatalog is server-owned, default-empty certification. Table variants
// must cover the full source context, never a supported-only subset. Functions
// are rebuilt by the consumer; only resulting battle facts belong in run state.
type CallbackCatalog struct {
	JobTables map[int]CallbackTable
	Entries   map[string]CallbackDefinition
}

// ApplyInvocations preflights all slots before executing any of them. Outer
// SP/admission, MP/CMP and item costs belong to the invoking consumer, which must
// call the same preflight before charging. Stop later custom slots after death.
func (s *LifetimeState) ApplyInvocations(c *CallbackContext, d CallbackCatalog, ops []CallbackInvocation, rng random.Generator) error {
	if err := s.ValidateInvocations(c, d, ops, rng); err != nil {
		return err
	}
	// Snapshot original state, context referents and bound producer contexts so
	// execution-time rejection restores every caller-visible reference.
	stateSnap := snapshotState(s)
	ctxSnap := snapshotContext(c)
	outerRollbacks := c.rollbacks
	var localRollbacks []func()
	c.rollbacks = &localRollbacks
	err := s.applySequence(c, d, ops, rng)
	c.rollbacks = outerRollbacks
	if err != nil {
		runRollbacks(localRollbacks)
		ctxSnap.restore(c)
		stateSnap.restore(s)
		return err
	}
	target := outerRollbacks
	if target == nil {
		target = s.rollbacks
	}
	if target != nil {
		*target = append(*target, func() { ctxSnap.restore(c) })
		*target = append(*target, localRollbacks...)
	}
	return nil
}

func (s *LifetimeState) applySequence(c *CallbackContext, d CallbackCatalog, ops []CallbackInvocation, rng random.Generator) error {
	for _, op := range ops {
		child := *c
		child.Arguments = slices.Clone(c.Arguments) // Each custom gem receives the original target.
		if err := s.invokeCallback(&child, d, op, rng); err != nil {
			return err
		}
		c.TargetContext = child.TargetContext
		c.Damage = child.Damage
		c.Status, c.Defeat = child.Status, child.Defeat
		c.ArithmeticDivisor = child.ArithmeticDivisor
		if s.actor(c.ActorID).HP <= 0 {
			break
		}
	}
	return nil
}

type callbackSelection struct {
	CallbackEntry
	child *callbackSelection
}

func (s *LifetimeState) callbackTable(c *CallbackContext, d CallbackCatalog, job int) ([]callbackSelection, error) {
	a := s.actor(c.ActorID)
	if job == 73 {
		job = (a.Attack + a.Defense + a.Agility) % 73
		if job <= 0 {
			job = 8
		}
	}
	table, ok := d.JobTables[job]
	if !ok || len(table.Variants) == 0 {
		return nil, ErrUnsupportedEffect
	}
	variant := 0
	if table.Select != nil {
		variant = table.Select(s, c)
	}
	if variant < 0 || variant >= len(table.Variants) {
		return nil, ErrUnsupportedEffect
	}
	entries := table.Variants[variant]
	selected := make([]callbackSelection, 0, len(entries))
	for _, entry := range entries {
		item := callbackSelection{CallbackEntry: entry}
		if d.Entries[entry.ID].Invocation.Kind == "job-82-generated" {
			child, err := s.generatedCallback(c, d)
			if err != nil {
				return nil, err
			}
			item.MPCost, item.Name, item.child = child.MPCost, "機構技能_"+child.Name, &child
		}
		selected = append(selected, item)
	}
	return selected, nil
}

func (s *LifetimeState) generatedCallback(c *CallbackContext, d CallbackCatalog) (callbackSelection, error) {
	a := s.actor(c.ActorID)
	sum := a.Attack + a.Defense + a.Agility + len(s.appendMemberIDs(nil))
	job := sum % 87
	if job <= 0 || job == 73 || job == 82 {
		job = 8
	}
	entries, err := s.callbackTable(c, d, job)
	if err != nil {
		return callbackSelection{}, err
	}
	if len(entries) == 0 || sum < 0 {
		return callbackSelection{}, ErrUnsupportedEffect
	}
	return entries[sum%len(entries)], nil
}

func (s *LifetimeState) invokeCallback(c *CallbackContext, d CallbackCatalog, op CallbackInvocation, rng random.Generator) error {
	switch op.Kind {
	case "entry":
		if op.GeneratedChildID != "" {
			return s.executeGenerated(c, d, callbackSelection{CallbackEntry: CallbackEntry{ID: op.GeneratedChildID, MPCost: op.GeneratedChildMP}}, rng)
		}
		return s.executeCallback(c, d, callbackSelection{CallbackEntry: CallbackEntry{ID: op.EntryID}}, rng)
	case "job-79-random":
		for range 2 {
			if err := s.invokeCallback(c, d, CallbackInvocation{Kind: "random"}, rng); err != nil {
				return err
			}
			if s.actor(c.ActorID).HP <= 0 {
				break
			}
		}
		return nil
	case "random", "tool-84":
		job := callbackJob(s.actor(c.ActorID).Jobs.JobID)
		if op.Kind == "random" {
			job = 1 + int(rng.Float64()*87)
		}
		entries, err := s.callbackTable(c, d, job)
		if err != nil || len(entries) == 0 {
			return err // Empty general-random tables are accepted no-effect.
		}
		entry := entries[int(rng.Float64()*float64(len(entries)))]
		for op.Kind == "random" && entry.Extended {
			entry = entries[int(rng.Float64()*float64(len(entries)))]
		}
		mp := s.actor(c.ActorID).MP
		if err := s.executeCallback(c, d, entry, rng); err != nil {
			return err
		}
		s.actor(c.ActorID).MP = max(mp, s.actor(c.ActorID).MP)
		return nil
	case "job-82-generated":
		child, err := s.generatedCallback(c, d)
		if err != nil {
			return err
		}
		return s.executeGenerated(c, d, child, rng)
	case "gem_secret_art_sky":
		a := s.actor(c.ActorID)
		for _, job := range []struct {
			id string
			sp int
		}{{a.Jobs.JobID, a.Jobs.SP}, {a.Jobs.OldJobID, a.Jobs.OldSP}} {
			if job.id == "" {
				continue
			}
			if callbackJob(job.id) == 73 {
				a = s.actor(c.ActorID)
				if a.MP > 0 {
					if a.Attack < 999 {
						a.Attack += len(c.PartyIDs)
					}
					a.MP--
				}
				return nil
			}
			entries, err := s.callbackTable(c, d, callbackJob(job.id))
			if err != nil {
				return err
			}
			if len(entries) == 0 || !entries[len(entries)-1].Extended {
				continue
			}
			entry := entries[len(entries)-1]
			if entry.RequiredSP <= job.sp && entry.MPCost <= s.actor(c.ActorID).MP {
				if err := s.executeExplicitCallback(c, d, entry, rng); err != nil {
					return err
				}
				s.actor(c.ActorID).MP = max(0, s.actor(c.ActorID).MP-entry.MPCost)
			}
			return nil
		}
		return nil
	default:
		name, ok := callingCommand(op.Kind)
		if !ok {
			return ErrUnsupportedEffect
		}
		job := callingJob(s.actor(c.ActorID).Jobs)
		if job == 0 {
			return nil
		}
		entries, err := s.callbackTable(c, d, job)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if callingMatch(entry.CallbackEntry, name) {
				return s.executeExplicitCallback(c, d, entry, rng)
			}
		}
		return nil
	}
}

func (s *LifetimeState) executeExplicitCallback(c *CallbackContext, d CallbackCatalog, entry callbackSelection, rng random.Generator) error {
	child := explicitCallbackTarget(c)
	err := s.executeCallback(&child, d, entry, rng)
	c.TargetContext = child.TargetContext
	c.Damage = child.Damage
	c.bound = child.bound
	c.ArithmeticDivisor = child.ArithmeticDivisor
	return err
}

func (s *LifetimeState) executeGenerated(c *CallbackContext, d CallbackCatalog, child callbackSelection, rng random.Generator) error {
	if child.MPCost > s.actor(c.ActorID).MP {
		return nil
	}
	return s.executeCallback(c, d, child, rng)
}

func (s *LifetimeState) executeCallback(c *CallbackContext, d CallbackCatalog, entry callbackSelection, rng random.Generator) error {
	if entry.child != nil {
		return s.executeGenerated(c, d, *entry.child, rng)
	}
	def, ok := d.Entries[entry.ID]
	if !ok {
		return ErrUnsupportedEffect
	}
	if def.Invocation.Kind != "" {
		return s.invokeCallback(c, d, def.Invocation, rng)
	}
	if def.Validate != nil {
		if err := def.Validate(s, c); err != nil {
			return err
		}
	}
	delegates := []CallbackInvocation(nil)
	if def.Delegates != nil {
		delegates = def.Delegates(s, c)
	}
	invoke := c.Invoke
	c.Invoke = func(op CallbackInvocation) error {
		if !slices.Contains(def.Children, op) && !slices.Contains(delegates, op) {
			return ErrUnsupportedEffect
		}
		return s.invokeCallback(c, d, op, rng)
	}
	defer func() { c.Invoke = invoke }()
	// A nested callback starts from the enclosing callback's counts, and the
	// enclosing one resumes from the totals.
	enclosing := c.bound
	c.flushCounters()
	c.bound = callbackBinding{}
	err := def.Execute(s, c, rng)
	c.flushCounters()
	c.bound = enclosing
	c.seedCounters()
	return err
}

func explicitCallbackTarget(c *CallbackContext) CallbackContext {
	child := *c
	target := ""
	if len(c.Arguments) > 0 {
		target = c.Arguments[0]
	}
	child.Arguments = []string{target}
	return child
}

func callbackJob(id string) int {
	if id == "starter" {
		return 0
	}
	job, err := strconv.Atoi(strings.TrimPrefix(id, "job-"))
	if err != nil {
		return -1
	}
	return job
}

func isCallingJob(job int) bool {
	switch job {
	case 59, 60, 61, 62, 63, 64, 65, 66, 67, 68, 69, 71, 80, 87:
		return true
	}
	return false
}

func callingJob(jobs BattleJobs) int {
	if job := callbackJob(jobs.OldJobID); isCallingJob(job) {
		return job
	}
	if job := callbackJob(jobs.JobID); isCallingJob(job) {
		return job
	}
	return 0
}

func callingCommand(kind string) (string, bool) {
	switch kind {
	case "gem_call_summon":
		return "summon", true
	case "gem_order_flee":
		return "dismiss", true
	case "gem_order_attack":
		return "attack", true
	case "gem_order_finisher":
		return "special", true
	case "gem_order_defend":
		return "defend", true
	case "gem_order_special_sky":
		return "", true
	}
	return "", false
}

func callingMatch(entry CallbackEntry, name string) bool {
	if name != "" {
		return entry.Name == name
	}
	switch entry.Name {
	case "summon", "dismiss", "attack", "special", "defend":
		return false
	}
	return !entry.Extended
}

// MustJobEntry resolves a fixed catalog reference. A missing ID is a programming error.
func MustJobEntry(entries []CallbackEntry, id string) CallbackEntry {
	for _, entry := range entries {
		if entry.ID == id {
			return entry
		}
	}
	panic("missing job entry: " + id)
}
