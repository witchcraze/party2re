package http

import (
	"context"
	"slices"
	"testing"

	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
)

// A location-bound Gateway command no facility registers is admitted nowhere.
// Registering the facilities also validates each listed command against the catalog.
func TestEveryLocationBoundGatewayCommandBelongsToAFacility(t *testing.T) {
	definitions := []playercontext.SceneDefinition{}
	for _, id := range FacilityIDs() {
		d := defaultScene(playercontext.SceneDefinition{ID: id, Parent: "town"})
		if id == "town" {
			d.Parent = ""
		}
		definitions = append(definitions, d)
	}
	service := contexttest.NewService(nil, nil, nil, playercontext.WithNavigation(&gatewayNavigationStore{}, definitions...),
		playercontext.WithGodVisitForfeit(func(context.Context, string) error { return nil }),
		playercontext.WithEntryEffects(playercontext.EntryEffects{
			ClaimAlchemy:  func(context.Context, string) (any, error) { return nil, nil },
			OpenOwnRecord: func(context.Context, string, string) (any, error) { return nil, nil },
			Log:           idlePlaceLog{},
		}))
	(&Handler{}).registerScenes(service)
	admitted := []string{}
	for _, d := range service.SceneDefinitions() {
		admitted = append(admitted, d.Actions...)
		admitted = append(admitted, d.SubjectActions...)
		admitted = append(admitted, d.OwnedSubjectActions...)
	}
	for _, def := range playercontext.DefaultCatalog {
		if def.OperationID != "executeCharacterAction" || !def.RequiredGates.Has(playercontext.GateLocationCheck) || def.ActivityKind != "" || def.Category == "navigation" || def.ID == "home_wake" {
			continue
		}
		if !slices.Contains(admitted, def.ID) {
			t.Errorf("%s is admitted by no facility", def.ID)
		}
	}
}
