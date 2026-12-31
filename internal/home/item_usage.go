package home

import (
	"context"
	"errors"
	"slices"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/progression"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
)

// errNoEffect is a sentinel returned by applyConsumableEffect when the item
// has no effect and must not be consumed (e.g. raw crystal with no weapon seal).
var errNoEffect = errors.New("item had no effect")

// orbItems are the legacy items 60..65 (_data.cgi); using one offers it to
// the Altar of Rebirth from either Home source.
var orbItems = map[string]rune{
	"item-060": corecharacter.OrbSilver, "item-061": corecharacter.OrbRed, "item-062": corecharacter.OrbBlue,
	"item-063": corecharacter.OrbGreen, "item-064": corecharacter.OrbYellow, "item-065": corecharacter.OrbPurple,
}

// wallpaperItems are the backgrounds of legacy items 231..236 and 245 (_data.cgi:1940–2010).
var wallpaperItems = map[string]string{
	"item-231": "bg_cosmic", "item-232": "bg_antlion", "item-233": "bg_burn", "item-234": "bg_grave",
	"item-235": "bg_library", "item-236": "bg_fortress", "item-245": "bg_snow",
}

type InventoryManager interface {
	FindByCharacterID(ctx context.Context, characterID string) (coreinventory.Inventory, error)
}

type ItemCatalog interface {
	FindByID(id string) (item.Definition, error)
}

// UseHomeItem inspects or consumes an owned item wherever it is kept: held in
// the inventory, else stored in the Depot.
func (s *Service) UseHomeItem(ctx context.Context, characterID, instanceID string) (*UseHomeItemResult, error) {
	char, err := s.charReader.FindByID(ctx, characterID)
	if err != nil {
		return nil, err
	}

	source := "inventory"
	inv, err := s.invMgr.FindByCharacterID(ctx, characterID)
	if err != nil {
		return nil, err
	}
	itemInst, found := inv.Find(instanceID)
	if !found {
		source = "depot"
		dp, err := s.depotMgr.FindByCharacterID(ctx, characterID)
		if err != nil {
			return nil, err
		}
		for _, it := range dp.Items {
			if it.ID == instanceID {
				itemInst, found = it, true
				break
			}
		}
	}

	if !found {
		return nil, ErrItemNotFound
	}

	def, err := s.catalog.FindByID(itemInst.DefinitionID)
	if err != nil {
		return nil, err
	}

	kind := def.LegacyHandKind()

	// Inspection of weapons
	if kind == 1 {
		power, weight := def.Power, def.Weight
		if power == 0 && weight == 0 {
			_, weight, power = item.CalculateWeaponStatsAndTable(def.ID, char, s.rng, false)
		}
		return &UseHomeItemResult{
			Action:     "inspect",
			ItemName:   def.Name,
			Kind:       1,
			Inspection: &HomeItemInspection{Power: power, Weight: weight, Price: def.Price},
			Character:  &char,
		}, nil
	}

	// Inspection of armors
	if kind == 2 {
		defense, weight := def.Power, def.Weight
		if defense == 0 && weight == 0 {
			defense, weight = item.CalculateArmorStats(def.ID, char, s.rng)
		}
		return &UseHomeItemResult{
			Action:     "inspect",
			ItemName:   def.Name,
			Kind:       2,
			Inspection: &HomeItemInspection{Power: defense, Weight: weight, Price: def.Price},
			Character:  &char,
		}, nil
	}

	// Consumable item logic. Legacy words only the held combat-only refusal
	// differently; a Depot one gets the generic refusal (lib/home.cgi:283–293,334–335).
	effect, ok := homeEffectFor(def)
	if def.UsageCategory == item.UsageCategoryCombatOnly || !ok || (def.UsageCategory != item.UsageCategoryNone && !def.UsageCategory.IsUsableAtHome()) {
		return nil, ItemRefusal{ItemName: def.Name, CombatOnly: def.UsageCategory == item.UsageCategoryCombatOnly && source == "inventory"}
	}

	var outcome HomeItemOutcome
	var kept bool
	deferred := source == "depot" && def.UsageCategory == item.UsageCategoryDepotAfterAction
	// The inventory is locked for both sources: a Depot callback may take a held item.
	req := economy.TransactionRequest{CharacterID: characterID, LockInventory: true}
	if source == "inventory" {
		req.CostFunc = func(c corecharacter.Character) (economy.ResourceCost, error) {
			if homeItemKept(def, c) {
				return economy.ResourceCost{}, nil
			}
			return economy.ResourceCost{ItemInstanceID: instanceID, ItemInstanceQty: 1}, nil
		}
	}
	txRes, err := s.runner.ExecuteTransaction(ctx, req, func(tc *economy.TxContext) error {
		if kept = homeItemKept(def, tc.Character); kept {
			if err := s.requireHeld(tc, source, instanceID); err != nil {
				return err
			}
		}
		// The effect runs before Depot consumption so that a no-effect sentinel
		// aborts the transaction without touching the Depot.
		var err error
		outcome, err = effect(s, tc, def) // errNoEffect carries its outcome
		// D4: legacy never checks mes after a Depot category-4 callback, so the
		// item is consumed even when the callback had no effect.
		if errors.Is(err, errNoEffect) && deferred {
			err = nil
		}
		if err != nil || kept || source != "depot" {
			return err
		}
		if err := s.depotMgr.ConsumeOne(tc.Context, characterID, instanceID); err != nil {
			if errors.Is(err, depot.ErrItemNotFound) || errors.Is(err, depot.ErrNotFound) {
				return ErrItemNotFound
			}
			return err
		}
		return nil
	})
	switch {
	case err == nil:
		return committedHomeItemResult(def, outcome, kept, deferred, &txRes.Character), nil
	case errors.Is(err, errNoEffect):
		// Rolled back: nothing consumed or changed.
		return &UseHomeItemResult{Action: "no_effect", ItemName: def.Name, Kind: 3, Outcome: &outcome, Character: &char}, nil
	case errors.Is(err, economy.ErrItemNotFound), errors.Is(err, economy.ErrInsufficientItemQuantity), errors.Is(err, ErrItemNotFound):
		return nil, ErrItemNotFound
	case errors.Is(err, economy.ErrCharacterNotFound):
		return nil, ErrCharacterNotFound
	default:
		return nil, err
	}
}

