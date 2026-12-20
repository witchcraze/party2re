package http

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/timer"
)

const gameTitle = "＠パーティーII"

// ShareOwner is what both anonymous share cards may show about their character.
type ShareOwner struct {
	CharacterID, Name, LoginMessage string
	Online                          bool
	// LastSavedAt is zero when no gameplay save is known.
	LastSavedAt time.Time
}

// CharacterCard is the complete set of facts the character card may show.
type CharacterCard struct {
	ShareOwner
	Gender                              corecharacter.Gender
	JobID, IconURL                      string
	Weapon, Armor, Item                 string
	Level, Attack, Defense, Agility, SP int
	MaxHP, MaxMP, Experience, Money     int
}

// HomeCard is the complete set of facts the Home card may show.
type HomeCard struct {
	ShareOwner
	// Phrase is empty when none is taught.
	Phrase  string
	Members []HomeCardMember
}

// HomeCardMember is one local member; a resident has no color of its own.
type HomeCardMember struct{ Name, Color, IconURL string }

// ShareCardReader returns corecharacter.ErrNotFound for missing and banned identities alike.
type ShareCardReader interface {
	CharacterCard(ctx context.Context, characterID string) (CharacterCard, error)
	HomeCard(ctx context.Context, characterID string) (HomeCard, error)
}

// WithShareCards serves the public share pages under the given public HTTPS base URL.
func WithShareCards(cards ShareCardReader, publicBaseURL string) Option {
	return func(h *Handler) {
		h.shareCards, h.publicBaseURL = cards, publicBaseURL
	}
}

//go:embed share_preview.png
var sharePreviewPNG []byte

const (
	sharePreviewPath = "/share/preview.png"
	// sharePlaceholder is sharePreviewPath relative to a card, under any public base path.
	sharePlaceholder = "../preview.png"
)

const shareStyle = `body{margin:0;background:#000;color:#fff;font:12px sans-serif}
main{display:inline-grid;grid-template-columns:auto auto;gap:4px;padding:4px}
section,table{border:1px solid #fff;padding:4px;margin:0 0 4px}
section{text-align:center}
.equipment{text-align:left}
img{width:64px;height:64px;object-fit:contain}
th{text-align:left;font-weight:normal}
td{text-align:right}
.online{color:#ff0}
.message{grid-column:1/-1;overflow-wrap:anywhere}
a{color:#6cf}
.home{display:block;max-width:300px}
.home h1,.home p{font:inherit;margin:4px 0}
.roster{display:flex;gap:4px;min-height:80px;align-items:flex-end;background:#333}
.roster div{text-align:center}
.roster img{display:block;margin:auto}`

const shareHead = `<!DOCTYPE html>
<html lang="ja"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<style>` + shareStyle + `</style>
`

const shareMeta = `<title>{{.Heading}} | {{.Title}}</title>
<link rel="canonical" href="{{.URL}}">
<meta name="description" content="{{.Summary}}">
<meta property="og:type" content="website">
<meta property="og:site_name" content="{{.Title}}">
<meta property="og:title" content="{{.Heading}} | {{.Title}}">
<meta property="og:description" content="{{.Summary}}">
<meta property="og:url" content="{{.URL}}">
<meta property="og:image" content="{{.ImageURL}}">
<meta name="twitter:card" content="summary">
</head><body>
`

var characterCardTemplate = template.Must(template.New("character").Parse(shareHead + shareMeta + `<main data-character-id="{{.CharacterID}}">
<div><section>{{.Name}}<br>Lv.{{.Level}} {{.GenderLabel}}<br><span data-job-id="{{.JobID}}">{{.JobName}}</span><br>
<a href="{{.URL}}" target="_blank" rel="noopener"><img src="{{.Icon}}" alt="{{.Name}}" referrerpolicy="no-referrer"></a></section>
<section class="equipment">E: {{or .Weapon "なし"}}<br>E: {{or .Armor "なし"}}<br>E: {{or .Item "なし"}}</section>
<section>{{if .Online}}<b class="online">ログイン中</b>{{else}}最終更新日<br>{{.LastSaved}}{{end}}</section></div>
<table>
<tr><th scope="row">攻撃力</th><td>{{.Attack}}</td></tr>
<tr><th scope="row">守備力</th><td>{{.Defense}}</td></tr>
<tr><th scope="row">素早さ</th><td>{{.Agility}}</td></tr>
<tr><th scope="row">ＳＰ</th><td>{{.SP}}</td></tr>
<tr><th scope="row">ＨＰ</th><td>{{.MaxHP}}</td></tr>
<tr><th scope="row">ＭＰ</th><td>{{.MaxMP}}</td></tr>
<tr><th scope="row">経験値</th><td>{{.Experience}}</td></tr>
<tr><th scope="row">ゴールド</th><td>{{.Money}}</td></tr>
</table>
<a class="message" href="{{.URL}}" target="_blank" rel="noopener">{{or .LoginMessage .Title}}</a>
</main></body></html>
`))

