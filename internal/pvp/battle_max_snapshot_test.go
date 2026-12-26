package pvp_test

import (
	"context"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

type boostedBuilder struct{}

func (boostedBuilder) BuildLifetimeActorFromCharacter(_ context.Context, char corecharacter.Character, _ string) (corebattle.LifetimeActor, error) {
	p := corebattle.Participant{ID: char.ID, MaxHP: 100, MaxMP: 120}
	if char.ID == "char-1" {
		p.MaxHP, p.MaxMP = 200, 20
	}
	return corebattle.LifetimeActor{Participant: p}, nil
}

func TestColosseum_JoinSnapshotsBattleLineMaxHP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	charRepo := newMockCharRepo()
	svc, err := pvp.NewService(newMemoryRoomRepository(), charRepo,
		pvptest.WithStubs(),
		pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()), pvp.WithParticipantBuilder(boostedBuilder{}), pvp.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	c1, c2 := createTestCharacter("char-1", "Alice", 500), createTestCharacter("char-2", "Bob", 500)
	charRepo.add(c1)
	charRepo.add(c2)
	detail, err := svc.CreateRoom(ctx, c1.ID, pvp.CreateRoomRequest{Name: "Duel", Bet: 10, MaxMembers: 2, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	if detail, err = svc.JoinRoom(ctx, c2.ID, detail.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	leader, joiner := detail.Members[0], detail.Members[1]
	if leader.BattleActor.MaxHP != 200 || leader.BattleActor.MaxMP != 20 || joiner.BattleActor.MaxHP != 100 || joiner.BattleActor.MaxMP != 120 {
		t.Fatalf("roster did not keep battle maxima: leader %+v, joiner %+v", leader, joiner)
	}
}
