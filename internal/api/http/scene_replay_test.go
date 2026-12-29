package http

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type replayStub struct {
	ReplayArchive
	t      *testing.T
	owner  string
	scenes []replay.Scene
	err    error
}

func (s *replayStub) GetLatest(_ context.Context, player, actor string, offset, limit int) (replay.LatestArchive, error) {
	if player != s.owner || actor != "hero" {
		s.t.Errorf("read as %s/%s", player, actor)
	}
	from := min(offset, len(s.scenes))
	return replay.LatestArchive{CopyID: "copy", Pending: true, Total: len(s.scenes), Scenes: s.scenes[from:min(from+limit, len(s.scenes))]}, s.err
}

func TestReplaySceneRendersAndPagesTheActorsArchive(t *testing.T) {
	f, store := newGatewayFixture(t), &gatewayNavigationStore{selection: playercontext.Selection{Destination: "replay"}}
	hp := 5
	stub := &replayStub{t: t, owner: f.char.PlayerID}
	for i := range 25 {
		stub.scenes = append(stub.scenes, replay.Scene{Title: "平原", Floor: i, Background: "stage-00", Field: "fog", Color: "#FFFFFF",
			Members: []replay.SceneMember{{Name: "Hero", Team: "party", Icon: "hero", HP: &hp, HPPercent: 50, Status: "毒"}, {Name: "ぬし", NPC: true, Team: "enemy", HPPercent: 100, Tension: 1.5}},
			Comments: []runhost.LogRow{
				{OccurredAt: time.Unix(2, 0), SpeakerKind: placelog.SpeakerNPC, Treasure: &runhost.TreasureResult{}},
				{OccurredAt: time.Unix(1, 0), SpeakerKind: placelog.SpeakerCharacter, Name: "Hero", Color: "#123456", Text: "やあ"},
			}})
	}
	service := contexttest.NewService(f, f, timertest.NewMemoryService(), testNavigation(store,
		playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "quest", Parent: "town"},
		playercontext.SceneDefinition{ID: "replay", Parent: "quest", Pageable: true}))
	h, err := NewTestHandler(f, f, &struct{ AdventureService }{}, navigationShopService{}, WithPlayerContext(service), WithReplay(stub))
	if err != nil {
		t.Fatal(err)
	}
	router := h.Router()

	status, response := navigationGET(t, router)
	data := decodeSceneData[ReplaySceneData](t, response)
	if status != 200 || data.CopyID != "copy" || !data.Pending || data.Total != 25 || len(data.Scenes) != 20 || data.Page.Next == nil || data.Page.Next.Offset != 20 || !hasHomeAction(response, "scene_page") {
		t.Fatalf("first page: %d %+v", status, data)
	}
	first := data.Scenes[0]
	if first.Title != "平原 0階" || *first.Members[0].HP != 5 || first.Members[1].HP != nil ||
		first.Comments[0].Name != "＠" || first.Comments[0].Text != "宝箱を開けたが、中は空だった。" || first.Comments[1].Text != "やあ" {
		t.Fatalf("scene: %+v", first)
	}
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_page","params":{"destination":"replay","offset":20,"limit":20}}`, nil)
	if status != 200 {
		t.Fatalf("page: %d %s", status, raw)
	}
	_, response = navigationGET(t, router)
	if data = decodeSceneData[ReplaySceneData](t, response); len(data.Scenes) != 5 || data.Scenes[0].Title != "平原 20階" || data.Page.Next != nil || hasHomeAction(response, "scene_page") {
		t.Fatalf("last page: %+v", data)
	}
	// A shorter Replay replaced the one being paged.
	stub.scenes = stub.scenes[:3]
	if _, response = navigationGET(t, router); len(decodeSceneData[ReplaySceneData](t, response).Scenes) != 0 {
		t.Fatal("page past the end")
	}
	for _, unreadable := range []error{replay.ErrArchiveSourceUnavailable, errors.New("read failed")} {
		stub.err = fmt.Errorf("archive: %w", unreadable)
		if status, _ := navigationGET(t, router); status != 500 {
			t.Fatalf("%v shown as %d", unreadable, status)
		}
	}
}
