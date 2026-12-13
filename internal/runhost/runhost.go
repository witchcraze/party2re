// Package runhost is the mode-neutral run host shared by every room library: the
// durable snapshot, enrollment, receipts, recipients, idle cleanup, individual
// exit, treasure inspection and the per-command transaction. A room library
// (Adventure stages, Challenge, ...) supplies only its own rules through Room.
package runhost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreinventory "github.com/witchcraze/party2re/internal/core/inventory"
	"github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/economy"
	"github.com/witchcraze/party2re/internal/placelog"
)

var (
	ErrConflict             = errors.New("run command conflicts with committed state")
	ErrForbidden            = errors.New("run actor is not authorized")
	ErrBusy                 = errors.New("character has unfinished run work")
	ErrUnavailable          = errors.New("run command implementation unavailable")
	ErrCooldown             = errors.New("run actor interval has not elapsed")
	ErrRecovery             = errors.New("run requires recovery")
	ErrNotFound             = errors.New("run not found")
	ErrNoParticipants       = errors.New("run requires at least 1 participant")
	ErrNotParticipant       = errors.New("character is not a participant in this run")
	ErrCharacterUnconscious = errors.New("character is unconscious (HP <= 0) and cannot enter a run")
	ErrCharacterExhausted   = errors.New("character is exhausted (tired >= 100) and must rest")
	ErrInvalidAction        = errors.New("invalid action for the current room state")
	ErrActorUnconscious     = errors.New("unconscious character cannot act")
	ErrNoUnopenedTreasure   = errors.New("no unopened treasure boxes remaining")
	ErrTreasureLimitReached = errors.New("character has reached treasure inspection limit")
	ErrRoomFull             = errors.New("run has no free member slot")
)

// State is the host-owned part of a durable run. A room library's snapshot
// embeds it, so the library's fields persist beside it in one flat document.
// Character records and executable callbacks never belong in this snapshot.
type State struct {
	ID        string    `json:"id"`
	Version   int       `json:"version"`
	Encoding  int       `json:"encoding"`
	Kind      string    `json:"kind"`
	Admission Admission `json:"admission"`
	LeaderID  string    `json:"leader_id"`
	Roster    []string  `json:"roster"`
	// Round is legacy $round: every mode's progress counter (floor, Lv.).
	Round        int                      `json:"round"`
	Enemies      []string                 `json:"enemies"`
	Battle       corebattle.LifetimeState `json:"battle"`
	LastActions  map[string]time.Time     `json:"last_actions"`
	Recipients   map[string]Recipient     `json:"recipients"`
	Boxes        []TreasureBox            `json:"boxes"`
	StartedAt    time.Time                `json:"started_at"`
	LastActivity time.Time                `json:"last_activity"`
	TimedOut     bool                     `json:"timed_out"`
	// Teams builds every combat frame from colors as legacy read_member does:
	// each other team's living member is the requester's enemy. A room with
	// no encounter (PvP) sets it; Enemies then never decides a frame.
	Teams bool `json:"teams,omitempty"`
	// Retained keeps the run, its enemies and its round after its last member
	// leaves: a system room (vs_king) outlives its members until it is deleted.
	Retained bool `json:"retained,omitempty"`
	// Log is the room's log, oldest first (write_comment).
	Log []LogRow `json:"log,omitempty"`
	// Phantom is the current encounter's phantom-field redirect roster, which
	// the room library records when it spawns the group.
	Phantom *PhantomRoster `json:"phantom,omitempty"`
}

// PhantomRoster names the encounter member the phantom field protects and its
// phantoms in member order (_skill.cgi:9706–9714).
type PhantomRoster struct {
	Target string   `json:"target"`
	Copies []string `json:"copies"`
}

// Snapshot is a room library's run type: a pointer exposing its embedded State.
type Snapshot[R any] interface {
	*R
	Host() *State
}

