package runhost

import (
	"reflect"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/random"
)

// rewardDraws records each draw's bound (200 for a float) and returns the
// queued values.
type rewardDraws struct {
	values, calls []int
	floats        []float64
}

func (d *rewardDraws) Intn(n int) int {
	d.calls = append(d.calls, n)
	v := d.values[0]
	d.values = d.values[1:]
	return v
}
func (d *rewardDraws) Float64() float64 {
	d.calls = append(d.calls, 200)
	v := d.floats[0]
	d.floats = d.floats[1:]
	return v
}

// rewardRoom is a room library halving rewards in calm mode and drawing a
// marker on each credited defeat, as Adventure's Calm and Royal Bee seams do.
func rewardRoom(calm bool, credited *[]string, marked *bool) RoomCombat {
	return RoomCombat{
		Habitat: func() string { return "Hive" },
		Scale: func(e Earnings) Earnings {
			if calm {
				e.EXP, e.Gold, e.Crystals = e.EXP/2, e.Gold/2, e.Crystals/2
			}
			return e
		},
		Credited: func(identity string, rng random.Generator) {
			*credited = append(*credited, identity)
			*marked = rng.Intn(3) == 0 || *marked
		},
	}
}

func runRewardFixture() (State, corebattle.TargetContext, corecharacter.Character) {
	actors := []corebattle.LifetimeActor{
		{Participant: corebattle.Participant{ID: "actor", TeamID: "party", HP: 10, Gear: &corebattle.BattleGearStats{}}},
		{Participant: corebattle.Participant{ID: "ally", TeamID: "party", HP: 10, Gear: &corebattle.BattleGearStats{}}},
		{Participant: corebattle.Participant{ID: "fallen", TeamID: "party", Gear: &corebattle.BattleGearStats{}}},
		{Participant: corebattle.Participant{ID: "enemy", TeamID: "enemy", Name: "Bee", HP: 30, MaxHP: 30, Gear: &corebattle.BattleGearStats{}, ExperienceReward: 25, GoldReward: 21}, NPC: true, EncounterIdentity: "bee-A"},
	}
	r := State{Roster: []string{"actor", "ally", "fallen"}, Battle: corebattle.LifetimeState{Actors: actors}}
	return r, corebattle.TargetContext{ActorID: "actor", PartyIDs: r.Roster, EnemyIDs: []string{"enemy"}}, corecharacter.Character{ID: "actor", Level: 2, Stats: corecharacter.Stats{MaxHP: 50}}
}

