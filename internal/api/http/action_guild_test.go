package http

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

// guildFixture is an in-memory guild: "g1" with the actor "hero" as master or
// member, a pending applicant and a gold medal decoration.
type guildFixture struct {
	*gatewayFixture
	g              guild.Guild
	role           guild.Role
	member         bool
	unmoved        bool // Found commits but the founder stays
	others         []guild.Guild
	readErr        error
	statusOverride *guild.Status
	outcome        guild.AssignOutcome
	calls          []string
	presences      []string
	decorations    []guild.Decoration
	log            *fakePlaceLog
}

func (f *guildFixture) Get(_ context.Context, id string) (guild.Detail, error) {
	if f.readErr != nil {
		return guild.Detail{}, f.readErr
	}
	if id != f.g.ID {
		return guild.Detail{}, guild.ErrGuildNotFound
	}
	members := []guild.Member{
		{CharacterID: "boss", CharacterName: "ボス", Role: guild.RoleLeader, Title: guild.DefaultTitleLeader},
		{CharacterID: "applicant", CharacterName: "申請者", Role: guild.RoleMember, Title: guild.DefaultTitlePending, IsPending: true},
	}
	if f.member {
		members = append(members, guild.Member{CharacterID: "hero", CharacterName: f.char.Name, Role: f.role, Title: "隊長"})
	}
	return guild.Detail{Guild: f.g, Members: members, Decorations: f.decorations}, nil
}

func (f *guildFixture) GetByCharacter(_ context.Context, id string) (guild.Guild, guild.Member, error) {
	if f.readErr != nil {
		return guild.Guild{}, guild.Member{}, f.readErr
	}
	if id != "hero" || !f.member {
		return guild.Guild{}, guild.Member{}, guild.ErrCharacterNotInGuild
	}
	return f.g, guild.Member{GuildID: f.g.ID, CharacterID: id, Role: f.role, Title: "隊長"}, nil
}

func (f *guildFixture) Status(ctx context.Context, id, selectedGuildID string) (guild.Status, error) {
	if f.readErr != nil {
		return guild.Status{}, f.readErr
	}
	if f.statusOverride != nil {
		return *f.statusOverride, nil
	}
	var status guild.Status
	g, m, err := f.GetByCharacter(ctx, id)
	switch {
	case err == nil:
		status.Guild = &g
		status.Member = &m
		status.IsLeader = m.Role == guild.RoleLeader && g.LeaderCharacterID == id
		status.CanLeave = true
		status.CanChangeMark = status.IsLeader
		status.CanChangeWallpaper = status.IsLeader
		status.CanDisband = status.IsLeader
		status.CanUpdateColor = status.IsLeader
		status.CanUpdateNotice = status.IsLeader
		status.CanAssign = status.IsLeader
	case errors.Is(err, guild.ErrCharacterNotInGuild):
		status.CanCreate = true
		status.CanApply = true
	default:
		return guild.Status{}, err
	}
	if selectedGuildID != "" {
		detail, err := f.Get(ctx, selectedGuildID)
		if err != nil {
			return guild.Status{}, err
		}
		status.Selected = &detail
		if status.CanApply && slices.ContainsFunc(detail.Members, func(member guild.Member) bool { return member.CharacterID == id }) {
			status.CanApply = false
		}
	}
	return status, nil
}

func (f *guildFixture) List(context.Context, int, int) ([]guild.Guild, error) {
	return append([]guild.Guild{f.g}, f.others...), f.readErr
}

func (f *guildFixture) Listing(context.Context) (guild.Listing, error) {
	return guild.Listing{}, f.readErr
}

func (f *guildFixture) record(ctx context.Context, call string) error {
	f.calls = append(f.calls, call)
	_, err := f.execute(ctx, "hero", 0)
	return err
}

