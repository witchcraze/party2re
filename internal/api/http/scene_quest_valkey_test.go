package http

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/adventure"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/testutil/gvgtest"
	"github.com/witchcraze/party2re/internal/testutil/partytest"
	"github.com/witchcraze/party2re/internal/testutil/pvptest"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
	vk "github.com/witchcraze/party2re/internal/valkey"
)

type questRoomReadClient struct {
	valkey.Client
	failKey      string
	afterMissing func()
}

func (c *questRoomReadClient) Do(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult {
	args := cmd.Commands()
	if args[0] != "GET" || args[1] != c.failKey {
		return c.Client.Do(ctx, cmd)
	}
	if c.afterMissing == nil {
		return valkey.NewErrorResult(errors.New("injected room body read failure"))
	}
	result := c.Client.Do(ctx, cmd)
	if valkey.IsValkeyNil(result.Error()) {
		c.afterMissing()
	}
	return result
}

func TestQuestValkeyRoomReadFailures(t *testing.T) {
	if os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("PARTY2_VALKEY_ADDR is not configured")
	}
	cfg := vk.ConfigFromEnvironment()
	cfg.DB = 10 // Isolate discovery indices from other suites.
	raw, err := vk.NewClientWithConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(raw.Close)
	client := &questRoomReadClient{Client: raw}
	ctx := t.Context()
	roomID := id.New()

	parties := party.NewValkeyRepository(client)
	arenas, err := pvp.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	battles, err := gvg.NewValkeyRoomRepository(client)
	if err != nil {
		t.Fatal(err)
	}
	chars := &multiPartyGatewayFixture{}
	partyService, err := party.NewService(parties, chars, partyTestStageCatalog{}, adventure.CalculateExitFatigue, partytest.WithStubs(chars), party.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	pvpService, err := pvp.NewService(arenas, chars, pvptest.WithStubs(), pvp.WithTransitionRepository(pvptest.NewMemoryTransitionRepository()), pvp.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	gvgService, err := gvg.NewService(battles, &struct{ gvg.GuildRepository }{}, chars, gvgtest.WithStubs(), gvg.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	store := &gatewayNavigationStore{}
	h, quest := questRouter(t, newGatewayFixture(t), store, partyService, WithPvP(pvpService), WithGvG(gvgService))
	store.selection = quest
	router := h.Router()

	for _, room := range []struct {
		name, key, index string
		publish          func() error
		listed           func(QuestSceneData) bool
	}{
		{"Party", party.DefaultLobbyKeyPrefix + roomID, party.DefaultLobbiesIndexKey, func() error {
			return parties.SaveParty(ctx, party.Party{ID: roomID, Name: "Party", Status: party.StatusRecruiting, MaxMembers: 2})
		}, func(data QuestSceneData) bool { return len(data.Parties) == 1 && data.Parties[0].ID == roomID }},
		{"PvP", pvp.DefaultRoomKeyPrefix + roomID, pvp.DefaultRoomsActiveIndexKey, func() error {
			return arenas.SaveRoom(ctx, pvp.ColosseumRoom{ID: roomID, Name: "Arena", Status: pvp.StatusRecruiting, MaxMembers: 2}, nil)
		}, func(data QuestSceneData) bool { return len(data.Arenas) == 1 && data.Arenas[0].ID == roomID }},
		{"GvG", gvg.DefaultRoomKeyPrefix + roomID, gvg.DefaultRoomsActiveIndexKey, func() error {
			return battles.SaveRoom(ctx, gvg.GvGRoom{ID: roomID, Name: "Guild battle", Status: gvg.StatusRecruiting, MaxMembers: 2}, nil)
		}, func(data QuestSceneData) bool {
			return len(data.GuildBattles) == 1 && data.GuildBattles[0].ID == roomID
		}},
	} {
		t.Run(room.name, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() {
				client.failKey, client.afterMissing = "", nil
				bg := context.Background()
				for _, err := range []error{
					raw.Do(bg, raw.B().Del().Key(room.key).Build()).Error(),
					raw.Do(bg, raw.B().Zrem().Key(room.index).Member(roomID).Build()).Error(),
				} {
					if err != nil {
						t.Error(err)
					}
				}
			})
			must(room.publish())
			body, err := raw.Do(ctx, raw.B().Get().Key(room.key).Build()).ToString()
			must(err)
			score := func() float64 {
				t.Helper()
				value, err := raw.Do(ctx, raw.B().Zscore().Key(room.index).Member(roomID).Build()).AsFloat64()
				must(err)
				return value
			}
			before := score()
			checkListing := func(want bool) {
				t.Helper()
				status, obs := navigationGET(t, router)
				if status != http.StatusOK || room.listed(decodeSceneData[QuestSceneData](t, obs)) != want {
					t.Fatalf("quest listing: status %d, want listed %t, scene %+v", status, want, obs.Scene)
				}
			}
			checkFailure := func() {
				t.Helper()
				if status, _ := navigationGET(t, router); status != http.StatusInternalServerError {
					t.Fatalf("quest read returned HTTP %d, want 500", status)
				}
				if got := score(); got != before {
					t.Fatalf("index score after failed read = %v, want %v", got, before)
				}
			}

			checkListing(true)
			client.failKey = room.key
			checkFailure()
			client.failKey = ""
			checkListing(true)

			replaceBody := func(value string) {
				t.Helper()
				must(raw.Do(ctx, raw.B().Set().Key(room.key).Value(value).Keepttl().Build()).Error())
			}
			replaceBody("{")
			checkFailure()
			replaceBody(body)
			checkListing(true)

			must(raw.Do(ctx, raw.B().Del().Key(room.key).Build()).Error())
			checkListing(false)
			if got := score(); got != before {
				t.Fatalf("index score after missing body = %v, want %v", got, before)
			}

			// Publish after the reader observes absence, before it can alter the index.
			client.failKey, client.afterMissing = room.key, func() { must(room.publish()) }
			checkListing(false)
			client.failKey, client.afterMissing = "", nil
			checkListing(true)
		})
	}
}
