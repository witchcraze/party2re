package character

import (
	"context"
	"errors"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestCreateReferralUsesCreationTransaction(t *testing.T) {
	for _, target := range []string{"", "missing", " referrer "} {
		t.Run(target, func(t *testing.T) {
			repo := newMockRepository()
			repo.characters["referrer"] = corecharacter.Character{ID: "referrer", PlayerID: "player-1"}
			type txKey struct{}
			calls := 0
			service, err := NewService(repo, WithStubs,
				WithTransactionProvider(&mockTransactionProvider{fn: func(ctx context.Context, fn func(context.Context) error) error {
					return fn(context.WithValue(ctx, txKey{}, true))
				}}),
				WithTransactionRunner(txtest.UnusedRunner{}),
				WithReferralDelivery(func(ctx context.Context, referrerID string, joining corecharacter.Character) error {
					calls++
					if ctx.Value(txKey{}) != true || referrerID != "referrer" || repo.characters[joining.ID].ID != joining.ID {
						t.Fatalf("delivery outside saved creation transaction: referrer=%q joining=%+v", referrerID, joining)
					}
					return nil
				}),
			)
			if err != nil {
				t.Fatal(err)
			}
			_, err = service.CreateWithOptions(context.Background(), "player-1", "Hero", CreationOptions{JobID: "job-01", Gender: "m", ReferrerCharacterID: target})
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if target == " referrer " {
				want = 1
			}
			if calls != want {
				t.Fatalf("deliveries=%d, want %d", calls, want)
			}
		})
	}
}

func TestCreateReferralErrors(t *testing.T) {
	failure := errors.New("referral failure")
	for _, stage := range []string{"lookup", "delivery"} {
		t.Run(stage, func(t *testing.T) {
			repo := newMockRepository()
			repo.characters["referrer"] = corecharacter.Character{ID: "referrer"}
			if stage == "lookup" {
				repo.err = failure
			}
			service, err := NewService(repo, WithStubs, WithTransactionProvider(&mockTransactionProvider{}), WithTransactionRunner(txtest.UnusedRunner{}),
				WithReferralDelivery(func(context.Context, string, corecharacter.Character) error { return failure }))
			if err != nil {
				t.Fatal(err)
			}
			created, err := service.CreateWithOptions(context.Background(), "player-1", "Hero", CreationOptions{JobID: "job-01", Gender: "m", ReferrerCharacterID: "referrer"})
			if !errors.Is(err, failure) || created.ID != "" {
				t.Fatalf("created=%+v err=%v", created, err)
			}
		})
	}
}
