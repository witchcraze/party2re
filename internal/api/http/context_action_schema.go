package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Keep discovery tied to the same ActionID-specific contract as execution and
// the catalog drift gate. Raw fields preserve signed int64 bounds exactly.
var contextParamsSchemas = loadContextParamsSchemas()

func loadContextParamsSchemas() map[string]json.RawMessage {
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				AllOf []struct {
					If struct {
						Properties map[string]struct{ Const json.RawMessage }
					}
					Then struct{ Properties map[string]json.RawMessage }
				}
			}
		}
	}
	if err := json.Unmarshal(openapiJSON, &spec); err != nil {
		panic(err)
	}
	schemas := make(map[string]json.RawMessage)
	for _, condition := range spec.Components.Schemas["CharacterActionRequest"].AllOf {
		var id string
		if err := json.Unmarshal(condition.If.Properties["action"].Const, &id); err != nil {
			panic(err)
		}
		if _, exists := schemas[id]; exists {
			panic("duplicate command schema: " + id)
		}
		schemas[id] = condition.Then.Properties["params"]
	}
	return schemas
}

// selectVerbs names the selection that opens a listed row by the command that
// does so in legacy (_town.cgi:12, quest.cgi:190, casino.cgi:95); an item or a
// guild is only looked at, which has no name.
var selectVerbs = map[string]string{"store": "はいる", "party": "さんか", "room": "さんか"}

func (h *Handler) contextAction(ctx context.Context, id string, template map[string]any, result playercontext.Result) (ContextAction, error) {
	def, ok := actionDefinition(id)
	if !ok {
		return ContextAction{}, fmt.Errorf("unknown offered command: %s", id)
	}
	raw, ok := contextParamsSchemas[id]
	if !ok {
		return ContextAction{}, fmt.Errorf("missing offered command schema: %s", id)
	}
	var schema map[string]json.RawMessage
	if err := json.Unmarshal(raw, &schema); err != nil {
		return ContextAction{}, err
	}
	var properties map[string]map[string]json.RawMessage
	if err := json.Unmarshal(schema["properties"], &properties); err != nil {
		return ContextAction{}, err
	}
	if id == "pvp_create" || id == "gvg_create" {
		properties["target_wins"]["maximum"] = json.RawMessage(strconv.Itoa(runhost.MaxOfferedTargetWins))
	}
	if id == "scene_enter" {
		values := make([]string, 0, len(h.sceneAdapters))
		for destination, adapter := range h.sceneAdapters {
			if adapter.read == nil || slices.ContainsFunc(hiddenEntries, func(e hiddenEntry) bool { return e.destination == destination }) {
				continue
			}
			ok, err := h.enterable(ctx, result, destination)
			if err != nil {
				return ContextAction{}, err
			}
			if ok {
				values = append(values, destination)
			}
		}
		slices.Sort(values)
		enum, err := json.Marshal(values)
		if err != nil {
			return ContextAction{}, err
		}
		properties["destination"]["enum"] = enum
	}
	for name, value := range template {
		property, ok := properties[name]
		if !ok {
			return ContextAction{}, fmt.Errorf("unknown template parameter: %s.%s", id, name)
		}
		constant, err := json.Marshal(value)
		if err != nil {
			return ContextAction{}, err
		}
		property["const"] = constant
	}
	var err error
	schema["properties"], err = json.Marshal(properties)
	if err != nil {
		return ContextAction{}, err
	}
	// Empty-object schemas still carry non-null required arrays.
	schema["required"], err = json.Marshal(append([]string{}, def.RequiredParams...))
	if err != nil {
		return ContextAction{}, err
	}
	encoded, err := json.Marshal(schema)
	if err != nil {
		return ContextAction{}, err
	}
	style := "secondary"
	if def.Category == "adventure" {
		style = "primary"
	}
	verb := def.LegacyVerb
	if id == "scene_select" {
		kind, _ := template["target_kind"].(string)
		verb = selectVerbs[kind]
	}
	return ContextAction{Action: id, Verb: verb, Label: def.Label, Category: def.Category, Style: style,
		RequiredParams: append([]string{}, def.RequiredParams...), ParamsSchema: encoded, ParamsTemplate: template,
		Waits: !(playercontext.ActionWaitGate{}).Allows(def, &result.Snapshot)}, nil
}

// enterable separates a destination the actor may not enter, or one the
// registry lacks, from a failed qualification read, which it returns.
func (h *Handler) enterable(ctx context.Context, result playercontext.Result, destination string) (bool, error) {
	err := h.playerContext.Enterable(ctx, result, destination)
	if errors.Is(err, playercontext.ErrSceneAccessDenied) || errors.Is(err, playercontext.ErrInvalidSelection) {
		return false, nil
	}
	return err == nil, err
}
