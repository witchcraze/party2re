package gvg

import "context"

// SetCharacterRoom injects an arbitrary character-to-room mapping for in-package tests.
func (m *MemoryRoomRepository) SetCharacterRoom(_ context.Context, characterID string, roomID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.charRooms[characterID] = roomID
	return nil
}
