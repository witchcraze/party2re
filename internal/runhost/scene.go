package runhost

import (
	"context"
	"log/slog"
	"reflect"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

// SceneView is the part of the screen legacy fixes before an operation runs
// (get_header_data) and the party's display color.
type SceneView struct {
	Title      string
	Floor      int
	Background string
	Color      string
}

// SceneFacts is the room an accepted operation leaves on its actor's screen
// (replay_screen_shot, system.cgi:1499–1521).
type SceneFacts struct {
	RunID, CommandID, ActorID string
	SceneView
	// Field is the shown field's background, empty without one.
	Field string
	// Team is the actor's side; a spectator has none.
	Team string
	// Actors are the room's members in order, unopened boxes last.
	Actors []corebattle.LifetimeActor
	// Log is the log the scene's comment window reads, newest first: the
	// room's, or the quest lobby's for an invitation.
	Log []LogRow
}

// SceneRecorder is Replay's port. The Stage methods join the run's
// transaction; Publish runs after its commit is confirmed.
type SceneRecorder interface {
	StageScene(context.Context, SceneFacts) (appended bool, err error)
	// StageExitCopy freezes the scenes so far for the exiting member; "" means there are none.
	StageExitCopy(ctx context.Context, runID, commandID, recipientID string) (copyID string, err error)
	Publish(ctx context.Context, recipientID string) error
}

// SetWaitingScenes connects pre-run Replay scene adoption for waiting lobbies.
func (s *Service[R, P]) SetWaitingScenes(adopt func(context.Context, string, string) error) {
	s.cfg.WaitingScenes = adopt
}

// beginScene takes the facts an operation's scene shows from before it runs;
// nil means the room records none.
func (s *Service[R, P]) beginScene(run *R, commandID, actor string) *SceneFacts {
	if s.cfg.Scenes == nil {
		return nil
	}
	r := P(run).Host()
	f := &SceneFacts{RunID: r.ID, CommandID: commandID, ActorID: actor, SceneView: s.cfg.SceneView(run), Field: r.Battle.Fields.Current()}
	if a := r.Actor(actor); a != nil {
		f.Team = a.TeamID
	}
	return f
}

// stageScene records the operation after its log rows, with log as the comment
// window: legacy appends a scene exactly when it writes the log (party.cgi:20–27).
func (s *Service[R, P]) stageScene(ctx context.Context, r *State, f *SceneFacts, log []LogRow) error {
	if f == nil {
		return nil
	}
	// Legacy decides whether a field is shown before the operation and which one
	// after it, so a field the operation creates or ends changes the next scene.
	if now := r.Battle.Fields.Current(); f.Field != "" && now != "" {
		f.Field = now
	}
	f.Actors = r.InRoom()
	for _, b := range r.Boxes {
		if b.IsUnopened() {
			f.Actors = append(f.Actors, b.combatActor())
		}
	}
	f.Log = log
	_, err := s.cfg.Scenes.StageScene(ctx, *f)
	return err
}

// publishReplay publishes pending copies after a confirmed member exit,
// including resuming an earlier copy after an empty exit. A failure leaves
// copies pending for a retry of the same command or the character's next exit.
func (s *Service[R, P]) publishReplay(ctx context.Context, receipt *Receipt) {
	if s.cfg.Scenes == nil || (receipt.ReplayCopy == "" && receipt.Disposition != "exit") {
		return
	}
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.cfg.Scenes.Publish(pctx, receipt.Command.ActorID); err != nil {
		if receipt.ReplayCopy != "" {
			receipt.ReplayPending = true
		}
		slog.WarnContext(ctx, "replay publication pending", "error_type", reflect.TypeOf(err).String())
	}
}
