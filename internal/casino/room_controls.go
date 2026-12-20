package casino

import "github.com/witchcraze/party2re/internal/playercontext"

// KickTarget is a room member the leader may remove.
type KickTarget struct {
	CharacterID string `json:"character_id"`
	Name        string `json:"name"`
}

// RoomControls describes candidates from an authorized room snapshot. Commands
// still recheck admission, phase, balance and other prerequisites when executed.
type RoomControls struct {
	Role        string       `json:"role"`
	CanStart    bool         `json:"can_start"`
	Actions     []string     `json:"actions"`
	KickTargets []KickTarget `json:"kick_targets"`
}

// coins is the actor's balance, which gates the High & Low call.
func (v RoomView) Controls(characterID string, coins int64) (RoomControls, error) {
	c := RoomControls{Role: playercontext.RoleMember, Actions: []string{}, KickTargets: []KickTarget{}}
	for _, m := range v.Members {
		if m.CharacterID != characterID {
			continue
		}
		if m.IsSpectator {
			c.Role = playercontext.RoleSpectator
			return c, nil
		}
		if v.Room.LeaderCharacterID == characterID {
			c.Role = playercontext.RoleLeader
			if v.Room.Round == 0 && v.Room.Status == RoomStatusWaiting {
				c.CanStart = true
				for _, target := range v.Members {
					if target.CharacterID != characterID {
						c.KickTargets = append(c.KickTargets, KickTarget{CharacterID: target.CharacterID, Name: target.CharacterName})
					}
				}
			}
		}
		if v.Room.Round <= 0 || v.Room.Status != RoomStatusInProgress {
			return c, nil
		}
		// A mid-game entrant (待機中) sits out; Doppel keeps marks open until all select.
		if m.Action == MemberWaiting || (v.Room.GameType != GameTypeDoppel && m.Action != MemberUndecided) {
			return c, nil
		}
		switch v.Room.GameType {
		case GameTypeIndian:
			c.Actions = []string{string(ActionCall), string(ActionShowdown), string(ActionFold)}
		case GameTypeHighLow:
			if highLowCanCall(v.Room.CurrentBet, v.Room.MaxBet, coins) {
				c.Actions = append(c.Actions, string(HighLowActionCall))
			}
			c.Actions = append(c.Actions, string(HighLowActionHigh))
			if v.Room.ParticipantCount > 2 {
				c.Actions = append(c.Actions, string(HighLowActionLow))
			}
			c.Actions = append(c.Actions, string(HighLowActionFold))
		case GameTypeDoppel:
			for _, mark := range doppelMarks(v.Room.StartingPlayerCount) {
				c.Actions = append(c.Actions, string(mark))
			}
		}
		return c, nil
	}
	return c, ErrRoomViewForbidden
}
