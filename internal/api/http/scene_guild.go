package http

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/wallpaper"
)

// GuildMemberView is one roster row as ＠めんばー lists it: name＠title.
type GuildMemberView struct {
	CharacterID string     `json:"character_id"`
	Name        string     `json:"name"`
	Title       string     `json:"title"`
	Role        guild.Role `json:"role"`
	Pending     bool       `json:"pending"`
}

// GuildView is one guild with its roster, pending applicants included, and decorations.
type GuildView struct {
	Guild       guild.Guild        `json:"guild"`
	Members     []GuildMemberView  `json:"members"`
	Decorations []guild.Decoration `json:"decorations"`
}

// GuildAffiliation is the actor's active guild membership.
type GuildAffiliation struct {
	Guild guild.Guild `json:"guild"`
	Role  guild.Role  `json:"role"`
	Title string      `json:"title"`
}

// WallpaperChoice is one ＠かべがみ choice of a guild or store.
type WallpaperChoice struct {
	Wallpaper string `json:"wallpaper"`
	Price     int    `json:"price"`
}

// GuildAssociationSceneData is the guild association (join_guild.cgi): a page of
// guilds, the selected guild's roster, and the mark and wallpaper choices.
type GuildAssociationSceneData struct {
	Parent      string            `json:"parent"`
	Affiliation *GuildAffiliation `json:"affiliation"`
	Guilds      []guild.Guild     `json:"guilds"`
	Page        ScenePage         `json:"page"`
	Selected    *GuildView        `json:"selected,omitempty"`
	Marks       []string          `json:"marks"`
	Wallpapers  []WallpaperChoice `json:"wallpapers"`

	status guild.Status
}

// GuildRoomSceneData is the actor's own guild room (guild.cgi).
type GuildRoomSceneData struct {
	Parent   string    `json:"parent"`
	View     GuildView `json:"view"`
	IsLeader bool      `json:"is_leader"`
	// Assignable are the ＠あたえる choices: the roster without its master (guild.cgi:ataeru), offered to the guild master.
	Assignable []GuildMemberView `json:"assignable"`
	// ColorSamples are the ＠からー sample palette, offered to the guild master.
	ColorSamples []HomeColorSample `json:"color_samples"`

	status guild.Status
}

// guildColorSamples is the guild.cgi ＠からー palette; it differs from Home's.
var guildColorSamples = []HomeColorSample{
	{"レッド", "#FF3333"}, {"ピンク", "#FF33CC"}, {"オレンジ", "#FF9933"}, {"イエロー", "#FFFF33"}, {"グリーン", "#33FF33"},
	{"アクア", "#33CCFF"}, {"ブルー", "#3333FF"}, {"パープル", "#CC66FF"}, {"グレイ", "#CCCCCC"}, {"ホワイト", "#FFFFFF"},
}

var guildMarks = func() []string {
	marks := make([]string, guild.MarkCount)
	for i := range marks {
		marks[i] = strconv.Itoa(i)
	}
	return marks
}()

// wallpaperChoices lists the ＠かべがみ catalog cheapest first by the base names the
// guild and store commands take, as legacy does (join_guild.cgi:103–106, store.cgi:598–617).
var wallpaperChoices = func() []WallpaperChoice {
	out := make([]WallpaperChoice, 0, len(wallpaper.Prices))
	for name, price := range wallpaper.Prices {
		out = append(out, WallpaperChoice{Wallpaper: name, Price: price})
	}
	slices.SortFunc(out, func(a, b WallpaperChoice) int {
		return cmp.Or(cmp.Compare(a.Price, b.Price), strings.Compare(a.Wallpaper, b.Wallpaper))
	})
	return out
}()

func toGuildView(detail guild.Detail) GuildView {
	view := GuildView{Guild: detail.Guild, Members: make([]GuildMemberView, 0, len(detail.Members)), Decorations: detail.Decorations}
	if view.Decorations == nil {
		view.Decorations = []guild.Decoration{}
	}
	for _, m := range detail.Members {
		view.Members = append(view.Members, GuildMemberView{CharacterID: m.CharacterID, Name: m.CharacterName, Title: m.Title, Role: m.Role, Pending: m.IsPending})
	}
	return view
}

