package battle

import (
	"testing"

	"github.com/witchcraze/party2re/internal/core/random"
)

func testAdmissionFixture() (LifetimeState, CallbackContext) {
	s := LifetimeState{
		Actors: []LifetimeActor{
			{
				Participant: Participant{ID: "p1", TeamID: "party", HP: 100, MaxHP: 100, MP: 50, MaxMP: 50, Gear: &BattleGearStats{}},
				Jobs:        BattleJobs{JobID: "job-01", SP: 100},
			},
			{Participant: Participant{ID: "e1", TeamID: "enemy", HP: 100, MaxHP: 100, Gear: &BattleGearStats{}}, NPC: true},
		},
	}
	c := CallbackContext{
		TargetContext: TargetContext{
			ActorID:  "p1",
			PartyIDs: []string{"p1"},
			EnemyIDs: []string{"e1"},
		},
	}
	return s, c
}

func TestAdmissionCacheSharesAdmittedEntriesAndSeparatesContextKeys(t *testing.T) {
	s, base := testAdmissionFixture()
	base.AdmissionCache = NewAdmissionCache()

	calls := 0
	catalog := CallbackCatalog{
		Entries: map[string]CallbackDefinition{
			"ok": {
				Validate: func(*LifetimeState, *CallbackContext) error {
					calls++
					return nil
				},
				Execute: func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
			},
			"job-50-entry-7": {
				Validate: func(*LifetimeState, *CallbackContext) error {
					calls++
					return nil
				},
				Execute: func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
			},
		},
	}
	opOK := []CallbackInvocation{{Kind: "entry", EntryID: "ok"}}

	// Repeated identical admission hits cache.
	if err := s.ValidateInvocations(&base, catalog, opOK, random.Default()); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateInvocations(&base, catalog, opOK, random.Default()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 Validate call with cache hit, got %d", calls)
	}

	// Non-magic-sword command shares key with empty command; magic-sword command does not.
	otherCmd := base
	otherCmd.Command = "defend"
	if err := s.ValidateInvocations(&otherCmd, catalog, opOK, random.Default()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("non-magic-sword command should hit cache, got %d calls", calls)
	}

	magicCmd := base
	magicCmd.Command = "attack"
	if err := s.ValidateInvocations(&magicCmd, catalog, opOK, random.Default()); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("magic-sword command must use distinct cache key, got %d calls", calls)
	}

	// StoredTool, Custom, and Arguments must each separate cache keys.
	stored := base
	stored.StoredTool = true
	if err := s.ValidateInvocations(&stored, catalog, opOK, random.Default()); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("StoredTool=true must use distinct cache key, got %d calls", calls)
	}

	custom := base
	custom.Custom = true
	if err := s.ValidateInvocations(&custom, catalog, opOK, random.Default()); err != nil {
		t.Fatal(err)
	}
	if calls != 4 {
		t.Fatalf("Custom=true must use distinct cache key, got %d calls", calls)
	}

	withArg := base
	withArg.Arguments = []string{"target"}
	if err := s.ValidateInvocations(&withArg, catalog, opOK, random.Default()); err != nil {
		t.Fatal(err)
	}
	if calls != 5 {
		t.Fatalf("non-empty Arguments must use distinct cache key, got %d calls", calls)
	}

	// job-50-entry-7 depends on Assets.StoredItem/StoredTarget and must never be cached.
	opAlacarte := []CallbackInvocation{{Kind: "entry", EntryID: "job-50-entry-7"}}
	if err := s.ValidateInvocations(&base, catalog, opAlacarte, random.Default()); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateInvocations(&base, catalog, opAlacarte, random.Default()); err != nil {
		t.Fatal(err)
	}
	if calls != 7 {
		t.Fatalf("job-50-entry-7 must never be cached, got %d calls", calls)
	}
}

