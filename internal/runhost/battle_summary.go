package runhost

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/economy"
)

// DefeatedMonster records one defeated enemy's name and appearance asset ID
// at the moment of KO (legacy _battle.cgi:172-174).
type DefeatedMonster struct {
	Name string `json:"name"`
	Icon string `json:"icon"`
}

// UnmarshalJSON accepts both the current {name,icon} object and legacy string-only
// entries persisted in runs.state_json or run_receipts.receipt_json prior to #4178.
func (m *DefeatedMonster) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var name string
		if err := json.Unmarshal(data, &name); err != nil {
			return err
		}
		*m = DefeatedMonster{Name: name}
		return nil
	}
	type alias DefeatedMonster
	var decoded alias
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*m = DefeatedMonster(decoded)
	return nil
}

// BattleRecord accumulates one member's combat totals inside a summary-enabled
// run (legacy record.cgi for types 1–3).
type BattleRecord struct {
	TotalDamage      int               `json:"total_damage"`
	MaxDamage        int               `json:"max_damage"`
	KOCount          int               `json:"ko_count"`
	DefeatedMonsters []DefeatedMonster `json:"defeated_monsters,omitempty"`
	Earned           Earnings          `json:"earned"`
	StartedAt        time.Time         `json:"started_at,omitempty"`
}

// BattleSummary is the exiting member's legacy battle result summary
// (_battle.cgi:1249–1327), returned on run_exit receipts for types 1–3.
type BattleSummary struct {
	TotalDamage      int               `json:"total_damage"`
	MaxDamage        int               `json:"max_damage"`
	KOCount          int               `json:"ko_count"`
	DefeatedMonsters []DefeatedMonster `json:"defeated_monsters"`
	Experience       int               `json:"experience"`
	Gold             int               `json:"gold"`
	Crystals         int               `json:"crystals"`
	DurationSeconds  int               `json:"duration_seconds"`
}

func (fx *Effects) recordDamage(actorID string, amount int) {
	if amount <= 0 {
		return
	}
	if fx.Damage == nil {
		fx.Damage = make(map[string][]int)
	}
	fx.Damage[actorID] = append(fx.Damage[actorID], amount)
}

func (fx *Effects) recordKO(actorID string, monster DefeatedMonster) {
	if fx.KOs == nil {
		fx.KOs = make(map[string][]DefeatedMonster)
	}
	fx.KOs[actorID] = append(fx.KOs[actorID], monster)
}

func (r *State) recordBattle(fx Effects) error {
	if len(fx.Damage) == 0 && len(fx.KOs) == 0 {
		return nil
	}
	if r.Records == nil {
		r.Records = make(map[string]BattleRecord)
	}
	for id, hits := range fx.Damage {
		if !slices.Contains(r.Roster, id) {
			continue
		}
		rec := r.Records[id]
		for _, amount := range hits {
			if amount <= 0 {
				continue
			}
			var err error
			rec.TotalDamage, err = economy.SafeAdd(rec.TotalDamage, amount)
			if err != nil {
				return err
			}
			if amount > rec.MaxDamage {
				rec.MaxDamage = amount
			}
		}
		r.Records[id] = rec
	}
	for id, monsters := range fx.KOs {
		if !slices.Contains(r.Roster, id) {
			continue
		}
		rec := r.Records[id]
		var err error
		rec.KOCount, err = economy.SafeAdd(rec.KOCount, len(monsters))
		if err != nil {
			return err
		}
		rec.DefeatedMonsters = append(rec.DefeatedMonsters, monsters...)
		r.Records[id] = rec
	}
	return nil
}

func (r *State) recordBattleEarnings(earned map[string]Earnings) error {
	if len(earned) == 0 {
		return nil
	}
	if r.Records == nil {
		r.Records = make(map[string]BattleRecord)
	}
	for id, e := range earned {
		if !slices.Contains(r.Roster, id) {
			continue
		}
		rec := r.Records[id]
		var err error
		rec.Earned, err = AddEarnings(rec.Earned, e)
		if err != nil {
			return err
		}
		r.Records[id] = rec
	}
	return nil
}

func (r *State) seedBattleStartTimes(joinedAt map[string]time.Time) {
	for _, id := range r.Roster {
		t := joinedAt[id]
		if t.IsZero() {
			continue
		}
		if r.Records == nil {
			r.Records = make(map[string]BattleRecord, len(r.Roster))
		}
		rec := r.Records[id]
		rec.StartedAt = t.UTC()
		r.Records[id] = rec
	}
}

func (r *State) exitBattleSummary(actor string, now time.Time) *BattleSummary {
	rec := r.Records[actor]
	delete(r.Records, actor)
	monsters := slices.Clone(rec.DefeatedMonsters)
	if monsters == nil {
		monsters = []DefeatedMonster{}
	}
	started := rec.StartedAt
	if started.IsZero() {
		started = r.StartedAt
	}
	duration := 0
	if !started.IsZero() {
		duration = max(0, int(now.Sub(started)/time.Second))
	}
	return &BattleSummary{
		TotalDamage:      rec.TotalDamage,
		MaxDamage:        rec.MaxDamage,
		KOCount:          rec.KOCount,
		DefeatedMonsters: monsters,
		Experience:       rec.Earned.EXP,
		Gold:             rec.Earned.Gold,
		Crystals:         rec.Earned.Crystals,
		DurationSeconds:  duration,
	}
}
