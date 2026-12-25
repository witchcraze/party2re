package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreequipment "github.com/witchcraze/party2re/internal/core/equipment"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type playerInspectFixture struct {
	*gatewayFixture
	actor, name string
	err         error
	location    *PlayerInspectionLocation
	inspector   *character.Inspector // answers in place of the canned results
}

func (f *playerInspectFixture) InspectPlayer(ctx context.Context, actorID, targetName string) (PlayerInspection, error) {
	f.executions++
	f.actor, f.name = actorID, targetName
	result := character.InspectResult{CharacterID: actorID, Name: "自分", Self: true}
	if targetName == "相手" {
		result = character.InspectResult{CharacterID: "peer", Name: "相手", JobID: "job-33", OldJobID: "job-01"}
	}
	if f.inspector != nil {
		var err error
		if result, err = f.inspector.Inspect(ctx, actorID, "", targetName); err != nil {
			return PlayerInspection{}, err
		}
	}
	return PlayerInspection{InspectResult: result, Gems: []string{}, GemNames: []string{}, Location: f.location}, f.err
}

func TestPlayerInspectGatewayLocation(t *testing.T) {
	for _, tc := range []struct {
		location *PlayerInspectionLocation
		title    string
	}{
		{nil, ""},
		{&PlayerInspectionLocation{PublicLocation: playercontext.PublicLocation{Kind: "quest"}}, "クエスト中"},
		{&PlayerInspectionLocation{PublicLocation: playercontext.PublicLocation{Kind: "scene", SceneID: "town"}}, "交流広場"},
		{&PlayerInspectionLocation{PublicLocation: playercontext.PublicLocation{Kind: "home", HomeOwnerCharacterID: "host", HomeOwnerName: "家主"}}, "家主の家"},
	} {
		f, router := playerInspectRouter(t)
		f.location = tc.location
		status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"player_inspect"}`, nil)
		var result PlayerInspection
		if err := json.Unmarshal(got["result"], &result); err != nil {
			t.Fatal(err)
		}
		if status != 200 || (result.Location == nil) != (tc.location == nil) || result.GemNames == nil {
			t.Fatalf("status=%d result=%+v", status, result)
		}
		if result.Location != nil && result.Location.Title != tc.title {
			t.Fatalf("location=%+v", result.Location)
		}
	}
}

func playerInspectRouter(t *testing.T) (*playerInspectFixture, http.Handler) {
	t.Helper()
	f := &playerInspectFixture{gatewayFixture: newGatewayFixture(t)}
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
		WithPlayerInspect(f), WithJob(&jobTempleFixture{}), WithPlayerContext(playercontext.NewService(f.gatewayFixture, f.gatewayFixture, timertest.NewMemoryService(), StandingIn("town"))), func(h *Handler) { h.homes = f.gatewayFixture })
	if err != nil {
		t.Fatal(err)
	}
	return f, h.Router()
}

func TestPlayerInspectGateway(t *testing.T) {
	for _, tc := range []struct {
		params, name, wantID, wantName string
		wantSelf                       bool
		wantJob, wantOldJob            string
	}{
		{`{}`, "", "hero", "自分", true, "", ""},
		{`{"target_character_name":"相手"}`, "相手", "peer", "相手", false, "賢者", "戦士"},
		{`{"target_character_name":"いない人"}`, "いない人", "hero", "自分", true, "", ""},
	} {
		t.Run(tc.params, func(t *testing.T) {
			f, router := playerInspectRouter(t)
			status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"player_inspect","params":`+tc.params+`}`, nil)
			var result PlayerInspection
			if err := json.Unmarshal(got["result"], &result); err != nil {
				t.Fatal(err)
			}
			if status != 200 || f.executions != 1 || f.actor != "hero" || f.name != tc.name ||
				result.CharacterID != tc.wantID || result.Name != tc.wantName || result.Self != tc.wantSelf ||
				result.JobName != tc.wantJob || result.OldJobName != tc.wantOldJob {
				t.Fatalf("status=%d calls=%d actor=%q name=%q result=%+v: %s", status, f.executions, f.actor, f.name, result, got)
			}
		})
	}
}

type inspectedCharacter struct{}

func (inspectedCharacter) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	return corecharacter.Character{ID: id}, nil
}

func (inspectedCharacter) FindByName(context.Context, string) (corecharacter.Character, error) {
	return corecharacter.Character{}, corecharacter.ErrNotFound
}

type emptySlots struct{}

func (emptySlots) FindByCharacterID(_ context.Context, id string) (coreequipment.Equipment, error) {
	return coreequipment.New(id)
}

type carriedItems []coreitem.Instance

func (c carriedItems) FindByCharacterID(_ context.Context, id string) (coreinventory.Inventory, error) {
	return coreinventory.Inventory{CharacterID: id, Items: c}, nil
}

func TestPlayerInspectGatewayShowsTheHeldTool(t *testing.T) {
	catalog, err := coreitem.InitialCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		id   string
		slot coreitem.Slot
	}{
		"empty hand": {},
		"consumable": {"item-001", coreitem.SlotNone},
		"shield":     {"item-161", coreitem.SlotOffHand},
		"accessory":  {"item-012", coreitem.SlotAccessory},
	} {
		t.Run(name, func(t *testing.T) {
			f, router := playerInspectRouter(t)
			var carried carriedItems
			var want coreitem.Definition
			if tc.id != "" {
				if want, err = catalog.FindByID(tc.id); err != nil || want.Slot != tc.slot {
					t.Fatalf("%s: slot %q, %v", tc.id, want.Slot, err)
				}
				carried = carriedItems{{ID: "held", DefinitionID: tc.id, Quantity: 1}}
			}
			f.inspector = &character.Inspector{Characters: inspectedCharacter{}, Equipment: emptySlots{}, Inventory: carried, Items: catalog}
			status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"player_inspect"}`, nil)
			var result PlayerInspection
			if err := json.Unmarshal(got["result"], &result); err != nil {
				t.Fatal(err)
			}
			if status != 200 || (result.Accessory != nil) != (tc.id != "") {
				t.Fatalf("status=%d: %s", status, got["result"])
			}
			if tool := result.Accessory; tool != nil && (tool.DefinitionID != tc.id || tool.Name != want.Name) {
				t.Fatalf("got %+v, want %s %s", tool, tc.id, want.Name)
			}
		})
	}
}

func TestPlayerInspectGatewayStrictParamsAndFailures(t *testing.T) {
	for _, params := range []string{`null`, `[]`, `{"character_id":"other"}`, `{"extra":1}`, `{"target_character_id":"peer"}`, `{"target_character_id":null}`, `{"target_character_name":7}`} {
		f, router := playerInspectRouter(t)
		status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"player_inspect","params":`+params+`}`, nil)
		if status != 400 || f.executions != 0 {
			t.Fatalf("%s: status=%d calls=%d: %s", params, status, f.executions, got)
		}
		assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
	}
	// A storage failure is never reported as a missing target.
	f, router := playerInspectRouter(t)
	f.err = errors.New("private storage failure")
	status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"player_inspect","params":{"target_character_name":"相手"}}`, nil)
	if status != 500 {
		t.Fatalf("status=%d: %s", status, got)
	}
	assertGatewayError(t, got, "EXECUTION_FAILED")
}
