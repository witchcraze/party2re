package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/gvg"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/pvp"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/validation"
)

// questLobbyPlace is the quest place, the lobby of every quest room kind.
var questLobbyPlace = placelog.Place{Kind: placelog.KindFacility, ID: "quest"}

// maxSpeechLength is the legacy $max_comment, counted after HTML escaping like
// letters; the whisper recipient is taken separately.
const maxSpeechLength = 500

// CharacterNameLookup resolves an addressed character by exact name.
type CharacterNameLookup interface {
	FindByName(ctx context.Context, name string) (corecharacter.Character, error)
}

// WithCharacterNames configures the recipient lookup of every command that names a character.
func WithCharacterNames(lookup CharacterNameLookup) Option {
	return func(h *Handler) { h.characterNames = lookup }
}

// SpeechResult echoes the stored row text.
type SpeechResult struct {
	Text    string `json:"text"`
	Private bool   `json:"private"`
}

type recipientNotFoundError struct{ name string }

func (e recipientNotFoundError) Error() string { return "recipient not found: " + e.name }

// recipientByName finds the character a gift or letter names, as legacy ＠あいて> does.
func (h *Handler) recipientByName(ctx context.Context, name string) (corecharacter.Character, error) {
	if h.characterNames == nil {
		return corecharacter.Character{}, errSceneNotConfigured
	}
	valid, err := validation.ValidateCharacterName(name)
	if err != nil {
		return corecharacter.Character{}, recipientNotFoundError{name: name}
	}
	recipient, err := h.characterNames.FindByName(ctx, valid)
	if errors.Is(err, corecharacter.ErrNotFound) {
		return corecharacter.Character{}, recipientNotFoundError{name: valid}
	}
	return recipient, err
}

func speechRejection(err error) (int, ErrorDetail) {
	var missing recipientNotFoundError
	if errors.As(err, &missing) {
		return http.StatusNotFound, ErrorDetail{Code: "RECIPIENT_NOT_FOUND", Message: "宛先の「" + missing.name + "」さんが見つかりません"}
	}
	if errors.Is(err, casino.ErrRoomNotFound) || errors.Is(err, casino.ErrMemberNotFound) {
		return casinoActionRejection(err)
	}
	switch {
	case errors.Is(err, pvp.ErrCharacterNotInRoom), errors.Is(err, pvp.ErrRoomNotFound), errors.Is(err, pvp.ErrMatchAlreadyStarted),
		errors.Is(err, pvp.ErrRoomInactive), errors.Is(err, pvp.ErrTransitionConflict):
		return pvpRunRejection(err)
	case errors.Is(err, gvg.ErrCharacterNotInRoom), errors.Is(err, gvg.ErrRoomNotFound), errors.Is(err, gvg.ErrMatchAlreadyStarted):
		return gvgRunRejection(err)
	case errors.Is(err, party.ErrCharacterNotInParty), errors.Is(err, party.ErrNotFound), errors.Is(err, party.ErrPartyNotRecruiting):
		return partyLobbyRejection(err)
	case errors.Is(err, runhost.ErrNotParticipant), errors.Is(err, runhost.ErrNotFound), errors.Is(err, runhost.ErrCooldown):
		return runRejection(err)
	}
	return 0, ErrorDetail{}
}

type sayParams struct {
	Text string `json:"text"`
}

type whisperParams struct {
	RecipientName string `json:"recipient_name"`
	Text          string `json:"text"`
}

// registerSpeech connects place_say and place_whisper (party.cgi:20-26,
// lib/system.cgi:251-263) once the options have configured their
// dependencies. Text is validated before execution, so invalid input never
// writes a row.
func (h *Handler) registerSpeech() {
	if h.playerContext == nil || h.placeLog == nil {
		return
	}
	if h.actionCommands == nil {
		h.actionCommands = make(map[string]actionCommand)
	}
	sayDef, _ := playercontext.GetAction("place_say")
	h.actionCommands["place_say"] = actionCommand{reject: speechRejection, prepare: func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
		var p sayParams
		if err := decodeActionParams(raw, sayDef.RequiredParams, &p); err != nil {
			return nil, err
		}
		text, err := validation.ValidateLegacyComment(p.Text, maxSpeechLength)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, _, _ string, current playercontext.Result) (any, error) {
			return h.speak(ctx, current, text, "")
		}, nil
	}}
	if h.characterNames == nil {
		return
	}
	whisperDef, _ := playercontext.GetAction("place_whisper")
	whisperVerb := legacyVerb("place_whisper")
	h.actionCommands["place_whisper"] = actionCommand{reject: speechRejection, prepare: func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
		var p whisperParams
		if err := decodeActionParams(raw, whisperDef.RequiredParams, &p); err != nil {
			return nil, err
		}
		name, row, err := whisperRow(whisperVerb, p.RecipientName, p.Text)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, _, _ string, current playercontext.Result) (any, error) {
			return h.speak(ctx, current, row, name)
		}, nil
	}}
	h.registerInvite("pvp_invite", questLobbyPlace, pvp.ErrCharacterNotInRoom, nil)
	h.registerInvite("gvg_invite", questLobbyPlace, gvg.ErrCharacterNotInRoom, nil)
	h.registerInvite("party_invite", questLobbyPlace, party.ErrCharacterNotInParty, h.recordPartyInvite)
	h.registerInvite("run_invite", questLobbyPlace, runhost.ErrNotParticipant, h.recordRunInvite)
	h.registerInvite("casino_room_invite", placelog.Place{Kind: placelog.KindFacility, ID: "casino"}, casino.ErrMemberNotFound, nil)
}

