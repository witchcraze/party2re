package http

import (
	"encoding/json"
	"regexp"
	"testing"

	"github.com/witchcraze/party2re/internal/playercontext"
)

var verbInput = regexp.MustCompile(`\{([^}]*)\}`)

// Every offer publishes the catalog's ＠ name, and a {param} in it is an input of that command.
func TestContextAction_PublishesTheVerb(t *testing.T) {
	h := new(Handler)
	for _, def := range playercontext.DefaultCatalog {
		action, err := h.contextAction(t.Context(), def.ID, nil, playercontext.Result{})
		if err != nil {
			t.Fatalf("%s: %v", def.ID, err)
		}
		if action.Verb != def.LegacyVerb {
			t.Errorf("%s verb = %q, want %q", def.ID, action.Verb, def.LegacyVerb)
		}
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(action.ParamsSchema, &schema); err != nil {
			t.Fatal(err)
		}
		for _, input := range verbInput.FindAllStringSubmatch(action.Verb, -1) {
			if schema.Properties[input[1]] == nil {
				t.Errorf("%s verb %q names no input", def.ID, action.Verb)
			}
		}
	}
}

func TestContextAction_NamesASelectionByWhatItOpens(t *testing.T) {
	for kind, want := range map[string]string{"store": "はいる", "party": "さんか", "room": "さんか", "item": "", "guild": ""} {
		action, err := new(Handler).contextAction(t.Context(), "scene_select", map[string]any{"target_kind": kind}, playercontext.Result{})
		if err != nil || action.Verb != want {
			t.Errorf("selecting a %s = ＠%q, %v; want %q", kind, action.Verb, err, want)
		}
	}
}
