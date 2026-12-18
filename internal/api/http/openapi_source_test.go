package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/openapitest"
)

// unsourcedInputs still have no source a player can use. Entries are only
// removed, by the Issue named; a new input declares its x-source instead.
var unsourcedInputs = map[string]int{
	"depot_send_item.recipient_character_id":  4007,
	"depot_send_money.recipient_character_id": 4007,
	"gemstore_send.recipient_character_id":    4007,
	"custom_skill_set.gems":                   4042,
	"fleamarket_list.item_id":                 4042,
	"gemstore_appraise.item_id":               4042,
	"store_interior_add.furniture_id":         4042,
	"store_list_barter.item_id":               4042,
	"store_list_gold.item_id":                 4042,
	"store_trade.item_id":                     4042,
	"store_wallpaper.wallpaper":               4042,
	"home_profile_update.bio_data":            4044,
	"player_inspect.target_character_id":      4111,
}

// offer is one scene observation listing a command, with the inputs it templates.
type offer struct {
	kind, location string
	template       map[string]any
}

// commandOffers lists every scene offering each command, from the registry
// alone. scene_select is checked against the production subjects in cmd/party2.
func commandOffers(spec map[string]any) map[string][]offer {
	offers := map[string][]offer{}
	for _, id := range FacilityIDs() {
		f := facilities[id]
		add := func(commands []string, kind string, subject playercontext.Subject) {
			bound := map[string]map[string]any{}
			if f.bind != nil {
				bound = f.bind(playercontext.Selection{Destination: id, Subject: subject}, "actor")
			}
			for _, command := range commands {
				offers[command] = append(offers[command], offer{kind, id, bound[command]})
			}
		}
		selected := playercontext.Subject{Kind: "subject", ID: "selected"}
		add(f.commands, "facility", playercontext.Subject{})
		add(f.subjectCommands, "subject", selected)
		add(f.ownedSubjectCommands, "subject", selected)
		if f.subjectCommands == nil && openapitest.HasScene(spec, "subject", id) {
			add(f.commands, "subject", selected)
		}
	}
	for _, def := range playercontext.DefaultCatalog {
		if def.ActivityKind != "" {
			offers[def.ID] = append(offers[def.ID], offer{"activity", def.ActivityKind, activityTemplate(def, playercontext.Activity{Kind: def.ActivityKind})})
		}
	}
	return offers
}

func TestEveryCommandInputDeclaresItsSource(t *testing.T) {
	spec := sourceSpec(t)
	remaining := maps.Clone(unsourcedInputs)
	offers := commandOffers(spec)
	for command, params := range commandParams() {
		for name, input := range inputsOf(params) {
			err := checkInputSource(spec, offers[command], name, input)
			id := command + "." + name
			if _, listed := remaining[id]; listed {
				if err == nil {
					t.Errorf("%s has a source; remove its exception", id)
				}
				delete(remaining, id)
			} else if err != nil {
				t.Errorf("%s: %v", id, err)
			}
		}
	}
	for id := range remaining {
		t.Errorf("exception for an input that does not exist: %s", id)
	}
}

