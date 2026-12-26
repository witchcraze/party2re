package runhost

import (
	"context"
	"errors"

	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/placelog"
)

// commentLabel names plain text in the operation list; legacy lists no action for it.
const commentLabel = "発言"

// Talk reports an operation anyone in the room may submit, fallen members and
// spectators included: Speak or a screenshot runs it, never Command.
func (k OperationKind) Talk() bool {
	return k == OperationComment || k == OperationWhisper || k == OperationScreenshot
}

// Speech is a comment, or with RecipientID a whisper, in the room a member's
// run ID or a spectator's room ID names.
type Speech struct {
	PlayerID, ActorID, RoomID string
	Text, RecipientID         string
}

// Speak writes a row to the room's log, which renews the room (write_comment).
// A member's whisper waits for its action interval; a comment never does
// (_battle.cgi:640–649).
// Transaction: WithRunForUpdate. Lock Order: runs(0) -> Replay source; no character locks.
func (s *Service[R, P]) Speak(ctx context.Context, speech Speech) error {
	speaker, err := s.ownedCharacter(ctx, speech.PlayerID, speech.ActorID)
	if err != nil {
		return err
	}
	found, err := s.roomRun(ctx, speech.RoomID)
	if err != nil {
		return err
	}
	if found == nil {
		return ErrNotFound
	}
	runID := P(found).Host().ID
	return s.cfg.Store.WithRunForUpdate(ctx, runID, false, func(ctx context.Context) error {
		run, err := s.cfg.Store.FindRun(ctx, runID)
		if err != nil {
			return err
		}
		if run == nil {
			return ErrNotFound
		}
		r := P(run).Host()
		if r.TimedOut {
			return ErrNotFound
		}
		if !r.Enrolled(speaker.ID) && !r.Admission.AllowSpectators {
			return ErrNotParticipant
		}
		now := s.cfg.Clock.Now()
		if speech.RecipientID != "" {
			if err := s.ready(r, speaker.ID, now); err != nil {
				return err
			}
		}
		scene := s.beginScene(run, id.New(), speaker.ID)
		r.writeLog(s.logLimit(), LogRow{Entry: placelog.Entry{OccurredAt: now, SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: speaker.ID,
			Name: speaker.Name, Color: speaker.Color, Text: speech.Text, RecipientCharacterID: speech.RecipientID}})
		r.LastActivity = now
		if err := s.stageScene(ctx, r, scene, r.visibleLog("")); err != nil {
			return err
		}
		return s.cfg.Store.SaveRunLog(ctx, *run)
	})
}

// Speak asks every kind's host; the first that holds the room decides.
func (h Hosts) Speak(ctx context.Context, speech Speech) error {
	for _, host := range h {
		if err := host.Speak(ctx, speech); !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return ErrNotFound
}

// Invite is a member's round-0 ＠さそう>name, which the Gateway has written to
// the quest lobby; Lobby is that log, newest first.
type Invite struct {
	PlayerID, ActorID, RunID string
	Lobby                    []placelog.Entry
}

// RecordInvite stages an invitation's scene. Legacy leaves the room's log
// untouched but points the scene's comment window at the quest lobby
// (_skill.cgi:769–777, system.cgi:194–208). A kind without Replay, or a run
// the actor left or started since, records nothing.
// Transaction: WithRunForUpdate. Lock Order: runs(0) -> Replay source; no character locks.
func (s *Service[R, P]) RecordInvite(ctx context.Context, inv Invite) error {
	if s.cfg.Scenes == nil {
		return nil
	}
	speaker, err := s.ownedCharacter(ctx, inv.PlayerID, inv.ActorID)
	if err != nil {
		return err
	}
	return s.cfg.Store.WithRunForUpdate(ctx, inv.RunID, false, func(ctx context.Context) error {
		run, err := s.cfg.Store.FindRun(ctx, inv.RunID)
		if err != nil || run == nil {
			return err
		}
		r := P(run).Host()
		if r.TimedOut || r.Round != 0 || !r.Enrolled(speaker.ID) {
			return nil
		}
		lobby := make([]LogRow, len(inv.Lobby))
		for i, e := range inv.Lobby {
			lobby[i] = LogRow{Entry: e}
		}
		return s.stageScene(ctx, r, s.beginScene(run, id.New(), speaker.ID), lobby)
	})
}

// RecordInvite goes to the host of the run's kind.
func (h Hosts) RecordInvite(ctx context.Context, inv Invite) error {
	host, err := h.owner(ctx, inv.RunID)
	if err != nil {
		return err
	}
	return host.RecordInvite(ctx, inv)
}
