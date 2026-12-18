package main

import (
	"encoding/json"
	"os"
	"slices"
	"sync"
	"testing"

	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/testutil/openapitest"
)

var embeddedOpenAPISpec = sync.OnceValues(func() ([]byte, error) {
	return os.ReadFile("../../internal/api/http/openapi.json")
})

func readOpenAPISpec(t *testing.T) []byte {
	t.Helper()
	data, err := embeddedOpenAPISpec()
	if err != nil {
		t.Fatalf("read embedded OpenAPI spec: %v", err)
	}
	return data
}

func TestProductionSceneRegistryMatchesNavigationSchemas(t *testing.T) {
	pc := newPlayerContext(&coreServices{}, &socServices{}, &econServices{}, &cmbtServices{}, &miscServices{})
	destinations, enterable := []string{}, []string{}
	for _, d := range pc.SceneDefinitions() {
		destinations = append(destinations, d.ID)
		// A confined scene is entered only by its feature command (run_spectate).
		if !d.Confined {
			enterable = append(enterable, d.ID)
		}
		if d.ID == "depot" && (d.Parent != "town" || !d.Pageable || d.CursorPageable || d.SubjectKind != "") {
			t.Fatalf("Depot must use the shared owned facility offset list: %+v", d)
		}
		if d.ID == "blackmarket" && (d.Parent != "oracle" || !d.ParentOnly || d.CanEnter == nil) {
			t.Fatalf("the black market must be entered only from the Oracle shop by qualified characters: %+v", d)
		}
		// Legacy registers these only in one's own home (home.cgi:26-42,73-105).
		if slices.Contains([]string{"home_inbox", "home_outbox", "home_notices", "home_custom_skill", "home_image"}, d.ID) && (d.Parent != "home" || !d.OwnedParentOnly) {
			t.Fatalf("own-Home scenes must be entered only from the actor's own home: %+v", d)
		}
		if d.SubjectKind == "store" && d.SubjectOwned == nil {
			t.Fatalf("store scenes must tell the owner from visitors: %+v", d)
		}
		if d.ID == "chapel" && (d.Parent != "town" || d.Pageable || d.CursorPageable || d.SubjectKind != "") {
			t.Fatalf("Chapel must be an owned facility without subjects or paging: %+v", d)
		}
	}
	if !slices.Contains(destinations, "depot") {
		t.Fatal("production Depot scene is missing")
	}
	if !slices.Contains(destinations, "chapel") {
		t.Fatal("production Chapel scene is missing")
	}
	slices.Sort(destinations)
	if facilities := apihttp.FacilityIDs(); !slices.Equal(facilities, destinations) {
		t.Errorf("HTTP facility registrations and scene definitions disagree: facilities=%v scenes=%v", facilities, destinations)
	}
	var spec map[string]any
	if err := json.Unmarshal(readOpenAPISpec(t), &spec); err != nil {
		t.Fatal(err)
	}
	checked := 0
	var visit func(any)
	visit = func(node any) {
		switch node := node.(type) {
		case map[string]any:
			if values, ok := node["enum"].([]any); ok && slices.Contains(values, any("town")) && slices.Contains(values, any("bank")) {
				got := make([]string, 0, len(values))
				for _, value := range values {
					got = append(got, value.(string))
				}
				slices.Sort(got)
				if !slices.Equal(got, enterable) {
					t.Errorf("navigation schema excludes registered destinations or invents them: %v; registry=%v", got, enterable)
				}
				checked++
			}
			for _, child := range node {
				visit(child)
			}
		case []any:
			for _, child := range node {
				visit(child)
			}
		}
	}
	visit(spec)
	if checked != 4 {
		t.Fatalf("expected enter/page inputs and destination/page metadata contracts, checked %d", checked)
	}
}

// Every scene that selects a subject publishes the list scene_select chooses from.
func TestProductionSubjectScenesPublishTheirChoices(t *testing.T) {
	var spec map[string]any
	if err := json.Unmarshal(readOpenAPISpec(t), &spec); err != nil {
		t.Fatal(err)
	}
	var kinds []any
	var target map[string]any
	for _, raw := range spec["components"].(map[string]any)["schemas"].(map[string]any)["CharacterActionRequest"].(map[string]any)["allOf"].([]any) {
		condition := raw.(map[string]any)
		if condition["if"].(map[string]any)["properties"].(map[string]any)["action"].(map[string]any)["const"] != "scene_select" {
			continue
		}
		inputs := condition["then"].(map[string]any)["properties"].(map[string]any)["params"].(map[string]any)["properties"].(map[string]any)
		kinds = inputs["target_kind"].(map[string]any)["enum"].([]any)
		target = inputs["target_id"].(map[string]any)
	}
	lists := target["x-source"].([]any)
	used := make([]bool, len(lists))
	pc := newPlayerContext(&coreServices{}, &socServices{}, &econServices{}, &cmbtServices{}, &miscServices{})
	for _, d := range pc.SceneDefinitions() {
		if d.SubjectKind == "" || d.InheritsSubject || d.Confined {
			continue
		}
		if !slices.Contains(kinds, any(d.SubjectKind)) {
			t.Errorf("scene_select.target_kind lacks %s of %s", d.SubjectKind, d.ID)
		}
		found := false
		for i, list := range lists {
			if openapitest.SceneSource(spec, "facility", d.ID, list.(map[string]any), target) == nil {
				found, used[i] = true, true
			}
		}
		// #4043 replaces choosing another home by ID with its owner's name.
		if found == (d.ID == "home") {
			t.Errorf("%s publishes a list of selectable subjects: %v", d.ID, found)
		}
	}
	for i, ok := range used {
		if !ok {
			t.Errorf("no subject scene publishes %v", lists[i])
		}
	}
}