func (f *guildFixture) Found(ctx context.Context, actor, name string) (guild.Founding, error) {
	if err := f.record(ctx, "create "+name); err != nil {
		return guild.Founding{}, err
	}
	f.g, f.member, f.role = guild.Guild{ID: "g2", Name: name, LeaderCharacterID: actor}, true, guild.RoleLeader
	return guild.Founding{Guild: f.g, Founder: f.char, Moved: !f.unmoved}, nil
}

func (f *guildFixture) ApplyToJoin(ctx context.Context, id, actor string) error {
	return f.record(ctx, "apply "+id+" "+actor)
}

func (f *guildFixture) Assign(ctx context.Context, id, actor, target, title string) (guild.AssignOutcome, error) {
	return f.outcome, f.record(ctx, fmt.Sprintf("assign %s %s %s %s", id, actor, target, title))
}

func (f *guildFixture) BroadcastCallout(ctx context.Context, id, actor, message string) error {
	return f.record(ctx, "callout "+id+" "+message)
}

func (f *guildFixture) RecordRoomPresence(_ context.Context, id string) error {
	f.presences = append(f.presences, id)
	return nil
}

func (f *guildFixture) UpdateColor(ctx context.Context, id, actor, color string) error {
	return f.record(ctx, "color "+id+" "+color)
}

func (f *guildFixture) UpdateNotice(ctx context.Context, id, actor, notice string) error {
	return f.record(ctx, "notice "+id+" "+notice)
}

func (f *guildFixture) ChangeMark(ctx context.Context, id, actor, mark string) (corecharacter.Character, error) {
	return f.char, f.record(ctx, "mark "+id+" "+mark)
}

func (f *guildFixture) ChangeWallpaper(ctx context.Context, id, actor, wallpaper string) (corecharacter.Character, error) {
	return f.char, f.record(ctx, "wallpaper "+id+" "+wallpaper)
}

func (f *guildFixture) Disband(ctx context.Context, id, actor string) error {
	return f.record(ctx, "disband "+id)
}

func (f *guildFixture) Leave(ctx context.Context, id, actor string) error {
	return f.record(ctx, "leave "+id)
}

func (f *guildFixture) DecayGuildPoints(context.Context, float64) (float64, error) { return 0, nil }

func newGuildFixture(t *testing.T, destination string, member bool, role guild.Role) (*guildFixture, *gatewayNavigationStore, *fakePlaceMembers, http.Handler) {
	t.Helper()
	f := &guildFixture{gatewayFixture: newGatewayFixture(t), g: guild.Guild{ID: "g1", Name: "銀の盾", LeaderCharacterID: "boss", Color: "#33CCFF"}, member: member, role: role, log: &fakePlaceLog{byPlace: map[placelog.Place][]placelog.Entry{}}}
	f.decorations = []guild.Decoration{{Kind: guild.GoldMedal, Icon: "medal_gold_medal"}}
	if role == guild.RoleLeader {
		f.g.LeaderCharacterID = "hero"
	}
	f.char.Name = "勇者"
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: destination}}
	members := &fakePlaceMembers{}
	timers := timertest.NewMemoryService()
	pc := contexttest.NewService(f.gatewayFixture, timers, playercontext.WithActionWait(timers, playercontext.DefaultActionWait), testNavigation(store,
		playercontext.SceneDefinition{ID: "town", Pageable: true},
		playercontext.SceneDefinition{ID: "join_guild", Parent: "town", SubjectKind: "guild", Pageable: true, SubjectAvailable: func(ctx context.Context, _, target string) (bool, error) {
			_, err := f.Get(ctx, target)
			return err == nil, nil
		}},
		playercontext.SceneDefinition{ID: "guild", Parent: "town", CanEnter: func(ctx context.Context, c corecharacter.Character) (bool, error) {
			_, _, err := f.GetByCharacter(ctx, c.ID)
			if errors.Is(err, guild.ErrCharacterNotInGuild) {
				return false, nil
			}
			return err == nil, err
		}}))
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
		WithGuild(f), WithPlayerContext(pc), WithPlaceLog(f.log), WithPlaceMembers(members), func(h *Handler) { h.homes = f.gatewayFixture })
	if err != nil {
		t.Fatal(err)
	}
	return f, store, members, h.Router()
}