// Admission is frozen under Party's roster lock. Generation is the lobby
// identity for Party admission and the owned request identity for solo
// admission. StageID, Season and Mode are lobby parameters whose meaning the
// room library owns.
type Admission struct {
	Generation   string                     `json:"generation"`
	PartyID      string                     `json:"party_id"`
	ActorID      string                     `json:"actor_id"`
	CharacterIDs []string                   `json:"character_ids"`
	Actors       []corebattle.LifetimeActor `json:"actors,omitempty"`
	StageID      string                     `json:"stage_id"`
	Season       string                     `json:"season"`
	Mode         string                     `json:"mode"`
	Speed        int                        `json:"speed"`
	// Name is the quest name players gave the room (legacy $p_name).
	Name string `json:"name,omitempty"`
	// MaxMembers and NeedJoin are the room's legacy $p_join and $need_join,
	// shown on the public quest list.
	MaxMembers int    `json:"max_members,omitempty"`
	NeedJoin   string `json:"need_join,omitempty"`
	// Bet is a PvP room's per-member stake (legacy $bet), shown on the quest list.
	Bet int `json:"bet,omitempty"`
	// AllowSpectators and PasswordHash are the room's legacy $is_visit and
	// $p_pass, frozen so spectating outlives the lobby. Password is a solo
	// start's input, which Enroll replaces with its PasswordHash.
	// AllowSpectatorsOmitted records an omitted Gateway flag so ReplaySolo
	// recognizes pre-#3212 receipts without relaxing explicit flags.
	AllowSpectators        bool   `json:"allow_spectators,omitempty"`
	AllowSpectatorsOmitted bool   `json:"-"`
	PasswordHash           string `json:"password_hash,omitempty"`
	Password               string `json:"-"`
	// ChallengeRecord distinguishes a saved zero from lobbies created before record capture.
	ChallengeRecord *int `json:"challenge_record,omitempty"`
	// Lobby carries a room library's own lobby facts, which its Open adopts.
	Lobby json.RawMessage `json:"lobby,omitempty"`
}

type Earnings struct {
	EXP      int `json:"experience"`
	Gold     int `json:"gold"`
	Crystals int `json:"crystals"`
}

// DispositionRemoved marks banished recipients and puppets whose watch ended.
const DispositionRemoved = "removed"

type Recipient struct {
	PlayerID    string   `json:"player_id"`
	Pending     Earnings `json:"pending"`
	Conditional Earnings `json:"conditional"`
	Applied     Earnings `json:"applied"`
	Inspected   int      `json:"inspected"`
	// TreasureKey is the allowance key of the recipient's last map-box opening.
	TreasureKey string `json:"treasure_key,omitempty"`
	// Disposition is empty for members, "puppet" for watchers, or "exit", "timeout", or DispositionRemoved for departures.
	Disposition  string    `json:"disposition"`
	PenaltyUntil time.Time `json:"penalty_until"`
	TimerPending bool      `json:"timer_pending"`
}

type Command struct {
	PlayerID string `json:"player_id"`
	ActorID  string `json:"actor_id"`
	RunID    string `json:"run_id"`
	ID       string `json:"id"`
	Version  int    `json:"version"`
	Action   string `json:"action"`
	TargetID string `json:"target_id"`
	Input    string `json:"input"`
	// SecondAction and SecondTargetID type the additional submission of the
	// legacy `＠A>a ＠B>b` text; FollowUpAction and FollowUpTargetID type the
	// darkness field's `＠field>＠follow-up target` continuation.
	SecondAction     string `json:"second_action,omitempty"`
	SecondTargetID   string `json:"second_target_id,omitempty"`
	FollowUpAction   string `json:"follow_up_action,omitempty"`
	FollowUpTargetID string `json:"follow_up_target_id,omitempty"`
}

// DeliveryOutcome records the structured result of settling a standing Tavern delivery.
type DeliveryOutcome struct {
	ItemName string `json:"item_name"`
	Paid     bool   `json:"paid"`
}

// Receipt contains only the executing actor's result, including after exit.
type Receipt struct {
	Command      Command                    `json:"command"`
	Version      int                        `json:"version"`
	Round        int                        `json:"round"`
	Disposition  string                     `json:"disposition"`
	Box          *TreasureBox               `json:"box,omitempty"`
	Recipient    Recipient                  `json:"recipient"`
	MonsterTames []battle.MonsterTameResult `json:"monster_tames,omitempty"`
	// BlockedByStatus identifies the status that prevented room dispatch, even if it cleared.
	BlockedByStatus string           `json:"blocked_by_status,omitempty"`
	Delivery        *DeliveryOutcome `json:"delivery,omitempty"`
	Kick            *KickNotice      `json:"kick,omitempty"`
	// ReplayCopy is the personal Replay copy an exit froze; ReplayPending
	// reports that its publication has not completed.
	ReplayCopy    string `json:"replay_copy,omitempty"`
	ReplayPending bool   `json:"-"`
	// JoinAttempt identifies the Join call that committed this receipt so lost-ack
	// recovery restores JoinedRoomName only for its own commit.
	JoinAttempt string `json:"join_attempt,omitempty"`
	// JoinedRoomName is returned only by a fresh system-room join for its lobby announcement.
	JoinedRoomName string `json:"-"`
}

