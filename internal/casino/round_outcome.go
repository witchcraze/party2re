package casino

import "slices"

// RoundOutcome holds the public facts of an applied game action, by display
// name, recorded where the action settles them.
type RoundOutcome struct {
	Paid         int64      // coins the actor staked; zero when a Doppel mark was only changed
	RaisedBet    int64      // the new current rate; zero unless the game went on
	Settled      bool       // the pot was decided, with no Payouts when nobody won
	Payouts      []Payout   // every winner
	DoppelParent string     // the leader whose mark decided a Doppel game
	ParentMark   DoppelMark // empty when the parent left without choosing
	Eliminated   []string   // participants removed for running out of coins
	NewLeader    string
}

// Payout is one winner's share. High & Low adds the call and card that won it.
type Payout struct {
	Name  string
	Coins int64
	Call  HighLowAction
	Card  string
}

func memberName(members []RoomMember, characterID string) string {
	if i := slices.IndexFunc(members, func(m RoomMember) bool { return m.CharacterID == characterID }); i >= 0 {
		return members[i].CharacterName
	}
	return ""
}
