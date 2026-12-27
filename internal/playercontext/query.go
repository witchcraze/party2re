package playercontext

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
)

// CharacterReader provides the persisted character state used by the query.
type CharacterReader interface {
	FindByID(ctx context.Context, id string) (character.Character, error)
}

// ActionReader provides unfinished work without depending on queue implementation.
type ActionReader interface {
	FindPendingByActorID(ctx context.Context, actorID string) ([]scheduling.ScheduledAction, error)
}

// TimerReader observes sleep duration and pending wake recovery without writes.
type TimerReader interface {
	GetRemainingLock(ctx context.Context, category, targetID string) (time.Duration, error)
	IsLocked(ctx context.Context, category, targetID string) (bool, error)
}

// Result shares the already-read state with presentation callers alongside ActionIDs.
// Run carries the owned run observation read during the query so HTTP scene
// composition does not repeat ObserveRun. Navigation is nil during an activity.
type Result struct {
	Snapshot         Snapshot
	AvailableActions []string
	Navigation       *NavigationObservation
	Run              *runhost.Observation
}

// Service builds uncached player observations using existing read contracts.
type Service struct {
	characters       CharacterReader
	actions          ActionReader
	timers           TimerReader
	navigation       NavigationRepository
	names            placelog.CharacterNameLookup
	scenes           map[string]SceneDefinition
	observeRun       RunObserver
	readActivities   ActivityReader
	publicActivities PublicActivityReader
	waitWriter       ActionWaitWriter
	waitDuration     time.Duration
	sleepStatus      SleepStatusReader
	forfeitGodVisit  func(ctx context.Context, characterID string) error
	entryEffects     EntryEffects
	departures       []DepartureRecovery
	placeLeave       func(ctx context.Context, characterID string) error
}

// NewService requires character, scheduled-action and sleep-timer readers and
// WithNavigation; it panics without the latter.
func NewService(characters CharacterReader, actions ActionReader, timers TimerReader, options ...func(*Service)) *Service {
	s := &Service{characters: characters, actions: actions, timers: timers}
	for _, option := range options {
		option(s)
	}
	if s.navigation == nil {
		panic("playercontext: navigation repository is required")
	}
	for _, scene := range godVisitScenes {
		if _, ok := s.scenes[scene]; ok && s.forfeitGodVisit == nil {
			panic("playercontext: scene " + scene + " requires WithGodVisitForfeit")
		}
	}
	if _, ok := s.scenes[sceneAlchemy]; ok && (s.entryEffects.ClaimAlchemy == nil || s.entryEffects.Log == nil) {
		panic("playercontext: scene " + sceneAlchemy + " requires WithEntryEffects")
	}
	if _, ok := s.scenes[sceneAdventureRecord]; ok && s.entryEffects.OpenOwnRecord == nil {
		panic("playercontext: scene " + sceneAdventureRecord + " requires WithEntryEffects")
	}
	return s
}

// Query verifies the owned viewer before any feature reads. Entry evaluation
// remains separate from HTTP scene composition.
// Reads are not a cross-store transaction; execution must revalidate.
func (s *Service) Query(ctx context.Context, charID, ownerID string) (Result, error) {
	if ownerID == "" {
		return Result{}, ErrNavigationForbidden
	}
	return s.query(ctx, charID, ownerID)
}

func (s *Service) query(ctx context.Context, charID, ownerID string) (Result, error) {
	char, err := s.characters.FindByID(ctx, charID)
	if err != nil {
		return Result{}, fmt.Errorf("load context character: %w", err)
	}
	if ownerID != "" && (char.PlayerID != ownerID || char.ID != charID) {
		return Result{}, ErrNavigationForbidden
	}
	actions, err := s.actions.FindPendingByActorID(ctx, charID)
	if err != nil {
		return Result{}, fmt.Errorf("load context scheduled actions: %w", err)
	}
	actions = slices.DeleteFunc(slices.Clone(actions), func(a scheduling.ScheduledAction) bool {
		return a.State != scheduling.StatePending && a.State != scheduling.StateProcessing
	})
	// Read pending Wake before its deadline so a concurrent publication cannot show Wake early.
	asleep := char.PendingWake
	if !asleep && s.timers != nil {
		locked, err := s.timers.IsLocked(ctx, timer.CategoryAsleep, charID)
		if err != nil {
			return Result{}, fmt.Errorf("load context wake recovery: %w", err)
		}
		asleep = locked
	}
	remaining, err := s.timers.GetRemainingLock(ctx, timer.CategorySleep, charID)
	if err != nil {
		return Result{}, fmt.Errorf("load context sleep timer: %w", err)
	}
	var wait time.Duration
	if s.waitWriter != nil {
		if wait, err = s.timers.GetRemainingLock(ctx, timer.CategoryActionWait, charID); err != nil {
			return Result{}, fmt.Errorf("load context action wait: %w", err)
		}
	}
	snapshot := Snapshot{
		ActionWait:     wait,
		Character:      char,
		OngoingActions: actions,
		SleepRemaining: remaining,
		Sleeping:       remaining > 0 || asleep,
		CanWake:        remaining <= 0 && asleep,
		LocationID:     LocationTown,
	}
	var run *runhost.Observation
	if s.observeRun != nil {
		run, err = s.observeRun(ctx, char.PlayerID, charID)
		if err != nil {
			return Result{}, fmt.Errorf("load context run activity: %w", err)
		}
		if run != nil {
			snapshot.Activities = append(snapshot.Activities, RunActivity(run))
		}
	}
	if s.readActivities != nil {
		activities, err := s.readActivities(ctx, char.PlayerID, charID)
		if err != nil {
			return Result{}, fmt.Errorf("load context activities: %w", err)
		}
		snapshot.Activities = append(snapshot.Activities, activities...)
	}
	if slices.ContainsFunc(snapshot.Activities, func(a Activity) bool { return a.BlocksWake }) {
		snapshot.CanWake = false
	}
	if location := activityLocation(snapshot.ActiveActivities()); location != "" {
		snapshot.LocationID = location
		return Result{Snapshot: snapshot, AvailableActions: Evaluate(snapshot), Run: run}, nil
	}
	navigation, err := s.observeNavigation(ctx, char)
	if err != nil {
		return Result{}, err
	}
	snapshot.LocationID = navigation.Selection.Destination
	snapshot.SceneActions = s.sceneActions(navigation)
	return Result{Snapshot: snapshot, AvailableActions: Evaluate(snapshot), Navigation: navigation}, nil
}