type ActorRun struct {
	RunID        string
	PartyID      string
	Version      int
	Round        int
	LeaderID     string
	Role         string
	IdleDue      bool
	LastActivity time.Time
	Recipient    Recipient
}

// RetainedEarnings is an unpaid unconditional balance left in a recipient
// ledger by a disposed timeout or a removal without exit settlement.
type RetainedEarnings struct {
	RunID     string
	Recipient Recipient
}

// RetainedEarningsStore owns the claim path for RetainedEarnings. The read
// precedes settlement; the write runs after it (Rank 8), locks the row and fails
// with ErrConflict unless its unpaid balance equals the credited one.
type RetainedEarningsStore interface {
	FindRetainedEarnings(context.Context, string) ([]RetainedEarnings, error)
	SaveRetainedRecipient(context.Context, string, string, Earnings, Recipient) error
}

// SystemStore keeps system-opened runs. A slot is a run's unique live
// identity; disposal releases it.
type SystemStore[R any] interface {
	// OpenRun writes a new run under its run lock. It fails with ErrConflict
	// while another live run holds slot.
	OpenRun(ctx context.Context, run R, slot string) error
	// FindSlot returns the live run holding slot, or "".
	FindSlot(ctx context.Context, slot string) (string, error)
	// JoinRun enrolls actor into the locked run, replacing a recipient row the
	// actor's exited or removed row and adding its unreleased earnings to
	// recipient; it returns the stored recipient. It fails with ErrBusy when
	// actor is enrolled elsewhere. Lock Order: after the actor's character row.
	JoinRun(ctx context.Context, runID, actor string, order int, recipient Recipient) (Recipient, error)
}

// LogStore saves room talk.
type LogStore[R any] interface {
	// SaveRunLog saves the locked run under its unchanged version, so talk never
	// conflicts with a command a member has prepared.
	SaveRunLog(ctx context.Context, run R) error
}

// Store keeps receipts and recipient dispositions beyond active state
// disposal. WithRunForUpdate must start before any ambient character transaction.
type Store[R any] interface {
	RetainedEarningsStore
	SystemStore[R]
	RoomStore
	LogStore[R]
	StartKeyStore
	LobbyTimeoutStore
	WithRunForUpdate(context.Context, string, bool, func(context.Context) error) error
	FindRun(context.Context, string) (*R, error)
	SaveRun(context.Context, R, int) error
	FindRunReceipt(context.Context, string, string) (*Receipt, error)
	SaveRunReceipt(context.Context, Receipt) error
	EnrollRun(context.Context, *State) error
	SaveRunRecipient(context.Context, string, string, Recipient) error
	FindActorRun(context.Context, string) (*R, error)
	FindAdmission(context.Context, string) (*Admission, error)
	FindPenalty(context.Context, string) (*ActorRun, error)
}

type Characters interface {
	FindByID(context.Context, string) (corecharacter.Character, error)
	FindByIDForUpdate(context.Context, string) (corecharacter.Character, error)
	Update(context.Context, corecharacter.Character) error
}

// Inventories locks party inventories before the requester's asset session
// and saves a changed tool hand inside it.
type Inventories interface {
	FindByCharacterID(context.Context, string) (coreinventory.Inventory, error)
	FindByCharacterIDForUpdate(context.Context, string) (coreinventory.Inventory, error)
	Save(context.Context, coreinventory.Inventory) error
}

type Blessings interface {
	GetActiveBlessing(context.Context, string) (string, error)
}

// JobAssetDepots locks and saves the requesting player's depot inside the
// ambient Command transaction, after the economy runner's inventory lock;
// observation reads it unlocked.
type JobAssetDepots interface {
	FindByCharacterID(context.Context, string) (depot.Depot, error)
	FindByCharacterIDForUpdate(context.Context, string) (depot.Depot, error)
	Save(context.Context, depot.Depot) error
}

