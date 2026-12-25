package guild

import (
	"context"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/notification"
)

type CharacterReader interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
}

// LetterSender saves letters in the transaction of ctx. It returns ErrLetterThrottled, having
// written nothing, for a letter refused by the consecutive-letter wait.
type LetterSender interface {
	SendLetter(ctx context.Context, senderID, recipientID, content string) error
}

// TransactionProvider executes functions within atomic database transactions.
type TransactionProvider interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// FounderMover moves a founder into the room of the guild it now belongs to.
type FounderMover func(ctx context.Context, playerID, characterID string) error

// Founding is a committed guild creation. Moved reports whether the founder
// also reached the guild room.
type Founding struct {
	Guild   Guild
	Founder corecharacter.Character
	Moved   bool
}

type ServiceOption func(*Service)

func WithCharacterReader(cr CharacterReader) ServiceOption {
	return func(s *Service) {
		s.charReader = cr
	}
}

func WithLetterSender(ls LetterSender) ServiceOption {
	return func(s *Service) {
		s.letterSender = ls
	}
}

func WithNewsPublisher(np notification.Publisher) ServiceOption {
	return func(s *Service) {
		s.newsPub = np
	}
}

// WithMemoryRecorder records founding, joining, leaving and disbanding in members' trajectories.
func WithMemoryRecorder(recorder corecharacter.MemoryRecorder) ServiceOption {
	return func(s *Service) {
		s.memories = recorder
	}
}

func WithTransactionProvider(tx TransactionProvider) ServiceOption {
	return func(s *Service) {
		s.txProvider = tx
	}
}

func WithClock(clock func() time.Time) ServiceOption { //lint:ignore production-deadcode deterministic clock seam for cross-package wiring tests (cmd/party2)
	return func(s *Service) {
		s.nowFunc = clock
	}
}

func authorizeCurrentLeader(g Guild, members []Member, charID string) error {
	if g.LeaderCharacterID != charID {
		return ErrUnauthorized
	}
	for i := range members {
		if members[i].CharacterID == charID {
			if members[i].Role != RoleLeader || members[i].IsPending {
				return ErrUnauthorized
			}
			return nil
		}
	}
	return ErrUnauthorized
}
