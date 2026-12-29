// Package collectiontest provides shared test doubles for item collection recording.
package collectiontest

import (
	"context"
	"slices"
	"sync"

	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	coreitem "github.com/witchcraze/party2re/internal/core/item"
)

// Record holds one item captured by Recorder.RecordHeldItems.
type Record struct {
	CharacterID string
	ItemID      string
	ItemName    string
	Category    coreitem.CollectionCategory
}

// Recorder records RecordHeldItems calls for tests.
// When Catalog is set, item names and categories come from it (with fallbackNames as fallback);
// otherwise ItemName defaults to the item ID (or fallbackNames) and Category comes from LegacyHandKindByID.
// Each recorded item is reported as newly registered.
type Recorder struct {
	Catalog coreitem.DefinitionProvider
	// Err fails every call. Set it directly only before calls can run concurrently; use SetErr afterwards.
	Err error

	mu      sync.Mutex
	records []Record
}

func (r *Recorder) RecordHeldItems(_ context.Context, characterID string, inv coreinventory.Inventory, fallbackNames ...map[string]string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return nil, r.Err
	}
	if len(inv.Items) == 0 {
		return nil, nil
	}
	var added [4][]string
	for _, held := range inv.Items {
		itemName := held.DefinitionID
		handKind := coreitem.LegacyHandKindByID(held.DefinitionID)
		if r.Catalog != nil {
			if def, err := r.Catalog.FindByID(held.DefinitionID); err == nil {
				itemName = def.Name
				handKind = def.LegacyHandKind()
			} else {
				itemName = fallbackName(held.DefinitionID, fallbackNames)
			}
		} else {
			itemName = fallbackName(held.DefinitionID, fallbackNames)
		}
		category := coreitem.LegacyCollectionCategory(handKind)
		r.records = append(r.records, Record{
			CharacterID: characterID,
			ItemID:      held.DefinitionID,
			ItemName:    itemName,
			Category:    category,
		})
		added[handKind] = append(added[handKind], itemName)
	}
	return slices.Concat(added[:]...), nil
}

func fallbackName(id string, fallbackNames []map[string]string) string {
	for _, names := range fallbackNames {
		if name, ok := names[id]; ok && name != "" {
			return name
		}
	}
	return id
}

// Records returns a snapshot of all recorded items.
func (r *Recorder) Records() []Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.records)
}

// ItemIDs returns the recorded item IDs in call order.
func (r *Recorder) ItemIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, len(r.records))
	for i, rec := range r.records {
		ids[i] = rec.ItemID
	}
	return ids
}

// ItemIDsFor returns the recorded item IDs for characterID in call order.
func (r *Recorder) ItemIDsFor(characterID string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var ids []string
	for _, rec := range r.records {
		if rec.CharacterID == characterID {
			ids = append(ids, rec.ItemID)
		}
	}
	return ids
}

// Reset clears all recorded entries.
func (r *Recorder) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = nil
}

// SetErr updates the error returned by subsequent RecordHeldItems calls.
func (r *Recorder) SetErr(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Err = err
}

// Nop is a no-op collection recorder that reports no newly registered items.
type Nop struct{}

func (Nop) RecordHeldItems(context.Context, string, coreinventory.Inventory, ...map[string]string) ([]string, error) {
	return nil, nil
}
