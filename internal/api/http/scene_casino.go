package http

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/playercontext"
)

type CasinoMenu struct {
	Coins        int64          `json:"coins"`
	GoldPerCoin  int            `json:"gold_per_coin"`
	SlotBetRates []int64        `json:"slot_bet_rates"`
	Prizes       []casino.Prize `json:"prizes"`
}

type CasinoLobbyRoom struct {
	casino.RoomSummary
	SelectParams playercontext.Subject `json:"select_params"`
}

type CasinoLobbySceneData struct {
	Parent      string            `json:"parent"`
	Menu        CasinoMenu        `json:"menu"`
	Rooms       []CasinoLobbyRoom `json:"rooms"`
	Page        ScenePage         `json:"page"`
	WindowLimit int               `json:"window_limit"`
}

type CasinoRoomParams struct {
	RoomID string `json:"room_id"`
}

// Selected rooms expose public lobby facts only. Admission is an explicit command.
type CasinoSelectedSceneData struct {
	Parent         string             `json:"parent"`
	Menu           CasinoMenu         `json:"menu"`
	Room           casino.RoomSummary `json:"room"`
	JoinParams     CasinoRoomParams   `json:"join_params"`
	SpectateParams *CasinoRoomParams  `json:"spectate_params"`
}

type CasinoRoomSceneData struct {
	Coins    int64               `json:"coins"`
	View     casino.RoomView     `json:"view"`
	Controls casino.RoomControls `json:"controls"`
}

func (h *Handler) casinoSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.casino == nil {
		return nil, errSceneNotConfigured
	}
	account, err := h.casino.GetAccount(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	menu := CasinoMenu{Coins: account.Coins, GoldPerCoin: casino.GoldPerCoin, SlotBetRates: casino.SlotBetRates(r.Snapshot.Character.JobID), Prizes: casino.GetPrizes()}
	n := r.Navigation.Selection
	if n.Subject != (playercontext.Subject{}) {
		room, err := h.casino.GetRoomSummary(ctx, n.Subject.ID)
		if errors.Is(err, casino.ErrRoomNotFound) {
			return nil, playercontext.ErrSelectionNotFound
		}
		if err != nil {
			return nil, err
		}
		data := CasinoSelectedSceneData{Parent: "town", Menu: menu, Room: *room, JoinParams: CasinoRoomParams{RoomID: room.ID}}
		if room.AllowSpectators {
			data.SpectateParams = &CasinoRoomParams{RoomID: room.ID}
		}
		return data, nil
	}
	limit := n.Limit
	if limit == 0 {
		limit = 20
	}
	rooms, hasNext, err := h.casino.ListRoomPage(ctx, n.Offset, limit)
	if err != nil {
		return nil, err
	}
	page := ScenePage{Mode: "offset", Offset: n.Offset, Limit: limit}
	if hasNext {
		page.Next = &playercontext.PageParams{Destination: "casino", Offset: n.Offset + len(rooms), Limit: limit}
	}
	rows := make([]CasinoLobbyRoom, 0, len(rooms))
	for _, room := range rooms {
		rows = append(rows, CasinoLobbyRoom{RoomSummary: room, SelectParams: playercontext.Subject{Kind: "room", ID: room.ID}})
	}
	return CasinoLobbySceneData{Parent: "town", Menu: menu, Rooms: rows, Page: page, WindowLimit: 100}, nil
}

// CasinoRoomActivity maps an admitted room view and its controls to Gateway activity facts.
func CasinoRoomActivity(view *casino.RoomView, controls casino.RoomControls) playercontext.Activity {
	activity := playercontext.Activity{
		Kind:  "casino",
		ID:    view.Room.ID,
		Phase: string(view.Room.Status),
		Round: view.Room.Round,
		Role:  controls.Role,
		// Rooms register no ＠ささやき (_casino.cgi:10–33).
		Actions: []string{"casino_room_leave", "place_say", "place_screenshot"},
		// Room commands use the room speed as their wait (_casino.cgi:57,114).
		Pace: time.Duration(view.Room.Speed) * time.Second,
	}
	if controls.CanStart {
		activity.Actions = append(activity.Actions, "casino_room_start", "casino_room_kick")
	}
	// The invitation is a pregame command for participants (_casino.cgi:11–27).
	if view.Room.Round == 0 && controls.Role != "spectator" {
		activity.Actions = append(activity.Actions, "casino_room_invite")
	}
	if len(controls.Actions) > 0 {
		activity.Actions = append(activity.Actions, "casino_room_action")
	}
	return activity
}

