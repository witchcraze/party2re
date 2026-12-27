package placelog

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/validation"
)

const (
	// KindCasinoRoom is a casino room's own log (_casino.cgi:5), keyed by room ID.
	KindCasinoRoom = "casino_room"
	// KindRunRoom is a quest room whose log the run host keeps, keyed by the
	// member's run ID or the spectator's room ID.
	KindRunRoom = "run_room"

	// MaxSpeechLength is the legacy $max_comment, counted after HTML escaping
	// like letters; the whisper recipient is taken separately.
	MaxSpeechLength = 500
)

var (
	// QuestLobbyPlace is the quest place, the lobby of every quest room kind.
	QuestLobbyPlace = Place{Kind: KindFacility, ID: "quest"}
	// CasinoLobbyPlace is the casino lobby place.
	CasinoLobbyPlace = Place{Kind: KindFacility, ID: "casino"}

	// ErrSpeakerForbidden reports that the acting character is missing or not
	// owned by the caller's PlayerID.
	ErrSpeakerForbidden = errors.New("placelog: speaker is not owned by player")
	// ErrUnknownInviteKind reports an unconfigured invitation room kind.
	ErrUnknownInviteKind = errors.New("placelog: unknown invite kind")
)

// RecipientNotFoundError reports that a command addressed a character who does
// not exist.
type RecipientNotFoundError struct {
	Name string
}

func (e RecipientNotFoundError) Error() string {
	return "recipient not found: " + e.Name
}

// LogStore reads viewer-filtered rows and appends new rows to a place log.
type LogStore interface {
	Read(ctx context.Context, place Place, viewerID string) ([]Entry, error)
	Append(ctx context.Context, place Place, entries ...Entry) error
}

// MemberReader reads live characters listed in a place.
type MemberReader interface {
	Read(ctx context.Context, place Place, now time.Time) ([]Member, error)
}

// SpeakerLookup loads the acting character to verify ownership and speaker facts.
type SpeakerLookup interface {
	FindByID(ctx context.Context, id string) (corecharacter.Character, error)
}

// CharacterNameLookup resolves an addressed character by exact name.
type CharacterNameLookup interface {
	FindByName(ctx context.Context, name string) (corecharacter.Character, error)
}

// ResolveRecipient finds the character a command addresses by name, as legacy
// ＠あいて> does. A malformed name belongs to nobody; a failed lookup is returned as is.
func ResolveRecipient(ctx context.Context, names CharacterNameLookup, name string) (corecharacter.Character, error) {
	if names == nil {
		return corecharacter.Character{}, errors.New("placelog: character name lookup is required")
	}
	valid, err := validation.ValidateCharacterName(name)
	if err != nil {
		return corecharacter.Character{}, RecipientNotFoundError{Name: name}
	}
	recipient, err := names.FindByName(ctx, valid)
	if errors.Is(err, corecharacter.ErrNotFound) {
		return corecharacter.Character{}, RecipientNotFoundError{Name: valid}
	}
	return recipient, err
}

// RoomRenewer checks room admission, runs publish to append the log row, and
// then renews the room's idle lifetime inside the room's synchronization boundary.
type RoomRenewer func(ctx context.Context, roomID, characterID string, publish func(context.Context) error) error

// WaitingRoom binds one waiting quest room kind's renewer and its miss sentinel.
type WaitingRoom struct {
	Renew    RoomRenewer
	NotFound error
}

// RunSpeech is a comment or whisper written to a run host's room log.
type RunSpeech struct {
	PlayerID    string
	ActorID     string
	RoomID      string
	Text        string
	RecipientID string
}

// RunSpeaker writes speech to an active run room log.
type RunSpeaker func(ctx context.Context, speech RunSpeech) error

// RowFormatter renders the stored row text of a validated whisper or invitation
// from the validated recipient name and optional body text.
type RowFormatter func(recipientName, body string) string

// InviteKind identifies the room kind issuing a lobby invitation.
type InviteKind string

const (
	InviteParty  InviteKind = "party"
	InvitePvP    InviteKind = "pvp"
	InviteGvG    InviteKind = "gvg"
	InviteRun    InviteKind = "adventure"
	InviteCasino InviteKind = "casino"
)

