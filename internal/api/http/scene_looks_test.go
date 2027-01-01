package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/runhost"
)

// Every character of a place has a picture, and every picture is one a pack can draw.
func TestFacilityLooks(t *testing.T) {
	library, err := assets.Open(nil)
	if err != nil {
		t.Fatal(err)
	}
	for id, look := range facilityLooks {
		f, ok := facilities[id]
		if !ok {
			t.Errorf("%s is no facility", id)
		}
		if named := f.npc != nil && f.npc.name != ""; named != (look.npc != "") {
			t.Errorf("%s: a named character %t, its picture %q", id, named, look.npc)
		}
		for _, icon := range []string{look.background, look.npc} {
			if _, listed := library.Image(icon, ""); icon != "" && !listed {
				t.Errorf("%s shows %s, which the list lacks", id, icon)
			}
		}
	}
	for id, f := range facilities {
		_, ok := facilityLooks[id]
		if owned := id == "home" || id == "guild" || id == "spectate"; f.placeLog && !ok && !owned {
			t.Errorf("%s has no picture", id)
		}
	}
}

type costumed struct{ unadorned }

func (costumed) GetActiveAppearance(context.Context, string) (string, error) { return "chr_012", nil }

// wardrobe answers only batched reads and counts them.
type wardrobe struct {
	AppearanceService
	worn  map[string]string
	err   error
	calls int
}

func (w *wardrobe) GetActiveAppearances(context.Context, []string) (map[string]string, error) {
	w.calls++
	return w.worn, w.err
}

// A list reads all costumes at once, and never shows default looks when they cannot be read.
func TestListsReadCostumesOnce(t *testing.T) {
	characters := &roomMembersCharStub{presentations: map[string]character.Presentation{
		"worn": {JobID: "job-01", Gender: "m"}, "plain": {JobID: "job-06", Gender: "f"}, "jobless": {},
	}}
	ids := []string{"worn", "plain", "jobless", "gone"}
	want := []string{"chr_012", "job_6_f", "chr_098", ""}
	var rows []character.PresenceSnapshot
	var members []casino.MemberObservation
	for _, id := range ids {
		rows = append(rows, character.PresenceSnapshot{CharacterID: id})
		members = append(members, casino.MemberObservation{CharacterID: id})
	}
	costumes := &wardrobe{worn: map[string]string{"worn": "chr_012"}}
	h := &Handler{appearances: costumes, characters: characters, presence: &fakePresence{rows: rows}}
	presence := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.handleGetPresence(w, httptest.NewRequest(http.MethodGet, "/api/v1/presence", nil))
		return w
	}

	w := presence()
	var got struct {
		Characters []presenceCharacter `json:"characters"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK || len(got.Characters) != len(ids) || costumes.calls != 1 {
		t.Fatalf("presence: %d %s, %d costume reads, %v", w.Code, w.Body, costumes.calls, err)
	}
	room, err := h.casinoMembers(t.Context(), casino.RoomView{Members: members})
	if err != nil || costumes.calls != 2 {
		t.Fatalf("casino: %v, %d costume reads", err, costumes.calls-1)
	}
	for i, id := range ids {
		if got.Characters[i].Icon != want[i] || room[i].Icon != want[i] {
			t.Errorf("%s looks %q online and %q in the casino, want %q", id, got.Characters[i].Icon, room[i].Icon, want[i])
		}
	}

	costumes.err = errors.New("store down")
	if w := presence(); w.Code != http.StatusInternalServerError {
		t.Errorf("presence without costumes: %d %s", w.Code, w.Body)
	}
	if _, err := h.casinoMembers(t.Context(), casino.RoomView{Members: members}); !errors.Is(err, costumes.err) {
		t.Errorf("casino without costumes: %v", err)
	}
}

// A costume precedes the job's look, as $m{icon} does.
func TestCostumeIsSeenInPlace(t *testing.T) {
	members := &fakePlaceMembers{}
	f, _, _, router := bankSceneRouter(t, WithPlaceMembers(members), WithAppearances(costumed{}))
	f.char.JobID, f.char.Gender = "job-01", corecharacter.GenderMale
	if status, observation := navigationGET(t, router); status != 200 || observation.Character.Icon != "chr_012" {
		t.Fatalf("own look: %d %+v", status, observation.Character)
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"presence_refresh","params":{}}`, nil); status != 200 || len(members.refreshedAs) != 1 || members.refreshedAs[0].Icon != "chr_012" {
		t.Fatalf("listed look: %d %s %+v", status, raw["error"], members.refreshedAs)
	}
}