func assertOffers(t *testing.T, observation PlayerContextResponse, offers map[string]bool) {
	t.Helper()
	for action, want := range offers {
		if offered(observation, action) != want {
			t.Fatalf("%s offered=%v, want %v", action, !want, want)
		}
	}
}

func TestGuildAssociationOffersCommandsByAffiliation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		member bool
		role   guild.Role
		offers map[string]bool
	}{
		{"unaffiliated", false, "", map[string]bool{"guild_create": true, "scene_select": true, "npc_talk": true, "guild_mark": false, "guild_leave": false, "guild_disband": false}},
		{"member", true, guild.RoleMember, map[string]bool{"guild_create": false, "guild_leave": true, "guild_mark": false, "guild_wallpaper": false, "guild_disband": false}},
		{"master", true, guild.RoleLeader, map[string]bool{"guild_create": false, "guild_leave": true, "guild_mark": true, "guild_wallpaper": true, "guild_disband": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, store, _, router := newGuildFixture(t, "join_guild", tc.member, tc.role)
			status, observation := navigationGET(t, router)
			data := decodeSceneData[GuildAssociationSceneData](t, observation)
			if status != 200 || observation.Scene.Title != "ギルド" || len(data.Guilds) != 1 || len(data.Marks) != 66 || data.CreationFee != guild.CreationFee || data.Wallpapers[0].Price != 0 ||
				(data.Affiliation != nil) != tc.member {
				t.Fatalf("scene: %d %+v", status, data)
			}
			// The commands accept every value the scene offers.
			for _, w := range data.Wallpapers {
				if price, err := guild.LookupWallpaperPrice(w.Wallpaper); err != nil || price != w.Price {
					t.Fatalf("offered wallpaper %+v: %d %v", w, price, err)
				}
			}
			for _, mark := range data.Marks {
				if err := guild.ValidateMark(mark.Mark); err != nil {
					t.Fatalf("offered mark %+v: %v", mark, err)
				}
			}
			assertOffers(t, observation, tc.offers)
			if store.writes != 0 || f.executions != 0 || len(f.presences) != 0 {
				t.Fatalf("GET mutated: %d %d %v", store.writes, f.executions, f.presences)
			}
		})
	}
}

func TestGuildAssociationSelectedGuildBindsApply(t *testing.T) {
	f, store, _, router := newGuildFixture(t, "join_guild", false, "")
	store.selection.Subject = playercontext.Subject{Kind: "guild", ID: "g1"}
	_, observation := navigationGET(t, router)
	data := decodeSceneData[GuildAssociationSceneData](t, observation)
	if data.Selected == nil || len(data.Selected.Members) != 2 || data.Selected.Members[0].Name != "ボス" || data.Selected.Members[1].Name != "申請者" || !data.Selected.Members[1].Pending || len(data.Selected.Decorations) != 1 {
		t.Fatalf("selected: %+v", data.Selected)
	}
	if f.characterCalls != 1 { // authorizeCharacter only; no per-member Get
		t.Fatalf("guild view made %d character Gets, want 1 (auth only)", f.characterCalls)
	}
	i := slices.IndexFunc(observation.AvailableActions, func(a ContextAction) bool { return a.Action == "guild_apply" })
	if i < 0 || observation.AvailableActions[i].ParamsTemplate["guild_id"] != "g1" {
		t.Fatalf("guild_apply not bound: %+v", observation.AvailableActions)
	}
	store.selection.Subject.ID = "gone"
	if _, observation := navigationGET(t, router); observation.Scene.Kind != "selection_unavailable" {
		t.Fatalf("missing guild: %+v", observation.Scene)
	}
}

