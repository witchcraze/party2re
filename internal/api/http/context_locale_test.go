package http

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func loadLocale(t *testing.T, name string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile("../../../web/src/locales/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var labels map[string]string
	if err := json.Unmarshal(raw, &labels); err != nil {
		t.Fatal(err)
	}
	return labels
}

// Every default activity and conflict scene title has Japanese and English
// entries under destination.<location_id> so web/src/play.ts localizes it.
func TestBrowserNamesEveryActivitySceneTitle(t *testing.T) {
	ja := loadLocale(t, "ja.json")
	en := loadLocale(t, "en.json")

	for locationID, wantJa := range activitySceneTitles {
		key := "destination." + locationID
		if ja[key] != wantJa {
			t.Errorf("ja %s = %q, want %q", key, ja[key], wantJa)
		}
		if strings.TrimSpace(en[key]) == "" {
			t.Errorf("en %s is empty", key)
		}
	}
}

// Every NPC offered_action that overrides its command's default label has a
// template-specialized English label (action.<action>.<param_value>) in en.json.
func TestBrowserNamesEveryCustomNPCOffer(t *testing.T) {
	en := loadLocale(t, "en.json")

	for id, fac := range facilities {
		if fac.npc == nil || fac.npc.offer == nil || fac.npc.offer.label == "" {
			continue
		}
		offer := fac.npc.offer
		matched := false
		for _, v := range offer.params {
			if s, ok := v.(string); ok && strings.TrimSpace(en["action."+offer.action+"."+s]) != "" {
				matched = true
			}
		}
		if !matched {
			t.Errorf("facility %s custom npcOffer (%s, %q) lacks action.%s.<param> in en.json", id, offer.action, offer.label, offer.action)
		}
	}
}
