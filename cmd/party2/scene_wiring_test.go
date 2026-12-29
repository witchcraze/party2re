package main

import (
	"net/http"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

func sceneTestContext(core *coreServices, misc *miscServices) *playercontext.Service {
	return newPlayerContext(core, contextSocServices(), &econServices{}, &cmbtServices{normal: &adventure.NormalRunService{}}, misc, 0)
}

// contextSocServices has the social services newPlayerContext needs while it wires.
func contextSocServices() *socServices {
	return &socServices{timer: timertest.NewMemoryService(), guild: &guild.Service{}}
}

// TestCompositionEveryOfferedSceneObservesThroughProductionServices enters every
// destination the town and each entered scene offer, so a production scene reader
// or an admitted command without a connected handler fails here.
func TestCompositionEveryOfferedSceneObservesThroughProductionServices(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, hero := a.register()

	entered := map[string]bool{}
	var visit func(parentID string, parent scenarioContext)
	visit = func(parentID string, parent scenarioContext) {
		t.Helper()
		ids := []string{}
		for {
			nav := parent.nav(t)
			for _, d := range nav.Destinations {
				ids = append(ids, d.ID)
			}
			// Other scenes page their own lists (guilds, wares), not destinations.
			if len(nav.Destinations) == 0 || !nav.hasNext() {
				break
			}
			parent = a.command(token, hero, "scene_page", nav.Page.Next, http.StatusOK).Context
		}
		// Reverse order starts on the last page just listed; each return
		// reopens the first page, from which entry pages forward.
		for _, id := range slices.Backward(ids) {
			// The walk spans HTTP rate-limit windows; each move's action wait is elapsed below.
			a.resetRateLimits(token)
			var scene scenarioContext
			for current := parent; ; current = a.command(token, hero, "scene_page", current.nav(t).Page.Next, http.StatusOK).Context {
				nav := current.nav(t)
				if i := slices.IndexFunc(nav.Destinations, func(d scenarioDestination) bool { return d.ID == id }); i >= 0 {
					scene = a.command(token, hero, "scene_enter", nav.Destinations[i].EnterParams, http.StatusOK).Context
					a.elapseActionWait(hero)
					break
				}
				if !nav.hasNext() {
					t.Fatalf("%s is no longer offered by %s", id, parentID)
				}
			}
			entered[id] = true
			first, second := a.context(token, hero), a.context(token, hero)
			if first.Character != second.Character {
				t.Fatalf("observing %s changed the character:\n%+v\n%+v", id, first.Character, second.Character)
			}
			firstNav := first.nav(t)
			if scene.Scene.LocationID != id || first.Scene.LocationID != id || firstNav.Parent != parentID {
				t.Fatalf("entering %s observed location %q/%q with parent %q; want parent %q",
					id, scene.Scene.LocationID, first.Scene.LocationID, firstNav.Parent, parentID)
			}
			visit(id, first)
			if parent = a.command(token, hero, "scene_back", map[string]any{}, http.StatusOK).Context; parent.Scene.LocationID != parentID {
				t.Fatalf("scene_back from %s observed %s; want %s", id, parent.Scene.LocationID, parentID)
			}
			a.elapseActionWait(hero)
		}
	}
	visit("town", a.context(token, hero))

	// Ungated scenes must have been offered; gated ones (CanEnter) appear only
	// to qualified characters, so the scenario does not force them.
	pc := sceneTestContext(&coreServices{}, &miscServices{})
	for _, d := range pc.SceneDefinitions() {
		// A confined scene is entered by its feature command, not offered.
		if d.ID != "town" && d.CanEnter == nil && !d.Confined && !entered[d.ID] {
			t.Errorf("registered destination %s was never offered", d.ID)
		}
	}
}
