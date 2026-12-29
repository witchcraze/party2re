package playercontext

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/witchcraze/party2re/internal/core/character"
)

func TestQueryForCommandRecoversDepartures(t *testing.T) {
	claimed, fault := errors.New("departure claimed"), errors.New("recovery failure")
	for name, tc := range map[string]struct {
		owner       string
		queryErrs   []error // the activity read of each successive query
		pending     bool    // the first check finds a claim that hides no activity
		recoverErrs []error
		checkErr    error
		wantErr     error
		wantCalls   []string
	}{
		"nothing claimed":            {owner: "owner", wantCalls: []string{"recover", "query", "check"}},
		"claimed during the query":   {owner: "owner", queryErrs: []error{claimed}, wantCalls: []string{"recover", "query", "check", "recover", "query"}},
		"pending after the query":    {owner: "owner", pending: true, wantCalls: []string{"recover", "query", "check", "recover", "query"}},
		"claimed again":              {owner: "owner", queryErrs: []error{claimed, claimed}, wantErr: claimed, wantCalls: []string{"recover", "query", "check", "recover", "query"}},
		"other query failure":        {owner: "owner", queryErrs: []error{fault}, wantErr: fault, wantCalls: []string{"recover", "query", "check"}},
		"first recovery failure":     {owner: "owner", recoverErrs: []error{fault}, wantErr: fault, wantCalls: []string{"recover"}},
		"repeated recovery failure":  {owner: "owner", queryErrs: []error{claimed}, recoverErrs: []error{nil, fault}, wantErr: fault, wantCalls: []string{"recover", "query", "check", "recover"}},
		"check failure":              {owner: "owner", checkErr: fault, wantErr: fault, wantCalls: []string{"recover", "query", "check"}},
		"another player's character": {owner: "other", wantErr: ErrNavigationForbidden},
		"no player":                  {wantErr: ErrNavigationForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			var calls []string
			next := func(errs *[]error) error {
				if len(*errs) == 0 {
					return nil
				}
				err := (*errs)[0]
				*errs = (*errs)[1:]
				return err
			}
			r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner"}, ctx: context.Background()}
			s := newTestService(r, r, r, inTown(),
				WithActivities(func(context.Context, string, string) ([]Activity, error) {
					calls = append(calls, "query")
					return nil, next(&tc.queryErrs)
				}),
				WithDepartureRecovery(DepartureRecovery{
					Recover: func(_ context.Context, id string) error {
						if id != "hero" {
							t.Fatalf("recovered %q", id)
						}
						calls = append(calls, "recover")
						return next(&tc.recoverErrs)
					},
					Unfinished: func(_ context.Context, _ string, queryErr error) (bool, error) {
						calls = append(calls, "check")
						return tc.pending || errors.Is(queryErr, claimed), tc.checkErr
					},
				}))
			got, err := s.QueryForCommand(r.ctx, "hero", tc.owner)
			if !errors.Is(err, tc.wantErr) || !reflect.DeepEqual(calls, tc.wantCalls) {
				t.Fatalf("err=%v calls=%v, want %v %v", err, calls, tc.wantErr, tc.wantCalls)
			}
			if tc.wantErr == nil && got.Snapshot.Character.ID != "hero" {
				t.Fatalf("lost result: %+v", got)
			}
			calls = nil
			if _, err := s.Query(r.ctx, "hero", "owner"); err != nil && tc.wantErr == nil || !reflect.DeepEqual(calls, []string{"query"}) {
				t.Fatalf("observation recovered: %v %v", calls, err)
			}
		})
	}
}

type renamedReader struct{ *queryReaders }

func (r renamedReader) FindByID(ctx context.Context, id string) (character.Character, error) {
	c, err := r.queryReaders.FindByID(ctx, id)
	c.ID = "other"
	return c, err
}

// With or without recoveries, QueryForCommand refuses the same viewers as Query.
func TestQueryForCommandRejectsViewersLikeQuery(t *testing.T) {
	recovery := WithDepartureRecovery(DepartureRecovery{Recover: func(context.Context, string) error {
		t.Error("recovered for a refused viewer")
		return nil
	}})
	r := &queryReaders{character: character.Character{ID: "hero", PlayerID: "owner"}, ctx: context.Background(), errAt: "character", err: errors.New("read failure")}
	for _, s := range []*Service{newTestService(r, r, r, inTown()), newTestService(r, r, r, inTown(), recovery)} {
		if _, err := s.QueryForCommand(r.ctx, "hero", ""); !errors.Is(err, ErrNavigationForbidden) || len(r.calls) != 0 {
			t.Fatalf("no player: %v after %v", err, r.calls)
		}
	}
	r.errAt = ""
	for _, s := range []*Service{newTestService(renamedReader{r}, r, r, inTown()), newTestService(renamedReader{r}, r, r, inTown(), recovery)} {
		if _, err := s.QueryForCommand(r.ctx, "hero", "owner"); !errors.Is(err, ErrNavigationForbidden) {
			t.Fatalf("another character's row: %v", err)
		}
	}
}