// requireHeld rechecks, under the transaction's locks, that a kept item is still held.
func (s *Service) requireHeld(tc *economy.TxContext, source, instanceID string) error {
	if source == "inventory" {
		if _, ok := tc.Inventory.Find(instanceID); !ok {
			return ErrItemNotFound
		}
		return nil
	}
	dp, err := s.depotMgr.FindByCharacterID(tc.Context, tc.Character.ID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(dp.Items, func(it item.Instance) bool { return it.ID == instanceID }) {
		return ErrItemNotFound
	}
	return nil
}

// committedHomeItemResult reports a committed callback; a kept item reports
// no_effect even though the callback's mutations were saved.
func committedHomeItemResult(def item.Definition, outcome HomeItemOutcome, kept, deferred bool, char *corecharacter.Character) *UseHomeItemResult {
	action := "consumed"
	if kept {
		action = "no_effect"
	}
	return &UseHomeItemResult{
		Action:    action,
		ItemName:  def.Name,
		Kind:      3,
		Consumed:  !kept,
		Deferred:  deferred,
		Outcome:   &outcome,
		Character: char,
	}
}

// homeEffect is one Home callback, run inside the item transaction. It mutates
// tc.Character and, for held items, tc.Inventory.
type homeEffect func(s *Service, tc *economy.TxContext, def item.Definition) (HomeItemOutcome, error)

// charEffect adapts a callback that only touches the character.
func charEffect(f func(s *Service, ctx context.Context, c *corecharacter.Character, def item.Definition) (HomeItemOutcome, error)) homeEffect {
	return func(s *Service, tc *economy.TxContext, def item.Definition) (HomeItemOutcome, error) {
		return f(s, tc.Context, &tc.Character, def)
	}
}

// homeEffectFor is the only list of items Home dispatches; anything else is
// rejected before a transaction starts.
func homeEffectFor(def item.Definition) (homeEffect, bool) {
	if pool, ok := recipePools[def.ID]; ok {
		return charEffect(func(s *Service, ctx context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
			return s.applyRecipeScrollConsumable(ctx, c, pool)
		}), true
	}
	if bag, ok := rewardBags[def.ID]; ok {
		return charEffect(func(s *Service, ctx context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
			return s.applyRewardBag(ctx, c, bag)
		}), true
	}
	if _, drawn := drawnLooks[def.ID]; drawn || def.Appearance != "" {
		return charEffect(func(s *Service, ctx context.Context, c *corecharacter.Character, d item.Definition) (HomeItemOutcome, error) {
			return s.applyCostumeConsumable(ctx, c, d)
		}), true
	}
	if background, ok := wallpaperItems[def.ID]; ok {
		return hangWallpaper(background), true
	}
	if orb, ok := orbItems[def.ID]; ok {
		return charEffect(func(_ *Service, _ context.Context, c *corecharacter.Character, d item.Definition) (HomeItemOutcome, error) {
			added, err := c.AddOrb(orb)
			if err != nil {
				return HomeItemOutcome{}, err
			}
			if !added {
				return HomeItemOutcome{Effect: HomeItemEffectOrbAlreadyOffered}, errNoEffect
			}
			return HomeItemOutcome{Effect: HomeItemEffectOrbOffered}, nil
		}), true
	}
	e, ok := homeEffects[def.ID]
	return e, ok
}

// statGain is a seed: base+U[0,spread) to one stat, drawn even when over-level
// nullifies it.
func statGain(spread, base int, key string, stat func(*corecharacter.Stats) *int) homeEffect {
	return charEffect(func(s *Service, _ context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
		v := s.randomInt(spread) + base
		if c.OverLevel {
			v = 0
		}
		*stat(&c.Stats) += v
		c.Stats.Clamp(c.OverLevel, c.Level)
		return HomeItemOutcome{Effect: HomeItemEffectStatGain, Stat: key, Amount: v}, nil
	})
}

// spGain credits SP, ignoring over-level.
func spGain(amount func(*Service) int) homeEffect {
	return charEffect(func(s *Service, _ context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
		v := amount(s)
		if err := c.AddSP(v); err != nil {
			return HomeItemOutcome{}, err
		}
		return HomeItemOutcome{Effect: HomeItemEffectStatGain, Stat: HomeStatSP, Amount: v}, nil
	})
}

var resetTired = charEffect(func(_ *Service, _ context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
	c.ResetTired()
	return HomeItemOutcome{Effect: HomeItemEffectTiredReset}, nil
})

func godReins(visit string) homeEffect {
	return charEffect(func(_ *Service, _ context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
		if c.GodVisit != "" {
			return noEffect, errNoEffect // already admitted; keep the reins
		}
		c.GodVisit = visit
		return HomeItemOutcome{Effect: HomeItemEffectGodVisit, GodVisit: visit}, nil
	})
}

// hangWallpaper replaces the background of the actor's home, which needs neither gold nor a town house.
func hangWallpaper(background string) homeEffect {
	return charEffect(func(s *Service, ctx context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
		if err := s.repo.UpdateHomeWallpaper(ctx, c.ID, background); err != nil {
			return HomeItemOutcome{}, err
		}
		return HomeItemOutcome{Effect: HomeItemEffectWallpaper}, nil
	})
}

func noStatChange(*Service, *economy.TxContext, item.Definition) (HomeItemOutcome, error) {
	return HomeItemOutcome{Effect: HomeItemEffectNone}, nil
}

var homeEffects = map[string]homeEffect{
	"item-016": statGain(4, 3, HomeStatMaxHP, func(st *corecharacter.Stats) *int { return &st.MaxHP }),
	"item-017": statGain(4, 3, HomeStatMaxMP, func(st *corecharacter.Stats) *int { return &st.MaxMP }),
	"item-018": statGain(6, 1, HomeStatAttack, func(st *corecharacter.Stats) *int { return &st.Attack }),
	"item-019": statGain(6, 1, HomeStatDefense, func(st *corecharacter.Stats) *int { return &st.Defense }),
	"item-020": statGain(6, 1, HomeStatAgility, func(st *corecharacter.Stats) *int { return &st.Agility }),
	"item-021": spGain(func(s *Service) int { return s.randomInt(3) + 1 }),
	"item-203": spGain(func(*Service) int { return 200 }),
	"item-022": charEffect(func(_ *Service, _ context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
		if err := progression.ApplyHappySeed(c); err != nil {
			return HomeItemOutcome{}, err
		}
		return HomeItemOutcome{Effect: HomeItemEffectLevelUpReserved}, nil
	}),
	"item-057": resetTired,
	"item-059": godReins(corecharacter.GodVisitHeaven),
	"item-262": godReins(corecharacter.GodVisitUnderworld),
	// Home ignores the returned stats from these two callbacks.
	"item-113": noStatChange,
	"item-114": noStatChange,
	"item-259": (*Service).openSealedBox,
	"item-023": charEffect(func(_ *Service, _ context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
		if err := c.AddSmallMedals(1); err != nil {
			return HomeItemOutcome{}, err
		}
		return HomeItemOutcome{Effect: HomeItemEffectSmallMedal}, nil
	}),
	"item-257": charEffect(func(_ *Service, _ context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
		if c.WeaponSeal <= 0 {
			return noEffect, errNoEffect // no seal to remove; keep the crystal
		}
		refund := sealRefundCrystals(c.WeaponSeal)
		c.WeaponSeal = 0
		if err := c.AddCrystal(refund); err != nil {
			return HomeItemOutcome{}, err
		}
		return HomeItemOutcome{Effect: HomeItemEffectSealRemoved, Amount: refund}, nil
	}),
	"item-207": charEffect(func(s *Service, ctx context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
		return s.applyFutureMemoryConsumable(ctx, *c)
	}),
	veteranRewardID: charEffect(func(s *Service, _ context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
		return s.applyVeteranReward(c)
	}),
	"item-058": charEffect(func(s *Service, ctx context.Context, c *corecharacter.Character, _ item.Definition) (HomeItemOutcome, error) {
		return s.applyPersonalityBook(ctx, c)
	}),
}
