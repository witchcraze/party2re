package character

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	corescheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/logging"
)

const expiryDay = 24 * time.Hour

// expiryRepo answers the locking read from current, which defaults to the listed evidence.
type expiryRepo struct {
	listed  []RetentionEvidence
	current map[string]RetentionEvidence
	fail    map[string]error
	deleted []string
}

func (r *expiryRepo) ListRetentionEvidence(context.Context) ([]RetentionEvidence, error) {
	return r.listed, r.fail["list"]
}

func (r *expiryRepo) LockRetentionEvidence(_ context.Context, id string) (RetentionEvidence, error) {
	if e, ok := r.current[id]; ok {
		return e, nil
	}
	i := slices.IndexFunc(r.listed, func(e RetentionEvidence) bool { return e.CharacterID == id })
	return r.listed[i], nil
}

func (r *expiryRepo) ExpireAccount(ctx context.Context, playerID string, confirm func(context.Context, string) error) error {
	id := playerID[len("owner-"):]
	if err := r.fail[id]; err != nil {
		return err
	}
	if err := confirm(ctx, id); err != nil {
		return err
	}
	r.deleted = append(r.deleted, id)
	return nil
}

type expiryQueue struct {
	actions []corescheduling.ScheduledAction
}

func (q *expiryQueue) ScheduleWithID(_ context.Context, id, actionType, actorID string, params map[string]string, at time.Time) error {
	q.actions = append(q.actions, corescheduling.ScheduledAction{ID: id, ActionType: actionType, ActorID: actorID, Params: params, ExecuteAt: at, State: corescheduling.StatePending})
	return nil
}

func (q *expiryQueue) FindPendingByActorID(_ context.Context, actorID string) (found []corescheduling.ScheduledAction, _ error) {
	for _, a := range q.actions {
		if a.ActorID == actorID {
			found = append(found, a)
		}
	}
	return found, nil
}

func (q *expiryQueue) RequeuePending(context.Context, corescheduling.ScheduledAction) error {
	return nil
}

var expiryNow = time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)

