package gvg_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func TestJoinRoomLegacyChecks(t *testing.T) {
	const color = "#FF3333"
	hash, err := runhost.HashPassword("secret")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, password, needJoin, applicantColor, applicantName string
		round, capacity                                         int
		want                                                    error
		recordsGuild                                            bool
	}{
		{name: "round before password", round: 1, capacity: 4, want: gvg.ErrRoomNotRecruiting},
		{name: "password before condition and capacity", needJoin: "hp_101_o", capacity: 4, want: gvg.ErrInvalidPassword},
		{name: "condition before guild", password: "secret", needJoin: "hp_101_o", capacity: 4, want: gvg.ErrNeedJoinNotMet},
		{name: "no guild before capacity", password: "secret", capacity: 4, want: gvg.ErrActorNotInGuild},
		{name: "friendly guild before capacity", password: "secret", applicantColor: gvg.DefaultColor, capacity: 4, want: gvg.ErrFriendlyGuildCannotBattle},
		{name: "name before capacity", password: "secret", applicantColor: color, applicantName: "Leader", capacity: 4, want: gvg.ErrAlreadyInRoom, recordsGuild: true},
		{name: "character before capacity", password: "secret", applicantColor: color, applicantName: "Renamed", capacity: 4, want: gvg.ErrAlreadyInRoom, recordsGuild: true},
		{name: "capacity before color", password: "secret", applicantColor: color, capacity: 4, want: gvg.ErrRoomFull, recordsGuild: true},
		{name: "fifth of a reused color", password: "secret", applicantColor: color, capacity: 8, want: gvg.ErrGuildMemberLimitExceeded, recordsGuild: true},
		{name: "same guild switched colors", password: "secret", applicantColor: "#AAAA33", capacity: 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			rooms, chars, guilds := gvg.NewMemoryRoomRepository(), newMockCharRepo(), newMockGuildRepo()
			room := gvg.GvGRoom{
				ID: "room", Status: gvg.StatusRecruiting, MaxMembers: tc.capacity,
				PasswordHash: hash, NeedJoin: tc.needJoin, Round: tc.round, PrizePool: 5,
				GuildColors: map[string]gvg.MatchGuild{color: {ID: "old"}},
			}
			members := []gvg.GvGMember{
				{CharacterID: "leader", CharacterName: "Leader", GuildID: "old", GuildColor: color},
				{CharacterID: "second", GuildID: "old", GuildColor: color},
				{CharacterID: "third", GuildID: "old", GuildColor: color},
				{CharacterID: "fourth", GuildID: "old", GuildColor: color},
			}
			applicantID := "applicant"
			if tc.applicantName == "Renamed" {
				applicantID = "leader"
				if err := rooms.SetCharacterRoom(ctx, applicantID, room.ID); err != nil {
					t.Fatal(err)
				}
			}
			if err := rooms.SaveRoom(ctx, room, members); err != nil {
				t.Fatal(err)
			}
			name := tc.applicantName
			if name == "" {
				name = "Applicant"
			}
			chars.characters[applicantID] = createTestCharacter(applicantID, name, 100, 0)
			newGuild := guild.Guild{ID: "new", Color: tc.applicantColor}
			if tc.want == nil {
				newGuild.ID = "old"
			}
			if tc.applicantColor != "" {
				guilds.guilds[newGuild.ID], guilds.charGuilds[applicantID] = newGuild, newGuild.ID
			}
			svc, err := gvg.NewService(rooms, guilds, chars, gvgtest.WithStubs(), gvg.WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			joined, err := svc.JoinRoom(ctx, applicantID, room.ID, tc.password)
			if !errors.Is(err, tc.want) {
				t.Fatalf("JoinRoom = %v, want %v", err, tc.want)
			}
			if tc.want == nil {
				if len(joined.Members) != 5 || joined.Members[4].GuildColor != tc.applicantColor {
					t.Fatalf("join in the new color = %+v", joined)
				}
				return
			}
			if tc.recordsGuild {
				room.GuildColors[color] = gvg.MatchGuild{ID: newGuild.ID}
			}
			after, err := rooms.GetRoom(ctx, room.ID)
			if err != nil || !reflect.DeepEqual(after, gvg.RoomDetail{Room: room, Members: members}) {
				t.Fatalf("room after rejection = %+v, %v", after, err)
			}
			mapped, err := rooms.GetCharacterRoom(ctx, applicantID)
			if applicantID == "leader" {
				if err != nil || mapped != room.ID {
					t.Fatalf("leader mapping = %q, %v", mapped, err)
				}
			} else if !errors.Is(err, gvg.ErrRoomNotFound) {
				t.Fatalf("rejected join published a mapping %q, %v", mapped, err)
			}
		})
	}
}

func TestJoinRejectsARoomWithoutGuildColors(t *testing.T) {
	ctx := t.Context()
	rooms, chars, guilds := gvg.NewMemoryRoomRepository(), newMockCharRepo(), newMockGuildRepo()
	if err := rooms.SaveRoom(ctx, gvg.GvGRoom{ID: "room", Status: gvg.StatusRecruiting, MaxMembers: 4}, []gvg.GvGMember{{CharacterID: "leader"}}); err != nil {
		t.Fatal(err)
	}
	chars.characters["applicant"] = createTestCharacter("applicant", "Applicant", 100, 0)
	guilds.guilds["g"], guilds.charGuilds["applicant"] = guild.Guild{ID: "g", Color: "#33CCFF"}, "g"
	svc, err := gvg.NewService(rooms, guilds, chars, gvgtest.WithStubs(), gvg.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.JoinRoom(ctx, "applicant", "room", ""); err == nil || !strings.Contains(err.Error(), "guild color") {
		t.Fatalf("JoinRoom = %v, want a missing guild color error", err)
	}
	if after, err := rooms.GetRoom(ctx, "room"); err != nil || len(after.Members) != 1 {
		t.Fatalf("rejected join changed the room: %+v, %v", after, err)
	}
}
