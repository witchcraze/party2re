package playercontext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/valkey-io/valkey-go"
)

// Renewed only by moving; a lost place means the town.
const navigationKeyPrefix = "party2:playercontext:navigation:"

type ValkeyNavigationRepository struct{ client valkey.Client }

// NewValkeyNavigationRepository panics if client is nil.
func NewValkeyNavigationRepository(client valkey.Client) *ValkeyNavigationRepository {
	if client == nil {
		panic("playercontext: Valkey client is required")
	}
	return &ValkeyNavigationRepository{client: client}
}

func (r *ValkeyNavigationRepository) Load(ctx context.Context, actorID string) (Selection, error) {
	if !navigationID.MatchString(actorID) {
		return Selection{}, ErrInvalidSelection
	}
	raw, err := r.client.Do(ctx, r.client.B().Get().Key(navigationKeyPrefix+actorID).Build()).ToString()
	if errors.Is(err, valkey.Nil) {
		return Selection{}, nil
	}
	if err != nil {
		return Selection{}, err
	}
	if len(raw) > 2048 {
		return Selection{}, ErrInvalidSelection
	}
	var selection Selection
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&selection); err != nil {
		return Selection{}, err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return Selection{}, ErrInvalidSelection
	}
	if !validSelection(selection) {
		return Selection{}, ErrInvalidSelection
	}
	return selection, nil
}

func (r *ValkeyNavigationRepository) Save(ctx context.Context, actorID string, selection Selection) error {
	if !navigationID.MatchString(actorID) || !validSelection(selection) {
		return ErrInvalidSelection
	}
	raw, err := json.Marshal(selection)
	if err != nil {
		return err
	}
	return r.client.Do(ctx, r.client.B().Set().Key(navigationKeyPrefix+actorID).Value(string(raw)).ExSeconds(604800).Build()).Error()
}

// InTown reports whether the saved scene is the town, the default without a record.
func (r *ValkeyNavigationRepository) InTown(ctx context.Context, actorID string) (bool, error) {
	n, err := r.Load(ctx, actorID)
	return n.Destination == "" || n.Destination == LocationTown, err
}

// Clear deletes the stored selection, which returns the actor to the town.
func (r *ValkeyNavigationRepository) Clear(ctx context.Context, actorID string) error {
	return r.client.Do(ctx, r.client.B().Del().Key(navigationKeyPrefix+actorID).Build()).Error()
}
