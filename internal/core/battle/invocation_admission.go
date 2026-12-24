package battle

import "github.com/witchcraze/party2re/internal/core/random"

// ValidateInvocations is the shared discovery/submission gate. It checks only
// facts settled before ops[0] starts and checks direct registration of later
// slots; catalog completeness for tables, children and delegates is verified
// in tests.
func (s *LifetimeState) ValidateInvocations(c *CallbackContext, d CallbackCatalog, ops []CallbackInvocation, rng random.Generator) error {
	if s == nil || c == nil || len(ops) == 0 {
		return ErrInvalidRequest
	}
	if err := s.validateTargetContext(c.TargetContext, rng); err != nil {
		return err
	}
	state := s.callbackCopy()
	context := cloneCallbackContext(*c)
	p := callbackAdmission{s: &state, c: &context, d: d, seen: map[CallbackInvocation]bool{}}
	if err := p.visit(ops[0]); err != nil {
		return err
	}
	for _, op := range ops[1:] {
		if err := p.checkDirect(op); err != nil {
			return err
		}
	}
	return nil
}

type callbackAdmission struct {
	s    *LifetimeState
	c    *CallbackContext
	d    CallbackCatalog
	seen map[CallbackInvocation]bool
}

func (p *callbackAdmission) checkEntry(op CallbackInvocation) (CallbackDefinition, error) {
	def, ok := p.d.Entries[op.EntryID]
	if !ok {
		return CallbackDefinition{}, ErrUnsupportedEffect
	}
	if op.GeneratedChildID != "" {
		if def.Invocation.Kind != "job-82-generated" || op.GeneratedChildMP < 0 {
			return CallbackDefinition{}, ErrUnsupportedEffect
		}
	}
	if def.Invocation.Kind != "" {
		if def.Execute != nil || def.Invocation.Kind == "entry" {
			return CallbackDefinition{}, ErrUnsupportedEffect
		}
	} else if def.Execute == nil || def.Validate == nil {
		return CallbackDefinition{}, ErrUnsupportedEffect
	}
	return def, nil
}

func (p *callbackAdmission) checkDirect(op CallbackInvocation) error {
	switch op.Kind {
	case "entry":
		_, err := p.checkEntry(op)
		return err
	case "job-79-random", "random", "job-82-generated", "tool-84", "gem_secret_art_sky":
		return nil
	default:
		if _, ok := callingCommand(op.Kind); !ok {
			return ErrUnsupportedEffect
		}
		return nil
	}
}

func (p *callbackAdmission) visit(op CallbackInvocation) error {
	if p.seen[op] {
		return nil
	}
	p.seen[op] = true
	switch op.Kind {
	case "entry":
		def, err := p.checkEntry(op)
		if err != nil {
			return err
		}
		c := *p.c
		if def.Validate != nil {
			if err := def.Validate(p.s, &c); err != nil {
				return err
			}
		}
		if def.Invocation.Kind != "" {
			child := def.Invocation
			if op.GeneratedChildID != "" {
				if op.GeneratedChildMP > p.s.actor(p.c.ActorID).MP {
					return nil // The captured source guard skips the entire child.
				}
				child = CallbackInvocation{Kind: "entry", EntryID: op.GeneratedChildID}
			}
			return p.visit(child)
		}
		return nil
	case "job-79-random", "random", "job-82-generated", "tool-84":
		return nil
	case "gem_secret_art_sky":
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
			return p.visitExplicit(entry)
		}
		return nil
	default:
		name, ok := callingCommand(op.Kind)
		if !ok {
			return ErrUnsupportedEffect
		}
		job := callingJob(p.s.actor(p.c.ActorID).Jobs)
		if job == 0 {
			return nil
		}
		entries, err := p.s.callbackTable(p.c, p.d, job)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if callingMatch(entry.CallbackEntry, name) {
				return p.visitExplicit(entry)
			}
		}
		return nil
	}
}

func (p *callbackAdmission) visitExplicit(entry callbackSelection) error {
	if entry.ID == "" || entry.RequiredSP < 0 || entry.MPCost < 0 {
		return ErrUnsupportedEffect
	}
	op := CallbackInvocation{Kind: "entry", EntryID: entry.ID}
	if entry.child != nil {
		op.GeneratedChildID, op.GeneratedChildMP = entry.child.ID, entry.child.MPCost
	}
	child := explicitCallbackTarget(p.c)
	orig := p.c
	p.c = &child
	defer func() { p.c = orig }()
	return p.visit(op)
}