var homeCardTemplate = template.Must(template.New("home").Parse(shareHead + shareMeta + `<main class="home" data-character-id="{{.CharacterID}}">
<h1>【{{.Heading}}】</h1>
<div class="roster">{{range .Members}}<div><font color="{{.Color}}">{{.Name}}</font><img src="{{.IconURL}}" alt="" referrerpolicy="no-referrer"></div>{{end}}</div>
{{if .Phrase}}<p>{{.Phrase}}</p>
{{end}}<p>{{if .Online}}<b class="online">ログイン中</b>{{else}}最終更新日: {{.LastSaved}}{{end}}</p>
<a class="message" href="{{.URL}}" target="_blank" rel="noopener">{{or .LoginMessage .Title}}</a>
</main></body></html>
`))

const (
	shareNotFoundPage = shareHead + `<title>` + gameTitle + `</title></head><body><p>プレイヤーデータが見つかりません</p></body></html>
`
	shareErrorPage = shareHead + `<title>` + gameTitle + `</title></head><body><p>カードを表示できません</p></body></html>
`
)

// shareCSPFormat lets any site frame a script-free page; links open outside the sandbox.
var shareCSPFormat = func() string {
	style := sha256.Sum256([]byte(shareStyle))
	return "default-src 'none'; img-src %s https://i.imgur.com; style-src 'sha256-" + base64.StdEncoding.EncodeToString(style[:]) +
		"'; base-uri 'none'; form-action 'none'; frame-ancestors *; sandbox allow-popups allow-popups-to-escape-sandbox"
}()

func (h *Handler) handleShareCharacter(w http.ResponseWriter, r *http.Request) {
	h.serveSharePage(w, r, h.characterCardPage)
}

func (h *Handler) handleShareHome(w http.ResponseWriter, r *http.Request) {
	h.serveSharePage(w, r, h.homeCardPage)
}

func (h *Handler) serveSharePage(w http.ResponseWriter, r *http.Request, render func(context.Context, string) ([]byte, error)) {
	if h.shareCards == nil || h.publicBaseURL == "" {
		writeError(w, http.StatusNotImplemented, errors.New("share pages are not configured"))
		return
	}
	w.Header().Set("Content-Security-Policy", fmt.Sprintf(shareCSPFormat, h.publicBaseURL+sharePreviewPath))
	page, err := render(r.Context(), r.PathValue("id"))
	switch {
	case errors.Is(err, corecharacter.ErrNotFound):
		writeSharePage(w, http.StatusNotFound, []byte(shareNotFoundPage))
	case err != nil:
		recordFailure(w, http.StatusInternalServerError, err, "")
		writeSharePage(w, http.StatusInternalServerError, []byte(shareErrorPage))
	default:
		writeSharePage(w, http.StatusOK, page)
	}
}

// shareView is the page frame both cards share.
type shareView struct{ Title, Heading, Summary, URL, ImageURL, LastSaved string }

func (h *Handler) shareView(owner ShareOwner, path, heading, summary string) shareView {
	saved := "不明"
	if !owner.LastSavedAt.IsZero() {
		saved = owner.LastSavedAt.In(timer.JST).Format("1/2 15:04")
	}
	return shareView{Title: gameTitle, Heading: heading, Summary: summary,
		URL: h.publicBaseURL + path + url.PathEscape(owner.CharacterID), ImageURL: h.publicBaseURL + sharePreviewPath, LastSaved: saved}
}

func (h *Handler) characterCardPage(ctx context.Context, characterID string) ([]byte, error) {
	card, err := h.shareCards.CharacterCard(ctx, characterID)
	if err != nil {
		return nil, err
	}
	view := struct {
		shareView
		CharacterCard
		Icon, GenderLabel, JobName string
	}{
		shareView:     h.shareView(card.ShareOwner, "/share/characters/", card.Name, card.Name+"のキャラクターカード"),
		CharacterCard: card, Icon: cmp.Or(card.IconURL, sharePlaceholder),
		GenderLabel: genderLabels[card.Gender], JobName: h.jobName(card.JobID),
	}
	if view.GenderLabel == "" || view.JobName == "" {
		return nil, fmt.Errorf("share card has unresolved gender %q or job %q", card.Gender, card.JobID)
	}
	return renderSharePage(characterCardTemplate, view)
}

func (h *Handler) homeCardPage(ctx context.Context, characterID string) ([]byte, error) {
	card, err := h.shareCards.HomeCard(ctx, characterID)
	if err != nil {
		return nil, err
	}
	for i, m := range card.Members {
		card.Members[i].Color, card.Members[i].IconURL = cmp.Or(m.Color, npcColor), cmp.Or(m.IconURL, sharePlaceholder)
	}
	heading := card.Name + "の家"
	return renderSharePage(homeCardTemplate, struct {
		shareView
		HomeCard
	}{h.shareView(card.ShareOwner, "/share/homes/", heading, heading+"のカード"), card})
}

func renderSharePage(page *template.Template, view any) ([]byte, error) {
	var out bytes.Buffer
	if err := page.Execute(&out, view); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// writeSharePage replaces the API's frame denial for this response only.
func writeSharePage(w http.ResponseWriter, status int, page []byte) {
	w.Header().Del("X-Frame-Options")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(page)
}

func (h *Handler) handleSharePreview(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(sharePreviewPNG)
}