// InviteAdmission checks read-only room admission for an invitation without
// modifying or renewing the room.
type InviteAdmission func(ctx context.Context, playerID, characterID, roomID string) error

// LobbySceneRecorder stages a pre-run Replay scene, invoking readLog to fetch
// the public log snapshot only when the room kind records scenes.
type LobbySceneRecorder func(ctx context.Context, actor corecharacter.Character, roomID string, readLog func(context.Context) ([]Entry, error)) error

// InviteRoute configures one room kind's lobby invitation workflow.
type InviteRoute struct {
	Lobby  Place
	Admit  InviteAdmission
	Record LobbySceneRecorder
}

// SpeechConfig wires the UI-independent speech and invitation workflows.
type SpeechConfig struct {
	Log                    LogStore
	Members                MemberReader
	Speakers               SpeakerLookup
	Names                  CharacterNameLookup
	CasinoRenew            RoomRenewer
	WaitingRooms           []WaitingRoom
	RunSpeak               RunSpeaker
	RecordWaitingRoomScene LobbySceneRecorder
	Invites                map[InviteKind]InviteRoute
	Now                    func() time.Time
}

// SpeechService coordinates say, whisper and room invitation publication
// independently of HTTP presentation.
type SpeechService struct {
	log                    LogStore
	members                MemberReader
	speakers               SpeakerLookup
	names                  CharacterNameLookup
	casinoRenew            RoomRenewer
	waitingRooms           []WaitingRoom
	runSpeak               RunSpeaker
	recordWaitingRoomScene LobbySceneRecorder
	invites                map[InviteKind]InviteRoute
	now                    func() time.Time
}

