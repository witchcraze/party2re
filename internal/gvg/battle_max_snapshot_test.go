package gvg_test

import (
	"context"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

// boostedBuilder reports a battle maximum above the stored one, as a held 113 does.
type boostedBuilder struct{}

func (boostedBuilder) BuildLifetimeActorFromCharacter(_ context.Context, char corecharacter.Character, _ string) (corebattle.LifetimeActor, error) {
	p := corebattle.Participant{ID: char.ID, MaxHP: 100, MaxMP: 120}
	if char.ID == "c1" {
		p.MaxHP, p.MaxMP = 200, 20
	}
	return corebattle.LifetimeActor{Participant: p}, nil
}

func TestJoinSnapshotsBattleLineMaxHP(t *testing.T) {
	ctx := context.Background()
	guildRepo, charRepo := newMockGuildRepo(), newMockCharRepo()
	svc, err := gvg.NewService(gvg.NewMemoryRoomRepository(), guildRepo, charRepo, gvgtest.WithStubs(), gvg.WithParticipantBuilder(boostedBuilder{}), gvg.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	charRepo.characters["c1"] = createTestCharacter("c1", "Leader", 100, 0)
	charRepo.characters["c2"] = createTestCharacter("c2", "Joiner", 100, 0)
	guildRepo.guilds["g1"] = guild.Guild{ID: "g1", Name: "Crimson", Color: "#FF3333"}
	guildRepo.guilds["g2"] = guild.Guild{ID: "g2", Name: "Azure", Color: "#33CCFF"}
	guildRepo.charGuilds["c1"], guildRepo.charGuilds["c2"] = "g1", "g2"

	detail, err := svc.CreateRoom(ctx, "c1", gvg.CreateRoomRequest{Name: "GvG", MaxMembers: 2, TargetWins: 1})
	if err != nil {
		t.Fatal(err)
	}
	if detail, err = svc.JoinRoom(ctx, "c2", detail.Room.ID, ""); err != nil {
		t.Fatal(err)
	}
	leader, joiner := detail.Members[0], detail.Members[1]
	if leader.BattleActor.MaxHP != 200 || leader.BattleActor.MaxMP != 20 || joiner.BattleActor.MaxHP != 100 || joiner.BattleActor.MaxMP != 120 {
		t.Fatalf("members did not record battle maxima: leader %+v, joiner %+v", leader, joiner)
	}
}
