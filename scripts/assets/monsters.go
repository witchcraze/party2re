package main

import (
	"fmt"
	"strings"

	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/boss"
	"github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/stagedata"
)

// Only the size classes are retained. Generation needs no original artwork.
func monsterSize(id string) string {
	switch {
	case strings.Contains(" "+small+" ", " "+id+" "):
		return "small"
	case strings.Contains(" "+medium+" ", " "+id+" "):
		return "medium"
	default:
		return "large"
	}
}

const small = "001 002 003 004 006 008 010 011 012 013 015 020 021 022 025 026 027 030 031 032 035 036 038 039 040 041 043 044 046 047 050 052 054 056 058 059 060 061 063 064 065 066 068 070 071 072 074 075 077 078 080 081 083 084 090 091 092 100 101 102 103 105 106 107 108 110 1101 1102 1105 111 114 115 120 1300 1301 1406 1501 160 1601 1602 1604 1605 1606 1607 161 162 163 164 165 180 1801 1802 1807 1808 1809 181 182 1821 190 191 192 193 194 195 196 198 199 200 201 203 206 208 234 900 901 902 903 904 905 906 907 908 912 913 914 918 920 921 930 931 932 934 935 937 941 947"
const medium = "1103 1104 1106 1108 1402 1810 204 207 209 210 211 212 215 217 220 222 223 224 226 229 230 231 232 237 238 240 245 250 254 258 260 923 924 926 948"

func (m manifest) monsters() error {
	stages, err := stagedata.Stages()
	if err != nil {
		return err
	}
	monsters, err := stagedata.Monsters()
	if err != nil {
		return err
	}
	rooms, err := boss.DefaultBossCatalog()
	if err != nil {
		return err
	}
	bosses := dungeon.NativeBossSpecies()
	species := map[string]string{}
	add := func(id, name string) {
		if id != "" && species[id] == "" {
			species[id] = strings.TrimRight(name, "ABCDEFGH")
		}
	}
	byID := map[string]string{}
	for _, enemy := range monsters {
		add(enemy.SpeciesID, enemy.Name)
		byID[enemy.ID] = enemy.SpeciesID
	}
	for _, stage := range stages {
		for _, roster := range append(stage.BossRosters, stage.EXXRoster) {
			for _, id := range roster {
				bosses[byID[id]] = true
			}
		}
	}
	for _, entry := range dungeon.SpeciesEntries() {
		add(entry.SpeciesID, entry.Name)
	}
	for _, room := range rooms {
		for _, b := range room.Bosses {
			add(b.Species, b.Name)
			bosses[b.Species] = true
		}
		for _, enemy := range room.Monsters {
			add(enemy.Species, enemy.Name)
		}
	}
	add("monster-712", "Transformed boss")
	bosses["monster-712"] = true
	for i, kind := range []string{"Plain", "Large", "Small", "Black", "Blue", "Old", "Round", "Sooty", "Gold"} {
		add(fmt.Sprintf("monster-%d", 900+i), kind+" chest")
	}
	for id, name := range species {
		asset := battle.MonsterAppearance(id)
		if !strings.HasPrefix(asset, "mon_") {
			return fmt.Errorf("invalid species %q", id)
		}
		img := assets.Subject{Name: name, Kind: "monster", Display: monsterSize(strings.TrimPrefix(asset, "mon_"))}
		if bosses[id] {
			img.BossDisplay = "large"
		}
		m.Images[asset] = img
	}
	return nil
}
