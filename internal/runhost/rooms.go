package runhost

import (
	"cmp"
	"context"
	"slices"
	"time"
)

// IdleCandidate is the bounded sweep metadata needed to select a run for locked cleanup.
type IdleCandidate struct {
	ID         string
	Cursor     string
	HasMembers bool
	Retained   bool
}

// RoomStore lists the live runs of one kind for the public quest list and the
// scheduled sweep, which also retires disposed runs.
type RoomStore interface {
	ListRuns(ctx context.Context, kind string) ([]State, error)
	ListIdleCandidates(ctx context.Context, kind string, cutoff time.Time, afterCursor string, limit int) ([]IdleCandidate, error)
	// RetireDisposedRuns deletes, in one bounded batch, runs disposed more than
	// retention ago with no enrollment: receipts, recipient rows without claimable
	// earnings or a penalty in effect, then the run.
	RetireDisposedRuns(ctx context.Context, retention time.Duration, limit int) error
}

// QuestRoom is a live run's public quest-list row (quest.cgi quest_html): no
// battle, earnings or recipient facts.
type QuestRoom struct {
	// RoomID is the lobby ID of a lobby-started run, else the run ID.
	RoomID     string `json:"room_id"`
	Name       string `json:"name"`
	Speed      int    `json:"speed"`
	StageID    string `json:"stage_id"`
	Mode       string `json:"mode,omitempty"`
	NeedJoin   string `json:"need_join,omitempty"`
	Round      int    `json:"round"`
	LeaderName string `json:"leader_name"`
	// MemberNames follows the roster: the leader first (admission order;
	// exit promotes Roster[0]), then join order; banished players whose place
	// stands come last.
	MemberNames []string `json:"member_names"`
	MaxMembers  int      `json:"max_members"`
	Bet         int      `json:"bet,omitempty"`
	// AllowSpectators and HasPassword decide the row's ＠けんがく (quest.cgi:150–163).
	AllowSpectators bool `json:"allow_spectators"`
	HasPassword     bool `json:"has_password"`
}

// ListQuestRooms lists this kind's live runs, newest first. System rooms (vs_king)
// are listed by their own owner, not here.
func (s *Service[R, P]) ListQuestRooms(ctx context.Context) ([]QuestRoom, error) {
	runs, err := s.cfg.Store.ListRuns(ctx, s.cfg.Kind)
	if err != nil {
		return nil, err
	}
	runs = slices.DeleteFunc(runs, func(r State) bool { return r.Retained || len(r.Roster) == 0 })
	slices.SortStableFunc(runs, func(a, b State) int { return b.StartedAt.Compare(a.StartedAt) })
	rooms := make([]QuestRoom, 0, len(runs))
	for _, r := range runs {
		rooms = append(rooms, r.QuestRoom())
	}
	return rooms, nil
}

// QuestRoom is the run's public quest-list row.
func (r *State) QuestRoom() QuestRoom {
	names := make(map[string]string, len(r.Battle.Actors))
	for _, a := range r.Battle.Actors {
		names[a.ID] = a.Name
	}
	members := make([]string, 0, len(r.Roster))
	for _, id := range slices.Concat(r.Roster, r.places()) {
		members = append(members, names[id])
	}
	a := r.Admission
	roomID := a.PartyID
	if roomID == "" {
		roomID = r.ID
	}
	return QuestRoom{
		RoomID: roomID, AllowSpectators: a.AllowSpectators, HasPassword: a.PasswordHash != "",
		Name: a.Name, Speed: a.Speed, StageID: r.stageID(), Mode: r.Mode, NeedJoin: a.NeedJoin, Round: r.Round,
		LeaderName: names[r.LeaderID], MemberNames: members, MaxMembers: a.MaxMembers, Bet: a.Bet,
	}
}

func (r *State) stageID() string { return cmp.Or(r.StageID, r.Admission.StageID) }