// Players keep their avatar in battle until they fall; everyone else shows the present form.
func TestRunActorLooks(t *testing.T) {
	h := &Handler{characters: &roomMembersCharStub{presentations: map[string]character.Presentation{
		"hero": {AvatarURL: "a", AuraEffect: 3}, "ally": {AvatarURL: "b", AuraEffect: 4}, "foe": {AvatarURL: "c"},
	}}}
	views, _, err := h.runActorViews(t.Context(), []runhost.ObservedActor{
		{ID: "hero", TeamID: "t", Icon: "job_79_m_change", HP: 1, MaxHP: 1},
		{ID: "ally", TeamID: "t", Icon: "chr_099", MaxHP: 1},
		{ID: "foe", NPC: true, Icon: "mon_516", Boss: true, Curse: 2, HP: 1, MaxHP: 1},
	}, "hero")
	if err != nil || len(views) != 3 {
		t.Fatalf("%+v %v", views, err)
	}
	type look struct {
		icon, url   string
		boss        bool
		aura, curse int
	}
	for i, want := range []look{{"job_79_m_change", "a", false, 3, 0}, {"chr_099", "", false, 0, 0}, {"mon_516", "", true, 0, 2}} {
		if got := (look{views[i].Icon, views[i].IconURL, views[i].Boss, views[i].AuraEffect, views[i].Curse}); got != want {
			t.Errorf("%s looks %+v, want %+v", views[i].ID, got, want)
		}
	}
}

// In Indian poker whoever folded or sits out is drawn as fallen; the other games keep everyone's look.
func TestCasinoLooks(t *testing.T) {
	h := &Handler{appearances: unadorned{}, characters: &roomMembersCharStub{presentations: map[string]character.Presentation{
		"a": {JobID: "job-01", Gender: "m"}, "b": {JobID: "job-06", Gender: "f"}, "c": {JobID: "job-02", Gender: "m"}, "d": {JobID: "job-02", Gender: "f"},
	}}}
	members := []casino.MemberObservation{
		{CharacterID: "a", Action: casino.MemberUndecided}, {CharacterID: "b", Action: casino.MemberAction(casino.ActionFold)},
		{CharacterID: "c", Action: casino.MemberWaiting}, {CharacterID: "d", IsSpectator: true, Action: casino.MemberWaiting},
	}
	for game, want := range map[casino.GameType][]string{
		casino.GameTypeIndian:  {"job_1_m", "chr_099", "chr_099", "job_2_f"},
		casino.GameTypeHighLow: {"job_1_m", "job_6_f", "job_2_m", "job_2_f"},
	} {
		got, err := h.casinoMembers(t.Context(), casino.RoomView{Room: casino.RoomObservation{RoomSummary: casino.RoomSummary{GameType: game}}, Members: members})
		if err != nil {
			t.Fatal(err)
		}
		for i, m := range got {
			if m.Icon != want[i] || members[i].Icon != "" {
				t.Errorf("%s: %s looks %q, want %q", game, m.CharacterID, m.Icon, want[i])
			}
		}
	}
}

func TestReplayBackground(t *testing.T) {
	for _, tc := range []struct{ background, field, want string }{
		{"stage-05", "", "bg_stage5"}, {"stage-26-winter", "", "bg_stage26_4"}, {"stage-05", "burn", "bg_burn"}, {"", "", ""},
	} {
		if got := replayBackground(replay.Scene{Background: tc.background, Field: tc.field}); got != tc.want {
			t.Errorf("%+v shows %q", tc, got)
		}
	}
}
