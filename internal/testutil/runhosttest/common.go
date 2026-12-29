// Package runhosttest supplies run host dependencies a test does not exercise.
package runhosttest

import (
	"context"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// Idle is a stub whose reads find nothing and whose waits do nothing.
type Idle struct{}

func (Idle) LastSave(context.Context, string) (time.Time, error) { return time.Time{}, nil }

func (Idle) ImposeActionWaitUntil(context.Context, string, time.Time) error { return nil }

// PublishRow stands for a room log row that was written.
func (Idle) PublishRow(context.Context) error { return nil }

func (Idle) PublishKick(context.Context, placelog.Kick) {}

func (Idle) PublishLeave(context.Context, placelog.Leave) {}

func (Idle) GetActiveBlessing(context.Context, string) (battle.Blessing, error) {
	return battle.BlessingNone, nil
}

func (Idle) GetActiveAppearance(context.Context, string) (string, error) { return "", nil }

// QuestNames has no store to read, so every name is free.
func QuestNames() *runhost.QuestNames { return runhost.NewQuestNames(timertest.NewMemoryService()) }

// WithStubs returns c with a stub in each nil field that production sets for
// every run kind. Entry checks admit, reads find nothing and waits do nothing.
// The asset runner and its repositories panic when called, so a test that runs
// combat must set them.
func WithStubs(c runhost.Common) runhost.Common {
	if c.Activity == nil {
		c.Activity = Idle{}
	}
	if c.ActionWait == nil {
		c.ActionWait = Idle{}
	}
	if c.PublishKick == nil {
		c.PublishKick = Idle{}.PublishKick
	}
	if c.Names == nil {
		c.Names = QuestNames()
	}
	if c.WaitingLog == nil {
		c.WaitingLog = func(context.Context, string) ([]placelog.Entry, error) { return nil, nil }
	}
	if c.CheckEntry == nil {
		c.CheckEntry = func(context.Context, string) error { return nil }
	}
	if c.Blessings == nil {
		c.Blessings = Idle{}
	}
	if c.Appearances == nil {
		c.Appearances = Idle{}
	}
	if c.JobAssetHelpers == nil {
		c.JobAssetHelpers = func(context.Context) ([]int, error) { return nil, nil }
	}
	if c.JobAssetRunner == nil {
		c.JobAssetRunner = struct{ economy.TransactionRunner }{}
	}
	if c.JobAssetDepots == nil {
		c.JobAssetDepots = struct{ runhost.JobAssetDepots }{}
	}
	if c.JobAssetEquipment == nil {
		c.JobAssetEquipment = struct{ depot.EquipmentRepository }{}
	}
	return c
}
