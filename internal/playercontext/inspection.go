package playercontext

import (
	"context"
	"errors"
	"fmt"

	"github.com/witchcraze/party2re/internal/core/character"
)

// PublicLocation contains only the coarse whereabouts visible to other players.
type PublicLocation struct {
	Kind                 string `json:"kind"`
	SceneID              string `json:"scene_id,omitempty"`
	HomeOwnerCharacterID string `json:"home_owner_character_id,omitempty"`
	HomeOwnerName        string `json:"home_owner_name,omitempty"`
}

// PublicActivityKind describes a character's viewer-independent activity for
// public whereabouts inspection.
type PublicActivityKind string

const (
	PublicActivityNone   PublicActivityKind = ""
	PublicActivityQuest  PublicActivityKind = "quest"
	PublicActivityHidden PublicActivityKind = "hidden"
)

// PublicActivitySource reports whether a character has viewer-independent
// public activity in one feature.
type PublicActivitySource interface {
	HasPublicActivity(ctx context.Context, characterID string) (bool, error)
}

// PublicActivitySourceFunc adapts a function to PublicActivitySource.
type PublicActivitySourceFunc func(ctx context.Context, characterID string) (bool, error)

func (f PublicActivitySourceFunc) HasPublicActivity(ctx context.Context, characterID string) (bool, error) {
	return f(ctx, characterID)
}

// PublicActivitySources evaluates every required public activity source and
// fails the whole read if any source fails.
type PublicActivitySources []PublicActivitySource

// HasPublicActivity reports whether any source reports public activity.
func (sources PublicActivitySources) HasPublicActivity(ctx context.Context, characterID string) (bool, error) {
	active := false
	for _, source := range sources {
		if source == nil {
			continue
		}
		ok, err := source.HasPublicActivity(ctx, characterID)
		if err != nil {
			return false, err
		}
		active = active || ok
	}
	return active, nil
}

// PublicActivityReader reveals coarse activity admission only, without an owner identity or run details.
type PublicActivityReader func(context.Context, string) (PublicActivityKind, error)

func WithPublicActivities(read PublicActivityReader) func(*Service) {
	return func(s *Service) { s.publicActivities = read }
}

// InspectLocation requires WithPublicActivities. It never queries owned context, validates selected products, or writes.
// A zero PublicLocation means the character has no publicly named whereabouts.
func (s *Service) InspectLocation(ctx context.Context, characterID string) (PublicLocation, error) {
	if err := ctx.Err(); err != nil {
		return PublicLocation{}, err
	}
	if s.publicActivities == nil {
		return PublicLocation{}, errors.New("playercontext: public activities reader is required")
	}
	activity, err := s.publicActivities(ctx, characterID)
	if err != nil {
		return PublicLocation{}, fmt.Errorf("read public activity: %w", err)
	}
	switch activity {
	case PublicActivityQuest:
		return PublicLocation{Kind: "quest"}, nil
	case PublicActivityHidden:
		return PublicLocation{}, nil
	}
	n, err := s.selection(ctx, characterID)
	if err != nil {
		return PublicLocation{}, err
	}
	definition, ok := s.scenes[n.Destination]
	if !ok || (n.Subject != (Subject{}) && n.Subject.Kind != definition.SubjectKind) {
		return PublicLocation{}, ErrInvalidSelection
	}
	// Watching a quest sets a vs_* module in legacy (quest.cgi:1142-1149).
	if n.Destination == "spectate" {
		return PublicLocation{Kind: "quest"}, nil
	}
	// A replay is a window over its place, not a place.
	if n.Destination == "replay" {
		n.Destination = definition.Parent
		definition = s.scenes[n.Destination]
	}
	if definition.HideLocation {
		return PublicLocation{}, nil
	}
	// Home sub-scenes are still inside the home being observed.
	if n.Destination != "home" && definition.Parent != "home" {
		return PublicLocation{Kind: "scene", SceneID: n.Destination}, nil
	}
	ownerID := characterID
	if n.Subject.Kind == "home" {
		ownerID = n.Subject.ID
	}
	owner, err := s.characters.FindByID(ctx, ownerID)
	if err != nil {
		if ownerID != characterID && errors.Is(err, character.ErrNotFound) {
			return PublicLocation{}, nil
		}
		return PublicLocation{}, fmt.Errorf("read home owner: %w", err)
	}
	if _, visitingGod := godVisitScenes[owner.GodVisit]; ownerID == characterID && visitingGod {
		return PublicLocation{}, nil
	}
	return PublicLocation{Kind: "home", HomeOwnerCharacterID: owner.ID, HomeOwnerName: owner.Name}, nil
}
