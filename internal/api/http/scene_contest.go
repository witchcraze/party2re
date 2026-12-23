package http

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/contest"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/validation"
)

type contestEnterRequest struct {
	PhotoID string `json:"photo_id"`
	Title   string `json:"title"`
}

type contestVoteRequest struct {
	EntryID string `json:"entry_id"`
	Comment string `json:"comment"`
}

type contestPhotoRequest struct {
	PhotoID string `json:"photo_id"`
}

type screenshotRequest struct {
	Title string `json:"title"`
}

// ContestSceneData is the round state, the entries open for voting and the
// actor's own photos, newest first (legacy screenshot order).
type ContestSceneData struct {
	Parent string `json:"parent"`
	contest.ContestOverview
	Photos []contest.Photo `json:"photos"`
}

// ContestResult is a contest hall command outcome with the host's reply.
// Warning reports a committed entry whose settlement scheduling failed.
type ContestResult struct {
	commandEcho
	Entry   *contest.ContestEntry `json:"entry,omitempty"`
	Vote    *contest.ContestVote  `json:"vote,omitempty"`
	Message string                `json:"message"`
	Warning string                `json:"warning,omitempty"`
}

// ScreenshotResult is the Gateway place_screenshot outcome.
type ScreenshotResult struct {
	Photo   contest.Photo `json:"photo"`
	Message string        `json:"message"`
}

// contestRefusal carries photo.cgi's refusal line for errors whose text needs request facts.
type contestRefusal struct {
	message string
	err     error
}

func (e contestRefusal) Error() string { return e.err.Error() }
func (e contestRefusal) Unwrap() error { return e.err }

func (h *Handler) photoNumber(ctx context.Context, actor, id string) (int, error) {
	photos, err := h.contest.ListPhotos(ctx, actor)
	if err != nil {
		return 0, err
	}
	i := slices.IndexFunc(photos, func(ph contest.Photo) bool { return ph.ID == id })
	if i < 0 {
		return 0, contest.ErrPhotoNotFound
	}
	return i + 1, nil
}

func (h *Handler) registerContestCommands() {
	service := h.contest
	if service == nil {
		withActionCommand[contestEnterRequest]("contest_enter", nil, nil)(h)
		withActionCommand[contestVoteRequest]("contest_vote", nil, nil)(h)
		withActionCommand[contestPhotoRequest]("contest_photo_delete", nil, nil)(h)
		return
	}
	withEchoCommand("contest_enter", func(ctx context.Context, actor string, p contestEnterRequest) (ContestResult, error) {
		p.PhotoID = strings.TrimSpace(p.PhotoID)
		n, err := h.photoNumber(ctx, actor, p.PhotoID)
		if err != nil {
			return ContestResult{}, err
		}
		entry, err := service.EnterContest(ctx, actor, p.PhotoID, p.Title)
		var warning string
		switch {
		case errors.Is(err, contest.ErrScheduleFailed):
			warning = "entry saved, but settlement scheduling failed"
		case errors.Is(err, contest.ErrInvalidTitle), errors.Is(err, contest.ErrTitleTooLong):
			return ContestResult{}, contestRefusal{entryTitleMessage(err), err}
		case err != nil:
			return ContestResult{}, err
		}
		msg := entryMessage(entry)
		return ContestResult{Entry: &entry, Message: msg, Warning: warning, commandEcho: commandEcho{target: fmt.Sprintf("%d枚目＠だいめい>%s", n, entry.Title), reply: msg}}, nil
	}, contestRejection)(h)
	withEchoCommand("contest_vote", func(ctx context.Context, actor string, p contestVoteRequest) (ContestResult, error) {
		p.EntryID = strings.TrimSpace(p.EntryID)
		// The reply names the entry and round, so read them before voting.
		overview, err := service.GetOverview(ctx)
		if err != nil {
			return ContestResult{}, err
		}
		vote, err := service.Vote(ctx, actor, p.EntryID, p.Comment)
		if errors.Is(err, contest.ErrAlreadyVoted) && overview.ActiveRound != nil {
			return ContestResult{}, contestRefusal{fmt.Sprintf("第%d回フォトコンテストでの一票は受け付け済みです。", overview.ActiveRound.Round), err}
		}
		if err != nil {
			return ContestResult{}, err
		}
		title := p.EntryID
		if i := slices.IndexFunc(overview.ActiveEntries, func(e contest.OpenEntry) bool { return e.ID == p.EntryID }); i >= 0 {
			title = overview.ActiveEntries[i].Title
		}
		return ContestResult{Vote: &vote, Message: "「" + title + "」に一票を入れました。"}, nil
	}, contestRejection)(h)
	withEchoCommand("contest_photo_delete", func(ctx context.Context, actor string, p contestPhotoRequest) (ContestResult, error) {
		p.PhotoID = strings.TrimSpace(p.PhotoID)
		n, err := h.photoNumber(ctx, actor, p.PhotoID)
		if err != nil {
			return ContestResult{}, err
		}
		if err := service.DeletePhoto(ctx, actor, p.PhotoID); err != nil {
			return ContestResult{}, err
		}

		return ContestResult{Message: fmt.Sprintf("アルバムから%d枚目を取り除きましたわ。", n)}, nil
	}, contestRejection)(h)
}

