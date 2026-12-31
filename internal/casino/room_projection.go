package casino

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
)

var ErrRoomViewForbidden = errors.New("casino room viewer is not an owned admitted character")

// RoomSummary is the explicit public lobby whitelist. No member turn data is included.
type RoomSummary struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	LeaderName string `json:"leader_name"`
	// MemberNames lists the leader first, then other participants in join order (party2/lib/casino.cgi casino_html).
	MemberNames      []string   `json:"member_names"`
	GameType         GameType   `json:"game_type"`
	Speed            RoomSpeed  `json:"speed"`
	MaxPlayers       int        `json:"max_players"`
	Rate             int64      `json:"rate"`
	HasPassword      bool       `json:"has_password"`
	AllowSpectators  bool       `json:"allow_spectators"`
	Status           RoomStatus `json:"status"`
	ParticipantCount int        `json:"participant_count"`
	SpectatorCount   int        `json:"spectator_count"`
}

type RoomObservation struct {
	RoomSummary
	LeaderCharacterID   string   `json:"leader_character_id"`
	Round               int      `json:"round"`
	CurrentBet          int64    `json:"current_bet"`
	MaxBet              int64    `json:"max_bet"`
	Pot                 int64    `json:"pot"`
	StartingPlayerCount int      `json:"starting_player_count,omitempty"`
	WinnerCharacterIDs  []string `json:"winner_character_ids,omitempty"`
}

type MemberObservation struct {
	CharacterID   string       `json:"character_id"`
	CharacterName string       `json:"character_name,omitempty"`
	Icon          string       `json:"icon"` // asset ID, added where it is shown
	IsSpectator   bool         `json:"is_spectator"`
	Action        MemberAction `json:"action"`
	Card          int          `json:"card"`
	CardDisplay   string       `json:"card_display,omitempty"`
}

// RoomView contains game-specific masked facts for an admitted viewer.
type RoomView struct {
	Room    RoomObservation     `json:"room"`
	Members []MemberObservation `json:"members"`
}

// OutOfHand reports whether m is drawn as fallen: in Indian poker, whoever
// folded or sits out (casino_indian.cgi member_html).
func (m MemberObservation) OutOfHand(game GameType) bool {
	return game == GameTypeIndian && !m.IsSpectator && (m.Action == MemberAction(ActionFold) || m.Action == MemberWaiting)
}

type characterNameBatchReader interface {
	FindNamesByIDs(ctx context.Context, ids []string) (map[string]string, error)
}

func summarizeRoom(detail RoomDetail, names map[string]string) RoomSummary {
	r := detail.Room
	summary := RoomSummary{
		ID: r.ID, Name: r.Name, GameType: r.GameType, Speed: r.Speed,
		MaxPlayers: r.MaxPlayers, Rate: r.Rate, HasPassword: r.HasPassword,
		AllowSpectators: r.AllowSpectators, Status: r.Status,
		MemberNames: make([]string, 0, len(detail.Members)),
	}
	resolve := func(id, stored string) string {
		if stored != "" {
			return stored
		}
		return names[id]
	}
	for _, m := range detail.Members {
		if m.IsSpectator {
			summary.SpectatorCount++
			continue
		}
		summary.ParticipantCount++
		if m.CharacterID == r.LeaderCharacterID {
			summary.LeaderName = resolve(m.CharacterID, m.CharacterName)
		}
	}
	if summary.LeaderName == "" && r.LeaderCharacterID != "" {
		summary.LeaderName = names[r.LeaderCharacterID]
	}
	if summary.LeaderName != "" {
		summary.MemberNames = append(summary.MemberNames, summary.LeaderName)
	}
	others := make([]RoomMember, 0, len(detail.Members))
	for _, m := range detail.Members {
		if m.IsSpectator || m.CharacterID == r.LeaderCharacterID {
			continue
		}
		others = append(others, m)
	}
	slices.SortStableFunc(others, func(a, b RoomMember) int { return a.JoinedAt.Compare(b.JoinedAt) })
	for _, m := range others {
		if name := resolve(m.CharacterID, m.CharacterName); name != "" {
			summary.MemberNames = append(summary.MemberNames, name)
		}
	}
	return summary
}

