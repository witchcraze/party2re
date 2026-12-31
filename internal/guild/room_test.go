package guild_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"

	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/testutil/socialtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestValidateMarkAcceptsLegacyMarksOnly(t *testing.T) {
	if len(guild.Marks) != 66 {
		t.Fatalf("offered %d marks, want 66", len(guild.Marks))
	}
	for i, mark := range guild.Marks {
		if err := guild.ValidateMark(mark); err != nil || mark != fmt.Sprintf("mark_%03d", i) || guild.MarkName(mark) != strconv.Itoa(i) {
			t.Fatalf("mark %d is %q: %v", i, mark, err)
		}
	}
	for _, bad := range []string{"", "7", "mark_066", "mark_7", "mark_-01", "<b>", " mark_001"} {
		if err := guild.ValidateMark(bad); !errors.Is(err, guild.ErrInvalidMark) {
			t.Fatalf("%q accepted: %v", bad, err)
		}
	}
}

func TestUpdateNoticeRejectsLegacyMarkup(t *testing.T) {
	stored := ""
	repo := &mockGuildRepo{
		getGuildFn: func(context.Context, string) (guild.Guild, []guild.Member, error) {
			return guild.Guild{ID: "g1", LeaderCharacterID: "leader"}, []guild.Member{{CharacterID: "leader", Role: guild.RoleLeader}}, nil
		},
		updateNoticeFn: func(_ context.Context, _ string, notice string) error { stored = notice; return nil },
	}
	svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
	ctx := context.Background()
	for _, bad := range []string{"", "a<b", "x,y", `"q"`, "a&b"} {
		if err := svc.UpdateNotice(ctx, "g1", "leader", bad); !errors.Is(err, guild.ErrInvalidNotice) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if err := svc.UpdateNotice(ctx, "g1", "leader", " 今夜集合！ "); err != nil || stored != "今夜集合！" {
		t.Fatalf("notice = %q, %v", stored, err)
	}
}

func TestRecordRoomPresenceTouchesGuild(t *testing.T) {
	var touched []string
	repo := &mockGuildRepo{touchActiveFn: func(_ context.Context, id string) error { touched = append(touched, id); return nil }}
	svc, _ := guild.NewService(repo, socialtest.Guild(), guild.WithTransactionProvider(txtest.Passthrough{}))
	if err := svc.RecordRoomPresence(context.Background(), "g1"); err != nil || len(touched) != 1 || touched[0] != "g1" {
		t.Fatalf("touched %v, %v", touched, err)
	}
}
