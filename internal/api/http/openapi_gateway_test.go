package http_test

import (
	"encoding/json"
	"strings"
	"testing"

	gamehttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/dungeon"
	"github.com/witchcraze/party2re/internal/testutil/openapitest"
)

var checkOpenAPIPayload = openapitest.CheckPayload

func TestOpenAPIPayloadComposition(t *testing.T) {
	for _, tc := range []struct {
		name, schema, valid, invalid string
	}{
		{"allOf", `{"allOf":[{"type":"integer"},{"minimum":1}]}`, `1`, `0`},
		{"if/then", `{"if":{"properties":{"kind":{"const":"selected"}}},"then":{"required":["id"]}}`, `{"kind":"selected","id":"1"}`, `{"kind":"selected"}`},
		{"not", `{"not":{"required":["subject"]}}`, `{"kind":"town"}`, `{"subject":{}}`},
		{"oneOf no match", `{"oneOf":[{"type":"integer"},{"type":"null"}]}`, `null`, `"1"`},
		{"oneOf multiple matches", `{"oneOf":[{"type":"integer"},{"minimum":1}]}`, `0`, `1`},
		{"oneOf siblings", `{"type":"integer","oneOf":[{"const":1},{"const":"1"}]}`, `1`, `"1"`},
		{"anyOf siblings", `{"type":"integer","anyOf":[{"const":1},{"const":"1"}]}`, `1`, `"1"`},
		{"open by default", `{"type":"object","properties":{"id":{"type":"string"}}}`, `{"id":"1","extra":true}`, `{"id":1,"extra":true}`},
		{"explicitly open", `{"type":"object","properties":{"id":{"type":"string"}},"additionalProperties":true}`, `{"id":"1","extra":true}`, `{"id":1,"extra":true}`},
		{"typed additional properties", `{"type":"object","additionalProperties":{"type":"integer"}}`, `{"extra":1}`, `{"extra":true}`},
		{"conditional siblings", `{"properties":{"kind":{"const":"selected"},"id":{"type":"string"}},"additionalProperties":false,"if":{"properties":{"kind":{"const":"selected"}}},"then":{"required":["id"],"properties":{"id":{"minLength":1}}}}`, `{"kind":"selected","id":"1"}`, `{"kind":"selected","id":""}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := decodeGatewayFixture(t, tc.schema).(map[string]any)
			if err := checkOpenAPIPayload(nil, schema, decodeGatewayFixture(t, tc.valid)); err != nil {
				t.Fatalf("valid payload: %v", err)
			}
			if err := checkOpenAPIPayload(nil, schema, decodeGatewayFixture(t, tc.invalid)); err == nil {
				t.Fatal("accepted invalid payload")
			}
		})
	}
}

func TestOpenAPIGatewayResultConditions(t *testing.T) {
	schemas := gatewayFixtureSchemas(t)
	schema := schemas["CharacterActionSuccess"].(map[string]any)
	// Null context represents a committed action whose refresh failed.
	rescue := decodeGatewayFixture(t, `{"success":true,"action":"rescue_request","result":{"id":"rescue","character_id":"hero","reason":"stuck","penalty_seconds":180,"created_at":"2026-01-01T00:00:00Z"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
	if err := checkOpenAPIPayload(schemas, schema, rescue); err != nil {
		t.Fatalf("valid rescue result: %v", err)
	}
	rescue["action"] = "player_inspect"
	if err := checkOpenAPIPayload(schemas, schema, rescue); err == nil {
		t.Fatal("accepted a rescue result for player_inspect")
	}
	inspectResult, err := json.Marshal(gamehttp.PlayerInspection{Gems: []string{}, GemNames: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	inspect := decodeGatewayFixture(t, string(inspectResult))
	record := rescue["result"]
	rescue["result"] = inspect
	if err := checkOpenAPIPayload(schemas, schema, rescue); err != nil {
		t.Fatalf("valid player inspection: %v", err)
	}
	rescue["action"] = "rescue_request"
	if err := checkOpenAPIPayload(schemas, schema, rescue); err == nil {
		t.Fatal("accepted a player inspection for rescue_request")
	}
	rescue["result"] = record
	delete(record.(map[string]any), "id")
	if err := checkOpenAPIPayload(schemas, schema, rescue); err == nil {
		t.Fatal("accepted a rescue result without its ID")
	}

	t.Run("adventure and runs conditions", func(t *testing.T) {
		recoverPayload := decodeGatewayFixture(t, `{"success":true,"action":"run_recover","result":null,"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, recoverPayload); err != nil {
			t.Fatalf("valid null run_recover result: %v", err)
		}
		recoverPayload["result"] = decodeGatewayFixture(t, `{}`)
		if err := checkOpenAPIPayload(schemas, schema, recoverPayload); err == nil {
			t.Fatal("accepted empty object for run_recover")
		}

		leavePayload := decodeGatewayFixture(t, `{"success":true,"action":"party_leave","result":{"message":"戦闘から逃げ出しました"},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, leavePayload); err != nil {
			t.Fatalf("valid party_leave result: %v", err)
		}
		leavePayload["result"].(map[string]any)["extra"] = true
		if err := checkOpenAPIPayload(schemas, schema, leavePayload); err == nil {
			t.Fatal("accepted undocumented property on RoomLeaveResult")
		}

		receiptPayload := decodeGatewayFixture(t, `{"success":true,"action":"run_chest","result":{"run_id":"run","command_id":"c1","version":2,"round":1,"disposition":"","box":{"id":"box-1","name":"宝箱","combat":{"hp":1000}},"recipient":{"pending":{"experience":0,"gold":0,"crystals":0},"conditional":{"experience":0,"gold":0,"crystals":0},"applied":{"experience":0,"gold":0,"crystals":0},"inspected":0},"inspections":[],"monster_tames":[]},"context":null,"context_error":{"code":"CONTEXT_REFRESH_FAILED","message":"refresh failed"}}`).(map[string]any)
		if err := checkOpenAPIPayload(schemas, schema, receiptPayload); err == nil {
			t.Fatal("accepted internal combat field on RunTreasureBox")
		}
	})
}

func TestOpenAPIDungeonRunObservation(t *testing.T) {
	schemas := gatewayFixtureSchemas(t)
	schema := schemas["RunSceneData"].(map[string]any)["properties"].(map[string]any)["dungeon"].(map[string]any)
	view := dungeon.RoomObservation{
		DungeonID: "map13", Round: 2, RoundLimit: 100, Floor: 1, FloorName: "Altar",
		Map: &dungeon.MapView{Radius: 1, Tiles: [][]string{{"floor"}}},
	}
	for _, tc := range []struct {
		name    string
		target  *dungeon.ChannelTarget
		withMap bool
	}{
		{"ordinary", nil, true},
		{"disclosed target", &dungeon.ChannelTarget{Channels: []string{"red"}, RerolledSince: true}, true},
		{"unavailable map", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observed := view
			observed.ChannelTarget = tc.target
			if !tc.withMap {
				observed.Map = nil
			}
			body, err := json.Marshal(observed)
			if err != nil {
				t.Fatal(err)
			}
			payload := decodeGatewayFixture(t, string(body)).(map[string]any)
			if err := checkOpenAPIPayload(schemas, schema, payload); err != nil {
				t.Fatal(err)
			}
			delete(payload, "map")
			if err := checkOpenAPIPayload(schemas, schema, payload); err == nil {
				t.Fatal("accepted a Dungeon observation without its map field")
			}
		})
	}
}

func gatewayFixtureSchemas(t *testing.T) map[string]any {
	t.Helper()
	root := decodeGatewayFixture(t, string(gamehttp.OpenAPISpec())).(map[string]any)
	return root["components"].(map[string]any)["schemas"].(map[string]any)
}

func decodeGatewayFixture(t *testing.T, raw string) any {
	t.Helper()
	var value any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}
