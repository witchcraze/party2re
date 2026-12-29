package battle

import "github.com/witchcraze/party2re/internal/economy"

// WithRepositoryRunner settles a single character in the service's own
// repositories and transaction, unless a test supplies a runner.
func WithRepositoryRunner() Option {
	return func(s *Service) {
		if s.txRunner != nil {
			return
		}
		runner, err := economy.NewService(s.charRepo, s.invRepo, economy.WithTransactionProvider(s.txProvider))
		if err != nil {
			panic(err)
		}
		s.txRunner = runner
	}
}
