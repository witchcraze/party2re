package main

import (
	"github.com/witchcraze/party2re/internal/challenge"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/party"
)

// challengeLobbyStages adapts the Challenge stage catalog to Party's Challenge rooms.
type challengeLobbyStages map[string]challenge.ChallengeTier

func (s challengeLobbyStages) FindChallengeStage(id string) (party.ChallengeStage, error) {
	t, ok := s[id]
	if !ok {
		return party.ChallengeStage{}, party.ErrStageNotFound
	}
	return party.ChallengeStage{Name: t.Name, MaxMembers: t.MaxParticipants, NeedJoin: t.NeedJoin}, nil
}

func (s challengeLobbyStages) AdmitChallengeMember(id string, c corecharacter.Character, creator bool) error {
	t, ok := s[id]
	if !ok {
		return party.ErrStageNotFound
	}
	return t.Admit(c, creator)
}
