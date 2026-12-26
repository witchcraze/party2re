package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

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

// SpeechService coordinates say, whisper and room invitation publication.
type SpeechService interface {
	Say(ctx context.Context, req placelog.SayRequest) (placelog.SpeechResult, error)
	Whisper(ctx context.Context, req placelog.WhisperRequest) (placelog.SpeechResult, error)
	Invite(ctx context.Context, req placelog.InviteRequest) (placelog.InviteResult, error)
}

// WithSpeech configures the UI-independent speech and invitation service.
func WithSpeech(service SpeechService) Option {
	return func(h *Handler) { h.speech = service }
}

// CharacterNameLookup resolves an addressed character by exact name.
type CharacterNameLookup interface {
	FindByName(ctx context.Context, name string) (corecharacter.Character, error)
}

// WithCharacterNames configures the recipient lookup of commands that name a character.
func WithCharacterNames(lookup CharacterNameLookup) Option {
	return func(h *Handler) { h.characterNames = lookup }
}

// SpeechResult echoes the stored row text.
type SpeechResult struct {
	Text    string `json:"text"`
	Private bool   `json:"private"`
}

// recipientByName finds the character a gift or letter names, as legacy ＠あいて> does.
func (h *Handler) recipientByName(ctx context.Context, name string) (corecharacter.Character, error) {
	valid, err := validation.ValidateCharacterName(name)
	if err != nil {
		return corecharacter.Character{}, placelog.RecipientNotFoundError{Name: name}
	}
	recipient, err := h.characterNames.FindByName(ctx, valid)
	if errors.Is(err, corecharacter.ErrNotFound) {
		return corecharacter.Character{}, placelog.RecipientNotFoundError{Name: valid}
	}
	return recipient, err
}

func speechRejection(err error) (int, ErrorDetail) {
	var missing placelog.RecipientNotFoundError
	if errors.As(err, &missing) {
		return http.StatusNotFound, ErrorDetail{Code: "RECIPIENT_NOT_FOUND", Message: "Player " + missing.Name + " was not found."}
	}
	if errors.Is(err, placelog.ErrSpeakerForbidden) {
		return http.StatusForbidden, ErrorDetail{Code: "FORBIDDEN", Message: "Speaker is not owned by the authenticated player."}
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

// commandRowFormatter renders a legacy whisper or invitation row as verb>name [body].
func commandRowFormatter(verb string) placelog.RowFormatter {
	return func(recipientName, body string) string {
		row := verb + ">" + recipientName
		if body != "" {
			row += " " + body
		}
		return row
	}
}

// registerSpeech connects place_say, place_whisper and room invitations
// (party.cgi:20-26, lib/system.cgi:251-263, _skill.cgi:769-791, _casino.cgi:122-145).
func (h *Handler) registerSpeech() {
	sayDef, _ := playercontext.GetAction("place_say")
	h.actionCommands["place_say"] = actionCommand{reject: speechRejection, prepare: func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
		var p sayParams
		if err := decodeActionParams(raw, sayDef.RequiredParams, &p); err != nil {
			return nil, err
		}
		text, err := placelog.ValidateSpeechText(p.Text)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, playerID, actorID string, current playercontext.Result) (any, error) {
			place, err := h.scenePlace(ctx, current)
			if err != nil {
				return SpeechResult{}, err
			}
			res, err := h.speech.Say(ctx, placelog.SayRequest{PlayerID: playerID, ActorID: actorID, Place: place, Text: text})
			return SpeechResult{Text: res.Text, Private: res.Private}, err
		}, nil
	}}
	whisperDef, _ := playercontext.GetAction("place_whisper")
	whisperFormat := commandRowFormatter(legacyVerb("place_whisper"))
	h.actionCommands["place_whisper"] = actionCommand{reject: speechRejection, prepare: func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
		var p whisperParams
		if err := decodeActionParams(raw, whisperDef.RequiredParams, &p); err != nil {
			return nil, err
		}
		name, body, err := placelog.ValidateWhisper(p.RecipientName, p.Text)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, playerID, actorID string, current playercontext.Result) (any, error) {
			place, err := h.scenePlace(ctx, current)
			if err != nil {
				return SpeechResult{}, err
			}
			res, err := h.speech.Whisper(ctx, placelog.WhisperRequest{
				PlayerID: playerID, ActorID: actorID, Place: place, RecipientName: name, Text: body, Format: whisperFormat,
			})
			return SpeechResult{Text: res.Text, Private: res.Private}, err
		}, nil
	}}
	h.registerInvite("pvp_invite", placelog.InvitePvP)
	h.registerInvite("gvg_invite", placelog.InviteGvG)
	h.registerInvite("party_invite", placelog.InviteParty)
	h.registerInvite("run_invite", placelog.InviteRun)
	h.registerInvite("casino_room_invite", placelog.InviteCasino)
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

func (h *Handler) registerInvite(action string, kind placelog.InviteKind) {
	def, _ := playercontext.GetAction(action)
	format := commandRowFormatter(legacyVerb(action))
	h.actionCommands[action] = actionCommand{reject: speechRejection, prepare: func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
		var p inviteParams
		if err := decodeActionParams(raw, def.RequiredParams, &p); err != nil {
			return nil, err
		}
		roomID := map[string]string{"room_id": p.RoomID, "party_id": p.PartyID, "run_id": p.RunID}[def.RequiredParams[0]]
		if p.RoomID+p.PartyID+p.RunID != roomID {
			return nil, errors.New("unexpected room parameter")
		}
		name, body := "", ""
		if p.RecipientName != "" {
			var err error
			if name, body, err = placelog.ValidateWhisper(p.RecipientName, p.Text); err != nil {
				return nil, err
			}
		}
		return func(ctx context.Context, playerID, actorID string, _ playercontext.Result) (any, error) {
			res, err := h.speech.Invite(ctx, placelog.InviteRequest{
				PlayerID: playerID, ActorID: actorID, Kind: kind, RoomID: roomID, RecipientName: name, Text: body, Format: format,
			})
			if err != nil {
				return nil, err
			}
			if res.Speech != nil {
				return SpeechResult{Text: res.Speech.Text, Private: res.Speech.Private}, nil
			}
			out := InviteCandidates{Message: "招待する相手を選んでください。", Candidates: make([]PlaceMember, 0, len(res.Candidates))}
			for _, m := range res.Candidates {
				out.Candidates = append(out.Candidates, PlaceMember{Kind: "character", Name: m.Name, Color: m.Color, IconURL: m.IconURL, AuraEffect: m.AuraEffect})
			}
			return out, nil
		}, nil
	}}
}
