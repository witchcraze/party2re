package http

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	corejob "github.com/witchcraze/party2re/internal/core/job"
	"github.com/witchcraze/party2re/internal/logging"
)

type fakeCards struct {
	card character.CharacterCard
	home character.HomeCard
	err  error
}

func (f fakeCards) HomeCard(context.Context, string) (character.HomeCard, error) {
	return f.home, f.err
}

func (f fakeCards) CharacterCard(context.Context, string) (character.CharacterCard, error) {
	return f.card, f.err
}

type shareJobs struct{ JobService }

func (shareJobs) ListDefinitions() []corejob.Definition {
	return []corejob.Definition{{ID: "warrior", Name: "戦士"}}
}

func shareOwner() character.ShareOwner {
	return character.ShareOwner{CharacterID: "hero-1", Name: "ゆうしゃ", LastSavedAt: time.Date(2026, 1, 2, 15, 4, 0, 0, time.UTC)}
}

func shareCard() character.CharacterCard {
	return character.CharacterCard{ShareOwner: shareOwner(), Gender: "m", JobID: "warrior", Level: 5,
		Weapon: "銅の剣", Attack: 11, Defense: 12, Agility: 13, SP: 14, MaxHP: 15, MaxMP: 16, Experience: 1717, Money: 1818}
}

func getShare(t *testing.T, cards ShareCardReader, base, path string) *httptest.ResponseRecorder {
	t.Helper()
	h := &Handler{jobs: shareJobs{}, maintenance: idleMaintenance{}, logger: logging.Nop()}
	WithShareCards(cards, base)(h)
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Host = "attacker.example"
	w := httptest.NewRecorder()
	h.Router().ServeHTTP(w, r)
	return w
}

const shareBase = "https://game.example"

func TestCharacterShareCard(t *testing.T) {
	t.Parallel()
	w := getShare(t, fakeCards{card: shareCard()}, shareBase, "/share/characters/hero-1?url=https://attacker.example")
	body := w.Body.String()
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "text/html; charset=utf-8" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	for _, want := range []string{
		`<link rel="canonical" href="https://game.example/share/characters/hero-1">`,
		`<meta property="og:title" content="ゆうしゃ | ＠パーティーII">`,
		`<meta property="og:url" content="https://game.example/share/characters/hero-1">`,
		`<meta property="og:image" content="https://game.example/share/preview.png">`,
		`<meta name="twitter:card" content="summary">`,
		`<a href="https://game.example/?referrer=hero-1" target="_blank" rel="noopener"><img src="../preview.png"`,
		`Lv.5 男`, `data-job-id="warrior">戦士<`, `E: 銅の剣<br>E: なし<br>E: なし`,
		`<td>11</td>`, `<td>12</td>`, `<td>13</td>`, `<td>14</td>`, `<td>15</td>`, `<td>16</td>`, `<td>1717</td>`, `<td>1818</td>`,
		`最終更新日<br>1/3 00:04`, `<a class="message" href="https://game.example/?referrer=hero-1" target="_blank" rel="noopener">＠パーティーII</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if _, mainBody, _ := strings.Cut(body, "<body>"); strings.Contains(mainBody, "https://game.example/share/characters/hero-1") {
		t.Errorf("character card body self-links to share URL: %s", mainBody)
	}
	if strings.Contains(body, "attacker.example") || strings.Contains(body, "<script") {
		t.Errorf("request or script reached the page: %s", body)
	}

	// The style hash must cover exactly the served style, or browsers drop it.
	_, rest, _ := strings.Cut(body, "<style>")
	style, _, _ := strings.Cut(rest, "</style>")
	sum := sha256.Sum256([]byte(style))
	csp := w.Header().Get("Content-Security-Policy")
	for _, want := range []string{"'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'", "default-src 'none'", "frame-ancestors *", "sandbox allow-popups allow-popups-to-escape-sandbox"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP %q lacks %q", csp, want)
		}
	}
	if !strings.Contains(csp, "img-src https://game.example/share/preview.png https://i.imgur.com;") ||
		strings.Contains(csp, "allow-scripts") || strings.Contains(csp, "allow-same-origin") || w.Header().Get("X-Frame-Options") != "" {
		t.Errorf("framing headers: %v", w.Header())
	}
	other := getShare(t, fakeCards{card: shareCard()}, shareBase, "/health")
	if other.Header().Get("X-Frame-Options") != "DENY" || other.Header().Get("Content-Security-Policy") != "default-src 'none'" {
		t.Errorf("API route lost its protection: %v", other.Header())
	}
	if image := getShare(t, nil, "", "/share/preview.png"); image.Code != http.StatusOK || http.DetectContentType(image.Body.Bytes()) != "image/png" {
		t.Errorf("preview: %d", image.Code)
	}
}

func TestCharacterShareCardStates(t *testing.T) {
	t.Parallel()
	online := shareCard()
	online.Online, online.LoginMessage = true, `"><script>alert('1')</script>&amp;`
	online.Name, online.IconURL = `<b onload=x>`, "https://i.imgur.com/abcde.gif"
	body := getShare(t, fakeCards{card: online}, shareBase, "/share/characters/hero-1").Body.String()
	if !strings.Contains(body, "ログイン中") || strings.Contains(body, "最終更新日") || !strings.Contains(body, `src="https://i.imgur.com/abcde.gif"`) {
		t.Errorf("online card: %s", body)
	}
	if strings.Contains(body, "<script") || strings.Contains(body, "<b onload") || !strings.Contains(body, "&#34;&gt;&lt;script&gt;alert(&#39;1&#39;)&lt;/script&gt;&amp;amp;") {
		t.Errorf("stored markup is not escaped exactly once: %s", body)
	}
	head, _, _ := strings.Cut(body, "</head>")
	if strings.Contains(head, "alert") || strings.Contains(head, "ログイン") {
		t.Errorf("metadata holds transient facts: %s", head)
	}

	unknown := shareCard()
	unknown.LastSavedAt = time.Time{}
	if body := getShare(t, fakeCards{card: unknown}, shareBase, "/share/characters/hero-1").Body.String(); !strings.Contains(body, "最終更新日<br>不明") {
		t.Errorf("unknown save: %s", body)
	}

	unresolved := shareCard()
	unresolved.JobID = "secret-job"
	for name, tc := range map[string]struct {
		cards  ShareCardReader
		base   string
		status int
	}{
		"missing":        {fakeCards{err: corecharacter.ErrNotFound}, shareBase, http.StatusNotFound},
		"store failure":  {fakeCards{card: shareCard(), err: errors.New("secret dsn")}, shareBase, http.StatusInternalServerError},
		"unresolved job": {fakeCards{card: unresolved}, shareBase, http.StatusInternalServerError},
		"no base URL":    {fakeCards{card: shareCard()}, "", http.StatusNotFound},
	} {
		w := getShare(t, tc.cards, tc.base, "/share/characters/hero-1")
		if w.Code != tc.status {
			t.Errorf("%s: %d", name, w.Code)
		}
		if tc.base == "" {
			if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "img-src 'none';") || strings.Contains(csp, sharePreviewPath) {
				t.Errorf("%s CSP: %q", name, csp)
			}
		}
		for _, leak := range []string{"hero-1", "ゆうしゃ", "secret", "ログイン", "最終更新日"} {
			if strings.Contains(w.Body.String(), leak) {
				t.Errorf("%s leaks %q", name, leak)
			}
		}
	}
}

