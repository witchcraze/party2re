package playercontext

import (
	"context"
	"log/slog"

	"github.com/witchcraze/party2re/internal/placelog"
)

const (
	sceneAlchemy         = "alchemy"
	sceneAdventureRecord = "home_adventure_record"
)

// EntryLog appends the rows of a delivery that entering a scene makes public.
type EntryLog interface {
	Append(ctx context.Context, place placelog.Place, entries ...placelog.Entry) error
}

// EntryEffects are the feature operations scene_enter runs. Each returns the
// feature's own result, or nil when it had nothing to deliver, and delivers
// once however often it runs.
type EntryEffects struct {
	ClaimAlchemy  func(ctx context.Context, characterID string) (any, error)
	OpenOwnRecord func(ctx context.Context, playerID, characterID string) (any, error)
	Log           EntryLog
}

// WithEntryEffects configures EnterScene. A service with either scene requires it.
func WithEntryEffects(effects EntryEffects) func(*Service) {
	return func(s *Service) { s.entryEffects = effects }
}

// SceneEntry is the saved selection and what the entry delivered, if anything.
type SceneEntry struct {
	Selection Selection
	Delivered any
}

// EnterScene is scene_enter: it saves the selection, then runs the scene's
// feature effect, so a rejected entry has none. The move stays committed when
// the effect fails: the error then comes with the saved selection. claimRows
// renders the log rows of a delivered synthesis; a nil claimRows or no rows logs
// nothing, and losing them is display-only.
func (s *Service) EnterScene(ctx context.Context, playerID, actorID, destination string, claimRows func(delivered any) []placelog.Entry) (SceneEntry, error) {
	selection, err := s.Enter(ctx, playerID, actorID, destination)
	if err != nil {
		return SceneEntry{}, err
	}
	entry := SceneEntry{Selection: selection}
	switch selection.Destination {
	case sceneAdventureRecord:
		// Only the owner's own record unlocks rewards (adventure_record.cgi add_event).
		if selection.Subject == (Subject{}) || selection.Subject.ID == actorID {
			entry.Delivered, err = s.entryEffects.OpenOwnRecord(ctx, playerID, actorID)
		}
	case sceneAlchemy:
		entry.Delivered, err = s.entryEffects.ClaimAlchemy(ctx, actorID)
		if err != nil || entry.Delivered == nil || claimRows == nil {
			break
		}
		rows := claimRows(entry.Delivered)
		if len(rows) == 0 {
			break
		}
		// finish replaces the input with an unregistered ＠ line, so legacy logs
		// the delivery (alchemy.cgi:17,185; party.cgi:20-25).
		place := placelog.Place{Kind: placelog.KindFacility, ID: sceneAlchemy}
		if logErr := s.entryEffects.Log.Append(ctx, place, rows...); logErr != nil {
			slog.WarnContext(ctx, "place log append failed", slog.String("place", place.Kind+":"+place.ID), slog.String("error", logErr.Error()))
		}
	}
	return entry, err
}