func TestRunDefeatRewardModifiers(t *testing.T) {
	for _, tc := range []struct {
		name          string
		blessing      battle.Blessing
		calm, try     bool
		gear          corebattle.BattleGearStats
		rolls, bounds []int
		want          Earnings
		rowEXP        int
		facts         []corebattle.Narration
	}{
		{name: "normal", rolls: []int{1, 2}, bounds: []int{50, 200, 3}, rowEXP: 25, want: Earnings{EXP: 25, Gold: 21, Crystals: 1}, facts: []corebattle.Narration{
			{Kind: corebattle.NarrateEarned, Actor: "actor", Amount: 1, Reward: &corebattle.Reward{Experience: 25, Currency: 21, Crystals: 1}}}},
		{name: "calm gold", calm: true, blessing: battle.BlessingGold, rolls: []int{1, 0, 2}, bounds: []int{50, 4, 200, 3}, rowEXP: 25, want: Earnings{EXP: 12, Gold: 15}, facts: []corebattle.Narration{
			{Kind: corebattle.NarrateGoldBlessed, Actor: "actor"},
			{Kind: corebattle.NarrateEarned, Actor: "actor", Amount: 1, Reward: &corebattle.Reward{Experience: 12, Currency: 15}}}},
		{name: "calm exp and equipment", calm: true, blessing: battle.BlessingExp, gear: corebattle.BattleGearStats{WeaponID: "weapon-01", ArmorID: "armor-01", AccessoryID: "item-167"}, rolls: []int{2, 0, 0, 2}, bounds: []int{50, 4, 4, 200, 3}, rowEXP: 30, want: Earnings{EXP: 27, Gold: 10}, facts: []corebattle.Narration{
			{Kind: corebattle.NarrateEXPBlessed, Actor: "actor"},
			{Kind: corebattle.NarrateEarned, Actor: "actor", Reward: &corebattle.Reward{Experience: 27, Currency: 10}}}},
		{name: "conditional misses", try: true, blessing: battle.BlessingExp, gear: corebattle.BattleGearStats{WeaponID: "weapon-01", ArmorID: "armor-01"}, rolls: []int{2, 3, 1, 0}, bounds: []int{50, 4, 4, 200, 3}, rowEXP: 25, want: Earnings{EXP: 25, Gold: 21}},
		{name: "conditional blessing", try: true, blessing: battle.BlessingGold, rolls: []int{2, 0, 0}, bounds: []int{50, 4, 200, 3}, rowEXP: 25, want: Earnings{EXP: 25, Gold: 31}, facts: []corebattle.Narration{{Kind: corebattle.NarrateGoldBlessed, Actor: "actor"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, role, requester := runRewardFixture()
			r.Actor("actor").Gear = &tc.gear
			rng := &rewardDraws{values: tc.rolls, floats: []float64{.9}}
			var effects Effects
			var credited []string
			marked := false
			port := defeatRewards(&r, rewardRoom(tc.calm, &credited, &marked), requester, tc.blessing, tc.try, rng, &effects)
			ctx := &corebattle.DefeatContext{EquipmentResetContext: corebattle.EquipmentResetContext{TargetContext: role}, Rewards: port}
			before := r.Actor("enemy").Clone()
			if err := r.Battle.ValidateDefeat(ctx, "enemy", rng); err != nil {
				t.Fatal(err)
			}
			if len(rng.calls) != 0 || !reflect.DeepEqual(before, *r.Actor("enemy")) || !reflect.DeepEqual(effects, Effects{}) || credited != nil {
				t.Fatal("admission changed caller state", rng.calls, effects)
			}
			if got, err := r.Battle.ApplyDefeat(ctx, "enemy", rng); err != nil || !got.RewardsReached {
				t.Fatal(got, err)
			}
			if target := r.Actor("enemy"); target.ExperienceReward != tc.rowEXP || target.GoldReward != before.GoldReward {
				t.Fatal("stored reward fields", target.ExperienceReward, target.GoldReward)
			}
			if !slices.Equal(rng.calls, tc.bounds) || !reflect.DeepEqual(effects.Earnings, map[string]Earnings{"actor": tc.want, "ally": tc.want}) || !slices.Equal(credited, []string{"bee-A"}) || marked != tc.try ||
				len(effects.Defeats) != 1 || effects.Defeats[0].Monster.Habitat != "Hive" {
				t.Fatal(effects, rng.calls)
			}
			facts := slices.DeleteFunc(r.Battle.TakeNarration(), func(n corebattle.Narration) bool { return n.Kind == corebattle.NarrateDefeated })
			if !reflect.DeepEqual(facts, tc.facts) {
				t.Fatalf("facts = %+v, want %+v", facts, tc.facts)
			}
			r.Recipients = make(map[string]Recipient)
			if err := r.RecordEarnings(effects.Earnings, tc.try); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"actor", "ally"} {
				p := r.Recipients[id]
				if tc.try && (p.Conditional != tc.want || p.Pending != (Earnings{})) || !tc.try && p.Pending != tc.want {
					t.Fatal(id, p)
				}
			}
		})
	}
}

func TestRunDefeatCaptureAndCrystalIdentity(t *testing.T) {
	r, role, requester := runRewardFixture()
	target := r.Actor("enemy")
	target.Status = "capture"
	target.EncounterIdentity = "ordinary-19-monster-39A"
	target.SpeciesID = "monster-182"
	rng := &rewardDraws{values: []int{1}, floats: []float64{.02, .02}}
	var effects Effects
	port := defeatRewards(&r, RoomCombat{}, requester, battle.BlessingNone, false, rng, &effects)
	ctx := &corebattle.DefeatContext{EquipmentResetContext: corebattle.EquipmentResetContext{TargetContext: role}, Rewards: port}
	for range 2 {
		if _, err := r.Battle.ApplyDefeat(ctx, "enemy", rng); err != nil {
			t.Fatal(err)
		}
		target.HP = 10
	}
	if !target.CrystalDropped || effects.Earnings["actor"].Crystals != 1 || len(effects.Defeats) != 2 || !effects.Defeats[0].Capture || effects.Defeats[1].Capture || !effects.Defeats[0].StrongKill || effects.Defeats[0].Monster.Habitat != "" {
		t.Fatal(target, effects)
	}
	rose := slices.DeleteFunc(r.Battle.TakeNarration(), func(n corebattle.Narration) bool { return n.Kind != corebattle.NarrateMonsterRose })
	if len(rose) != 1 || rose[0].Actor != "actor" || rose[0].Name != "Bee" {
		t.Fatal(rose)
	}
	if !slices.Equal(rng.calls, []int{50, 200, 200}) {
		t.Fatal(rng.calls)
	}
	if captured := effects.Defeats[0].Monster; captured.MonsterID != "ordinary-19-monster-39" || captured.SpeciesID != "monster-182" {
		t.Fatal("capture species", captured)
	}
}