// casinoRoomTitle is the room's $this_title (_casino.cgi:69–70).
func casinoRoomTitle(r casino.RoomObservation) string {
	if r.GameType == casino.GameTypeDoppel {
		return fmt.Sprintf("%s 賭けコイン%d枚", r.Name, r.Rate)
	}
	return fmt.Sprintf("%s ★レート%d枚 ★現在のレート%d枚 ★最大レート%d枚", r.Name, r.Rate, r.CurrentBet, r.MaxBet)
}

func (h *Handler) casinoActivityData(ctx context.Context, result playercontext.Result, fact playercontext.Activity) (*CasinoRoomSceneData, error) {
	if h.casino == nil {
		return nil, errSceneNotConfigured
	}
	actor := result.Snapshot.Character
	account, err := h.casino.GetAccount(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	view, err := h.casino.GetRoomView(ctx, fact.ID, actor.PlayerID, actor.ID)
	if err != nil {
		return nil, err
	}
	controls, err := view.Controls(actor.ID, account.Coins)
	if err != nil {
		return nil, err
	}
	// Membership/phase can change between the activity query and detail read.
	// Fail the observation instead of combining stale eligibility with new facts.
	if view.Room.ID != fact.ID || string(view.Room.Status) != fact.Phase || view.Room.Round != fact.Round || controls.Role != fact.Role || controls.CanStart != slices.Contains(fact.Actions, "casino_room_start") || (len(controls.Actions) > 0) != slices.Contains(fact.Actions, "casino_room_action") {
		return nil, errors.New("casino activity changed during observation")
	}
	if !slices.Contains(result.AvailableActions, "casino_room_start") {
		controls.CanStart = false
		controls.KickTargets = []casino.KickTarget{}
	}
	if !slices.Contains(result.AvailableActions, "casino_room_action") {
		controls.Actions = []string{}
	}
	return &CasinoRoomSceneData{Coins: account.Coins, View: *view, Controls: controls}, nil
}

var casinoFacility = facility{
	title: "カジノ", commands: []string{"casino_slot", "casino_exchange", "casino_prize_exchange", "casino_room_create"},
	subjectCommands: []string{"casino_room_join", "casino_room_spectate"},
	bind: func(n playercontext.Selection, _ string) map[string]map[string]any {
		room := map[string]any{"room_id": n.Subject.ID}
		return map[string]map[string]any{"casino_room_join": room, "casino_room_spectate": room}
	},
	read: (*Handler).casinoSceneData, placeLog: true,
	present: func(_ *Handler, _ context.Context, _ playercontext.Result, data any) scenePresentation {
		switch data := data.(type) {
		case CasinoLobbySceneData:
			return scenePresentation{next: data.Page.Next}
		case CasinoSelectedSceneData:
			presentation := scenePresentation{title: &data.Room.Name}
			if data.SpectateParams == nil {
				presentation.hide = []string{"casino_room_spectate"}
			}
			return presentation
		}
		return scenePresentation{}
	},
	npc: &npcProfile{name: "@バニー", words: casinoWords, inspect: "@バニー「きゃぁッ☆エッチィ〜☆」"},
}

// casino.cgi @words.
var casinoWords = []string{
	"コインは１枚20Gです☆", "ゴールドをコインに両替してね☆", "賞品は他ではなかなか手に入れることができないレアなアイテムばかりよ☆",
	"スロットの絵柄を３つそろえるとコインが増えて幸せになれるわよ☆", "ゆっくりしていってね☆",
}
