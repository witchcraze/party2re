package http

import (
	"bytes"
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

// CharacterCard is the complete set of facts an anonymous share card may show.
type CharacterCard struct {
	CharacterID, Name, Gender, JobID    string
	Weapon, Armor, Item                 string
	IconURL, LoginMessage               string
	Level, Attack, Defense, Agility, SP int
	MaxHP, MaxMP, Experience, Money     int
	Online                              bool
	// LastSavedAt is zero when no gameplay save is known.
	LastSavedAt time.Time
}

// CharacterCardReader returns corecharacter.ErrNotFound for missing and banned identities alike.
type CharacterCardReader interface {
	CharacterCard(ctx context.Context, characterID string) (CharacterCard, error)
}

// WithCharacterCards serves the public share pages under the given public HTTPS base URL.
func WithCharacterCards(cards CharacterCardReader, publicBaseURL string) Option {
	return func(h *Handler) {
		h.characterCards, h.publicBaseURL = cards, publicBaseURL
	}
}

//go:embed share_preview.png
var sharePreviewPNG []byte

const sharePreviewPath = "/share/preview.png"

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
a{color:#6cf}`

const shareHead = `<!DOCTYPE html>
<html lang="ja"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<style>` + shareStyle + `</style>
`

var characterCardTemplate = template.Must(template.New("card").Parse(shareHead + `<title>{{.Name}} | {{.Title}}</title>
<link rel="canonical" href="{{.URL}}">
<meta name="description" content="{{.Name}}のキャラクターカード">
<meta property="og:type" content="website">
<meta property="og:site_name" content="{{.Title}}">
<meta property="og:title" content="{{.Name}} | {{.Title}}">
<meta property="og:description" content="{{.Name}}のキャラクターカード">
<meta property="og:url" content="{{.URL}}">
<meta property="og:image" content="{{.ImageURL}}">
<meta name="twitter:card" content="summary">
</head><body><main data-character-id="{{.CharacterID}}">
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

const (
	shareNotFoundPage = shareHead + `<title>` + gameTitle + `</title></head><body><p>プレイヤーデータが見つかりません</p></body></html>
`
	shareErrorPage = shareHead + `<title>` + gameTitle + `</title></head><body><p>カードを表示できません</p></body></html>
`
)

// shareCSP lets any site frame a script-free page; links open outside the sandbox.
var shareCSP = func() string {
	style := sha256.Sum256([]byte(shareStyle))
	return "default-src 'none'; img-src 'self' https://i.imgur.com; style-src 'sha256-" + base64.StdEncoding.EncodeToString(style[:]) +
		"'; base-uri 'none'; form-action 'none'; frame-ancestors *; sandbox allow-popups allow-popups-to-escape-sandbox"
}()

func (h *Handler) handleShareCharacter(w http.ResponseWriter, r *http.Request) {
	if h.characterCards == nil || h.publicBaseURL == "" {
		writeError(w, http.StatusNotImplemented, errors.New("share pages are not configured"))
		return
	}
	page, err := h.characterCardPage(r.Context(), r.PathValue("id"))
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

func (h *Handler) characterCardPage(ctx context.Context, characterID string) ([]byte, error) {
	card, err := h.characterCards.CharacterCard(ctx, characterID)
	if err != nil {
		return nil, err
	}
	view := struct {
		CharacterCard
		Title, URL, ImageURL, Icon, GenderLabel, JobName, LastSaved string
	}{
		CharacterCard: card, Title: gameTitle,
		URL:      h.publicBaseURL + "/share/characters/" + url.PathEscape(card.CharacterID),
		ImageURL: h.publicBaseURL + sharePreviewPath,
		Icon:     card.IconURL, GenderLabel: genderLabels[card.Gender], JobName: h.jobName(card.JobID),
		LastSaved: "不明",
	}
	if view.GenderLabel == "" || view.JobName == "" {
		return nil, fmt.Errorf("share card has unresolved gender %q or job %q", card.Gender, card.JobID)
	}
	if view.Icon == "" {
		view.Icon = "../preview.png" // resolves under any public base path
	}
	if !card.LastSavedAt.IsZero() {
		view.LastSaved = card.LastSavedAt.In(timer.JST).Format("1/2 15:04")
	}
	var page bytes.Buffer
	if err := characterCardTemplate.Execute(&page, view); err != nil {
		return nil, err
	}
	return page.Bytes(), nil
}

// writeSharePage replaces the API's frame denial for this response only.
func writeSharePage(w http.ResponseWriter, status int, page []byte) {
	w.Header().Del("X-Frame-Options")
	w.Header().Set("Content-Security-Policy", shareCSP)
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