type ActorBuilder interface {
	BuildLifetimeActor(context.Context, string, string) (corebattle.LifetimeActor, error)
}

type Settler interface {
	ApplyPostBattleResult(context.Context, battle.ApplyPostBattleRequest) (battle.ApplyPostBattleResponse, error)
}

type Clock interface{ Now() time.Time }

// Lobby serializes live waiting-roster validation, but never owns SQL asset
// locks. Roster validation runs under the matching SQL handoff lock.
type Lobby interface {
	WithRoster(context.Context, string, string, func(context.Context, Admission) error) error
	CleanupLobby(context.Context, Admission) error
	CheckSoloAdmission(context.Context, string) error
}

// Penalty projects a committed absolute deadline. SQL ownership remains held
// until this succeeds; Home must independently enforce the durable deadline.
type Penalty interface {
	ProjectRunPenalty(context.Context, string, time.Time) error
}

// Room is a room library: the mode rules the host consults (legacy vs_*.cgi
// and the $m{lib} branches of shared routines). Hooks run inside the host's
// command transaction after the run and character locks.
type Room[R any] interface {
	// Prepare validates and normalizes the lobby parameters before enrollment.
	Prepare(*Admission) error
	// AdmitMember checks one locked member against the room's entry rules.
	AdmitMember(ctx context.Context, r *R, id string) error
	// Open fixes the room after member checks, once every member's actor is
	// built. release undoes an entry claim when the enrollment does not commit.
	Open(ctx context.Context, r *R) (release func(context.Context) error, err error)
	// Actions are the room's own commands (add_battle_action), run by Act.
	Actions() []string
	Act(ctx context.Context, r *R, cmd Command) (Effects, error)
	// Exit returns the room's exit bonus and fatigue for actor.
	Exit(r *R, actor string) (Earnings, int, error)
	// Record writes actor's history at exit or timeout.
	Record(ctx context.Context, r *R, actor, disposition string) error
	// Conditional reports whether new earnings are held until the room converts them.
	Conditional(r *R) bool
}

// SystemRoom is Room's part for a room the system opens with no members,
// that characters join while its battle runs (quest.cgi add_member, type 6)
// and that can outlive its members.
type SystemRoom[R any] interface {
	// Join checks c against the room's join rules and applies the join's own
	// effects to c; the host saves c in the join transaction.
	Join(r *R, c *corecharacter.Character) error
	// Retain reports whether r survives its last member's exit.
	Retain(r *R) bool
	// Banish applies the room's effects to a member a room NPC banished
	// (vs_king.cgi dejon); the host removes the member without settlement.
	Banish(r *R, c *corecharacter.Character) error
}

// Effects are one command's new earnings, consumption and settlement facts.
type Effects struct {
	Earnings      map[string]Earnings
	Consumed      map[string][]corebattle.ConsumedItem
	RoomActivity  bool
	ActorActivity bool
	ReleaseStock  bool
	// Room actions can write the room's own line or disable NPC actions.
	NPCComment, ResponseDisabled bool
	UnsealDemonKing              bool
	Defeats                      []battle.ExplicitDefeat
	// Operation, Narration, WallBump, Kicked, Responder, Response, ResponseNarration and
	// Round are the command's log facts: the parsed submission, its narration,
	// the mover's face and the kicked member's name, the NPC that responded with its operation and narration, and a team
	// room's round announcement.
	Operation         *LoggedOperation
	Narration         []LoggedNarration
	WallBump          string
	Kicked            string
	Responder         string
	Response          *LoggedOperation
	ResponseNarration []LoggedNarration
	Round             *RoundResult
	// Settled writes the room's own records after the settler and before the
	// retained-earnings claim (Rank 8).
	Settled func(context.Context) error
	// Committed runs once after this command's own commit, never on replay
	// or an unconfirmed commit (best-effort side effects outside SQL).
	Committed func(context.Context)
}