// Legacy $win makes a strong kill a PvP win and skips the capture draw.
func TestRunDefeatWinCountsPvPWithoutCapture(t *testing.T) {
	r, role, requester := runRewardFixture()
	r.Actor("enemy").Status = "capture"
	rng := &rewardDraws{values: []int{1}}
	var effects Effects
	port := defeatRewards(&r, RoomCombat{Win: true}, requester, battle.BlessingNone, false, rng, &effects)
	ctx := &corebattle.DefeatContext{EquipmentResetContext: corebattle.EquipmentResetContext{TargetContext: role}, Rewards: port}
	if _, err := r.Battle.ApplyDefeat(ctx, "enemy", rng); err != nil {
		t.Fatal(err)
	}
	if d := effects.Defeats; len(d) != 1 || !d[0].PvP || !d[0].StrongKill || d[0].Capture || !slices.Equal(rng.calls, []int{50}) {
		t.Fatal(d, rng.calls)
	}
}

func TestRunDefeatSelfAndNPCAdjustRowWithoutCredit(t *testing.T) {
	for _, npc := range []bool{false, true} {
		r, role, requester := runRewardFixture()
		r.Actor("actor").NPC = npc
		r.Actor("actor").SetHeldTool("item-167")
		id := "actor"
		if npc {
			id = "ally"
		}
		r.Actor(id).ExperienceReward = 25
		var effects Effects
		rng := &rewardDraws{}
		ctx := &corebattle.DefeatContext{EquipmentResetContext: corebattle.EquipmentResetContext{TargetContext: role}, Rewards: defeatRewards(&r, RoomCombat{}, requester, battle.BlessingGold, false, rng, &effects)}
		got, err := r.Battle.ApplyDefeat(ctx, id, rng)
		if err != nil || !got.Defeated || got.RewardsReached || r.Actor(id).ExperienceReward != 30 || !reflect.DeepEqual(effects, Effects{}) || r.Actor(id).CrystalDropRolled || len(rng.calls) != 0 {
			t.Fatal(npc, got, err, effects, rng.calls)
		}
	}
}