func TestGuildRoomObservesRosterForMembersOnly(t *testing.T) {
	f, store, _, router := newGuildFixture(t, "guild", true, guild.RoleMember)
	f.decorations = append(f.decorations, guild.Decoration{Kind: "order", Icon: "medal_order"})
	status, observation := navigationGET(t, router)
	data := decodeSceneData[GuildRoomSceneData](t, observation)
	if status != 200 || observation.Scene.Title != "銀の盾" || len(data.View.Members) != 3 || data.View.Members[0].Name != "ボス" || data.View.Members[2].Name != "勇者" || data.IsLeader || len(data.Assignable) != 0 || len(data.ColorSamples) != 0 {
		t.Fatalf("room: %d %+v", status, data)
	}
	if f.characterCalls != 1 { // authorizeCharacter only; no per-member Get
		t.Fatalf("guild room made %d character Gets, want 1 (auth only)", f.characterCalls)
	}
	if len(data.View.Decorations) != 2 || !slices.ContainsFunc(observation.Scene.Members, func(m PlaceMember) bool {
		return m.Kind == "npc" && m.Name == "勲章" && m.IconURL == ""
	}) || !slices.ContainsFunc(observation.Scene.Members, func(m PlaceMember) bool {
		return m.Kind == "npc" && m.Name == "金メダル" && m.IconURL == ""
	}) {
		t.Fatalf("decoration not listed: %+v", observation.Scene.Members)
	}
	assertOffers(t, observation, map[string]bool{"guild_callout": true, "npc_talk": true, "place_say": true, "guild_color": false, "guild_message": false, "guild_assign": false})
	if store.writes != 0 || f.executions != 0 || len(f.presences) != 0 {
		t.Fatal("GET mutated")
	}

	f.role, f.g.LeaderCharacterID = guild.RoleLeader, "hero"
	_, observation = navigationGET(t, router)
	if data := decodeSceneData[GuildRoomSceneData](t, observation); !data.IsLeader || len(data.ColorSamples) != 10 || len(data.View.Members) != 3 ||
		slices.ContainsFunc(data.Assignable, func(m GuildMemberView) bool { return m.CharacterID == "hero" }) || len(data.Assignable) != 2 {
		t.Fatalf("leader room: %+v", data)
	}
	assertOffers(t, observation, map[string]bool{"guild_color": true, "guild_message": true, "guild_assign": true})

	// Expelled while inside: the room is unavailable and only navigation remains.
	f.member = false
	_, observation = navigationGET(t, router)
	if observation.Scene.Kind != "selection_unavailable" || offered(observation, "guild_callout") {
		t.Fatalf("expelled: %+v", observation.Scene)
	}
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("scene_back", `{}`), nil); status != 200 {
		t.Fatalf("expelled actor could not leave: %d %s", status, raw)
	}
}

func TestGuildScenesFollowServiceStatusOfferFlags(t *testing.T) {
	t.Run("association reads flags from status without recomputing role", func(t *testing.T) {
		f, store, _, router := newGuildFixture(t, "join_guild", true, guild.RoleMember)
		store.selection.Subject = playercontext.Subject{Kind: "guild", ID: "g1"}
		detail, err := f.Get(context.Background(), "g1")
		if err != nil {
			t.Fatal(err)
		}
		member := guild.Member{GuildID: "g1", CharacterID: "hero", Role: guild.RoleMember, Title: "隊員"}
		f.statusOverride = &guild.Status{
			Guild:         &f.g,
			Member:        &member,
			Selected:      &detail,
			CanApply:      true,
			CanChangeMark: true,
			CanLeave:      false,
		}
		_, observation := navigationGET(t, router)
		assertOffers(t, observation, map[string]bool{
			"guild_create":    false,
			"guild_apply":     true,
			"guild_mark":      true,
			"guild_wallpaper": false,
			"guild_leave":     false,
			"guild_disband":   false,
		})
	})

	t.Run("room reads flags from status without recomputing leader", func(t *testing.T) {
		f, _, _, router := newGuildFixture(t, "guild", true, guild.RoleLeader)
		member := guild.Member{GuildID: "g1", CharacterID: "hero", Role: guild.RoleLeader, Title: guild.DefaultTitleLeader}
		f.statusOverride = &guild.Status{
			Guild:           &f.g,
			Member:          &member,
			IsLeader:        false,
			CanUpdateColor:  true,
			CanUpdateNotice: false,
			CanAssign:       false,
		}
		_, observation := navigationGET(t, router)
		data := decodeSceneData[GuildRoomSceneData](t, observation)
		if data.IsLeader || len(data.ColorSamples) != 10 || len(data.Assignable) != 0 {
			t.Fatalf("room data = %+v", data)
		}
		assertOffers(t, observation, map[string]bool{
			"guild_callout": true,
			"guild_color":   true,
			"guild_message": false,
			"guild_assign":  false,
		})
	})
}

