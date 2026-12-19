package party

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/core/timer"
)

// Option configures optional parameters on Service.
type Option func(*Service)

// ActionWaitWriter extends a kicked member's action wait until an absolute deadline.
type ActionWaitWriter interface {
	ImposeActionWaitUntil(ctx context.Context, characterID string, until time.Time) error
}

// WithActionWait configures the kick wait writer.
func WithActionWait(writer ActionWaitWriter) Option {
	return func(s *Service) {
		s.actionWait = writer
	}
}

// WithOnceQuota configures the shared once-dungeon quota.
func WithOnceQuota(quota *timer.OnceQuota) Option {
	return func(s *Service) {
		s.onceQuota = quota
	}
}

// WithTransactionProvider configures the transaction boundary provider.
func WithTransactionProvider(txProvider TransactionProvider) Option {
	return func(s *Service) {
		s.txProvider = txProvider
	}
}

// WithNewsPublisher configures the news publisher.
func WithNewsPublisher(news NewsPublisher) Option {
	return func(s *Service) {
		s.news = news
	}
}

// LifetimeActorBuilder constructs a battle LifetimeActor snapshot from a character ID.
type LifetimeActorBuilder interface {
	BuildLifetimeActor(ctx context.Context, characterID, icon string) (battle.LifetimeActor, error)
}

// WithLifetimeActorBuilder configures the member battle-row snapshot builder.
func WithLifetimeActorBuilder(builder LifetimeActorBuilder) Option {
	return func(s *Service) {
		s.lifetimeActorBuilder = builder
	}
}

// TavernExitSettler resets Tavern fullness and settles any standing delivery on lobby exit.
type TavernExitSettler interface {
	ResetFullness(ctx context.Context, characterID string) error
	SettleDelivery(ctx context.Context, characterID string) (*DeliveryOutcome, error)
}

// SetTavernExitSettler configures the TavernExitSettler on an existing service.
func (s *Service) SetTavernExitSettler(settler TavernExitSettler) {
	s.tavernExit = settler
}
