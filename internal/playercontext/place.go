package playercontext

import (
	"cmp"
	"context"
	"log/slog"

	"github.com/witchcraze/party2re/internal/placelog"
)

// WithPlaceDeparture removes a character from the member list of the place it
// leaves (legacy leave_member).
func WithPlaceDeparture(leave func(ctx context.Context, characterID string) error) func(*Service) {
	return func(s *Service) { s.placeLeave = leave }
}

// SelectionPlace is the place where actorID stands under selection n. The guild
// and spectated rooms share the identity of their scene here; their owners know
// the room.
func SelectionPlace(actorID string, n Selection) placelog.Place {
	switch {
	case n.Destination == "home":
		return placelog.Place{Kind: "home", ID: cmp.Or(n.Subject.ID, actorID)}
	case n.Subject.Kind == "store":
		// A store keeps its own log and members, keyed by its owner's lasting
		// store (store.cgi:1,18,26); the district keeps the town's (town1.cgi:11).
		return placelog.Place{Kind: "store", ID: n.Subject.ID}
	}
	return placelog.Place{Kind: placelog.KindFacility, ID: n.Destination}
}

// departPlace runs after the actor's departure committed, so a failure is
// logged and the stale entry expires on its own.
func (s *Service) departPlace(ctx context.Context, actorID string) {
	if err := s.placeLeave(ctx, actorID); err != nil {
		slog.WarnContext(ctx, "place member not removed", slog.String("character_id", actorID), slog.String("error", err.Error()))
	}
}

// deselect drops the room an actor chose and entered, so ＠にげる leads back to
// the list it came from (_casino.cgi:193–194, _battle.cgi:1184–1186). The entry
// committed, so a failure is logged and leaves the room chosen.
func (s *Service) deselect(ctx context.Context, actorID string, n *NavigationObservation) {
	if n == nil || n.Selection.Subject == (Subject{}) {
		return
	}
	if err := s.navigation.Save(ctx, actorID, Selection{Destination: n.Selection.Destination}); err != nil {
		slog.WarnContext(ctx, "entered room not deselected", slog.String("character_id", actorID), slog.String("error", err.Error()))
	}
}