func TestGuildRoomRejectsNonMembers(t *testing.T) {
	_, _, _, router := newGuildFixture(t, "town", false, "")
	_, observation := navigationGET(t, router)
	if data := decodeSceneData[TownSceneData](t, observation); slices.ContainsFunc(data.Destinations, func(d SceneDestination) bool { return d.ID == "guild" }) {
		t.Fatal("non-member offered the guild room")
	}
	if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("scene_enter", `{"destination":"guild"}`), nil); status/100 != 4 {
		t.Fatalf("non-member entered: %d", status)
	}
}

func TestGuildScenesFailOnRequiredRead(t *testing.T) {
	for _, destination := range []string{"join_guild", "guild"} {
		f, _, _, router := newGuildFixture(t, destination, true, guild.RoleMember)
		f.readErr = errors.New("private")
		if status, observation := navigationGET(t, router); status != 500 || observation.Scene.Data != nil {
			t.Fatalf("%s partial observation: %d %+v", destination, status, observation)
		}
	}
}

func TestGuildRoomPresenceKeepsGuildActive(t *testing.T) {
	f, _, members, router := newGuildFixture(t, "guild", true, guild.RoleMember)
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("presence_refresh", `{}`), nil); status != 200 {
		t.Fatalf("%d %s", status, raw)
	}
	if !slices.Equal(f.presences, []string{"g1"}) || len(members.refreshed) != 1 || members.refreshed[0] != (placelog.Place{Kind: "guild", ID: "g1"}) {
		t.Fatalf("presence %v place %v", f.presences, members.refreshed)
	}
}

// Entering the room is enough; it needs no further command.
func TestEnteringTheGuildRoomKeepsGuildActive(t *testing.T) {
	f, _, members, router := newGuildFixture(t, "town", true, guild.RoleMember)
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("scene_enter", `{"destination":"guild"}`), nil); status != 200 {
		t.Fatalf("%d %s", status, raw)
	}
	if want := []placelog.Place{{Kind: placelog.KindFacility, ID: "town"}, {Kind: "guild", ID: "g1"}}; !slices.Equal(f.presences, []string{"g1"}) || !slices.Equal(members.refreshed, want) {
		t.Fatalf("presence %v place %v", f.presences, members.refreshed)
	}
}

func TestGuildRoomTalkShowsMessageOrRoster(t *testing.T) {
	f, _, _, router := newGuildFixture(t, "guild", true, guild.RoleMember)
	f.g.Notice = "今夜集合"
	_, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"npc_talk","params":{}}`, nil)
	if r := npcResult(t, raw); r.NPCName != "@銀の盾" || !r.Private || r.Dialogue != "今夜集合" {
		t.Fatalf("notice talk %+v", r)
	}
	f.g.Notice = ""
	_, raw = gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"npc_talk","params":{}}`, nil)
	if r := npcResult(t, raw); r.Dialogue != "ボス＠ギルマス,申請者＠参加申請中,勇者＠隊長" {
		t.Fatalf("roster talk %+v", r)
	}
}

// guildLog renders a place's rows oldest first as speaker: text.
func guildLog(f *guildFixture, place placelog.Place) []string {
	var out []string
	for _, e := range slices.Backward(f.log.byPlace[place]) {
		out = append(out, e.Name+": "+e.Text)
	}
	return out
}