func TestInputSourceRejectsWrongDeclarations(t *testing.T) {
	spec := sourceSpec(t)
	temple := []offer{{"facility", "job", nil}}
	for name, tc := range map[string]struct {
		offers []offer
		input  string
		want   string
	}{
		"missing":                 {temple, `{"type":"string"}`, "no source"},
		"unknown word":            {temple, `{"type":"string","x-source":"server"}`, "unknown source"},
		"list absent":             {temple, `{"type":"string","x-source":[{"list":"/scene/data/seeds","value":"id"}]}`, "publishes no list"},
		"list absent elsewhere":   {append([]offer{{"facility", "bank", nil}}, temple...), `{"type":"string","x-source":[{"list":"/scene/data/jobs","value":"job_id"}]}`, "publishes no list"},
		"list no scene publishes": {temple, `{"type":"string","x-source":[{"list":"/scene/data/jobs","value":"job_id"},{"list":"/scene/data/seeds","value":"id"}]}`, "no offering scene"},
		"value absent":            {temple, `{"type":"string","x-source":[{"list":"/scene/data/jobs","value":"id"}]}`, `value "id"`},
		"value of another type":   {temple, `{"type":"integer","x-source":[{"list":"/scene/data/jobs","value":"job_id"}]}`, `value "job_id"`},
		"label absent":            {temple, `{"type":"string","x-source":[{"list":"/scene/data/jobs","value":"job_id","label":["title"]}]}`, `label "title"`},
		"price absent":            {temple, `{"type":"string","x-source":[{"list":"/scene/data/jobs","value":"job_id","price":{"field":"price","unit":"gold"}}]}`, `price "price"`},
		"template never bound":    {temple, `{"type":"string","x-source":"template"}`, "does not template"},
		"typed object":            {temple, `{"type":"object","x-source":"player"}`, "cannot render"},
		"typed array":             {temple, `{"type":"array","items":{"type":"string"},"x-source":"player"}`, "cannot render"},
	} {
		t.Run(name, func(t *testing.T) {
			var input map[string]any
			if err := json.Unmarshal([]byte(tc.input), &input); err != nil {
				t.Fatal(err)
			}
			if err := checkInputSource(spec, tc.offers, "input", input); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// checkInputSource validates one input's x-source against the scenes offering it.
func checkInputSource(spec map[string]any, offers []offer, name string, input map[string]any) error {
	source, declared := input["x-source"]
	if !declared {
		if input["enum"] != nil || input["const"] != nil || input["type"] == "boolean" || name == "command_id" {
			return nil
		}
		return errors.New("no source: declare x-source")
	}
	value := input
	if items, ok := input["items"].(map[string]any); ok && input["type"] == "array" {
		value = items
	}
	if !slices.Contains([]any{"string", "integer", "number"}, value["type"]) {
		return fmt.Errorf("the browser cannot render type %v", value["type"])
	}
	switch source := source.(type) {
	case string:
		return checkWordSource(source, offers, name, input)
	case []any:
		return checkListSource(spec, offers, name, source, value)
	}
	return fmt.Errorf("unknown source %v", source)
}

func checkWordSource(source string, offers []offer, name string, input map[string]any) error {
	switch source {
	case "player":
		if input["type"] == "array" {
			return errors.New("the browser cannot render a typed array")
		}
		return nil
	case "template":
		for _, o := range offers {
			if _, ok := o.template[name]; !ok {
				return fmt.Errorf("%s/%s does not template it", o.kind, o.location)
			}
		}
		return nil
	}
	return fmt.Errorf("unknown source %q", source)
}

func checkListSource(spec map[string]any, offers []offer, name string, source []any, value map[string]any) error {
	resolved := make([]error, len(source))
	used := make([]bool, len(source))
	for _, o := range offers {
		if _, templated := o.template[name]; templated {
			continue
		}
		found := false
		for i, raw := range source {
			list, ok := raw.(map[string]any)
			if !ok {
				used[i] = raw == "player"
				continue
			}
			if resolved[i] = openapitest.SceneSource(spec, o.kind, o.location, list, value); resolved[i] == nil {
				found, used[i] = true, true
			}
		}
		if !found {
			return errors.Join(resolved...)
		}
	}
	for i, ok := range used {
		if !ok && len(offers) > 0 {
			return fmt.Errorf("no offering scene publishes %v: %w", source[i], resolved[i])
		}
	}
	return nil
}

func sourceSpec(t *testing.T) map[string]any {
	t.Helper()
	var spec map[string]any
	if err := json.Unmarshal(openapiJSON, &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

func commandParams() map[string]map[string]any {
	params := map[string]map[string]any{}
	for id, raw := range contextParamsSchemas {
		var schema map[string]any
		if err := json.Unmarshal(raw, &schema); err != nil {
			panic(err)
		}
		params[id] = schema
	}
	return params
}

// inputsOf lists a command's inputs; a batch of objects is its line's fields.
func inputsOf(params map[string]any) map[string]map[string]any {
	inputs := map[string]map[string]any{}
	properties, _ := params["properties"].(map[string]any)
	for name, raw := range properties {
		input := raw.(map[string]any)
		items, _ := input["items"].(map[string]any)
		line, _ := items["properties"].(map[string]any)
		if len(line) == 0 {
			inputs[name] = input
		}
		for field, raw := range line {
			inputs[name+"."+field] = raw.(map[string]any)
		}
	}
	return inputs
}
