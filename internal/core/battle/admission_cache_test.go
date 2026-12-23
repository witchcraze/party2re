package battle

import (
	"testing"

	"github.com/witchcraze/party2re/internal/core/random"
)

func testAdmissionFixture() (LifetimeState, CallbackContext) {
	s := LifetimeState{
		Actors: []LifetimeActor{
			{Participant: Participant{ID: "p1", TeamID: "party", HP: 100, MaxHP: 100, MP: 50, MaxMP: 50, Gear: &BattleGearStats{}}},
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

	withArg := base
	withArg.Arguments = []string{"target"}
	if err := s.ValidateInvocations(&withArg, catalog, opOK, random.Default()); err != nil {
		t.Fatal(err)
	}
	if calls != 4 {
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
	if calls != 6 {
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
	if heavyCalls != 1 {
		t.Fatalf("expected heavy to hit cache while still deducting budget, got %d calls", heavyCalls)
	}
}
