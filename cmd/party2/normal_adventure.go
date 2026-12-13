package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/runhost"
)

// lobbyAdmissionAdapter hands a run host the roster of a Party lobby of kind.
type lobbyAdmissionAdapter struct {
	service   *party.Service
	store     *party.ValkeyRepository
	kind      string
	onCleanup func(context.Context, string) error
}

func (a lobbyAdmissionAdapter) CheckSoloAdmission(ctx context.Context, actor string) error {
	_, _, err := a.service.GetActiveParty(ctx, actor)
	if errors.Is(err, party.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return runhost.ErrBusy
}

func (a lobbyAdmissionAdapter) WithRoster(ctx context.Context, actor, partyID string, start func(context.Context, runhost.Admission) error) error {
	return a.service.WithLobbyRoster(ctx, a.kind, actor, partyID, func(ctx context.Context, p party.Party, members []party.Member) error {
		return start(ctx, party.AdmissionFromRoster(actor, p, members))
	})
}

func (a lobbyAdmissionAdapter) CleanupLobby(ctx context.Context, snapshot runhost.Admission) error {
	state := party.LobbyState{Party: party.Party{ID: snapshot.PartyID, LeaderCharacterID: snapshot.ActorID}}
	for _, id := range snapshot.CharacterIDs {
		state.Members = append(state.Members, party.Member{PartyID: snapshot.PartyID, CharacterID: id})
	}
	if err := a.store.CleanupParty(ctx, state); err != nil {
		return err
	}
	if a.onCleanup != nil {
		if err := a.onCleanup(ctx, snapshot.PartyID); err != nil {
			slog.WarnContext(ctx, "waiting lobby staging cleanup after handoff failed", slog.String("party_id", snapshot.PartyID), slog.String("error", err.Error()))
		}
	}
	return nil
}

type normalPenaltyAdapter struct {
	timers interface {
		ExtendLockUntil(context.Context, string, string, time.Time) error
	}
}

func (a normalPenaltyAdapter) ProjectRunPenalty(ctx context.Context, actor string, until time.Time) error {
	return a.timers.ExtendLockUntil(ctx, timer.CategorySleep, actor, until)
}