// whisperRow validates a whisper and renders its row as the legacy command
// line. Legacy logs a whisper without a body as the bare command; a
// whitespace-only body still gets the character and length checks.
func whisperRow(verb, recipientName, body string) (name, row string, err error) {
	if name, err = validation.ValidateCharacterName(recipientName); err != nil {
		return "", "", err
	}
	row = verb + ">" + name
	text, err := validation.ValidateLegacyComment(body, maxSpeechLength)
	switch {
	case errors.Is(err, validation.ErrEmpty):
		if err := validation.ValidateVerbatimLine(validation.StripLegacyText(body), maxSpeechLength); err != nil {
			return "", "", err
		}
	case err != nil:
		return "", "", err
	default:
		row += " " + text
	}
	return name, row, nil
}

// inviteParams names the room by the action's one required ID parameter.
type inviteParams struct {
	RoomID        string `json:"room_id"`
	PartyID       string `json:"party_id"`
	RunID         string `json:"run_id"`
	RecipientName string `json:"recipient_name"`
	Text          string `json:"text"`
}

// InviteCandidates answers ＠さそう without a recipient: the characters
// currently in the lobby, as legacy lists them instead of writing.
type InviteCandidates struct {
	Message    string        `json:"message"`
	Candidates []PlaceMember `json:"candidates"`
}

// registerInvite connects a room's ＠さそう (_skill.cgi:769-791,
// _casino.cgi:122-145): a whisper written to the lobby's log instead of the
// room's, so the room is not renewed and its log is untouched. Eligibility (members
// before round 1) is the room activity's; notInRoom rejects a stale room ID.
// Party lobbies, GvG rooms and round-0 runs invite from the quest place too
// (_skill.cgi:161-162, vs_guild.cgi:1). A non-nil recorded runs after the
// whisper is written.
func (h *Handler) registerInvite(action string, lobby placelog.Place, notInRoom error, recorded func(context.Context, playercontext.Result, string) error) {
	def, _ := playercontext.GetAction(action)
	verb := legacyVerb(action)
	h.actionCommands[action] = actionCommand{reject: speechRejection, prepare: func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
		var p inviteParams
		if err := decodeActionParams(raw, def.RequiredParams, &p); err != nil {
			return nil, err
		}
		roomID := map[string]string{"room_id": p.RoomID, "party_id": p.PartyID, "run_id": p.RunID}[def.RequiredParams[0]]
		if p.RoomID+p.PartyID+p.RunID != roomID {
			return nil, errors.New("unexpected room parameter")
		}
		name, row := "", ""
		if p.RecipientName != "" {
			var err error
			if name, row, err = whisperRow(verb, p.RecipientName, p.Text); err != nil {
				return nil, err
			}
		}
		return func(ctx context.Context, _, _ string, current playercontext.Result) (any, error) {
			if room, ok := activityFact(current, def.ActivityKind); !ok || room.ID != roomID {
				return nil, notInRoom
			}
			if name != "" {
				out, err := h.writeSpeech(ctx, current, lobby, row, name)
				if err != nil {
					return SpeechResult{}, err
				}
				if recorded != nil {
					if recErr := recorded(ctx, current, roomID); recErr != nil {
						slog.WarnContext(ctx, "invite replay scene not recorded",
							slog.String("action", action), slog.String("room_id", roomID), slog.String("error", recErr.Error()))
					}
				}
				return out, nil
			}
			out := InviteCandidates{Message: "招待する相手を選んでください。", Candidates: []PlaceMember{}}
			if h.placeMembers == nil {
				return out, nil
			}
			rows, err := h.placeMembers.Read(ctx, lobby, time.Now())
			if err != nil {
				return nil, err
			}
			for _, m := range rows {
				out.Candidates = append(out.Candidates, PlaceMember{Kind: "character", Name: m.Name, Color: m.Color, IconURL: m.IconURL, AuraEffect: m.AuraEffect})
			}
			return out, nil
		}, nil
	}}
}

