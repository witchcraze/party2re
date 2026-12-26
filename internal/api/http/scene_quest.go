package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/witchcraze/party2re/internal/adventure"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/validation"
)

// QuestStageLister supplies the actor's stage choices for the ＠つくる form
// and resolves the stage names for PvP and GvG match creation.
type QuestStageLister interface {
	AvailableStages(corecharacter.Character) []adventure.Stage
	FindByID(string) (adventure.Stage, error)
}

// WithQuestStages connects the quest scene's stage choices.
func WithQuestStages(stages QuestStageLister) Option {
	return func(h *Handler) { h.questStages = stages }
}

// QuestRunLister lists one run kind's in-progress rooms for the quest list.
type QuestRunLister interface {
	ListQuestRooms(context.Context) ([]runhost.QuestRoom, error)
}

type QuestStage struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// QuestMatchStage is a PvP/GvG form stage: pvp_create's and gvg_create's stage.
type QuestMatchStage struct {
	Stage int    `json:"stage"`
	Name  string `json:"name"`
}

// QuestRun is an in-progress run's public row: spectate_params when allowing
// visitors (＠けんがく, quest.cgi:154–158).
type QuestRun struct {
	runhost.QuestRoom
	Kind           string               `json:"kind"`
	StageName      string               `json:"stage_name"`
	SpectateParams *QuestSpectateParams `json:"spectate_params,omitempty"`
}

// QuestSealingRoom is a live sealing room's public row: join_params while
// it is joinable (＠さんか), else spectate_params (＠けんがく, quest.cgi:149–153).
type QuestSealingRoom struct {
	runhost.QuestRoom
	JoinParams     *QuestSealingJoinParams `json:"join_params,omitempty"`
	SpectateParams *QuestSpectateParams    `json:"spectate_params,omitempty"`
}

type QuestSealingJoinParams struct {
	RunID string `json:"run_id"`
}

type QuestRoomParams struct {
	RoomID string `json:"room_id"`
}

type QuestSpectateParams struct {
	RoomID string `json:"room_id"`
}

// QuestParty is a waiting Party lobby's public row: select_params while it has
// space (＠さんか), else spectate_params when allowing visitors (＠けんがく, quest.cgi:159–167).
type QuestParty struct {
	party.PartySummary
	SelectParams   *playercontext.Subject `json:"select_params,omitempty"`
	SpectateParams *QuestSpectateParams   `json:"spectate_params,omitempty"`
}

// QuestArena is a waiting PvP room's public row: join_params while it has
// space (＠さんか), else spectate_params when allowing visitors (＠けんがく, quest.cgi:159–167).
type QuestArena struct {
	pvp.RoomSummary
	JoinParams     *QuestRoomParams     `json:"join_params,omitempty"`
	SpectateParams *QuestSpectateParams `json:"spectate_params,omitempty"`
}

// QuestGuildBattle is a waiting GvG room's public row: join_params while it has
// space (＠さんか), else spectate_params when allowing visitors (＠けんがく, quest.cgi:159–167).
type QuestGuildBattle struct {
	gvg.RoomSummary
	JoinParams     *QuestRoomParams     `json:"join_params,omitempty"`
	SpectateParams *QuestSpectateParams `json:"spectate_params,omitempty"`
}

// QuestSceneData is the quest place (quest.cgi): creatable stages, waiting
// Party lobbies, in-progress runs, sealing rooms and PvP/GvG waiting rooms.
type QuestSceneData struct {
	Parent          string             `json:"parent"`
	Stages          []QuestStage       `json:"stages"`
	Modes           []string           `json:"modes"`
	ChallengeStages []QuestStage       `json:"challenge_stages"`
	DungeonStages   []QuestStage       `json:"dungeon_stages"`
	MatchStages     []QuestMatchStage  `json:"match_stages"`
	Parties         []QuestParty       `json:"parties"`
	Runs            []QuestRun         `json:"runs"`
	SealingRooms    []QuestSealingRoom `json:"sealing_rooms"`
	Arenas          []QuestArena       `json:"arenas"`
	GuildBattles    []QuestGuildBattle `json:"guild_battles"`
	Destinations    []SceneDestination `json:"destinations"`
	Page            ScenePage          `json:"page"`
	// inGuild shows the ＠ギルドバトル form, offered only to guild members (quest.cgi:449).
	inGuild bool
}

type QuestPartyParams struct {
	PartyID string `json:"party_id"`
}

// QuestSelectedSceneData shows one lobby's public row; joining is an explicit command.
type QuestSelectedSceneData struct {
	Parent     string             `json:"parent"`
	Party      party.PartySummary `json:"party"`
	JoinParams QuestPartyParams   `json:"join_params"`
}

