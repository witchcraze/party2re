package party

import (
	"context"

	"github.com/witchcraze/party2re/internal/runhost"
)

// CleanupAdmission retries committed room deletion from a run admission snapshot.
func (r *ValkeyRepository) CleanupAdmission(ctx context.Context, snapshot runhost.Admission) error {
	return r.CleanupParty(ctx, lobbyStateFromAdmission(snapshot))
}

func lobbyStateFromAdmission(snapshot runhost.Admission) LobbyState {
	state := LobbyState{Party: Party{ID: snapshot.PartyID, LeaderCharacterID: snapshot.ActorID}}
	for _, id := range snapshot.CharacterIDs {
		state.Members = append(state.Members, Member{PartyID: snapshot.PartyID, CharacterID: id})
	}
	return state
}

// CleanupParty retries committed room deletion using a durable roster, even after the lobby is gone.
// Reverse mappings are removed only when they still belong to this room.
func (r *ValkeyRepository) CleanupParty(ctx context.Context, state LobbyState) error {
	id := state.Party.ID
	for _, charID := range lobbyCharacterIDs(state) {
		if err := r.client.Do(ctx, r.client.B().Delifeq().Key(r.characterKey(charID)).Value(id).Build()).Error(); err != nil {
			return err
		}
	}
	if err := r.client.Do(ctx, r.client.B().Del().Key(r.lobbyKey(id)).Build()).Error(); err != nil {
		return err
	}
	return r.client.Do(ctx, r.client.B().Zrem().Key(r.lobbiesIndexKey).Member(id).Build()).Error()
}

func lobbyCharacterIDs(state LobbyState) []string {
	ids := []string{state.Party.LeaderCharacterID}
	for _, m := range state.Members {
		ids = append(ids, m.CharacterID)
	}
	return ids
}