// affiliation is the actor's active guild, or nil when it has none.
func (h *Handler) affiliation(ctx context.Context, actorID string) (*GuildAffiliation, error) {
	g, m, err := h.guild.GetByCharacter(ctx, actorID)
	if errors.Is(err, guild.ErrCharacterNotInGuild) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &GuildAffiliation{Guild: g, Role: m.Role, Title: m.Title}, nil
}

func (h *Handler) guildAssociationSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.guild == nil {
		return nil, errSceneNotConfigured
	}
	n := r.Navigation.Selection
	status, err := h.guild.Status(ctx, r.Snapshot.Character.ID, n.Subject.ID)
	if errors.Is(err, guild.ErrGuildNotFound) {
		return nil, playercontext.ErrSelectionNotFound
	}
	if err != nil {
		return nil, err
	}
	var affiliation *GuildAffiliation
	if status.Guild != nil && status.Member != nil {
		affiliation = &GuildAffiliation{Guild: *status.Guild, Role: status.Member.Role, Title: status.Member.Title}
	}
	limit := cmp.Or(n.Limit, 20)
	data := GuildAssociationSceneData{Parent: "town", Affiliation: affiliation, Guilds: []guild.Guild{},
		Page: ScenePage{Mode: "offset", Offset: n.Offset, Limit: limit}, Marks: guildMarks, Wallpapers: wallpaperChoices, status: status}
	if status.Selected != nil {
		view := toGuildView(*status.Selected)
		data.Selected = &view
		return data, nil
	}
	guilds, err := h.guild.List(ctx, n.Offset, limit)
	if err != nil {
		return nil, err
	}
	data.Guilds = append(data.Guilds, guilds...)
	// shortcut: a full page offers a next page that may be empty; upgrade if List reports totals.
	if len(guilds) == limit {
		data.Page.Next = &playercontext.PageParams{Destination: n.Destination, Offset: n.Offset + limit, Limit: limit}
	}
	return data, nil
}

func (h *Handler) guildRoomSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.guild == nil {
		return nil, errSceneNotConfigured
	}
	actor := r.Snapshot.Character.ID
	status, err := h.guild.Status(ctx, actor, "")
	if err != nil {
		return nil, err
	}
	if status.Guild == nil {
		return nil, playercontext.ErrSelectionNotFound
	}
	detail, err := h.guild.Get(ctx, status.Guild.ID)
	if errors.Is(err, guild.ErrGuildNotFound) {
		return nil, playercontext.ErrSelectionNotFound
	}
	if err != nil {
		return nil, err
	}
	view := toGuildView(detail)
	data := GuildRoomSceneData{Parent: "town", View: view, IsLeader: status.IsLeader, Assignable: []GuildMemberView{}, ColorSamples: []HomeColorSample{}, status: status}
	if status.CanUpdateColor {
		data.ColorSamples = guildColorSamples
	}
	if status.CanAssign {
		data.Assignable = slices.DeleteFunc(slices.Clone(view.Members), func(m GuildMemberView) bool { return m.CharacterID == actor })
	}
	return data, nil
}

// guildRoomTalk is ＠はなす in the guild room (guild.cgi:hanasu): the guild
// message privately, or the member list when there is none.
func guildRoomTalk(h *Handler, ctx context.Context, r playercontext.Result) (NPCResult, error) {
	data, err := h.guildRoomSceneData(ctx, r)
	if err != nil {
		return NPCResult{}, err
	}
	view := data.(GuildRoomSceneData).View
	text := view.Guild.Notice
	if text == "" {
		rows := make([]string, 0, len(view.Members))
		for _, m := range view.Members {
			rows = append(rows, m.Name+"＠"+m.Title)
		}
		text = strings.Join(rows, ",")
	}
	return NPCResult{NPCName: "@" + view.Guild.Name, Dialogue: text, Private: true}, nil
}

var decorationNames = map[string]string{
	"bronze_medal":     "銅メダル",
	"silver_medal":     "銀メダル",
	guild.GoldMedal:    "金メダル",
	"order":            "勲章",
	"trophy":           "トロフィー",
	"championship_cup": "優勝杯",
	"champion_cup":     "王者杯",
}

func decorationCaption(d guild.Decoration) string {
	name := cmp.Or(decorationNames[d.Kind], d.Kind)
	if d.Ordinal > 0 {
		return name + strconv.Itoa(d.Ordinal)
	}
	return name
}

