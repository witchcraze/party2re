package player

import "context"

// Population returns the registered player count and the registration limit (0 when
// unlimited), the same count registration checks (legacy index.cgi:26).
func (s *Service) Population(ctx context.Context) (registered, limit int, err error) {
	registered, err = s.players.CountActive(ctx)
	if err != nil {
		return 0, 0, err
	}
	return registered, max(s.maxPlayers, 0), nil
}
