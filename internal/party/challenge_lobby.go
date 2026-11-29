package party

import (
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
}

// ChallengeStages supplies Challenge stage facts and their creator and joiner
// gates, adapted from the Challenge catalog at the composition root.
type ChallengeStages interface {
	FindChallengeStage(stageID string) (ChallengeStage, error)
	AdmitChallengeMember(stageID string, c corecharacter.Character, creator bool) error
}

// WithChallengeStages enables Challenge rooms.
func WithChallengeStages(stages ChallengeStages) Option {
	return func(s *Service) { s.challengeStages = stages }
}

func (s *Service) findChallengeStage(id string) (ChallengeStage, error) {
	if s.challengeStages == nil {
		return ChallengeStage{}, ErrStageNotFound
	}
	return s.challengeStages.FindChallengeStage(id)
}

// stageName is the listed stage name of a lobby of kind.
func (s *Service) stageName(kind, id string) string {
	if kind == KindChallenge {
		st, err := s.findChallengeStage(id)
		if err != nil {
			return ""
		}
		return st.Name
	}
	st, err := s.stages.FindByID(id)
	if err != nil {
		return ""
	}
	return st.Name
}
