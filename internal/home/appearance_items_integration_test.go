package home_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/home"
)

var errInjectedWallpaper = errors.New("injected wallpaper failure")

type failingWallpaperRepo struct{ home.Repository }

func (failingWallpaperRepo) UpdateHomeWallpaper(context.Context, string, string) error {
	return errInjectedWallpaper
}

// failingConsume loses the item only after its effect was saved.
type failingConsume struct{ depot.Manager }

func (failingConsume) ConsumeOne(context.Context, string, string) error { return errInjectedWallpaper }

// Backgrounds of legacy items 231–236 and 245 (_data.cgi:1940–2010).
var wallpapers = map[string]string{
	"item-231": "bg_cosmic", "item-232": "bg_antlion", "item-233": "bg_burn", "item-234": "bg_grave",
	"item-235": "bg_library", "item-236": "bg_fortress", "item-245": "bg_snow",
}

func (f bagFixture) home(t *testing.T) home.CharacterHome {
	t.Helper()
	h, err := f.homes.GetHome(context.Background(), f.charID)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestWallpaperItem_Integration(t *testing.T) {
	t.Parallel()
	for def, background := range wallpapers {
		for _, source := range []string{"inventory", "depot"} {
			t.Run(def+"/"+source, func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				// Neither gold, a town house nor room in the Depot is asked for.
				f := newBagFixture(t, "Wall", def, source, 1)
				res, err := f.newSvc(nil, 0).UseHomeItem(ctx, f.charID, f.bagID)
				if err != nil {
					t.Fatal(err)
				}
				if _, left := f.state(t); !res.Consumed || res.Outcome.Effect != home.HomeItemEffectWallpaper || left != 0 || f.home(t).BgImg != background {
					t.Fatalf("consumed=%v outcome=%+v left=%d home=%+v, want %s", res.Consumed, res.Outcome, left, f.home(t), background)
				}
			})
		}
	}
}

func TestWallpaperItem_Integration_KeepsTheHouseAndIsSpentOnTheSameWallpaper(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newBagFixture(t, "WallKeep", "item-231", "depot", -1)
	expires := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	if err := f.homes.SaveHome(ctx, home.CharacterHome{CharacterID: f.charID, TownID: "town1", HouseStyle: "003", ExpiresAt: &expires, BgImg: "bg_cosmic"}); err != nil {
		t.Fatal(err)
	}
	want := f.home(t)
	if _, err := f.newSvc(nil, 0).UseHomeItem(ctx, f.charID, f.bagID); err != nil {
		t.Fatal(err)
	}
	got := f.home(t)
	want.UpdatedAt = got.UpdatedAt
	if _, left := f.state(t); left != 0 || !reflect.DeepEqual(got, want) {
		t.Fatalf("left=%d home=%+v, want %+v", left, got, want)
	}
}

func TestWallpaperItem_Integration_FailureKeepsTheItemAndTheBackground(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tt := range []struct {
		name, source string
		svc          func(bagFixture) *home.Service
	}{
		{"held, background not saved", "inventory", func(f bagFixture) *home.Service { return f.newSvcOver(failingWallpaperRepo{f.homes}, nil, 0) }},
		{"stored, background not saved", "depot", func(f bagFixture) *home.Service { return f.newSvcOver(failingWallpaperRepo{f.homes}, nil, 0) }},
		{"stored, item not spent", "depot", func(f bagFixture) *home.Service {
			return f.newSvc(failingConsume{depot.Manager{Repository: f.depotRepo}}, 0)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newBagFixture(t, "WallFail", "item-245", tt.source, -1)
			if err := f.homes.UpdateHomeWallpaper(ctx, f.charID, "bg_farm"); err != nil {
				t.Fatal(err)
			}
			if _, err := tt.svc(f).UseHomeItem(ctx, f.charID, f.bagID); !errors.Is(err, errInjectedWallpaper) {
				t.Fatalf("err = %v, want the injected failure", err)
			}
			if _, left := f.state(t); left != 1 || f.home(t).BgImg != "bg_farm" {
				t.Fatalf("left=%d background=%s, want the item and bg_farm", left, f.home(t).BgImg)
			}
		})
	}
}

// Drawn appearances spend one item from either source, whatever room the Depot has.
func TestDrawnAppearanceItem_Integration(t *testing.T) {
	t.Parallel()
	for def, want := range map[string]string{"item-043": "mon_108", "item-141": "chr_098"} { // the highest number
		for _, source := range []string{"inventory", "depot"} {
			t.Run(def+"/"+source, func(t *testing.T) {
				f := newBagFixture(t, "Looks", def, source, 1)
				worn := &wornLooks{}
				svc := f.newSvc(nil, 1000)
				svc.SetCostumeApplier(worn)
				res, err := svc.UseHomeItem(context.Background(), f.charID, f.bagID)
				if err != nil {
					t.Fatal(err)
				}
				if _, left := f.state(t); !res.Consumed || left != 0 || !reflect.DeepEqual(worn.icons, []string{want}) {
					t.Fatalf("consumed=%v left=%d worn=%v, want %s", res.Consumed, left, worn.icons, want)
				}
			})
		}
	}
}

type wornLooks struct{ icons []string }

func (w *wornLooks) ApplyCostume(_ context.Context, _, icon string) (func(context.Context) error, error) {
	w.icons = append(w.icons, icon)
	return func(context.Context) error { return nil }, nil
}