func (h *Handler) questSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	n := r.Navigation.Selection
	if n.Subject != (playercontext.Subject{}) {
		p, err := h.parties.GetPartySummary(ctx, n.Subject.ID)
		if errors.Is(err, party.ErrNotFound) {
			return nil, playercontext.ErrSelectionNotFound
		}
		if err != nil {
			return nil, err
		}
		return QuestSelectedSceneData{Parent: "town", Party: p, JoinParams: QuestPartyParams{PartyID: p.ID}}, nil
	}
	limit := n.Limit
	if limit == 0 {
		limit = 20
	}
	page, err := h.parties.ListParties(ctx, party.StatusRecruiting, limit, n.Offset)
	if err != nil {
		return nil, err
	}
	scenePage := ScenePage{Mode: "offset", Offset: n.Offset, Limit: limit}
	if end := n.Offset + len(page.Items); end < page.Total {
		scenePage.Next = &playercontext.PageParams{Destination: "quest", Offset: end, Limit: limit}
	}
	rows := make([]QuestParty, 0, len(page.Items))
	for _, p := range page.Items {
		row := QuestParty{PartySummary: p}
		switch {
		case p.CurrentMembers < p.MaxMembers:
			row.SelectParams = &playercontext.Subject{Kind: "party", ID: p.ID}
		case p.AllowSpectators:
			row.SpectateParams = &QuestSpectateParams{RoomID: p.ID}
		}
		rows = append(rows, row)
	}
	available := h.questStages.AvailableStages(r.Snapshot.Character)
	stages := make([]QuestStage, 0, len(available))
	for _, st := range available {
		stages = append(stages, QuestStage{ID: st.ID, Name: st.Name})
	}
	modes, err := h.normalRuns.CrawlModes(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	// The ＠チャレンジ form offers the ordered prefix for the actor's job level (quest.cgi:272–277).
	challengeStages := []QuestStage{}
	for _, t := range h.challenges.AvailableTiers(r.Snapshot.Character.JobLevel) {
		challengeStages = append(challengeStages, QuestStage{ID: t.ID, Name: t.Name})
	}
	// The ＠ダンジョン form appears from job level 1 (quest.cgi:362) and lists the
	// maps the actor may lead (quest.cgi:236–251).
	dungeonStages := []QuestStage{}
	if r.Snapshot.Character.JobLevel > 0 {
		maps, err := h.dungeons.ListDungeons(ctx, r.Snapshot.Character)
		if err != nil {
			return nil, err
		}
		for _, d := range maps {
			dungeonStages = append(dungeonStages, QuestStage{ID: d.ID, Name: d.Name})
		}
	}
	data := QuestSceneData{Parent: "town", Stages: stages, Modes: modes, ChallengeStages: challengeStages, DungeonStages: dungeonStages, MatchStages: h.matchStages(r.Snapshot.Character.JobLevel), Parties: rows, Runs: []QuestRun{}, SealingRooms: []QuestSealingRoom{}, Arenas: []QuestArena{}, GuildBattles: []QuestGuildBattle{}, Destinations: []SceneDestination{}, Page: scenePage}
	affiliation, err := h.affiliation(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	data.inGuild = affiliation != nil
	// Only Party lobbies page; the other rooms are few and listed on the first page.
	if n.Offset == 0 {
		if adapter, ok := h.sceneAdapters["replay"]; ok {
			data.Destinations = append(data.Destinations, SceneDestination{ID: "replay", Title: adapter.title, EnterParams: sceneEnterParams{Destination: "replay"}})
		}
		if err := h.questOtherRooms(ctx, &data); err != nil {
			return nil, err
		}
	}
	return data, nil
}

// matchStages labels the PvP/GvG stages offered by the domain.
func (h *Handler) matchStages(jobLevel int) []QuestMatchStage {
	ids := validation.OfferedMatchStages(jobLevel)
	out := make([]QuestMatchStage, 0, len(ids))
	for _, i := range ids {
		if name := h.matchStageName(i); name != "" {
			out = append(out, QuestMatchStage{Stage: i, Name: name})
		}
	}
	return out
}

func (h *Handler) matchStageName(stage int) string {
	st, err := h.questStages.FindByID(fmt.Sprintf("stage-%02d", stage))
	if err != nil {
		return ""
	}
	return st.Name
}

// questNameTakenRejection words the duplicate-name check every creation shares (quest.cgi:572–574).
func questNameTakenRejection() (int, ErrorDetail) {
	return http.StatusConflict, ErrorDetail{Code: "QUEST_NAME_TAKEN", Message: "A quest with that name already exists. Choose another name."}
}

// questCreationEcho renders the public facts from the quest creation forms (quest.cgi:608–889).
func questCreationEcho(name, location string, capacity, speed int, hasPassword bool, passwordLabel string) commandEcho {
	speedName := map[int]string{3: "さくさく", 18: "まったり", 25: "じっくり"}[speed]
	target := fmt.Sprintf("%s%s＠参加人数>%d人＠%s", name, location, capacity, speedName)
	if hasPassword {
		target += "＠" + passwordLabel + ">必要"
	}
	return commandEcho{target: target}
}

// questOtherRooms adds the room kinds other than Party lobbies (quest.cgi:80–170).
func (h *Handler) questOtherRooms(ctx context.Context, data *QuestSceneData) error {
	sealed, err := h.sealingRooms.QuestRooms(ctx)
	if err != nil {
		return err
	}
	for _, room := range sealed {
		row := QuestSealingRoom{QuestRoom: room.QuestRoom}
		if room.Joinable {
			row.JoinParams = &QuestSealingJoinParams{RunID: room.RoomID}
		} else {
			row.SpectateParams = &QuestSpectateParams{RoomID: room.RoomID}
		}
		data.SealingRooms = append(data.SealingRooms, row)
	}
	// Legacy $type order (quest.cgi:117–126); Sealing rooms list themselves.
	for _, k := range []struct {
		kind string
		runs QuestRunLister
	}{{"normal", h.normalRuns}, {"dungeon", h.dungeons}, {"challenge", h.challenges}, {"pvp", h.pvpRuns}, {"gvg", h.gvgRuns}} {
		rooms, err := k.runs.ListQuestRooms(ctx)
		if err != nil {
			return err
		}
		for _, room := range rooms {
			run := QuestRun{QuestRoom: room, Kind: k.kind, StageName: h.runStageName(k.kind, room.StageID)}
			if room.AllowSpectators {
				run.SpectateParams = &QuestSpectateParams{RoomID: room.RoomID}
			}
			data.Runs = append(data.Runs, run)
		}
	}
	arenas, err := h.pvp.ListRooms(ctx)
	if err != nil {
		return err
	}
	for _, room := range arenas {
		row := QuestArena{RoomSummary: room}
		switch {
		case room.CurrentMembers < room.MaxMembers:
			row.JoinParams = &QuestRoomParams{RoomID: room.ID}
		case room.AllowSpectators:
			row.SpectateParams = &QuestSpectateParams{RoomID: room.ID}
		}
		data.Arenas = append(data.Arenas, row)
	}
	battles, err := h.gvg.ListRooms(ctx)
	if err != nil {
		return err
	}
	for _, room := range battles {
		row := QuestGuildBattle{RoomSummary: room}
		switch {
		case room.CurrentMembers < room.MaxMembers:
			row.JoinParams = &QuestRoomParams{RoomID: room.ID}
		case room.AllowSpectators:
			row.SpectateParams = &QuestSpectateParams{RoomID: room.ID}
		}
		data.GuildBattles = append(data.GuildBattles, row)
	}
	return nil
}

// questFacility is 冒険に出る (config.cgi @places, lib/quest.cgi): every room
// kind is created here, waiting rooms are joined from its list, and rooms
// allowing visitors are spectated.
var questFacility = facility{
	title: "冒険中のパーティー", commands: []string{"adventure_start", "party_create", "challenge_create", "challenge_start", "dungeon_create", "dungeon_start", "pvp_create", "gvg_create", "pvp_join", "gvg_join", "run_spectate", "sealing_join"},
	subjectCommands: []string{"party_join"},
	read:            (*Handler).questSceneData, placeLog: true,
	present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
		switch data := data.(type) {
		case QuestSceneData:
			presentation := scenePresentation{next: data.Page.Next}
			if !slices.ContainsFunc(data.SealingRooms, func(r QuestSealingRoom) bool { return r.JoinParams != nil }) {
				presentation.hide = append(presentation.hide, "sealing_join")
			}
			if len(data.DungeonStages) == 0 {
				presentation.hide = append(presentation.hide, "dungeon_create", "dungeon_start")
			}
			if !data.inGuild {
				presentation.hide = append(presentation.hide, "gvg_create")
			}
			if !slices.ContainsFunc(data.Arenas, func(r QuestArena) bool { return r.JoinParams != nil }) {
				presentation.hide = append(presentation.hide, "pvp_join")
			}
			if !slices.ContainsFunc(data.GuildBattles, func(r QuestGuildBattle) bool { return r.JoinParams != nil }) {
				presentation.hide = append(presentation.hide, "gvg_join")
			}
			return presentation
		case QuestSelectedSceneData:
			presentation := scenePresentation{title: &data.Party.Name}
			if data.Party.CurrentMembers >= data.Party.MaxMembers {
				presentation.hide = []string{"party_join"}
			}
			return presentation
		}
		return scenePresentation{}
	},
}

// runStageName names a run's stage, Dungeon map or Challenge stage; PvP and
// GvG runs and removed stages name none.
func (h *Handler) runStageName(kind, stageID string) string {
	switch kind {
	case "normal":
		if stage, err := h.questStages.FindByID(stageID); err == nil {
			return stage.Name
		}
	case "dungeon":
		if d, err := h.dungeons.FindDungeon(stageID); err == nil {
			return d.Name
		}
	case "challenge":
		for _, tier := range h.challenges.ListTiers() {
			if tier.ID == stageID {
				return tier.Name
			}
		}
	}
	return ""
}