func TestAdmissionCacheDoesNotPoisonOnCycleFailure(t *testing.T) {
	s, c := testAdmissionFixture()
	c.AdmissionCache = NewAdmissionCache()

	bCalls := 0
	catalog := CallbackCatalog{
		Entries: map[string]CallbackDefinition{
			"A": {
				Validate: func(*LifetimeState, *CallbackContext) error { return nil },
				Execute:  func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
				Delegates: func(*LifetimeState, *CallbackContext) []CallbackInvocation {
					return []CallbackInvocation{
						{Kind: "entry", EntryID: "B"},
						{Kind: "entry", EntryID: "C"},
					}
				},
			},
			"B": {
				Validate: func(*LifetimeState, *CallbackContext) error {
					bCalls++
					return nil
				},
				Execute: func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
				Delegates: func(*LifetimeState, *CallbackContext) []CallbackInvocation {
					return []CallbackInvocation{{Kind: "entry", EntryID: "A"}}
				},
			},
			"C": {
				Validate: func(*LifetimeState, *CallbackContext) error { return ErrUnsupportedEffect },
				Execute:  func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
			},
		},
	}

	if err := s.ValidateInvocations(&c, catalog, []CallbackInvocation{{Kind: "entry", EntryID: "A"}}, random.Default()); err != ErrUnsupportedEffect {
		t.Fatalf("expected ErrUnsupportedEffect for A, got %v", err)
	}
	// B depends on A (which fails via C); B must not have been cached.
	if err := s.ValidateInvocations(&c, catalog, []CallbackInvocation{{Kind: "entry", EntryID: "B"}}, random.Default()); err != ErrUnsupportedEffect {
		t.Fatalf("expected ErrUnsupportedEffect for B after failed A, got %v", err)
	}
	if bCalls != 2 {
		t.Fatalf("expected B to be validated twice (never cached on failure), got %d", bCalls)
	}
}

func TestAdmissionCacheRespectsContinuationBudget(t *testing.T) {
	s, c := testAdmissionFixture()
	c.AdmissionCache = NewAdmissionCache()

	heavyCalls := 0
	catalog := CallbackCatalog{
		Entries: map[string]CallbackDefinition{
			"heavy": {
				Validate: func(_ *LifetimeState, ctx *CallbackContext) error {
					heavyCalls++
					const need = maxInvocationContinuations/2 + 1
					if *ctx.admissionBudget < need {
						return ErrUnsupportedEffect
					}
					*ctx.admissionBudget -= need
					return nil
				},
				Execute: func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
			},
			"pair": {
				Validate: func(*LifetimeState, *CallbackContext) error { return nil },
				Execute:  func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
				Delegates: func(*LifetimeState, *CallbackContext) []CallbackInvocation {
					return []CallbackInvocation{
						{Kind: "entry", EntryID: "heavy"},
						{Kind: "entry", EntryID: "heavy2"},
					}
				},
			},
			"heavy2": {
				Validate: func(_ *LifetimeState, ctx *CallbackContext) error {
					const need = maxInvocationContinuations/2 + 1
					if *ctx.admissionBudget < need {
						return ErrUnsupportedEffect
					}
					*ctx.admissionBudget -= need
					return nil
				},
				Execute: func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
			},
		},
	}

	if err := s.ValidateInvocations(&c, catalog, []CallbackInvocation{{Kind: "entry", EntryID: "heavy"}}, random.Default()); err != nil {
		t.Fatal(err)
	}
	// pair delegates to heavy (cached, consumes >half budget) then heavy2 (>half budget) -> must still fail.
	if err := s.ValidateInvocations(&c, catalog, []CallbackInvocation{{Kind: "entry", EntryID: "pair"}}, random.Default()); err != ErrUnsupportedEffect {
		t.Fatalf("expected budget exhaustion ErrUnsupportedEffect, got %v", err)
	}
	// Cached pass hits heavy (still 1 call), fails at heavy2, then uncached fallback confirms failure (+1 call).
	if heavyCalls != 2 {
		t.Fatalf("expected 2 heavy calls (initial + uncached fallback confirmation), got %d", heavyCalls)
	}
}

