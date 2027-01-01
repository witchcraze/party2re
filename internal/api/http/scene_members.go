package http

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
)

// PlaceMembers is the per-place member list.
type PlaceMembers interface {
	Refresh(ctx context.Context, place placelog.Place, member placelog.Member, now time.Time) error
	Read(ctx context.Context, place placelog.Place, now time.Time) ([]placelog.Member, error)
}

// PlaceMember is the public projection of a member: the facility NPC first,
// then characters. Character IDs stay server-side.
type PlaceMember struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Color string `json:"color"`
	// Icon is an asset ID, shown where IconURL, the player's avatar, is empty.
	Icon       string `json:"icon"`
	Boss       bool   `json:"boss,omitempty"`
	IconURL    string `json:"icon_url"`
	AuraEffect int    `json:"aura_effect"`
}

// WithPlaceMembers configures the member list refreshed by commands and
// observed by the scenes that keep a place log.
func WithPlaceMembers(members PlaceMembers) Option {
	return func(h *Handler) { h.placeMembers = members }
}

// AppearanceService reads the appearances that characters wear.
type AppearanceService interface {
	battle.AppearanceProvider
	// GetActiveAppearances reads many at once; whoever wears none is not in the map.
	GetActiveAppearances(ctx context.Context, characterIDs []string) (map[string]string, error)
}

// WithAppearances configures the costumes that members of a place are seen in.
func WithAppearances(appearances AppearanceService) Option {
	return func(h *Handler) { h.appearances = appearances }
}

func (h *Handler) readPlaceMembers(ctx context.Context, current playercontext.Result, presentation scenePresentation) ([]PlaceMember, error) {
	out := []PlaceMember{}
	if npc := h.sceneAdapters[current.Snapshot.LocationID].npc; npc != nil && npc.name != "" && !presentation.npcAbsent {
		out = append(out, PlaceMember{Kind: "npc", Name: npc.name, Color: npcColor, Icon: facilityLooks[current.Snapshot.LocationID].npc})
	}
	out = append(out, presentation.members...)
	place, err := h.scenePlace(ctx, current)
	if err != nil {
		return nil, err
	}
	rows, err := h.placeMembers.Read(ctx, place, time.Now())
	if err != nil {
		return nil, err
	}
	for _, m := range rows {
		out = append(out, placeMember(m))
	}
	return out, nil
}

// actorIcons are the asset IDs of the characters' present looks. One who no
// longer exists has none.
func (h *Handler) actorIcons(ctx context.Context, ids []string) (map[string]string, error) {
	characters, err := h.characters.GetPresentations(ctx, ids)
	if err != nil {
		return nil, err
	}
	worn, err := h.appearances.GetActiveAppearances(ctx, slices.Collect(maps.Keys(characters)))
	if err != nil {
		return nil, err
	}
	icons := make(map[string]string, len(characters))
	for id, c := range characters {
		icons[id] = battle.ActorAppearance(worn[id], c.JobID, c.Gender)
	}
	return icons, nil
}

func placeMember(m placelog.Member) PlaceMember {
	return PlaceMember{Kind: "character", Name: m.Name, Color: m.Color, Icon: m.Icon, IconURL: m.IconURL, AuraEffect: m.AuraEffect}
}

// listedPlaceKey holds the placelog.Place whose member list the command's
// preflight refreshed, zero where the actor's place keeps none.
type listedPlaceKey struct{}

// memberPlace is the place that lists the actor, or zero where none does. An
// unavailable scene has no place; its member entry simply expires. A casino room
// keeps no member list (_casino.cgi read_member); its roster is the room view.
func (h *Handler) memberPlace(ctx context.Context, current playercontext.Result) (placelog.Place, error) {
	_, inRoom := activityFact(current, "casino")
	if inRoom || !h.sceneAdapters[current.Snapshot.LocationID].placeLog || (current.Navigation != nil && current.Navigation.Unavailable) {
		return placelog.Place{}, nil
	}
	return h.scenePlace(ctx, current)
}

// refreshArrivedMember lists the actor in the place a command moved it to, as
// legacy auto_reload loads the new place at once (lib/system.cgi idou).
func (h *Handler) refreshArrivedMember(ctx context.Context, current playercontext.Result) (context.Context, error) {
	from, ran := ctx.Value(listedPlaceKey{}).(placelog.Place)
	if !ran {
		return ctx, nil
	}
	place, err := h.memberPlace(ctx, current)
	if err != nil || place == from {
		return ctx, err
	}
	return h.listPlaceMember(ctx, current, place)
}

// refreshPlaceMember lists the actor in its current place before a command
// runs, as legacy read_member precedes the action (party.cgi:19-20). The command
// must run with the returned context.
func (h *Handler) refreshPlaceMember(ctx context.Context, current playercontext.Result) (context.Context, error) {
	place, err := h.memberPlace(ctx, current)
	if err != nil {
		return ctx, err
	}
	return h.listPlaceMember(context.WithValue(ctx, listedPlaceKey{}, place), current, place)
}

// listPlaceMember lists the actor in place, its current memberPlace.
func (h *Handler) listPlaceMember(ctx context.Context, current playercontext.Result, place placelog.Place) (context.Context, error) {
	if place == (placelog.Place{}) {
		return ctx, nil
	}
	characterID, location := current.Snapshot.Character.ID, current.Snapshot.LocationID
	var err error
	if visiting := h.sceneAdapters[location].visiting; visiting != nil {
		if ctx, err = visiting(h, ctx); err != nil {
			return ctx, err
		}
	}
	profile, err := h.characters.GetProfile(ctx, characterID)
	if err != nil {
		return ctx, err
	}
	icon, err := battle.ResolveActorAppearance(ctx, h.appearances, profile.Character)
	if err != nil {
		return ctx, err
	}
	if err := h.placeMembers.Refresh(ctx, place, placelog.Member{
		CharacterID: characterID, Name: profile.Character.Name, Color: profile.Character.Color,
		Icon: icon, IconURL: profile.Profile.AvatarURL, AuraEffect: profile.Profile.AuraEffect,
	}, time.Now()); err != nil {
		return ctx, err
	}
	if refreshed := h.sceneAdapters[location].refreshed; refreshed != nil {
		return ctx, refreshed(h, ctx, place)
	}
	return ctx, nil
}

// registerPresenceRefresh connects presence_refresh, the legacy page reload.
// The dispatcher's preflight member refresh and gameplay save are its whole effect.
func (h *Handler) registerPresenceRefresh() {
	h.actionCommands["presence_refresh"] = actionCommand{prepare: func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
		var none struct{}
		if err := decodeActionParams(raw, nil, &none); err != nil {
			return nil, err
		}
		return func(context.Context, string, string, playercontext.Result) (any, error) { return struct{}{}, nil }, nil
	}}
}
