package main

import (
	"fmt"
	"strings"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/challenge"
	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/store"
	"github.com/witchcraze/party2re/internal/town"
	"github.com/witchcraze/party2re/internal/wallpaper"
)

func catalog() (manifest, error) {
	m := manifest{Format: 1, Images: map[string]assets.Subject{}, Displays: map[string]assets.Display{
		"person":     {Narrow: "40", Wide: "48", Ratio: "1:1", Recommended: 160},
		"small":      {Narrow: "40", Wide: "48", Ratio: "1:1", Recommended: 160},
		"medium":     {Narrow: "60", Wide: "72", Ratio: "1:1", Recommended: 240},
		"large":      {Narrow: "80", Wide: "96", Ratio: "1:1", Recommended: 320},
		"item":       {Narrow: "32", Wide: "32", Ratio: "1:1", Recommended: 128},
		"mark":       {Narrow: "16", Wide: "16", Ratio: "1:1", Recommended: 64},
		"background": {Narrow: "fill", Wide: "fill", Ratio: "16:9 to 3:1", Recommended: 1536},
		"aura":       {Narrow: "60", Wide: "72", Ratio: "1:1", Recommended: 240},
		"curse":      {Narrow: "target", Wide: "target", Ratio: "1:1", Recommended: 320},
	}}
	jobs, err := job.InitialCatalog()
	if err != nil {
		return m, err
	}
	forms := map[string]string{"job-59": "mix", "job-60": "mix", "job-63": "mix", "job-64": "mix", "job-71": "mix", "job-79": "change", "job-82": "ex", "job-84": "ex"}
	for _, j := range jobs.Definitions() {
		for _, gender := range []character.Gender{character.GenderMale, character.GenderFemale} {
			if j.RequiredGender != "" && j.RequiredGender != gender {
				continue
			}
			id := character.JobAppearance(j.ID, gender)
			if id == "" {
				return m, fmt.Errorf("invalid job %q", j.ID)
			}
			m.add(id, "job", j.Name, "person")
			if suffix := forms[j.ID]; suffix != "" {
				m.add(id+"_"+suffix, "job", j.Name+" ("+suffix+")", "person")
			}
		}
	}
	m.add("job_0", "job", "Merged helper", "person")
	m.add("job_0_m", "job", "Shadow (male)", "person")
	m.add("job_0_f", "job", "Shadow (female)", "person")
	if err := m.monsters(); err != nil {
		return m, err
	}
	items, err := item.InitialCatalog()
	if err != nil {
		return m, err
	}
	for n := 1; n <= 38; n++ {
		m.add(fmt.Sprintf("chr_%03d", n), "character", fmt.Sprintf("Character %03d", n), "person")
	}
	for _, d := range items.Definitions() {
		for _, id := range []string{d.Appearance, d.FemaleAppearance} {
			if strings.HasPrefix(id, "chr_") {
				m.add(id, "character", d.Name, "person")
			}
		}
	}
	for id, name := range map[string]string{
		"019": "Sheep", "022": "Frog", "024": "Travelling merchant", "026": "Maid", "029": "Visitor", "030": "White cat", "031": "Black cat",
		"032": "Helper 32", "033": "Helper 33", "038": "Missing monster disguise", "051": "Rebirth", "052": "Divine disguise",
		"060": "Casino hostess", "061": "Name giver", "062": "Shrine maiden", // characters of the places, beside those above
		"098": "Unknown character", "099": "Fallen character",
	} {
		m.add("chr_"+id, "character", name, "person")
	}
	// Store interiors share numbered art with battle dummies and banquet dishes.
	subjects := map[string]string{"001": "Dummy 1", "002": "Dummy 2", "003": "Dummy 3", "010": "Soup", "011": "Tea", "015": "Drink", "016": "Juice", "020": "Meat", "021": "Rice", "022": "Pasta", "023": "Curry"}
	for id, valid := range store.ValidFurnitures {
		if valid {
			name := subjects[id]
			if name == "" {
				name = "Interior " + id
			}
			m.add("item_"+id, "item", name, "item")
		}
	}
	m.add("item_090", "item", "Guardian pillar", "item")
	for _, t := range town.AllTowns() {
		for _, id := range t.HouseStyles {
			m.add("house_"+id, "house", t.Name+" "+id, "item")
		}
	}
	for _, id := range guild.Marks {
		m.add(id, "mark", "Guild mark "+guild.MarkName(id), "mark")
	}
	for _, kind := range guild.MedalKinds() {
		m.add(guild.MedalAppearance(kind), "medal", strings.ReplaceAll(kind, "_", " "), "mark")
	}
	for _, key := range strings.Fields("full playing waiting leader arena challenge dungeon guild vs_king mode_calm mode_hard mode_normal mode_try speed_jikkuri speed_mattari speed_sakusaku") {
		m.add("state_"+key, "state", strings.ReplaceAll(key, "_", " "), "mark")
	}
	// Profile values index the effect table, not its file numbers.
	for i, name := range []string{"Flame", "Wings 1", "Wings 2", "Blue flame", "Black flame", "Wings 3", "Ornament 1", "Ornament 2"} {
		m.add(fmt.Sprintf("effect_%02d", i+1), "effect", name, "aura")
	}
	m.add("effect_901", "effect", "Curse foreground", "curse")
	m.add("effect_902", "effect", "Curse background", "curse")
	return m, m.backgrounds()
}

func (m manifest) add(id, kind, name, display string) {
	m.Images[id] = assets.Subject{Kind: kind, Name: name, Display: display}
}

func (m manifest) backgrounds() error {
	add := func(key, name string) { m.add("bg_"+key, "background", name, "background") }
	for id := range wallpaper.Prices {
		add(wallpaper.Name(id), strings.ReplaceAll(wallpaper.Name(id), "_", " "))
	}
	for _, key := range strings.Fields(`accessory alchemy bank black_market chapel dungeon1 dungeon2 dungeon3 event1 event2 event3 free gem_store god helper join_guild map17_under name_change photo plantation quest reborn takarakuzi u_god
 cosmic antlion burn phantom grave library fortress sanctuary snow sealed darkness den
 map16_amethyst map16_emerald map16_gibeon map16_ruby map16_sapphire map16_topaz`) {
		add(key, strings.ReplaceAll(key, "_", " "))
	}
	stages, err := adventure.InitialStageCatalog()
	if err != nil {
		return err
	}
	for _, s := range stages.Stages() {
		n := strings.TrimPrefix(strings.TrimPrefix(s.ID, "stage-"), "0")
		if len(s.Seasons) == 0 {
			add("stage"+n, s.Name)
		}
		for i, season := range s.Seasons {
			add(fmt.Sprintf("stage%s_%d", n, i+1), s.Name+" "+season.Season)
		}
	}
	for _, d := range dungeon.DefaultDungeonCatalog() {
		add("map"+strings.TrimPrefix(d.ID, "native-map-"), d.Name)
	}
	tiers, err := challenge.LoadTiers()
	if err != nil {
		return err
	}
	for id, t := range tiers {
		add("challenge"+id, t.Name)
	}
	return nil
}