func TestRunDefeatLevelUpBranch(t *testing.T) {
	for _, tc := range []struct {
		level, saved, direct, released int
		conditional, over, ex, want    bool
	}{
		{level: 2, saved: 30, direct: 6, released: 4, want: true},
		{level: 2, saved: 30, direct: 5, released: 4},
		{level: 2, saved: 30, direct: 6, released: 4, conditional: true},
		{level: 2, saved: 40, conditional: true, want: true},
		{level: 2, saved: 30, direct: 10, ex: true},
		{level: 99, saved: 98010},
		{level: 99, saved: 98010, over: true, want: true},
		{level: 150, saved: 225000, over: true},
	} {
		requester := corecharacter.Character{ID: "actor", Level: tc.level, Experience: tc.saved, OverLevel: tc.over}
		got, err := levelUpDue(&corebattle.LifetimeState{SpecialBossField: tc.ex}, requester, tc.conditional, tc.released, tc.direct)
		if err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
}

func TestRunDefeatEarnedEXPReachesPlayerBranch(t *testing.T) {
	for _, conditional := range []bool{false, true} {
		r, targets, requester := runRewardFixture()
		requester.Experience = 15
		rng := &fixedRNG{value: .9}
		var fx Effects
		defeat := &corebattle.DefeatContext{
			EquipmentResetContext: corebattle.EquipmentResetContext{TargetContext: targets},
			Rewards:               defeatRewards(&r, RoomCombat{}, requester, battle.BlessingNone, conditional, rng, &fx),
		}
		op := corebattle.PlayerOperation{
			Tail: corebattle.PlayerTailContext{
				DamageContext: corebattle.DamageContext{EffectContext: corebattle.EffectContext{TargetContext: targets, RequesterLevel: &requester.Level}},
				DefeatContext: defeat,
			},
			First: corebattle.PlayerAction{
				EntryID: "test-defeat",
				Validate: func(s *corebattle.LifetimeState) error {
					return s.ValidateDefeat(defeat, "enemy", rng)
				},
				Execute: func(s *corebattle.LifetimeState, rng random.Generator) (corebattle.PlayerActionFacts, error) {
					_, err := s.ApplyDefeat(defeat, "enemy", rng)
					return corebattle.PlayerActionFacts{}, err
				},
			},
			ResponseEnabled: true,
			LevelUp: func(s *corebattle.LifetimeState, _ random.Generator) (bool, error) {
				return levelUpDue(s, requester, conditional, 0, fx.Earnings[requester.ID].EXP)
			},
		}
		result, err := r.Battle.ApplyPlayerOperation(&op, rng)
		if err != nil || !result.Accepted || result.ResponseReached != conditional || fx.Earnings[requester.ID].EXP != 25 {
			t.Fatal(conditional, result, fx.Earnings, err)
		}
	}
}

// Item212's last strike without a target defeats a blank name: the actor counts
// the KO and may find a crystal, but no monster is recorded, tamed or credited.
func TestRunDefeatOfBlankName(t *testing.T) {
	r, role, requester := runRewardFixture()
	r.Actor("actor").Gear = &corebattle.BattleGearStats{WeaponID: "weapon-01", ArmorID: "armor-01"}
	wearer := r.Actor("ally")
	wearer.ItemDefinitionIDs, wearer.Gear.AccessoryID, wearer.BaseStats.Attack = []string{"item-212"}, "item-212", 100
	r.Actor("enemy").HP = 0
	enemy := r.Actor("enemy").Clone()
	rng := &rewardDraws{values: []int{0, 0, 1}, floats: []float64{0, 0}}
	var effects Effects
	var credited []string
	marked := false
	port := defeatRewards(&r, rewardRoom(false, &credited, &marked), requester, battle.BlessingNone, false, rng, &effects)
	nobody := *port
	nobody.Apply = func(s *corebattle.LifetimeState, c corebattle.TargetContext, id string) error {
		if id != "" {
			return nil // The wearer's own credit is ordinary.
		}
		return port.Apply(s, c, id)
	}
	ctx := &corebattle.DefeatContext{EquipmentResetContext: corebattle.EquipmentResetContext{TargetContext: role}, Rewards: &nobody}
	if _, err := r.Battle.ApplyDefeat(ctx, "ally", rng); err != nil {
		t.Fatal(err)
	}
	// Enemy pick, damage roll, crystal at 1/50, then the beginner gear's bonus.
	if !slices.Equal(rng.calls, []int{200, 200, 50, 4}) {
		t.Fatal(rng.calls)
	}
	if want := (Effects{Earnings: map[string]Earnings{"actor": {EXP: 5, Crystals: 1}}, KOs: map[string][]DefeatedMonster{"actor": {{}}}}); !reflect.DeepEqual(effects, want) || credited != nil {
		t.Fatalf("%+v %v", effects, credited)
	}
	if !reflect.DeepEqual(enemy, *r.Actor("enemy")) {
		t.Fatal(r.Actor("enemy"))
	}
	facts := r.Battle.TakeNarration()
	if last := facts[len(facts)-1]; last.Kind != corebattle.NarrateEarned || last.Amount != 1 || *last.Reward != (corebattle.Reward{Experience: 5, Crystals: 1}) {
		t.Fatalf("%+v", facts)
	}
}

// _battle.cgi:145–183: within one command a blank name keeps a won crystal,
// including the boss room's multiplier but not the calm halving; a miss rolls
// again. The next command starts without it.
func TestRunBlankNameKeepsCrystalForCommand(t *testing.T) {
	triple := func(e Earnings) Earnings { e.Crystals *= 3; return e }
	half := func(e Earnings) Earnings { e.Crystals /= 2; return e }
	for _, tc := range []struct {
		name        string
		scale       func(Earnings) Earnings
		draws       []int
		rolls, want int
		dropped     []int
	}{
		{name: "hit is reused", draws: []int{0}, rolls: 1, want: 2, dropped: []int{1, 1}},
		{name: "miss rolls again", draws: []int{1, 0}, rolls: 2, want: 1, dropped: []int{0, 1}},
		{name: "boss multiplier compounds", scale: triple, draws: []int{0}, rolls: 1, want: 3 + 9, dropped: []int{1, 1}},
		{name: "calm keeps the full drop", scale: half, draws: []int{0}, rolls: 1, dropped: []int{1, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, role, requester := runRewardFixture()
			rng := &rewardDraws{values: tc.draws}
			var effects Effects
			port := defeatRewards(&r, RoomCombat{Scale: tc.scale}, requester, battle.BlessingNone, false, rng, &effects)
			for range 2 {
				if err := port.Apply(&r.Battle, role, ""); err != nil {
					t.Fatal(err)
				}
			}
			var dropped []int
			for _, n := range r.Battle.TakeNarration() {
				dropped = append(dropped, int(n.Amount))
			}
			if len(rng.calls) != tc.rolls || effects.Earnings["actor"].Crystals != tc.want || !slices.Equal(dropped, tc.dropped) {
				t.Fatal(rng.calls, effects.Earnings, dropped)
			}
			rng.values = []int{1}
			effects = Effects{}
			next := defeatRewards(&r, RoomCombat{Scale: tc.scale}, requester, battle.BlessingNone, false, rng, &effects)
			if err := next.Apply(&r.Battle, role, ""); err != nil || len(rng.calls) != tc.rolls+1 || effects.Earnings["actor"].Crystals != 0 {
				t.Fatal("next command", err, rng.calls, effects.Earnings)
			}
		})
	}
}

func TestRunDefeatRefusesUploadedIconCapture(t *testing.T) {
	for _, tc := range []struct {
		name        string
		icon        string
		wantCapture bool
	}{
		{name: "legacy upload path", icon: "upload/custom.gif", wantCapture: false},
		{name: "bare upload", icon: "upload", wantCapture: false},
		{name: "upload asset id", icon: "upload_custom", wantCapture: false},
		{name: "external https avatar", icon: "https://i.imgur.com/abc12.gif", wantCapture: false},
		{name: "uppercase https avatar", icon: "HTTPS://i.imgur.com/abc12.gif", wantCapture: false},
		{name: "external http avatar", icon: "http://example.com/a.gif", wantCapture: false},
		{name: "data uri avatar", icon: "data:image/png;base64,AA==", wantCapture: false},
		{name: "starter job icon", icon: "job_0_m", wantCapture: true},
		{name: "job icon", icon: "job_14_f", wantCapture: true},
		{name: "costume icon", icon: "chr_012", wantCapture: true},
		{name: "monster icon", icon: "mon_001", wantCapture: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, role, requester := runRewardFixture()
			target := r.Actor("enemy")
			target.Name = "踊り子A"
			target.Icon = tc.icon
			rng := &rewardDraws{values: []int{1}, floats: []float64{0}}
			var effects Effects
			port := defeatRewards(&r, RoomCombat{}, requester, battle.BlessingNone, false, rng, &effects)
			ctx := &corebattle.DefeatContext{EquipmentResetContext: corebattle.EquipmentResetContext{TargetContext: role}, Rewards: port}
			if _, err := r.Battle.ApplyDefeat(ctx, "enemy", rng); err != nil {
				t.Fatal(err)
			}
			// Capture draw is always consumed before checking the icon (_battle.cgi:241).
			if !slices.Equal(rng.calls, []int{50, 200}) {
				t.Fatalf("rng calls = %v, want [50 200]", rng.calls)
			}
			if len(effects.Defeats) != 1 || effects.Defeats[0].Capture != tc.wantCapture {
				t.Fatalf("defeats = %+v, want capture=%v", effects.Defeats, tc.wantCapture)
			}
			if got := effects.Defeats[0].Monster; got.MonsterName != "踊り子" || got.Icon != tc.icon {
				t.Fatalf("monster record = %+v, want name=踊り子 icon=%q", got, tc.icon)
			}
		})
	}
}
