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

// Every ongoing work type and default fallback the context returns has Japanese
// and English labels in the browser dictionaries.
func TestBrowserNamesEveryOngoingAction(t *testing.T) {
	ja := loadLocale(t, "ja.json")
	en := loadLocale(t, "en.json")

	if got := ongoingActionLabel("home_sleep"); got != "休息中" {
		t.Fatalf("ongoingActionLabel(home_sleep) = %q, want 休息中", got)
	}
	if got := ongoingActionLabel("unknown_work"); got != defaultOngoingActionLabel {
		t.Fatalf("ongoingActionLabel(unknown_work) = %q, want %q", got, defaultOngoingActionLabel)
	}
	if ja["ongoing.pending"] != defaultOngoingActionLabel {
		t.Errorf("ja ongoing.pending = %q, want %q", ja["ongoing.pending"], defaultOngoingActionLabel)
	}
	if strings.TrimSpace(en["ongoing.pending"]) == "" {
		t.Errorf("en ongoing.pending is empty")
	}
	for actionType, wantJa := range ongoingActionLabels {
		key := "ongoing." + actionType
		if ja[key] != wantJa {
			t.Errorf("ja %s = %q, want %q", key, ja[key], wantJa)
		}
		if strings.TrimSpace(en[key]) == "" {
			t.Errorf("en %s is empty", key)
		}
	}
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
