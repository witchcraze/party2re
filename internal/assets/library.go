package assets

import (
	"embed"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
)

// manifestJSON lists every image the game can ask for; scripts/assets generates it.
//
//go:embed manifest.json
var manifestJSON []byte

// fallbackFiles is a pack like any other, except that it names an image by its kind.
//
//go:embed fallback
var fallbackFiles embed.FS

// Manifest is the content of the list.
type Manifest struct {
	Format   int                `json:"format"`
	Displays map[string]Display `json:"displays"`
	Images   map[string]Subject `json:"images"`
}

// Display is the space images are drawn in.
type Display struct {
	Narrow      string `json:"below_64rem"`
	Wide        string `json:"from_64rem"`
	Ratio       string `json:"ratio"`
	Recommended int    `json:"recommended_width_px"`
}

// Subject is what an image shows.
type Subject struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Display     string `json:"display"`
	BossDisplay string `json:"boss_display,omitempty"`
}

func readManifest() (m Manifest, err error) {
	return m, json.Unmarshal(manifestJSON, &m, json.RejectUnknownMembers(true))
}

func (m Manifest) shapes() map[string]Shape {
	shapes := make(map[string]Shape, len(m.Images))
	for id, img := range m.Images {
		shapes[id] = Scene
		if m.Displays[img.Display].Ratio == "1:1" {
			shapes[id] = Square
		}
	}
	return shapes
}

// Image is a checked file. ETag and Version, its short form for URLs, change with its content.
type Image struct {
	Files               fs.FS
	Name, ETag, Version string
}

// Listing is what a client needs to ask for an image once and to give it its space.
type Listing struct {
	Version     string `json:"version"`
	Display     string `json:"display"`
	BossDisplay string `json:"boss_display,omitempty"`
}

// Pack credits the images it supplies to the game, those of an earlier pack left out.
type Pack struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Units   []Credit `json:"units"`
	// Unknown holds the IDs the manifest does not list. They are never served.
	Unknown []string `json:"-"`
}

// Credit is a unit with the IDs of its images in use.
type Credit struct {
	ID string `json:"id"`
	Unit
	Images []string `json:"images"`
}

// square is the background of the place where play begins. A pack that has it draws
// people and places, so it can be a theme; one of marks alone has none.
const square = "bg_park"

// Hour puts a pack before the others on the top page from an hour of the day until the next one's.
type Hour struct {
	From int    `json:"from"`
	Pack string `json:"pack"`
}

// Library holds an image for every ID in the manifest. Close it after use.
type Library struct {
	images   map[string]Image
	own      map[string]map[string]Image // what each pack has, by the pack's ID
	subjects map[string]Subject
	packs    []Pack
	hours    []Hour
	roots    []*os.Root
}

// Open checks the packs in dirs, the first with the highest priority, and
// leaves the IDs none of them has to the fallback of their kind. The packs must
// not change while the library is in use.
func Open(dirs []string, hours ...Hour) (_ *Library, err error) {
	list, err := readManifest()
	if err != nil {
		return nil, err
	}
	shapes := list.shapes()
	l := &Library{images: make(map[string]Image, len(list.Images)), own: map[string]map[string]Image{}, subjects: list.Images, hours: hours}
	defer func() {
		if err != nil {
			err = errors.Join(err, l.Close())
		}
	}()
	for _, dir := range dirs {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return nil, fmt.Errorf("asset pack: %w", err)
		}
		l.roots = append(l.roots, root)
		p, err := loadPack(root.FS(), shapes)
		if err != nil {
			return nil, fmt.Errorf("asset pack %s: %w", dir, err)
		}
		if l.own[p.ID] != nil {
			return nil, fmt.Errorf("asset pack %s: an earlier pack has the same ID %s", dir, p.ID)
		}
		l.add(p, list, func(id string) string { return id })
		if len(l.own[p.ID]) == 0 { // nothing to serve from it, even by its name
			if err := root.Close(); err != nil {
				return nil, fmt.Errorf("asset pack %s: %w", dir, err)
			}
		}
	}
	for _, h := range hours {
		if l.own[h.Pack] == nil {
			return nil, fmt.Errorf("hour %d: no asset pack has the ID %s", h.From, h.Pack)
		}
	}
	kinds := map[string]Shape{}
	for id, img := range list.Images {
		kinds[img.Kind] = shapes[id]
	}
	files, err := fs.Sub(fallbackFiles, "fallback")
	if err != nil {
		return nil, err
	}
	p, err := loadPack(files, kinds)
	if err != nil {
		return nil, fmt.Errorf("fallback images: %w", err)
	}
	l.add(p, list, func(id string) string { return list.Images[id].Kind })
	if len(l.images) != len(list.Images) {
		return nil, fmt.Errorf("a kind of image has no fallback")
	}
	return l, nil
}

