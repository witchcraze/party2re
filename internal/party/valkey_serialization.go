package party

import (
	"encoding/json"
	"fmt"
)

// LobbyState names a lobby and the members whose mappings CleanupParty removes.
type LobbyState struct {
	Party   Party
	Members []Member
}

type storedParty struct {
	Party
	PasswordHash    string `json:"password_hash,omitempty"`
	ChallengeRecord *int   `json:"challenge_record,omitempty"`
}

func newStoredParty(p Party) storedParty {
	return storedParty{Party: p, PasswordHash: p.PasswordHash, ChallengeRecord: p.challengeRecord}
}

func (sp storedParty) toParty() Party {
	p := sp.Party
	p.PasswordHash = sp.PasswordHash
	p.challengeRecord = sp.ChallengeRecord
	return p
}

type storedMember struct {
	Member
	BattleActorJSON string `json:"battle_actor_json"`
}

type storedLobbyState struct {
	Party       storedParty      `json:"party"`
	Members     []storedMember   `json:"members"`
	SleepUntil  int64            `json:"sleep_until_ms,omitempty"`
	SleepUntils map[string]int64 `json:"sleep_untils_ms,omitempty"`
}

func (s storedLobbyState) toParty() Party {
	p := s.Party.toParty()
	p.sleepUntil = s.SleepUntil
	return p
}

func newStoredMember(m Member) (storedMember, error) {
	actorJSON, err := json.Marshal(m.BattleActor)
	return storedMember{Member: m, BattleActorJSON: string(actorJSON)}, err
}

func decodeStoredMembers(stored []storedMember) ([]Member, error) {
	members := make([]Member, len(stored))
	for i, sm := range stored {
		members[i] = sm.Member
		if err := json.Unmarshal([]byte(sm.BattleActorJSON), &members[i].BattleActor); err != nil {
			return nil, fmt.Errorf("battle row of lobby member %s: %w", sm.CharacterID, err)
		}
	}
	return members, nil
}

// UnmarshalJSON accepts the "{}" that Lua cjson writes for an empty member list.
func (s *storedLobbyState) UnmarshalJSON(data []byte) error {
	type Alias storedLobbyState
	aux := struct {
		Members json.RawMessage `json:"members"`
		*Alias
	}{
		Alias: (*Alias)(s),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if string(aux.Members) == "{}" {
		s.Members = nil
		return nil
	}
	return json.Unmarshal(aux.Members, &s.Members)
}
