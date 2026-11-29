package main

import (
	"context"
	"errors"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
)

func sleepIdleCasinoCharacter(ctx context.Context, timers timer.Service, characterID string, until time.Time) (err error) {
	if !until.After(time.Now()) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	token := id.New()
	claimed, err := timers.TryLockWithToken(ctx, timer.CategoryWaking, characterID, token, 30*time.Second)
	if err != nil {
		return err
	}
	if !claimed {
		return home.ErrWakeInProgress
	}
	defer func() {
		releaseCtx, releaseCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer releaseCancel()
		_, releaseErr := timers.ReleaseLockWithToken(releaseCtx, timer.CategoryWaking, characterID, token)
		err = errors.Join(err, releaseErr)
	}()
	if !until.After(time.Now()) {
		return nil
	}
	// Keep Wake pending even if extending sleep succeeds in Valkey but returns an error.
	if err := timers.SetLock(timer.WithClaim(ctx, timer.CategoryWaking, token), timer.CategoryAsleep, characterID, 365*24*time.Hour); err != nil {
		return err
	}
	return timers.ExtendLockUntil(ctx, timer.CategorySleep, characterID, until)
}