func TestGuildCommands(t *testing.T) {
	association, room := placelog.Place{Kind: placelog.KindFacility, ID: "join_guild"}, placelog.Place{Kind: "guild", ID: "g1"}
	for _, tc := range []struct {
		destination, action, params string
		role                        guild.Role
		outcome                     guild.AssignOutcome
		call, message               string
		log                         []string // join_guild.cgi / guild.cgi $com and $npc_com
	}{
		{"join_guild", "guild_mark", `{"mark":"mark_012"}`, guild.RoleLeader, "", "mark g1 mark_012", "銀の盾のマークは今から「12」です。いかがでしょうか？", []string{"勇者: ＠まーく>12", "@支配人: 銀の盾のマークは今から「12」です。いかがでしょうか？"}},
		{"join_guild", "guild_wallpaper", `{"wallpaper":"bg_farm"}`, guild.RoleLeader, "", "wallpaper g1 bg_farm", "銀の盾の壁紙は今から「farm」です。いかがでしょうか？", []string{"勇者: ＠かべがみ>farm", "@支配人: 銀の盾の壁紙は今から「farm」です。いかがでしょうか？"}},
		{"join_guild", "guild_leave", `{}`, guild.RoleMember, "", "leave g1", "銀の盾の脱退手続きを承りました。", []string{"勇者: ＠だったい", "@支配人: 銀の盾の脱退手続きを承りました。"}},
		{"join_guild", "guild_disband", `{}`, guild.RoleLeader, "", "disband g1", "銀の盾の解散を承りました。これで手続きは完了です。", []string{"勇者: ＠かいさん", "@支配人: 銀の盾の解散を承りました。これで手続きは完了です。"}},
		{"guild", "guild_callout", `{"message":"集合"}`, guild.RoleMember, "", "callout g1 集合", "銀の盾の皆さんに宛てて、呼びかけの手紙を発送しました。", []string{"勇者: ＠よびかける>集合", "@銀の盾: 銀の盾の皆さんに宛てて、呼びかけの手紙を発送しました。"}},
		{"guild", "guild_color", `{"color":"#ff3333"}`, guild.RoleLeader, "", "color g1 #ff3333", "新しいギルドカラーは#FF3333です。", []string{"勇者: ＠からー>#ff3333 新しいギルドカラーは#FF3333です。"}},
		{"guild", "guild_message", `{"message":"ようこそ"}`, guild.RoleLeader, "", "notice g1 ようこそ", "ギルドに新しいメッセージを掲示しました。", []string{"勇者: ＠めっせーじ>ようこそ ギルドに新しいメッセージを掲示しました。"}},
		{"guild", "guild_assign", `{"member_id":"applicant","title":"見習い"}`, guild.RoleLeader, guild.AssignApproved, "assign g1 hero applicant 見習い", "勇者さんが銀の盾の仲間に加わりました。", []string{"勇者: ＠あたえる>勇者＠やくしょく>見習い", "@銀の盾: 勇者さんが銀の盾の仲間に加わりました。"}},
		{"guild", "guild_assign", `{"member_id":"applicant","title":"追放"}`, guild.RoleLeader, guild.AssignRejected, "assign g1 hero applicant 追放", "勇者さんの加入申請を断りました。", []string{"勇者: ＠あたえる>勇者＠やくしょく>追放", "@銀の盾: 勇者さんの加入申請を断りました。"}},
		{"guild", "guild_assign", `{"member_id":"boss","title":"追放"}`, guild.RoleLeader, guild.AssignExpelled, "assign g1 hero boss 追放", "勇者さんの追放が決まり、銀の盾の名簿から外れました。", []string{"勇者: ＠あたえる>勇者＠やくしょく>追放", "@銀の盾: 勇者さんの追放が決まり、銀の盾の名簿から外れました。"}},
		{"guild", "guild_assign", `{"member_id":"applicant","title":"見習い"}`, guild.RoleLeader, guild.AssignStaleApplicationRemoved, "assign g1 hero applicant 見習い", "勇者さんはすでに別のギルドの一員です。申請を一覧から外しました。", []string{"勇者: ＠あたえる>勇者＠やくしょく>見習い", "@銀の盾: 勇者さんはすでに別のギルドの一員です。申請を一覧から外しました。"}},
		{"guild", "guild_assign", `{"member_id":"boss","title":"副長"}`, guild.RoleLeader, guild.AssignRetitled, "assign g1 hero boss 副長", "", []string{"勇者: ＠あたえる>勇者＠やくしょく>副長"}},
	} {
		t.Run(tc.call+" "+string(tc.outcome), func(t *testing.T) {
			f, _, _, router := newGuildFixture(t, tc.destination, true, tc.role)
			f.outcome = tc.outcome
			status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
			got := tavernResult[GuildResult](t, raw)
			// guild.cgi color/message append to the actor's row; no NPC speaks.
			actorOnly := tc.action == "guild_color" || tc.action == "guild_message"
			if status != 200 || !slices.Equal(f.calls, []string{tc.call}) || got.Message != tc.message || got.Outcome != tc.outcome || (got.NPCName == "") != actorOnly {
				t.Fatalf("%d %v %+v", status, f.calls, got)
			}
			place := cmp.Or(map[string]placelog.Place{"join_guild": association}[tc.destination], room)
			if log := guildLog(f, place); !slices.Equal(log, tc.log) || f.log.writes != 1 {
				t.Fatalf("log %q (%d writes), want %q", log, f.log.writes, tc.log)
			}
			if waitMS(t, raw) <= 0 {
				t.Fatal("command did not start its wait")
			}
		})
	}
}

