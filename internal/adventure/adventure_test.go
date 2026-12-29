package adventure

import (
	"context"
	"sync"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

type testClock struct{ now time.Time }

func (c *testClock) Now() time.Time { return c.now }

type repositoryStub struct {
	mu      sync.Mutex
	saveErr error
}

func (r *repositoryStub) AddStageClear(context.Context, string, string, string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saveErr
}

func (r *repositoryStub) GetStageClearCounts(_ context.Context, _ string) ([]StageClearCount, error) {
	return nil, nil
}

func (*repositoryStub) GetRecordUnlocks(context.Context, string) (RecordUnlocks, error) {
	return RecordUnlocks{}, nil
}

type characterRepositoryStub struct {
	mu        sync.Mutex
	value     corecharacter.Character
	chars     map[string]corecharacter.Character
	updateErr error
}

func (r *characterRepositoryStub) FindByID(_ context.Context, id string) (corecharacter.Character, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.chars) > 0 {
		if c, ok := r.chars[id]; ok {
			return c, nil
		}
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	if r.value.ID == "" || r.value.ID != id {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return r.value, nil
}

func (r *characterRepositoryStub) Update(_ context.Context, value corecharacter.Character) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.updateErr != nil {
		return r.updateErr
	}
	r.value = value
	return nil
}

func TestAdventureNewServiceWithCatalogsNilDependencies(t *testing.T) {
	adventures := &repositoryStub{}
	characters := &characterRepositoryStub{}
	stages, err := InitialStageCatalog()
	if err != nil {
		t.Fatalf("InitialStageCatalog() error = %v", err)
	}
	if _, err := NewServiceWithCatalogs(nil, characters, stages); err == nil {
		t.Fatal("NewServiceWithCatalogs(nil, ...) expected error, got nil")
	}
	if _, err := NewServiceWithCatalogs(adventures, nil, stages); err == nil {
		t.Fatal("NewServiceWithCatalogs(..., nil, ...) expected error, got nil")
	}
	if _, err := NewServiceWithCatalogs(adventures, characters, nil); err == nil {
		t.Fatal("NewServiceWithCatalogs(..., nil) expected error, got nil")
	}
	if svc, err := NewServiceWithCatalogs(adventures, characters, stages); err != nil || svc == nil {
		t.Fatalf("NewServiceWithCatalogs() = %v, %v", svc, err)
	}
}

func TestAdventureRealClock(t *testing.T) {
	clock := RealClock{}
	now := clock.Now()
	if now.IsZero() {
		t.Fatal("RealClock.Now() returned zero time")
	}
}