func (s *Service) activeRoomDetails(ctx context.Context) ([]RoomDetail, error) {
	rooms, err := s.roomRepo.ListActiveRooms(ctx)
	if err != nil {
		return nil, err
	}
	filtered := make([]RoomDetail, 0, len(rooms))
	for _, detail := range rooms {
		if detail.Room.Status == RoomStatusDisbanded {
			continue
		}
		filtered = append(filtered, detail)
	}
	slices.SortFunc(filtered, func(a, b RoomDetail) int { return strings.Compare(a.Room.ID, b.Room.ID) })
	return filtered[:min(100, len(filtered))], nil
}

func (s *Service) resolveParticipantNames(ctx context.Context, rooms []RoomDetail) (map[string]string, error) {
	if len(rooms) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{})
	ids := make([]string, 0, len(rooms)*2)
	add := func(id string) {
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, detail := range rooms {
		leaderNamed := false
		for _, m := range detail.Members {
			if m.IsSpectator {
				continue
			}
			if m.CharacterName != "" {
				if m.CharacterID == detail.Room.LeaderCharacterID {
					leaderNamed = true
				}
				continue
			}
			add(m.CharacterID)
		}
		if !leaderNamed {
			add(detail.Room.LeaderCharacterID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if batch, ok := s.charRepo.(characterNameBatchReader); ok {
		return batch.FindNamesByIDs(ctx, ids)
	}
	names := make(map[string]string, len(ids))
	for _, id := range ids {
		ch, err := s.charRepo.FindByID(ctx, id)
		if errors.Is(err, corecharacter.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		names[id] = ch.Name
	}
	return names, nil
}

// ListRoomPage returns one lobby page of active room summaries, resolving participant names
// for only the returned page in one batch read.
func (s *Service) ListRoomPage(ctx context.Context, offset, limit int) ([]RoomSummary, bool, error) {
	details, err := s.activeRoomDetails(ctx)
	if err != nil {
		return nil, false, err
	}
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 20
	}
	start, end := min(offset, len(details)), min(offset+limit, len(details))
	pageDetails := details[start:end]
	names, err := s.resolveParticipantNames(ctx, pageDetails)
	if err != nil {
		return nil, false, err
	}
	result := make([]RoomSummary, 0, len(pageDetails))
	for _, detail := range pageDetails {
		result = append(result, summarizeRoom(detail, names))
	}
	return result, end < len(details), nil
}

// HasRoom reports whether roomID is an active casino room.
func (s *Service) HasRoom(ctx context.Context, _, roomID string) (bool, error) {
	rooms, err := s.activeRoomDetails(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(rooms, func(d RoomDetail) bool { return d.Room.ID == roomID }), nil
}

// GetRoomSummary returns the public summary for one active room, resolving its participant names
// in one batch read.
func (s *Service) GetRoomSummary(ctx context.Context, roomID string) (*RoomSummary, error) {
	details, err := s.activeRoomDetails(ctx)
	if err != nil {
		return nil, err
	}
	for _, detail := range details {
		if detail.Room.ID != roomID {
			continue
		}
		names, err := s.resolveParticipantNames(ctx, []RoomDetail{detail})
		if err != nil {
			return nil, err
		}
		summary := summarizeRoom(detail, names)
		return &summary, nil
	}
	return nil, ErrRoomNotFound
}

// GetRoomView authorizes both ownership and live admission at the service boundary.
// It does not refresh room lifetime or progress gameplay. Expired rooms are absent.
func (s *Service) GetRoomView(ctx context.Context, roomID, playerID, characterID string) (*RoomView, error) {
	if playerID == "" || characterID == "" {
		return nil, ErrRoomViewForbidden
	}
	char, err := s.charRepo.FindByID(ctx, characterID)
	if err != nil {
		return nil, err
	}
	if char.PlayerID != playerID {
		return nil, ErrRoomViewForbidden
	}
	var view *RoomView
	err = s.withRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		if err := s.checkPendingDeparture(lockedCtx, characterID); err != nil {
			return err
		}
		detail, err := s.getRoomDetail(lockedCtx, roomID, characterID)
		if err != nil {
			return err
		}
		if detail.Room.Status == RoomStatusDisbanded || detail.Room.UpdatedAt.Before(time.Now().UTC().Add(-s.idle.Timeout)) {
			return ErrRoomNotFound
		}
		admitted := false
		for _, m := range detail.Members {
			if m.CharacterID == characterID {
				admitted = true
			}
		}
		if !admitted {
			return ErrRoomViewForbidden
		}
		r := detail.Room
		view = &RoomView{Room: RoomObservation{RoomSummary: summarizeRoom(*detail, nil), LeaderCharacterID: r.LeaderCharacterID, Round: r.Round, CurrentBet: r.CurrentBet, MaxBet: r.MaxBet, Pot: r.Pot, StartingPlayerCount: r.StartingPlayerCount, WinnerCharacterIDs: r.WinnerCharacterIDs}, Members: make([]MemberObservation, 0, len(detail.Members))}
		for _, m := range detail.Members {
			view.Members = append(view.Members, MemberObservation{CharacterID: m.CharacterID, CharacterName: m.CharacterName, IsSpectator: m.IsSpectator, Action: m.Action, Card: m.Card, CardDisplay: m.CardDisplay})
		}
		slices.SortFunc(view.Members, func(a, b MemberObservation) int { return strings.Compare(a.CharacterID, b.CharacterID) })
		return nil
	})
	return view, err
}

// getRoomDetail builds a masked snapshot for trusted command callers.
// External observations must use GetRoomView to verify player ownership/admission.
func (s *Service) getRoomDetail(ctx context.Context, roomID string, viewingCharID string) (*RoomDetail, error) {
	var detail *RoomDetail
	err := s.withRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		var err error
		detail, err = s.readRoomDetail(lockedCtx, roomID, viewingCharID)
		return err
	})
	return detail, err
}