// recordPartyInvite stages a waiting Adventure party lobby's invitation scene
// with the quest lobby's comment window (_skill.cgi:769–777, party.cgi:21–26).
func (h *Handler) recordPartyInvite(ctx context.Context, current playercontext.Result, partyID string) error {
	return h.recordLobbyScene(ctx, current, partyID, questLobbyPlace)
}

// recordRunInvite stages the run's scene, whose comment window legacy points
// at the quest lobby (_skill.cgi:769–777, party.cgi:20–27).
func (h *Handler) recordRunInvite(ctx context.Context, current playercontext.Result, runID string) error {
	lobby, err := h.placeLog.Read(ctx, questLobbyPlace, "")
	if err != nil {
		return err
	}
	char := current.Snapshot.Character
	return h.runs.RecordInvite(ctx, runhost.Invite{PlayerID: char.PlayerID, ActorID: char.ID, RunID: runID, Lobby: lobby})
}

// speak appends one character row to the current place. A nonempty recipient
// name makes it a whisper, visible only to the sender and the recipient. The
// row is the command's only effect, so an append failure is not swallowed.
func (h *Handler) speak(ctx context.Context, current playercontext.Result, text, recipientName string) (SpeechResult, error) {
	place, err := h.scenePlace(ctx, current)
	if err != nil {
		return SpeechResult{}, err
	}
	return h.writeSpeech(ctx, current, place, text, recipientName)
}

// writeSpeech appends the actor's row to place, resolving the recipient first.
func (h *Handler) writeSpeech(ctx context.Context, current playercontext.Result, place placelog.Place, text, recipientName string) (SpeechResult, error) {
	char := current.Snapshot.Character
	recipientID := ""
	if recipientName != "" {
		recipient, err := h.characterNames.FindByName(ctx, recipientName)
		if errors.Is(err, corecharacter.ErrNotFound) {
			return SpeechResult{}, recipientNotFoundError{name: recipientName}
		}
		if err != nil {
			return SpeechResult{}, err
		}
		recipientID = recipient.ID
	}
	if place.Kind == placeKindRunRoom {
		err := h.runs.Speak(ctx, runhost.Speech{PlayerID: char.PlayerID, ActorID: char.ID, RoomID: place.ID, Text: text, RecipientID: recipientID})
		return SpeechResult{Text: text, Private: recipientID != ""}, err
	}
	row := placelog.Entry{OccurredAt: time.Now().UTC(), SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: char.ID,
		Name: char.Name, Color: char.Color, Text: text, RecipientCharacterID: recipientID}
	// Writing a room's log keeps the room alive (casino.cgi:124-129): admission
	// runs first, then the log append, then the renewal under the room lock.
	if place.Kind == placeKindCasinoRoom {
		if err := h.casino.RenewRoom(ctx, place.ID, char.ID, func(ctx context.Context) error {
			return h.placeLog.Append(ctx, place, row)
		}); err != nil {
			return SpeechResult{}, err
		}
		return SpeechResult{Text: row.Text, Private: recipientID != ""}, nil
	}
	// So does a waiting quest room's (quest.cgi:86–91): admission runs first,
	// then the log append, then the renewal inside the room's lobby boundary.
	if place.Kind == placelog.KindQuestRoom {
		if err := h.renewWaitingRoom(ctx, place.ID, char.ID, func(ctx context.Context) error {
			return h.placeLog.Append(ctx, place, row)
		}); err != nil {
			return SpeechResult{}, err
		}
		if err := h.recordLobbyScene(ctx, current, place.ID, place); err != nil {
			slog.WarnContext(ctx, "lobby replay scene not recorded",
				slog.String("party_id", place.ID), slog.String("error", err.Error()))
		}
		return SpeechResult{Text: row.Text, Private: recipientID != ""}, nil
	}
	if err := h.placeLog.Append(ctx, place, row); err != nil {
		return SpeechResult{}, err
	}
	return SpeechResult{Text: row.Text, Private: recipientID != ""}, nil
}

// renewWaitingRoom asks each kind's waiting rooms in turn; the kind holding
// roomID validates admission, runs publish, and renews the room, or rejects a
// speaker who is neither a member nor a spectator it admits.
func (h *Handler) renewWaitingRoom(ctx context.Context, roomID, characterID string, publish func(context.Context) error) error {
	published := false
	wrapped := func(ctx context.Context) error {
		published = true
		return publish(ctx)
	}
	if h.parties != nil {
		if err := h.parties.RenewLobby(ctx, roomID, characterID, wrapped); published || !errors.Is(err, party.ErrNotFound) {
			return err
		}
	}
	if h.pvp != nil {
		if err := h.pvp.RenewRoom(ctx, roomID, characterID, wrapped); published || !errors.Is(err, pvp.ErrRoomNotFound) {
			return err
		}
	}
	if h.gvg != nil {
		return h.gvg.RenewRoom(ctx, roomID, characterID, wrapped)
	}
	return party.ErrNotFound
}
