package character

import (
	"context"
	"errors"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
	"strings"
	"testing"
)

func TestService_CreatePublishesJoiningNews(t *testing.T) {
	repo := newMockRepository()
	var category, line string
	calls := 0
	type txKey struct{}
	txProvider := &mockTransactionProvider{fn: func(ctx context.Context, fn func(context.Context) error) error {
		return fn(context.WithValue(ctx, txKey{}, true))
	}}
	service, err := NewService(repo, WithStubs, WithTransactionProvider(txProvider), WithTransactionRunner(txtest.UnusedRunner{}), WithNewsPublisher(func(ctx context.Context, cat, text string) error {
		if ctx.Value(txKey{}) != true || len(repo.characters) != 1 {
			t.Fatal("news must follow saving and use the same transaction")
		}
		calls++
		category, line = cat, text
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	created, err := service.Create(context.Background(), "player-1", "Hero")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || category != "character" {
		t.Fatalf("joining news: calls=%d category=%q", calls, category)
	}
	if !strings.Contains(line, created.Name) || strings.Contains(line, created.ID) || strings.Contains(line, created.PlayerID) {
		t.Fatalf("news must name the character without internal IDs: %q", line)
	}
	if err := repo.Save(context.Background(), created); err != nil {
		t.Fatal(err)
	}
	created.Name = "NewHero"
	if err := repo.Update(context.Background(), created); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("ordinary persistence published joining news: calls=%d", calls)
	}
}

func TestService_CreateNewsFailures(t *testing.T) {
	failure := errors.New("injected failure")
	for _, stage := range []string{"validation", "save", "publisher", "commit"} {
		t.Run(stage, func(t *testing.T) {
			repo := newMockRepository()
			if stage == "save" {
				repo.err = failure
			}
			txProvider := &mockTransactionProvider{fn: func(ctx context.Context, fn func(context.Context) error) error {
				if err := fn(ctx); err != nil {
					return err
				}
				if stage == "commit" {
					return failure
				}
				return nil
			}}
			calls := 0
			service, err := NewService(repo, WithStubs, WithTransactionProvider(txProvider), WithTransactionRunner(txtest.UnusedRunner{}), WithNewsPublisher(func(context.Context, string, string) error {
				calls++
				if stage == "publisher" {
					return failure
				}
				return nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			name := "Hero"
			wantErr, wantCalls := failure, 1
			if stage == "validation" {
				name, wantErr, wantCalls = "", ErrInvalidName, 0
			} else if stage == "save" {
				wantCalls = 0
			}
			created, err := service.Create(context.Background(), "player-1", name)
			if !errors.Is(err, wantErr) || created.ID != "" || calls != wantCalls {
				t.Fatalf("created=%+v err=%v calls=%d; want error=%v calls=%d", created, err, calls, wantErr, wantCalls)
			}
		})
	}
}