var (
	guildAssociationCommands = []string{"guild_create", "guild_mark", "guild_wallpaper", "guild_leave", "guild_disband"}
	// guildAssociationFacility is join_guild.cgi; ＠さんか applies to the selected guild.
	guildAssociationFacility = facility{
		title: "ギルド", commands: guildAssociationCommands, subjectCommands: append(slices.Clone(guildAssociationCommands), "guild_apply"),
		read: (*Handler).guildAssociationSceneData, placeLog: true,
		bind: func(n playercontext.Selection, _ string) map[string]map[string]any {
			if n.Subject == (playercontext.Subject{}) {
				return nil
			}
			return map[string]map[string]any{"guild_apply": {"guild_id": n.Subject.ID}}
		},
		present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
			d := data.(GuildAssociationSceneData)
			p := scenePresentation{next: d.Page.Next}
			if !d.status.CanCreate {
				p.hide = append(p.hide, "guild_create")
			}
			if !d.status.CanApply {
				p.hide = append(p.hide, "guild_apply")
			}
			if !d.status.CanChangeMark {
				p.hide = append(p.hide, "guild_mark")
			}
			if !d.status.CanChangeWallpaper {
				p.hide = append(p.hide, "guild_wallpaper")
			}
			if !d.status.CanLeave {
				p.hide = append(p.hide, "guild_leave")
			}
			if !d.status.CanDisband {
				p.hide = append(p.hide, "guild_disband")
			}
			return p
		},
		npc: &npcProfile{name: "@支配人", words: []string{
			fmt.Sprintf("%d日以上、どなたも「＠ぎるど」で訪れないと、そのギルドは自動で解散となります。ご注意ください。", int(guild.InactivityDisbandDuration/(24*time.Hour))),
			"旅の仲間と集まる場所をお探しですか？　それならギルドはいかがでしょう。",
			"一度お届けいただいたギルド名は変更できません。皆さんでよくご相談ください。",
			"ギルドの最高責任者はギルドマスター、通称ギルマスです。",
			"皆さんの役職にどんな名前をつけるかは、ギルマスにお任せしています。",
			"マークも壁紙も、変更は何度でも承ります。その都度、料金を頂戴します。",
			"加入がお済みでしたら、仲間とギルド戦に挑んでみてはいかがですか？",
			fmt.Sprintf("設立をご希望ですね。手続きには%d Gをご用意ください。", guild.CreationFee),
			fmt.Sprintf("マークの変更料は一回につき%d Gです。", guild.MarkChangeFee),
			"ギルド戦で優勝なさるたびに、お部屋を飾る勝利メダルが一つ増えますよ。",
		}},
	}
	// guildRoomFacility is guild.cgi: the actor's own guild, with a log shared by its members.
	guildRoomFacility = facility{
		title: "所属ギルド", commands: []string{"guild_callout", "guild_color", "guild_message", "guild_assign"},
		read: (*Handler).guildRoomSceneData, placeLog: true, npc: &npcProfile{talk: guildRoomTalk},
		place: func(h *Handler, ctx context.Context, r playercontext.Result) (placelog.Place, error) {
			g, _, err := h.guild.GetByCharacter(ctx, r.Snapshot.Character.ID)
			if err != nil {
				return placelog.Place{}, err
			}
			return placelog.Place{Kind: "guild", ID: g.ID}, nil
		},
		refreshed: func(h *Handler, ctx context.Context, p placelog.Place) error {
			return h.guild.RecordRoomPresence(ctx, p.ID)
		},
		present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
			d := data.(GuildRoomSceneData)
			title := d.View.Guild.Name
			p := scenePresentation{title: &title}
			if !d.status.CanUpdateColor {
				p.hide = append(p.hide, "guild_color")
			}
			if !d.status.CanUpdateNotice {
				p.hide = append(p.hide, "guild_message")
			}
			if !d.status.CanAssign {
				p.hide = append(p.hide, "guild_assign")
			}
			for _, decoration := range d.View.Decorations {
				p.members = append(p.members, PlaceMember{Kind: "npc", Name: decorationCaption(decoration), Color: npcColor, IconURL: decoration.Icon})
			}
			return p
		},
	}
)