func TestGuildCreateReportsTheFoundersMove(t *testing.T) {
	f, _, _, router := newGuildFixture(t, "join_guild", false, "")
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("guild_create", `{"name":"新月"}`), nil)
	got := tavernResult[GuildResult](t, raw)
	if status != 200 || got.Message != "「新月」の設立を承認いたしました。おめでとうございます！" || got.Selection == nil || *got.Selection != (playercontext.Selection{Destination: "guild"}) || got.Character == nil {
		t.Fatalf("%d %+v %v", status, got, f.calls)
	}
	// The echo stays in the association; the new room opens with the grant.
	if log := guildLog(f, placelog.Place{Kind: placelog.KindFacility, ID: "join_guild"}); !slices.Equal(log, []string{"勇者: ＠つくる>新月", "@支配人: 「新月」の設立を承認いたしました。おめでとうございます！"}) {
		t.Fatalf("association log %q", log)
	}
	if room := f.log.byPlace[placelog.Place{Kind: "guild", ID: "g2"}]; len(room) != 1 || room[0].SpeakerKind != placelog.SpeakerNPC || room[0].Name != "@支配人" ||
		room[0].Text != "設立のお手続きが済みました。皆さん、ようこそ。＠ギルド>新月" || room[0].RecipientCharacterID != "" {
		t.Fatalf("room seed %+v", room)
	}
	stay, _, _, stayRouter := newGuildFixture(t, "join_guild", false, "")
	stay.unmoved = true
	status, raw = gatewayRequest(t, stayRouter, "hero", "session", "application/json", saleGatewayBody("guild_create", `{"name":"新月"}`), nil)
	if unmoved := tavernResult[GuildResult](t, raw); status != 200 || unmoved.Selection != nil || unmoved.Message != got.Message || unmoved.Guild == nil || len(stay.calls) != 1 {
		t.Fatalf("unmoved founder: %d %+v %v", status, unmoved, stay.calls)
	}
	f2, _, _, router2 := newGuildFixture(t, "join_guild", false, "")
	f2.log.err = errors.New("valkey down") // display-only rows never fail the command
	status, raw = gatewayRequest(t, router2, "hero", "session", "application/json", saleGatewayBody("guild_create", `{"name":"ab\n\u0301"}`), nil)
	got = tavernResult[GuildResult](t, raw)
	if status != 200 || got.Message != "「ab」の設立を承認いたしました。おめでとうございます！" {
		t.Fatalf("decode_pt guild_create: %d %+v %v", status, got, f2.calls)
	}
}