// NewSpeechService builds a SpeechService with validated core dependencies.
func NewSpeechService(cfg SpeechConfig) (*SpeechService, error) {
	if cfg.Log == nil || cfg.Members == nil || cfg.Speakers == nil || cfg.Names == nil {
		return nil, errors.New("placelog: log, members, speakers and names are required")
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &SpeechService{
		log:                    cfg.Log,
		members:                cfg.Members,
		speakers:               cfg.Speakers,
		names:                  cfg.Names,
		casinoRenew:            cfg.CasinoRenew,
		waitingRooms:           slices.Clone(cfg.WaitingRooms),
		runSpeak:               cfg.RunSpeak,
		recordWaitingRoomScene: cfg.RecordWaitingRoomScene,
		invites:                maps.Clone(cfg.Invites),
		now:                    now,
	}, nil
}

// ValidateSpeechText validates public speech text under the legacy comment rules.
func ValidateSpeechText(raw string) (string, error) {
	return validation.ValidateLegacyComment(raw, MaxSpeechLength)
}

// ValidateWhisper validates a whisper or invitation recipient name and optional
// body text. A whitespace-only body stays empty after character and length checks.
func ValidateWhisper(recipientName, body string) (name, text string, err error) {
	if name, err = validation.ValidateCharacterName(recipientName); err != nil {
		return "", "", err
	}
	text, err = validation.ValidateLegacyComment(body, MaxSpeechLength)
	switch {
	case errors.Is(err, validation.ErrEmpty):
		if err := validation.ValidateVerbatimLine(validation.StripLegacyText(body), MaxSpeechLength); err != nil {
			return "", "", err
		}
		return name, "", nil
	case err != nil:
		return "", "", err
	default:
		return name, text, nil
	}
}

// SayRequest describes a public speech operation.
type SayRequest struct {
	PlayerID string
	ActorID  string
	Place    Place
	Text     string
}

// WhisperRequest describes a private speech operation.
type WhisperRequest struct {
	PlayerID      string
	ActorID       string
	Place         Place
	RecipientName string
	Text          string
	Format        RowFormatter
}

// SpeechResult echoes the stored row text and privacy flag.
type SpeechResult struct {
	Text    string
	Private bool
}

// InviteRequest describes either listing lobby candidates (empty RecipientName)
// or sending a private invitation whisper into the room's lobby.
type InviteRequest struct {
	PlayerID      string
	ActorID       string
	Kind          InviteKind
	RoomID        string
	RecipientName string
	Text          string
	Format        RowFormatter
}

// InviteResult carries either the written private row (Speech != nil) or the
// lobby candidate list when no recipient was named.
type InviteResult struct {
	Speech     *SpeechResult
	Candidates []Member
}

// Say validates public speech, verifies actor ownership, and publishes the row
// to the target place with any required room admission and renewal.
func (s *SpeechService) Say(ctx context.Context, req SayRequest) (SpeechResult, error) {
	text, err := ValidateSpeechText(req.Text)
	if err != nil {
		return SpeechResult{}, err
	}
	speaker, err := s.resolveSpeaker(ctx, req.PlayerID, req.ActorID)
	if err != nil {
		return SpeechResult{}, err
	}
	return s.publish(ctx, speaker, req.Place, text, "")
}

// Whisper validates private speech, verifies actor ownership, resolves the
// recipient, and publishes the private row to the target place.
func (s *SpeechService) Whisper(ctx context.Context, req WhisperRequest) (SpeechResult, error) {
	name, body, err := ValidateWhisper(req.RecipientName, req.Text)
	if err != nil {
		return SpeechResult{}, err
	}
	speaker, err := s.resolveSpeaker(ctx, req.PlayerID, req.ActorID)
	if err != nil {
		return SpeechResult{}, err
	}
	row := formatRow(req.Format, name, body)
	return s.publish(ctx, speaker, req.Place, row, name)
}

// Invite verifies actor ownership and read-only room admission, then either
// lists present lobby characters or writes a private invitation to the lobby
// log and triggers best-effort invitation recording without renewing the room.
func (s *SpeechService) Invite(ctx context.Context, req InviteRequest) (InviteResult, error) {
	route, ok := s.invites[req.Kind]
	if !ok {
		return InviteResult{}, ErrUnknownInviteKind
	}
	if route.Admit == nil {
		return InviteResult{}, errors.New("placelog: invite admission is required")
	}
	var name, body string
	if req.RecipientName != "" {
		var err error
		if name, body, err = ValidateWhisper(req.RecipientName, req.Text); err != nil {
			return InviteResult{}, err
		}
	}
	speaker, err := s.resolveSpeaker(ctx, req.PlayerID, req.ActorID)
	if err != nil {
		return InviteResult{}, err
	}
	if err := route.Admit(ctx, speaker.PlayerID, speaker.ID, req.RoomID); err != nil {
		return InviteResult{}, err
	}
	if name == "" {
		rows, err := s.members.Read(ctx, route.Lobby, s.now())
		if err != nil {
			return InviteResult{}, err
		}
		return InviteResult{Candidates: rows}, nil
	}
	row := formatRow(req.Format, name, body)
	recipient, err := ResolveRecipient(ctx, s.names, name)
	if err != nil {
		return InviteResult{}, err
	}
	entry := Entry{
		OccurredAt:           s.now().UTC(),
		SpeakerKind:          SpeakerCharacter,
		SpeakerCharacterID:   speaker.ID,
		Name:                 speaker.Name,
		Color:                speaker.Color,
		Text:                 row,
		RecipientCharacterID: recipient.ID,
	}
	if err := s.log.Append(ctx, route.Lobby, entry); err != nil {
		return InviteResult{}, err
	}
	if route.Record != nil {
		if recErr := route.Record(ctx, speaker, req.RoomID, func(ctx context.Context) ([]Entry, error) {
			return s.log.Read(ctx, route.Lobby, "")
		}); recErr != nil {
			slog.WarnContext(ctx, "invite replay scene not recorded",
				slog.String("kind", string(req.Kind)), slog.String("room_id", req.RoomID), slog.String("error", recErr.Error()))
		}
	}
	out := SpeechResult{Text: row, Private: true}
	return InviteResult{Speech: &out}, nil
}

func (s *SpeechService) resolveSpeaker(ctx context.Context, playerID, actorID string) (corecharacter.Character, error) {
	if playerID == "" || actorID == "" {
		return corecharacter.Character{}, ErrSpeakerForbidden
	}
	char, err := s.speakers.FindByID(ctx, actorID)
	if errors.Is(err, corecharacter.ErrNotFound) || (err == nil && char.PlayerID != playerID) {
		return corecharacter.Character{}, ErrSpeakerForbidden
	}
	if err != nil {
		return corecharacter.Character{}, err
	}
	return char, nil
}

func (s *SpeechService) publish(ctx context.Context, speaker corecharacter.Character, place Place, text, recipientName string) (SpeechResult, error) {
	recipientID := ""
	if recipientName != "" {
		recipient, err := ResolveRecipient(ctx, s.names, recipientName)
		if err != nil {
			return SpeechResult{}, err
		}
		recipientID = recipient.ID
	}
	if place.Kind == KindRunRoom {
		if s.runSpeak == nil {
			return SpeechResult{}, errors.New("placelog: run speech handler is required")
		}
		if err := s.runSpeak(ctx, RunSpeech{
			PlayerID:    speaker.PlayerID,
			ActorID:     speaker.ID,
			RoomID:      place.ID,
			Text:        text,
			RecipientID: recipientID,
		}); err != nil {
			return SpeechResult{}, err
		}
		return SpeechResult{Text: text, Private: recipientID != ""}, nil
	}
	row := Entry{
		OccurredAt:           s.now().UTC(),
		SpeakerKind:          SpeakerCharacter,
		SpeakerCharacterID:   speaker.ID,
		Name:                 speaker.Name,
		Color:                speaker.Color,
		Text:                 text,
		RecipientCharacterID: recipientID,
	}
	// Writing a room's log keeps the room alive (casino.cgi:124-129): admission
	// runs first, then the log append, then the renewal under the room lock.
	if place.Kind == KindCasinoRoom {
		if s.casinoRenew == nil {
			return SpeechResult{}, errors.New("placelog: casino room renewer is required")
		}
		if err := s.casinoRenew(ctx, place.ID, speaker.ID, func(ctx context.Context) error {
			return s.log.Append(ctx, place, row)
		}); err != nil {
			return SpeechResult{}, err
		}
		return SpeechResult{Text: row.Text, Private: recipientID != ""}, nil
	}
	// So does a waiting quest room's (quest.cgi:86-91): admission runs first,
	// then the log append, then the renewal inside the room's lobby boundary.
	if place.Kind == KindQuestRoom {
		if err := s.renewWaitingRoom(ctx, place.ID, speaker.ID, func(ctx context.Context) error {
			return s.log.Append(ctx, place, row)
		}); err != nil {
			return SpeechResult{}, err
		}
		if s.recordWaitingRoomScene != nil {
			if recErr := s.recordWaitingRoomScene(ctx, speaker, place.ID, func(ctx context.Context) ([]Entry, error) {
				return s.log.Read(ctx, place, "")
			}); recErr != nil {
				slog.WarnContext(ctx, "lobby replay scene not recorded",
					slog.String("party_id", place.ID), slog.String("error", recErr.Error()))
			}
		}
		return SpeechResult{Text: row.Text, Private: recipientID != ""}, nil
	}
	if err := s.log.Append(ctx, place, row); err != nil {
		return SpeechResult{}, err
	}
	return SpeechResult{Text: row.Text, Private: recipientID != ""}, nil
}

// renewWaitingRoom asks each kind's waiting rooms in turn; the kind holding
// roomID validates admission, runs publish, and renews the room, or rejects a
// speaker who is neither a member nor a spectator it admits. Once publish has
// been invoked, no subsequent kind is tried so duplicate publication cannot occur.
func (s *SpeechService) renewWaitingRoom(ctx context.Context, roomID, characterID string, publish func(context.Context) error) error {
	if len(s.waitingRooms) == 0 {
		return errors.New("placelog: waiting room renewer is required")
	}
	published := false
	wrapped := func(ctx context.Context) error {
		published = true
		return publish(ctx)
	}
	for i, room := range s.waitingRooms {
		if room.Renew == nil {
			return errors.New("placelog: waiting room renewer is required")
		}
		err := room.Renew(ctx, roomID, characterID, wrapped)
		if published || i == len(s.waitingRooms)-1 || room.NotFound == nil || !errors.Is(err, room.NotFound) {
			return err
		}
	}
	return nil
}

func formatRow(format RowFormatter, recipientName, body string) string {
	if format != nil {
		return format(recipientName, body)
	}
	if body == "" {
		return recipientName
	}
	return recipientName + " " + body
}