func newExpiry(t *testing.T, repo *expiryRepo, queue *expiryQueue, retention time.Duration, now time.Time) *InactivityExpiry {
	t.Helper()
	x, err := NewInactivityExpiry(repo, repo, queue, retention, logging.Nop(), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func idleFor(id string, level, jobLevel int, idle time.Duration) RetentionEvidence {
	return RetentionEvidence{PlayerID: "owner-" + id, CharacterID: id, Level: level, JobLevel: jobLevel, LastSave: expiryNow.Add(-idle).Unix()}
}

func TestInactivityExpiryPredicates(t *testing.T) {
	const general, week = 30 * expiryDay, 7 * expiryDay
	for _, tc := range []struct {
		name            string
		level, jobLevel int
		idle, retention time.Duration
		want            bool
	}{
		{"general before", 50, 3, general - time.Second, general, false},
		{"general equal", 50, 3, general, general, false},
		{"general after", 50, 3, general + time.Second, general, true},
		{"beginner equal", 2, 0, week, general, false},
		{"beginner after", 2, 0, week + time.Second, general, true},
		{"level 3 is no beginner", 3, 0, week + time.Second, general, false},
		{"changed job is no beginner", 1, 1, week + time.Second, general, false},
		{"shorter general period wins", 1, 0, 3*expiryDay + time.Second, 3 * expiryDay, true},
	} {
		repo := &expiryRepo{listed: []RetentionEvidence{idleFor("a", tc.level, tc.jobLevel, tc.idle)}}
		if err := newExpiry(t, repo, &expiryQueue{}, tc.retention, expiryNow).Handle(t.Context(), corescheduling.ScheduledAction{}); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := len(repo.deleted) == 1; got != tc.want {
			t.Errorf("%s: deleted = %t, want %t", tc.name, got, tc.want)
		}
	}
}

func TestInactivityExpiryGuards(t *testing.T) {
	const general = 30 * expiryDay
	old := idleFor("old", 50, 3, 40*expiryDay)
	baseline := func(idle time.Duration) RetentionEvidence {
		e := idleFor("baseline", 50, 3, idle)
		e.Baseline = true
		return e
	}
	injected := errors.New("injected")
	for _, tc := range []struct {
		name      string
		repo      expiryRepo
		retention time.Duration
		now       time.Time
		want      []string
		fails     bool
	}{
		{"disabled", expiryRepo{listed: []RetentionEvidence{old}}, 0, expiryNow, nil, false},
		{"rollout general grace", expiryRepo{listed: []RetentionEvidence{old, baseline(general)}}, general, expiryNow, nil, false},
		{"rollout beginner grace", expiryRepo{listed: []RetentionEvidence{old, baseline(7 * expiryDay)}}, 3 * expiryDay, expiryNow, nil, false},
		{"rollout grace over", expiryRepo{listed: []RetentionEvidence{old, baseline(general + time.Second)}}, general, expiryNow, []string{"old", "baseline"}, false},
		{"zero baseline", expiryRepo{listed: []RetentionEvidence{old, {CharacterID: "baseline", Baseline: true}}}, general, expiryNow, nil, true},
		{"future baseline", expiryRepo{listed: []RetentionEvidence{old, baseline(-time.Second)}}, general, expiryNow, nil, true},
		{"unset system clock with a baseline", expiryRepo{listed: []RetentionEvidence{old, baseline(40 * expiryDay)}}, general, time.Unix(0, 0), nil, true},
		{"invalid baseline behind a waiting one", expiryRepo{listed: []RetentionEvidence{baseline(expiryDay), {CharacterID: "zero", Baseline: true}, old}}, general, expiryNow, nil, true},
		{"missing and future clocks are kept and reported", expiryRepo{listed: []RetentionEvidence{{CharacterID: "missing"}, idleFor("future", 1, 0, -time.Second), old}}, general, expiryNow, []string{"old"}, true},
		{"unset system clock", expiryRepo{listed: []RetentionEvidence{old}}, general, time.Unix(0, 0), nil, true},
		{"ownership changed", expiryRepo{listed: []RetentionEvidence{old}, current: map[string]RetentionEvidence{"old": {CharacterID: "old", PlayerID: "other", LastSave: old.LastSave}}}, general, expiryNow, nil, false},
		{"saved since listing", expiryRepo{listed: []RetentionEvidence{old}, current: map[string]RetentionEvidence{"old": idleFor("old", 50, 3, -time.Second)}}, general, expiryNow, nil, false},
		{"advanced since listing", expiryRepo{listed: []RetentionEvidence{idleFor("new", 2, 0, 8*expiryDay)}, current: map[string]RetentionEvidence{"new": idleFor("new", 3, 0, 8*expiryDay)}}, general, expiryNow, nil, false},
		{"deleted since listing", expiryRepo{listed: []RetentionEvidence{old}, fail: map[string]error{"old": ErrNotFound}}, general, expiryNow, nil, false},
		{"one failure does not stop the others", expiryRepo{listed: []RetentionEvidence{idleFor("bad", 50, 3, 40*expiryDay), old}, fail: map[string]error{"bad": injected}}, general, expiryNow, []string{"old"}, true},
		{"list failure", expiryRepo{listed: []RetentionEvidence{old}, fail: map[string]error{"list": injected}}, general, expiryNow, nil, true},
	} {
		err := newExpiry(t, &tc.repo, &expiryQueue{}, tc.retention, tc.now).Handle(t.Context(), corescheduling.ScheduledAction{})
		if (err != nil) != tc.fails || !slices.Equal(tc.repo.deleted, tc.want) {
			t.Errorf("%s: deleted %v, error %v; want %v, failure %t", tc.name, tc.repo.deleted, err, tc.want, tc.fails)
		}
	}
}

func TestInactivityExpirySchedule(t *testing.T) {
	queue := &expiryQueue{}
	if err := newExpiry(t, &expiryRepo{}, queue, 0, expiryNow).Reconcile(t.Context()); err != nil || len(queue.actions) != 0 {
		t.Fatalf("disabled reservation: %+v, %v", queue.actions, err)
	}
	// 23:59 JST reserves the midnight one minute later; midnight itself reserves the next.
	for _, now := range []time.Time{expiryNow.Add(-time.Minute), expiryNow} {
		for range 2 {
			if err := newExpiry(t, &expiryRepo{}, queue, expiryDay, now).Reconcile(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(queue.actions) != 2 || !queue.actions[0].ExecuteAt.Equal(expiryNow) || !queue.actions[1].ExecuteAt.Equal(expiryNow.Add(expiryDay)) {
		t.Fatalf("reservations = %+v", queue.actions)
	}
	for _, a := range queue.actions {
		if err := a.Validate(); err != nil {
			t.Error(err)
		}
	}
}