func (s *Service) readRoomDetail(ctx context.Context, roomID, viewingCharID string) (*RoomDetail, error) {
	room, err := s.roomRepo.GetRoom(ctx, roomID)
	if err != nil {
		return nil, err
	}
	members, err := s.roomRepo.ListMembers(ctx, roomID)
	if err != nil {
		return nil, err
	}

	admitted := false
	for _, m := range members {
		if m.CharacterID == viewingCharID && viewingCharID != "" {
			admitted = true
		}
	}
	maskedMembers := make([]RoomMember, len(members))
	for i, m := range members {
		masked := m
		masked.CardDisplay = ""
		if m.Card >= 0 {
			if room.GameType == GameTypeDoppel && m.Card < len(AuthenticDoppelMarks) {
				masked.CardDisplay = string(AuthenticDoppelMarks[m.Card])
			} else if m.Card < len(AuthenticCardNames) {
				masked.CardDisplay = AuthenticCardNames[m.Card]
			}
		}

		if m.IsSpectator {
			masked.Card = -1
			masked.CardDisplay = ""
			masked.Action = MemberUndecided
		} else if !admitted {
			masked.Card = -1
			masked.CardDisplay = "？"
			masked.Action = MemberUndecided
		} else if room.Round > 0 {
			switch room.GameType {
			case GameTypeIndian:
				// Forehead card rule (party2/lib/casino_indian.cgi:28):
				// A player cannot see their own card while active in an in-progress round, but sees others.
				if m.CharacterID == viewingCharID && m.Action != MemberAction(ActionFold) && m.Action != MemberWaiting {
					masked.Card = -1
					masked.CardDisplay = "？"
				}
			case GameTypeHighLow:
				// High-Low rule (party2/lib/casino_highlow.cgi:33-50):
				// Player sees own card and own action; others' cards and their actions except call are hidden
				if m.CharacterID != viewingCharID && m.Action != MemberWaiting {
					masked.Card = -1
					masked.CardDisplay = "？"
					if m.Action != MemberUndecided && m.Action != MemberAction(HighLowActionCall) {
						masked.Action = MemberHidden
					}
				}
			case GameTypeDoppel:
				// Doppel rule (party2/lib/casino_doppel.cgi:23-36):
				// Player sees own chosen mark; others show only that one is chosen
				if m.CharacterID != viewingCharID && m.Card >= 0 {
					masked.Card = -1
					masked.CardDisplay = "？"
					masked.Action = MemberHidden
				}
			}
		}
		maskedMembers[i] = masked
	}

	return &RoomDetail{
		Room:    *room,
		Members: maskedMembers,
	}, nil
}
