package http

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/witchcraze/party2re/internal/casino"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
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

// casinoRoomTitle is the room's $this_title (_casino.cgi:69–70).
func casinoRoomTitle(r casino.RoomObservation) string {
	if r.GameType == casino.GameTypeDoppel {
		return fmt.Sprintf("%s 賭けコイン%d枚", r.Name, r.Rate)
	}
	return fmt.Sprintf("%s レート%d枚（現在%d枚、上限%d枚）", r.Name, r.Rate, r.CurrentBet, r.MaxBet)
}

func (h *Handler) casinoActivityData(ctx context.Context, result playercontext.Result, fact playercontext.Activity) (*CasinoRoomSceneData, error) {
	var coins int64
	var view casino.RoomView
	var controls casino.RoomControls
	if obs, ok := fact.Detail.(*casino.RoomActivitySnapshot); ok && obs != nil {
		coins, view, controls = obs.Coins, obs.View, obs.Controls
		controls.Actions = append([]string{}, controls.Actions...)
		controls.KickTargets = append([]casino.KickTarget{}, controls.KickTargets...)
	} else {
		actor := result.Snapshot.Character
		account, err := h.casino.GetAccount(ctx, actor.ID)
		if err != nil {
			return nil, err
		}
		v, err := h.casino.GetRoomView(ctx, fact.ID, actor.PlayerID, actor.ID)
		if err != nil {
			return nil, err
		}
		c, err := v.Controls(actor.ID, account.Coins)
		if err != nil {
			return nil, err
		}
		// Membership/phase can change between the activity query and detail read.
		// Fail the observation instead of combining stale eligibility with new facts.
		if v.Room.ID != fact.ID || string(v.Room.Status) != fact.Phase || v.Room.Round != fact.Round || c.Role != fact.Role || c.CanStart != slices.Contains(fact.Actions, "casino_room_start") || (len(c.Actions) > 0) != slices.Contains(fact.Actions, "casino_room_action") {
			return nil, errors.New("casino activity changed during observation")
		}
		coins, view, controls = account.Coins, *v, c
	}
	if !slices.Contains(result.AvailableActions, "casino_room_start") {
		controls.CanStart = false
		controls.KickTargets = []casino.KickTarget{}
	}
	if !slices.Contains(result.AvailableActions, "casino_room_action") {
		controls.Actions = []string{}
	}
	var err error
	if view.Members, err = h.casinoMembers(ctx, view); err != nil {
		return nil, err
	}
	return &CasinoRoomSceneData{Coins: coins, View: view, Controls: controls}, nil
}

// casinoMembers adds everyone's look. As in the original it shows no avatar here.
func (h *Handler) casinoMembers(ctx context.Context, view casino.RoomView) ([]casino.MemberObservation, error) {
	members := slices.Clone(view.Members)
	ids := make([]string, len(members))
	for i, m := range members {
		ids[i] = m.CharacterID
	}
	icons, err := h.actorIcons(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i, m := range members {
		members[i].Icon = icons[m.CharacterID]
		if m.OutOfHand(view.Room.GameType) {
			members[i].Icon = corebattle.FallenAppearance
		}
	}
	return members, nil
}

var casinoFacility = facility{
	title: "カジノ", read: (*Handler).casinoSceneData, placeLog: true,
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
	npc: &npcProfile{name: "@バニー", words: casinoWords, inspect: "@バニー「あら、私は賞品じゃないわよ？ 見るなら棚のほうをどうぞ☆」"},
}

var casinoWords = []string{
	fmt.Sprintf("いらっしゃい☆ コインのお値段は%dGで一枚よ。", casino.GoldPerCoin),
	"手持ちが寂しくなったら声をかけて。お財布のゴールドで、コインを用意するから☆",
	"賞品の棚、もう見た？ 冒険者さんが目の色を変える品をそろえてあるの☆",
	"スロットは同じ絵柄が三つ並べば当たり。外れたコインは戻らないから、ほどほどにね☆",
	"今日は見物だけ？ それでも歓迎するわ☆",
}