func TestAdmissionCacheTablePropagatesCycleHitAndPending(t *testing.T) {
	s, c := testAdmissionFixture()
	c.AdmissionCache = NewAdmissionCache()

	const need = maxInvocationContinuations/2 + 1
	skyCalls := 0
	catalog := CallbackCatalog{
		JobTables: map[int]CallbackTable{
			1: {Variants: [][]CallbackEntry{{{ID: "sky-ext", Extended: true}}}},
		},
		Entries: map[string]CallbackDefinition{
			"sky-ext": {
				Validate: func(_ *LifetimeState, ctx *CallbackContext) error {
					skyCalls++
					if *ctx.admissionBudget < need {
						return ErrUnsupportedEffect
					}
					*ctx.admissionBudget -= need
					return nil
				},
				Execute: func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
				Delegates: func(*LifetimeState, *CallbackContext) []CallbackInvocation {
					return []CallbackInvocation{{Kind: "entry", EntryID: "sky-cycle"}}
				},
			},
			"sky-cycle": {
				Validate: func(*LifetimeState, *CallbackContext) error { return nil },
				Execute:  func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
				Delegates: func(*LifetimeState, *CallbackContext) []CallbackInvocation {
					return []CallbackInvocation{{Kind: "entry", EntryID: "sky-ext"}}
				},
			},
			"sky-pair": {
				Validate: func(*LifetimeState, *CallbackContext) error { return nil },
				Execute:  func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
				Delegates: func(*LifetimeState, *CallbackContext) []CallbackInvocation {
					return []CallbackInvocation{
						{Kind: "entry", EntryID: "sky-cycle"},
						{Kind: "entry", EntryID: "heavy2"},
					}
				},
			},
			"heavy2": {
				Validate: func(_ *LifetimeState, ctx *CallbackContext) error {
					if *ctx.admissionBudget < need {
						return ErrUnsupportedEffect
					}
					*ctx.admissionBudget -= need
					return nil
				},
				Execute: func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
			},
		},
	}

	// Visiting gem_secret_art_sky enters table() with explicitTarget=true;
	// sky-cycle revisits sky-ext in p.seen, setting cycleHit=true.
	if err := s.ValidateInvocations(&c, catalog, []CallbackInvocation{{Kind: "gem_secret_art_sky"}}, random.Default()); err != nil {
		t.Fatal(err)
	}
	if skyCalls != 1 {
		t.Fatalf("expected 1 sky-ext call, got %d", skyCalls)
	}

	// Verify sky-cycle under explicitTarget=true was cached with conservative totalUsed (need),
	// never with under-counted cost 0.
	skyCycleKey := admissionCacheKey{
		callbackVisit: callbackVisit{
			CallbackInvocation: CallbackInvocation{Kind: "entry", EntryID: "sky-cycle"},
			afterEffects:       false,
			explicitTarget:     true,
		},
		actorID:  "p1",
		argCount: 1,
	}
	cost, ok := c.AdmissionCache.admitted[skyCycleKey]
	if !ok {
		t.Fatal("expected sky-cycle from table() to be committed to AdmissionCache")
	}
	if cost < need {
		t.Fatalf("sky-cycle cached cost = %d, want >= %d (cycleHit must propagate from table())", cost, need)
	}

	// Repeating gem_secret_art_sky must hit cache without re-running sky-ext.
	if err := s.ValidateInvocations(&c, catalog, []CallbackInvocation{{Kind: "gem_secret_art_sky"}}, random.Default()); err != nil {
		t.Fatal(err)
	}
	if skyCalls != 1 {
		t.Fatalf("expected gem_secret_art_sky cache hit, got %d sky-ext calls", skyCalls)
	}
}

func TestAdmissionCacheFallsBackOnDoubleCountedBudget(t *testing.T) {
	s, c := testAdmissionFixture()
	c.AdmissionCache = NewAdmissionCache()

	const need = maxInvocationContinuations/2 + 1
	catalog := CallbackCatalog{
		Entries: map[string]CallbackDefinition{
			"shared": {
				Validate: func(_ *LifetimeState, ctx *CallbackContext) error {
					if *ctx.admissionBudget < need {
						return ErrUnsupportedEffect
					}
					*ctx.admissionBudget -= need
					return nil
				},
				Execute: func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
			},
			"branchB": {
				Validate: func(*LifetimeState, *CallbackContext) error { return nil },
				Execute:  func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
				Delegates: func(*LifetimeState, *CallbackContext) []CallbackInvocation {
					return []CallbackInvocation{{Kind: "entry", EntryID: "shared"}}
				},
			},
			"branchC": {
				Validate: func(*LifetimeState, *CallbackContext) error { return nil },
				Execute:  func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
				Delegates: func(*LifetimeState, *CallbackContext) []CallbackInvocation {
					return []CallbackInvocation{{Kind: "entry", EntryID: "shared"}}
				},
			},
			"dag": {
				Validate: func(*LifetimeState, *CallbackContext) error { return nil },
				Execute:  func(*LifetimeState, *CallbackContext, random.Generator) error { return nil },
				Delegates: func(*LifetimeState, *CallbackContext) []CallbackInvocation {
					return []CallbackInvocation{
						{Kind: "entry", EntryID: "branchB"},
						{Kind: "entry", EntryID: "branchC"},
					}
				},
			},
		},
	}

	// Cache branchB (cost = need).
	if err := s.ValidateInvocations(&c, catalog, []CallbackInvocation{{Kind: "entry", EntryID: "branchB"}}, random.Default()); err != nil {
		t.Fatal(err)
	}
	// dag reaches shared via both branchB and branchC. Without cache, shared is visited once
	// (cost = need <= maxInvocationContinuations). With cache, branchB hits cache (charging need)
	// and branchC visits shared again, exceeding budget — fallback to uncached must admit dag.
	if err := s.ValidateInvocations(&c, catalog, []CallbackInvocation{{Kind: "entry", EntryID: "dag"}}, random.Default()); err != nil {
		t.Fatalf("expected dag to be admitted via uncached fallback, got %v", err)
	}
}
