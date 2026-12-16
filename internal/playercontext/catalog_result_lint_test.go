package playercontext_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/playercontext"
)

// verifyGatewayResults checks that each Gateway command has exactly one
// CharacterActionSuccess condition referencing a named result schema.
func verifyGatewayResults(spec *openAPISpec) []string {
	var errs []string
	count := make(map[string]int)
	for i, condition := range spec.Components.Schemas["CharacterActionSuccess"].AllOf {
		id, err := actionDiscriminator(spec, condition)
		if err != nil {
			errs = append(errs, fmt.Sprintf("result condition %d: %v", i, err))
			continue
		}
		count[id]++
		var result openAPISchema
		if condition.Then != nil {
			result = condition.Then.Properties["result"]
		}
		if result.Ref == "" {
			errs = append(errs, fmt.Sprintf("result condition for %q must reference a result schema", id))
		} else if _, err := resolveSchema(spec, result); err != nil {
			errs = append(errs, fmt.Sprintf("result condition for %q: %v", id, err))
		}
	}
	gateway := make(map[string]bool)
	for _, act := range playercontext.DefaultCatalog {
		if act.OperationID != "executeCharacterAction" {
			continue
		}
		gateway[act.ID] = true
		switch count[act.ID] {
		case 1:
		case 0:
			errs = append(errs, fmt.Sprintf("missing result condition for %q", act.ID))
		default:
			errs = append(errs, fmt.Sprintf("found %d result conditions for %q; require exactly one", count[act.ID], act.ID))
		}
	}
	for id := range count {
		if !gateway[id] {
			errs = append(errs, fmt.Sprintf("result condition for unknown Gateway command %q", id))
		}
	}
	return errs
}

func TestCatalog_GatewayResultContracts(t *testing.T) {
	for _, err := range verifyGatewayResults(loadOpenAPISpec(t)) {
		t.Error(err)
	}
}

func TestCatalog_GatewayResultDiagnostics(t *testing.T) {
	tests := []struct {
		name, want string
		mutate     func(*openAPISpec)
	}{
		{"duplicate", `found 2 result conditions for "rescue_request"`, func(s *openAPISpec) {
			schema := s.Components.Schemas["CharacterActionSuccess"]
			schema.AllOf = append(schema.AllOf, schema.AllOf...)
			s.Components.Schemas["CharacterActionSuccess"] = schema
		}},
		{"missing", `missing result condition for "scene_back"`, func(s *openAPISpec) {
			schema := s.Components.Schemas["CharacterActionSuccess"]
			schema.AllOf = slices.DeleteFunc(slices.Clone(schema.AllOf), func(c openAPISchema) bool {
				return c.If != nil && string(c.If.Properties["action"].Const) == `"scene_back"`
			})
			s.Components.Schemas["CharacterActionSuccess"] = schema
		}},
		{"unknown condition", `unknown Gateway command "no_such_action"`, func(s *openAPISpec) {
			s.Components.Schemas["CharacterActionSuccess"].AllOf[0].If.Properties["action"] = openAPISchema{Const: []byte(`"no_such_action"`)}
		}},
		{"malformed", "malformed action discriminator", func(s *openAPISpec) {
			s.Components.Schemas["CharacterActionSuccess"].AllOf[0].If = nil
		}},
		{"inline result", "must reference a result schema", func(s *openAPISpec) {
			s.Components.Schemas["CharacterActionSuccess"].AllOf[0].Then.Properties["result"] = openAPISchema{Type: "object"}
		}},
		{"unresolved", "unresolved schema reference", func(s *openAPISpec) {
			s.Components.Schemas["CharacterActionSuccess"].AllOf[0].Then.Properties["result"] = openAPISchema{Ref: "#/components/schemas/Missing"}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spec := loadOpenAPISpec(t)
			tc.mutate(spec)
			errs := verifyGatewayResults(spec)
			if !slices.ContainsFunc(errs, func(e string) bool { return strings.Contains(e, tc.want) }) {
				t.Fatalf("want %q, got %v", tc.want, errs)
			}
		})
	}
}