func (h *Handler) registerScreenshot() {
	if h.playerContext == nil || h.placeLog == nil || h.contest == nil {
		return
	}
	if h.actionCommands == nil {
		h.actionCommands = make(map[string]actionCommand)
	}
	def, _ := playercontext.GetAction("place_screenshot")
	h.actionCommands["place_screenshot"] = actionCommand{
		reject: contestRejection,
		prepare: func(raw json.RawMessage) (func(context.Context, string, string, playercontext.Result) (any, error), error) {
			var p screenshotRequest
			if err := decodeActionParams(raw, def.RequiredParams, &p); err != nil {
				return nil, err
			}
			title, err := validation.ValidateLegacyComment(p.Title, maxSpeechLength)
			if err != nil && !errors.Is(err, validation.ErrEmpty) {
				return nil, err
			}
			return func(ctx context.Context, _, actorID string, current playercontext.Result) (any, error) {
				return h.executePlaceScreenshot(ctx, actorID, title, current)
			}, nil
		},
	}
}

// executePlaceScreenshot captures the scene the actor observes now: its title
// unless the actor gives one, members and newest public log rows.
func (h *Handler) executePlaceScreenshot(ctx context.Context, actorID, title string, current playercontext.Result) (any, error) {
	observation, err := h.playerContextResponse(ctx, current, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	scene := observation.Scene
	if scene.Kind == "selection_unavailable" {
		return nil, playercontext.ErrSelectionNotFound
	}
	members := scene.Members
	var readyAt time.Time
	switch data := scene.Data.(type) {
	case ActivitySceneData:
		if run := data.Run; run != nil {
			readyAt = run.ReadyAt
			members, err = h.roomMembers(ctx, run.Actors, run.Boxes...)
		} else if room := data.Casino; room != nil {
			var players []RunActorView
			for _, m := range room.View.Members {
				if !m.IsSpectator {
					players = append(players, RunActorView{ID: m.CharacterID, Name: m.CharacterName})
				}
			}
			members, err = h.roomMembers(ctx, players)
		} else if room := cmp.Or(data.Party, data.PvP, data.GvG); room != nil {
			members, err = h.roomMembers(ctx, room.Actors)
		} else if lobby, ok := waitingRoom(current); ok {
			members, err = h.partyLobbyMembers(ctx, lobby.ID)
		}
	case *SpectateSceneData:
		room := cmp.Or(data.Run, data.Lobby)
		members, err = h.roomMembers(ctx, room.Actors, room.Boxes...)
	}
	if err != nil {
		return nil, err
	}
	capture := contest.ScreenshotCapture{Title: cmp.Or(title, scene.Title), ReadyAt: readyAt, Members: []contest.ScreenshotMember{}, Logs: []contest.ScreenshotLogEntry{}}
	for _, m := range members {
		capture.Members = append(capture.Members, contest.ScreenshotMember(m))
	}
	for _, row := range scene.PlaceLog {
		if row.Private {
			continue
		}
		if len(capture.Logs) == contest.MaxScreenshotLogLines {
			break
		}
		capture.Logs = append(capture.Logs, contest.ScreenshotLogEntry{OccurredAt: row.OccurredAt, SpeakerKind: row.SpeakerKind, Name: row.Name, Color: row.Color, Text: row.Text})
	}
	photo, err := h.contest.CaptureScreenshot(ctx, actorID, capture)
	if err != nil {
		if errors.Is(err, contest.ErrMaxPhotosReached) {
			return nil, contestRefusal{
				message: "アルバムがいっぱいです。フォトコン会場で「＠けす」を使って空きを作ってください。",
				err:     err,
			}
		}
		return nil, err
	}
	return ScreenshotResult{
		Photo:   photo,
		Message: "アルバムにスクリーンショットを保存しました。",
	}, nil
}

// partyLobbyMembers shows a waiting Party lobby's roster as place members.
func (h *Handler) partyLobbyMembers(ctx context.Context, partyID string) ([]PlaceMember, error) {
	if h.parties == nil {
		return nil, errSceneNotConfigured
	}
	d, err := h.parties.GetParty(ctx, partyID)
	if err != nil {
		return nil, err
	}
	actors := make([]RunActorView, 0, len(d.Members))
	for _, m := range d.Members {
		actors = append(actors, RunActorView{ID: m.CharacterID, Name: m.CharacterName})
	}
	return h.roomMembers(ctx, actors)
}

// roomMembers shows a room's actors and unopened boxes as place members. A
// match's team color replaces the character's own.
func (h *Handler) roomMembers(ctx context.Context, actors []RunActorView, boxes ...RunBoxView) ([]PlaceMember, error) {
	var playerIDs []string
	for _, a := range actors {
		if !a.NPC {
			playerIDs = append(playerIDs, a.ID)
		}
	}
	var presentations map[string]character.Presentation
	if len(playerIDs) > 0 {
		var err error
		presentations, err = h.characters.GetPresentations(ctx, playerIDs)
		if err != nil {
			return nil, err
		}
	}
	members := make([]PlaceMember, 0, len(actors)+len(boxes))
	for _, a := range actors {
		m := PlaceMember{Kind: "npc", Name: "@" + strings.TrimPrefix(a.Name, "@"), Color: npcColor}
		if !a.NPC {
			pres, ok := presentations[a.ID]
			if !ok {
				return nil, character.ErrNotFound
			}
			m = PlaceMember{Kind: "character", Name: a.Name, Color: pres.Color, IconURL: pres.AvatarURL, AuraEffect: pres.AuraEffect}
		}
		if strings.HasPrefix(a.TeamID, "#") {
			m.Color = a.TeamID
		}
		members = append(members, m)
	}
	for _, b := range boxes {
		if b.unopened() {
			members = append(members, PlaceMember{Kind: "npc", Name: "@" + strings.TrimPrefix(b.Name, "@"), Color: npcColor})
		}
	}
	return members, nil
}

func entryMessage(e contest.ContestEntry) string {
	return fmt.Sprintf("第%d回フォトコンテストへのご応募、承りました。「%s」ですわね。", e.Round, e.Title)
}

func entryTitleMessage(err error) string {
	switch {
	case errors.Is(err, contest.ErrTitleEmpty):
		return "この一枚に題名をつけてくださる？"
	case errors.Is(err, contest.ErrTitleTooLong):
		return fmt.Sprintf("少し長いですわ。題名は%d文字以内に収めてくださる？", contest.MaxTitleLength)
	case errors.Is(err, contest.ErrTitleHasFullwidthAt):
		return "題名から「＠」を外してくださる？"
	case errors.Is(err, contest.ErrTitleHasForbiddenChars):
		return "題名に「,;\"'&<>@」は使えませんわ。"
	case errors.Is(err, contest.ErrTitleHasWhitespace):
		return "題名の空白を詰めてくださる？"
	default:
		return "その題名は受け付けられませんわ。別の文字でお願いね。"
	}
}

func (h *Handler) contestSceneData(ctx context.Context, r playercontext.Result) (any, error) {
	if h.contest == nil {
		return nil, errSceneNotConfigured
	}
	overview, err := h.contest.GetOverview(ctx)
	if err != nil {
		return nil, err
	}
	photos, err := h.contest.ListPhotos(ctx, r.Snapshot.Character.ID)
	if err != nil {
		return nil, err
	}
	if photos == nil {
		photos = []contest.Photo{}
	}
	return ContestSceneData{Parent: "town", ContestOverview: overview, Photos: photos}, nil
}

func contestRejection(err error) (int, ErrorDetail) {
	var refusal contestRefusal
	var entered contest.AlreadyEnteredError
	switch {
	case errors.As(err, &refusal):
		return http.StatusConflict, ErrorDetail{Code: "CONTEST_REFUSED", Message: refusal.message}
	case errors.As(err, &entered):
		return http.StatusConflict, ErrorDetail{Code: "CONTEST_ALREADY_ENTERED", Message: "「" + entered.Title + "」で応募を受け付けました。追加の応募はできません。"}
	case errors.Is(err, contest.ErrDuplicateTitle):
		return http.StatusConflict, ErrorDetail{Code: "CONTEST_DUPLICATE_TITLE", Message: "その題名はほかの応募作品に使われています。別の題名を選んでください。"}
	case errors.Is(err, contest.ErrConsecutiveEntryDisallowed):
		return http.StatusConflict, ErrorDetail{Code: "CONTEST_CONSECUTIVE_ENTRY", Message: "今回の出品者は続けて応募できません。\n次の回が始まってから応募してください。"}
	case errors.Is(err, contest.ErrPhotoNotFound), errors.Is(err, contest.ErrForbidden):
		return http.StatusBadRequest, ErrorDetail{Code: "CONTEST_PHOTO_NOT_FOUND", Message: "Choose one of your observed photos."}
	case errors.Is(err, contest.ErrEntryNotFound):
		return http.StatusBadRequest, ErrorDetail{Code: "CONTEST_ENTRY_NOT_FOUND", Message: "Choose one of the observed entries."}
	case errors.Is(err, contest.ErrContestNotActive):
		return http.StatusConflict, ErrorDetail{Code: "CONTEST_NOT_ACTIVE", Message: "No contest is open for voting."}
	case errors.Is(err, contest.ErrCommentTooLong):
		return http.StatusBadRequest, ErrorDetail{Code: "CONTEST_COMMENT_TOO_LONG", Message: "The comment is too long."}
	case errors.Is(err, contest.ErrCharacterNotFound):
		return http.StatusNotFound, ErrorDetail{Code: "CHARACTER_NOT_FOUND", Message: "Character not found."}
	case errors.Is(err, contest.ErrScreenshotCooldown), errors.Is(err, runhost.ErrCooldown):
		return runRejection(runhost.ErrCooldown)
	case errors.Is(err, casino.ErrRoomNotFound), errors.Is(err, casino.ErrRoomViewForbidden), errors.Is(err, party.ErrNotFound),
		errors.Is(err, playercontext.ErrSelectionNotFound), errors.Is(err, playercontext.ErrSceneAccessDenied):
		return http.StatusConflict, ErrorDetail{Code: "ACTION_UNAVAILABLE", Message: "Action is currently unavailable."}
	default:
		return 0, ErrorDetail{}
	}
}

// photo.cgi @words; {name} is the actor ($m).
var contestFacility = facility{
	title: "フォトコン会場", commands: []string{"contest_enter", "contest_vote", "contest_photo_delete"},
	read: (*Handler).contestSceneData, placeLog: true,
	npc: &npcProfile{name: "@ワコール", words: []string{
		"主催のワコールですわ。今日はどんな一枚を見せてくださる？",
		"{name}さん、応募する一枚をアルバムから選んでくださる？　いらない写真はここで消せますわ。",
		"上位に入った方には賞金のほかに、賞品もご用意していますの。",
		"あなたが票を入れた作品が優勝したら、小さなメダルを差し上げますわ。",
		"題名ひとつで写真の見え方も変わりますの。コメントにもぜひ心を込めてくださる？",
		"撮りためたスクリーンショットを見返してみて。残すのも消すのも、あなた次第ですわ。",
		"いつもと違う衣装で写ってみてはいかが？　同じ場所でも、ぐっと絵になりますわ。",
		fmt.Sprintf("アルバムは%d枚でいっぱいですの。次を撮る前に「＠けす」で空きを作ってくださる？", contest.MaxPhotosPerCharacter),
	}},
}