type Config[R any] struct {
	// Kind namespaces run identities derived from admission generations.
	Kind string
	// MaxMembers caps an admitted roster; zero is legacy $max_party (4).
	MaxMembers    int
	Store         Store[R]
	Characters    Characters
	Inventories   Inventories
	Builder       ActorBuilder
	Settler       Settler
	Jobs          job.DefinitionProvider
	Lobby         Lobby
	WaitingLog    func(context.Context, string) ([]placelog.Entry, error)
	WaitingScenes func(context.Context, string, string) error
	Penalty       Penalty
	Activity      ActivityReader
	ActionWait    ActionWait
	Clock         Clock
	RNG           random.Generator
	CheckEntry    func(context.Context, string) error
	ExitEffects   func(context.Context, string) (*DeliveryOutcome, error)
	Room          Room[R]
	// ObserveRoom projects mode-specific facts from the owned snapshot for the
	// observing actor.
	ObserveRoom func(r *R, actor string) any
	// CombatRoom is Room's part of explicit combat; nil keeps the host defaults.
	CombatRoom CombatRoom[R]
	// SystemRoom enables Open, Join and retained empty runs; nil disables them.
	SystemRoom SystemRoom[R]
	Blessings  Blessings
	// Scenes records the room's operations for Replay under SceneView's title;
	// nil records none, as for every kind legacy does not record.
	Scenes    SceneRecorder
	SceneView func(*R) SceneView
	// Unsealed runs after a command's stage19 treasure creation commits, never
	// on receipt replay; it receives the run name and the party, leader first.
	Unsealed func(ctx context.Context, name string, unsealers []corebattle.LifetimeActor)

	// The requester's asset session for combat callbacks (job50/job78/job86);
	// without a runner, combat runs without one. JobAssetEquipment keeps
	// equipment_slots on a changed tool hand; explicit test adapters may omit it.
	JobAssetRunner    economy.TransactionRunner
	JobAssetHelpers   func(context.Context) ([]int, error)
	JobAssetDepots    JobAssetDepots
	JobAssetEquipment depot.EquipmentRepository
}

type Service[R any, P Snapshot[R]] struct {
	cfg        Config[R]
	sweepAfter atomic.Pointer[string]
}

func NewService[R any, P Snapshot[R]](cfg Config[R]) (*Service[R, P], error) {
	if cfg.Kind == "" || cfg.Store == nil || cfg.Characters == nil || cfg.Builder == nil || cfg.Settler == nil || cfg.Clock == nil || cfg.Penalty == nil || cfg.Room == nil {
		return nil, ErrUnavailable
	}
	if cfg.RNG == nil {
		cfg.RNG = random.Default()
	}
	return &Service[R, P]{cfg: cfg}, nil
}

func (s *Service[R, P]) maxMembers() int {
	if s.cfg.MaxMembers > 0 {
		return s.cfg.MaxMembers
	}
	return 4
}

func (s *Service[R, P]) SetExitEffects(apply func(context.Context, string) (*DeliveryOutcome, error)) {
	s.cfg.ExitEffects = apply
}

func (s *Service[R, P]) SetBlessings(provider Blessings) { s.cfg.Blessings = provider }

// SetWaitingLog connects the waiting rooms' logs that open their runs' logs.
func (s *Service[R, P]) SetWaitingLog(read func(context.Context, string) ([]placelog.Entry, error)) {
	s.cfg.WaitingLog = read
}

// ID derives a run identity from an admission generation.
func (s *Service[R, P]) ID(generation string) string {
	h := sha256.Sum256([]byte(s.cfg.Kind + ":" + generation))
	return hex.EncodeToString(h[:16])
}

type commandKey struct{}
type admissionContext struct{}

// commandContext marks ctx as running inside runID's command transaction.
func commandContext(ctx context.Context, runID string) context.Context {
	return context.WithValue(ctx, commandKey{}, runID)
}

// inCommand reports whether ctx runs inside runID's command transaction.
func inCommand(ctx context.Context, runID string) bool {
	return ctx.Value(commandKey{}) == runID
}

// CheckMutation protects conflicting service mutations without taking a run
// lock after character locks. Native commands carry the already-held run identity.
func (s *Service[R, P]) CheckMutation(ctx context.Context, actor string) error {
	run, err := s.cfg.Store.FindActorRun(ctx, actor)
	if err != nil {
		return err
	}
	if run != nil && !inCommand(ctx, P(run).Host().ID) {
		return ErrBusy
	}
	return nil
}