// Close releases the directories of the packs, whose images then no longer open. It is safe to repeat.
func (l *Library) Close() error {
	var errs []error
	for _, root := range l.roots {
		errs = append(errs, root.Close())
	}
	return errors.Join(errs...)
}

// add gives the listed IDs still without an image the one p has under key. A pack
// that can come first, as a theme or at its hour, then shows all its images, so all
// of them are credited.
func (l *Library) add(p loadedPack, list Manifest, key func(id string) string) {
	_, whole := p.images[square]
	whole = whole || slices.ContainsFunc(l.hours, func(h Hour) bool { return h.Pack == p.ID })
	own := map[string]Image{}
	used := map[string][]string{}
	for _, id := range slices.Sorted(maps.Keys(list.Images)) {
		img, found := p.images[key(id)]
		if !found {
			continue
		}
		own[id] = img
		if _, taken := l.images[id]; !taken {
			l.images[id] = img
		} else if !whole {
			continue
		}
		unit := p.Images[key(id)].Unit
		used[unit] = append(used[unit], id)
	}
	l.own[p.ID] = own
	credits := Pack{ID: p.ID, Name: p.Name, Version: p.Version, Units: []Credit{}, Unknown: p.unknown}
	for _, unit := range slices.Sorted(maps.Keys(used)) {
		credits.Units = append(credits.Units, Credit{ID: unit, Unit: p.Units[unit], Images: used[unit]})
	}
	l.packs = append(l.packs, credits)
}

// Image finds the image of an ID, in the named pack before the others. An empty
// name keeps the order of priority. An ID the manifest does not list has no image,
// and neither has a pack that is not in use.
func (l *Library) Image(id, pack string) (Image, bool) {
	own, known := l.own[pack]
	if pack != "" && !known {
		return Image{}, false
	}
	if img, ok := own[id]; ok {
		return img, true
	}
	img, ok := l.images[id]
	return img, ok
}

// Hours are the packs of the top page by the hour they start at, empty when one order serves all day.
func (l *Library) Hours() []Hour { return l.hours }

// Listings lists every image by its ID, as Image finds it in the named pack before
// the others. A pack that is not in use has no list.
func (l *Library) Listings(pack string) (map[string]Listing, bool) {
	if _, known := l.own[pack]; pack != "" && !known {
		return nil, false
	}
	listings := make(map[string]Listing, len(l.subjects))
	for id, subject := range l.subjects {
		img, _ := l.Image(id, pack)
		listings[id] = Listing{Version: img.Version, Display: subject.Display, BossDisplay: subject.BossDisplay}
	}
	return listings, true
}

// Themes are the packs that can draw a whole screen, in the order of priority.
func (l *Library) Themes() []Pack {
	return slices.DeleteFunc(slices.Clone(l.packs[:len(l.packs)-1]), func(p Pack) bool { _, found := l.own[p.ID][square]; return !found }) // the last one is the fallback
}

// Packs credits every image in use, in the order of priority and the fallbacks last.
func (l *Library) Packs() []Pack { return l.packs }