func TestHomeShareCard(t *testing.T) {
	t.Parallel()
	card := character.HomeCard{ShareOwner: shareOwner(), Phrase: `<i>やあ</i>`, Members: []character.HomeCardMember{
		{Name: "スラ"}, {Name: `"><script>x</script>`, Color: "#12abEF", IconURL: "https://i.imgur.com/abcde.gif"},
	}}
	w := getShare(t, fakeCards{home: card}, "https://game.example:8443/api", "/share/homes/hero-1")
	body := w.Body.String()
	csp := w.Header().Get("Content-Security-Policy")
	if w.Code != http.StatusOK || !strings.Contains(csp, "img-src https://game.example:8443/api/share/preview.png https://i.imgur.com;") ||
		w.Header().Get("X-Frame-Options") != "" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	for _, want := range []string{
		`<link rel="canonical" href="https://game.example:8443/api/share/homes/hero-1">`,
		`<meta property="og:url" content="https://game.example:8443/api/share/homes/hero-1">`,
		`<meta property="og:title" content="ゆうしゃの家 | ＠パーティーII">`,
		`<h1>【ゆうしゃの家】</h1>`,
		`<font color="` + npcColor + `">スラ</font><img src="../preview.png"`,
		`<font color="#12abEF">&#34;&gt;&lt;script&gt;x&lt;/script&gt;</font><img src="https://i.imgur.com/abcde.gif"`,
		`<p>&lt;i&gt;やあ&lt;/i&gt;</p>`, `最終更新日: 1/3 00:04`,
		`<a class="message" href="https://game.example:8443/api/?referrer=hero-1" target="_blank" rel="noopener">＠パーティーII</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s in %s", want, body)
		}
	}
	if _, mainBody, _ := strings.Cut(body, "<body>"); strings.Contains(mainBody, "https://game.example:8443/api/share/homes/hero-1") {
		t.Errorf("home card body self-links to share URL: %s", mainBody)
	}
	if head, _, _ := strings.Cut(body, "</head>"); strings.Contains(head, "スラ") || strings.Contains(head, "やあ") {
		t.Errorf("metadata holds transient facts: %s", head)
	}

	empty := getShare(t, fakeCards{home: character.HomeCard{ShareOwner: shareOwner()}}, shareBase, "/share/homes/hero-1").Body.String()
	if !strings.Contains(empty, `<div class="roster"></div>`+"\n<p>最終更新日") {
		t.Errorf("empty home: %s", empty)
	}
	missing := fakeCards{err: corecharacter.ErrNotFound}
	if got, want := getShare(t, missing, shareBase, "/share/homes/x"), getShare(t, missing, shareBase, "/share/characters/x"); got.Code != http.StatusNotFound || got.Body.String() != want.Body.String() {
		t.Errorf("missing home: %d %s", got.Code, got.Body)
	}
	if got := getShare(t, fakeCards{err: errors.New("secret dsn")}, shareBase, "/share/homes/hero-1"); got.Code != http.StatusInternalServerError || strings.Contains(got.Body.String(), "secret") {
		t.Errorf("failed home: %d %s", got.Code, got.Body)
	}
	if disabled := getShare(t, fakeCards{home: card}, "", "/share/homes/hero-1"); disabled.Code != http.StatusNotFound ||
		!strings.Contains(disabled.Header().Get("Content-Security-Policy"), "img-src 'none';") ||
		strings.Contains(disabled.Header().Get("Content-Security-Policy"), sharePreviewPath) {
		t.Errorf("disabled home: %d %v", disabled.Code, disabled.Header())
	}
}
