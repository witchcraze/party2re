package http

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/witchcraze/party2re/internal/theme"
)

type keptThemes struct {
	kept map[string]string
	err  error
}

func (k keptThemes) Theme(_ context.Context, id string) (string, error) { return k.kept[id], k.err }
func (k keptThemes) SetTheme(_ context.Context, id, theme string) error {
	k.kept[id] = theme
	return k.err
}

var offeredThemes = theme.NewService([]theme.Choice{{ID: "day", Name: "昼"}, {ID: "night", Name: "夜"}}, true, keptThemes{kept: map[string]string{}})

func TestHomeThemeIsChosenAtHomeForOnesOwnScreen(t *testing.T) {
	kept := map[string]string{"other": "night"}
	packs := []theme.Choice{{ID: "day", Name: "昼のひまわり"}, {ID: "night", Name: "夕暮れのランタン"}}
	log := &fakePlaceLog{}
	_, _, router := homeSceneRouter(t, WithThemes(theme.NewService(packs, true, keptThemes{kept: kept})), WithPlaceLog(log))

	status, response := navigationGET(t, router)
	want := []HomeTheme{{"@default", "おまかせ"}, {"@hours", "時間帯にあわせる"}, {"day", "昼のひまわり"}, {"night", "夕暮れのランタン"}}
	if data := decodeSceneData[HomeSceneData](t, response); status != 200 || !slices.Equal(data.Themes, want) || !hasHomeAction(response, "home_theme") || response.Theme != "" {
		t.Fatalf("own home: %d %+v theme %q", status, data.Themes, response.Theme)
	}
	choose := func(id string) (int, map[string]string) {
		t.Helper()
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"home_theme","params":{"theme":"`+id+`"}}`, nil)
		out := map[string]string{}
		for k, v := range raw {
			out[k] = string(v)
		}
		return status, out
	}
	if status, raw := choose("night"); status != 200 || raw["result"] != `{"id":"night","name":"夕暮れのランタン"}` || !strings.Contains(raw["context"], `"theme":"night"`) || kept["hero"] != "night" {
		t.Fatalf("choose: %d %v, kept %v", status, raw, kept)
	}
	if len(log.rows) != 0 {
		t.Errorf("others were told: %+v", log.rows)
	}
	// An unknown one is refused with the names an agent can choose from, and nothing changes.
	if status, raw := choose("dawn"); status != 400 || !strings.Contains(raw["error"], "HOME_THEME_UNKNOWN") || !strings.Contains(raw["error"], "夕暮れのランタン") || kept["hero"] != "night" {
		t.Errorf("unknown theme: %d %v", status, raw)
	}
	if status, _ := choose("@default"); status != 200 {
		t.Errorf("back to the default: %d", status)
	}
	if _, response := navigationGET(t, router); response.Theme != "" {
		t.Errorf("the default is named: %q", response.Theme)
	}

	// In someone else's home it is not offered, refused, and what the owner wears stays theirs.
	if status, raw := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"scene_home","params":{"owner_name":"Other"}}`, nil); status != 200 {
		t.Fatalf("visit: %d %s", status, raw)
	}
	_, response = navigationGET(t, router)
	if data := decodeSceneData[HomeSceneData](t, response); len(data.Themes) != 0 || hasHomeAction(response, "home_theme") || response.Theme != "" {
		t.Errorf("a visitor sees themes %+v and wears %q", data.Themes, response.Theme)
	}
	if status, _ := choose("day"); status == 200 || kept["hero"] != "@default" || kept["other"] != "night" {
		t.Errorf("a visitor chose: %d %v", status, kept)
	}
}

func TestHomeThemeNeedsAChoice(t *testing.T) {
	_, _, router := homeSceneRouter(t, WithThemes(theme.NewService([]theme.Choice{{ID: "day"}}, false, nil)))
	if _, response := navigationGET(t, router); hasHomeAction(response, "home_theme") {
		t.Error("one pack leaves nothing to choose, yet the command is offered")
	}
	_, _, router = homeSceneRouter(t, WithThemes(theme.NewService([]theme.Choice{{ID: "day"}, {ID: "night"}}, false, keptThemes{err: errors.New("store down")})))
	if status, _ := navigationGET(t, router); status != 500 {
		t.Errorf("an unread theme = %d, want 500 instead of a default", status)
	}
}