func TestGuildApplyNamesMasterAndUsesSelectedGuild(t *testing.T) {
	f, store, _, router := newGuildFixture(t, "join_guild", false, "")
	store.selection.Subject = playercontext.Subject{Kind: "guild", ID: "g1"}
	status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("guild_apply", `{"guild_id":"g1"}`), nil)
	if got := tavernResult[GuildResult](t, raw); status != 200 || got.Message != "銀の盾のギルドマスター、勇者さんに申請のお手紙を送りました。お返事をお待ちください。" || !slices.Equal(f.calls, []string{"apply g1 hero"}) {
		t.Fatalf("%d %+v %v", status, got, f.calls)
	}
	if log := guildLog(f, placelog.Place{Kind: placelog.KindFacility, ID: "join_guild"}); !slices.Equal(log, []string{"勇者: ＠さんか>銀の盾", "@支配人: 銀の盾のギルドマスター、勇者さんに申請のお手紙を送りました。お返事をお待ちください。"}) {
		t.Fatalf("apply log %q", log)
	}
	// A guild other than the observed subject is rejected before execution.
	f.calls = nil
	if status, _ := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("guild_apply", `{"guild_id":"g9"}`), nil); status/100 != 4 || len(f.calls) != 0 {
		t.Fatalf("unbound guild accepted: %d %v", status, f.calls)
	}
}

func TestGuildCommandErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		code   string
		status int
	}{
		{guild.ErrUnauthorized, "GUILD_FORBIDDEN", 403},
		{guild.ErrCannotKickLeader, "GUILD_FORBIDDEN", 403},
		{guild.ErrTargetNotMember, "GUILD_MEMBER_NOT_FOUND", 409},
		{guild.ErrCharacterNotInGuild, "GUILD_NOT_MEMBER", 409},
		{guild.ErrReservedRoleTitle, "GUILD_INVALID_INPUT", 400},
		{guild.ErrInvalidNotice, "GUILD_INVALID_INPUT", 400},
		{errors.New("private storage failure"), "EXECUTION_FAILED", 500},
	} {
		t.Run(tc.code, func(t *testing.T) {
			f, _, _, router := newGuildFixture(t, "guild", true, guild.RoleLeader)
			f.executionErr = fmt.Errorf("private wrapped: %w", tc.err)
			status, got := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody("guild_assign", `{"member_id":"boss","title":"副長"}`), nil)
			assertGatewayError(t, got, tc.code)
			if status != tc.status || (tc.status == 500 && strings.Contains(fmt.Sprint(got), "private")) {
				t.Fatalf("error mapping: %d %s", status, got)
			}
			if f.log.writes != 0 {
				t.Fatalf("rejection logged %d rows", f.log.writes)
			}
		})
	}
}

func TestGuildRoomDecorationCaptions(t *testing.T) {
	f, _, _, router := newGuildFixture(t, "guild", true, guild.RoleMember)
	f.decorations = []guild.Decoration{
		{ID: "d1", Kind: "bronze_medal", Icon: "bronze.svg", Ordinal: 1},
		{ID: "d2", Kind: "bronze_medal", Icon: "bronze.svg", Ordinal: 2},
		{ID: "d3", Kind: guild.GoldMedal, Icon: "gold.svg"},
		{ID: "d4", Kind: guild.GoldMedal, Icon: "gold.svg", Ordinal: 3},
		{ID: "d5", Kind: "order", Icon: "medal_order"},
	}
	want := []string{"銅メダル1", "銅メダル2", "金メダル", "金メダル3", "勲章"}
	for range 2 {
		status, observation := navigationGET(t, router)
		if status != 200 {
			t.Fatalf("status=%d", status)
		}
		var got []string
		for _, m := range observation.Scene.Members {
			if m.Kind == "npc" {
				got = append(got, m.Name)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("decoration captions = %v, want %v", got, want)
		}
	}
}
