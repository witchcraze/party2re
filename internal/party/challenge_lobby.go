package party

import (
	"context"
	"errors"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

// KindChallenge marks a Challenge room (quest.cgi challenge, type 3); the
// empty kind is an Adventure Party.
const KindChallenge = "challenge"

// ErrLobbyKind rejects a lobby handed to another kind's start.
var ErrLobbyKind = errors.New("lobby belongs to another quest kind")

// ChallengeStage is the room facts a Challenge stage file fixes.
type ChallengeStage struct {
	Name       string
	MaxMembers int
	NeedJoin   string
	Background string // asset ID
}

// ChallengeStages supplies the Challenge stage facts needed by a lobby.
type ChallengeStages interface {
	FindChallengeStage(stageID string) (ChallengeStage, error)
	AdmitChallengeMember(stageID string, c corecharacter.Character, creator bool) error
	ChallengeRecord(ctx context.Context, stageID string) (int, error)
}

// WithChallengeStages configures the Challenge stage facts.
func WithChallengeStages(stages ChallengeStages) Option {
	return func(s *Service) { s.challengeStages = stages }
}

// stageName is the listed stage name of a lobby of kind.
func (s *Service) stageName(kind, id string) string {
	if kind == KindDungeon {
		st, err := s.dungeonStages.FindDungeonStage(id)
		if err != nil {
			return ""
		}
		return st.Name
	}
	if kind == KindChallenge {
		st, err := s.challengeStages.FindChallengeStage(id)
		if err != nil {
			return ""
		}
		return st.Name
	}
	st, err := s.stages.FindLobbyStage(id)
	if err != nil {
		return ""
	}
	return st.Name
}
