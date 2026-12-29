package database_test

import (
	"database/sql"
	"testing"

	"github.com/witchcraze/party2re/internal/costume"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/testutil/lotterytest"
)

func TestRepositoriesRejectAMissingDependency(t *testing.T) {
	db := &sql.DB{}
	if _, err := database.NewRankingRepository(nil, costume.NewMemoryCostumeRepository()); err == nil {
		t.Error("ranking repository built without a database")
	}
	if _, err := database.NewRankingRepository(db, nil); err == nil {
		t.Error("ranking repository built without a costume reader")
	}
	if _, err := database.NewLotteryRepository(nil, lotterytest.AnyBuyer); err == nil {
		t.Error("lottery repository built without a database")
	}
	if _, err := database.NewLotteryRepository(db, nil); err == nil {
		t.Error("lottery repository built without a ticket purchase check")
	}
}
