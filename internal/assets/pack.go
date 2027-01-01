// Package assets checks unpacked image packs and turns asset IDs into their images.
package assets

import (
	"crypto/sha256"
	json "encoding/json/v2"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

type pack struct {
	Format  int             `json:"format"`
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Version string          `json:"version"`
	Units   map[string]Unit `json:"units"`
	Images  map[string]struct {
		File string `json:"file"`
		Unit string `json:"unit"`
	} `json:"images"`
}

// Unit credits images made in one way under one license.
type Unit struct {
	Methods     []string `json:"methods"`
	Tools       []string `json:"tools"`
	Models      []string `json:"models"`
	Creator     string   `json:"creator"`
	Date        string   `json:"date"`
	License     string   `json:"license"`
	LicenseText string   `json:"license_text,omitempty"`
	Credits     []string `json:"credits"`
	Sources     []struct {
		Ref   string `json:"ref"`
		Terms string `json:"terms"`
	} `json:"sources"`
	Record string `json:"record"`
}

// players.theme holds a pack's ID, so this length is the column's.
var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,254}$`)

func blank(s string) bool { return strings.TrimSpace(s) == "" }

func (u Unit) validate() error {
	if blank(u.Creator) || blank(u.License) || len(u.Tools) == 0 || len(u.Methods) == 0 || u.Models == nil || u.Credits == nil || u.Sources == nil {
		return fmt.Errorf("missing creator, license, tools, methods, models, credits or sources")
	}
	if slices.ContainsFunc(u.Tools, blank) || slices.ContainsFunc(u.Models, blank) || slices.ContainsFunc(u.Credits, blank) {
		return fmt.Errorf("blank tool, model or credit")
	}
	if _, err := time.Parse(time.DateOnly, u.Date); err != nil {
		return err
	}
	record, err := url.Parse(u.Record)
	if err != nil || record.Scheme != "https" || record.Hostname() == "" || record.User != nil {
		return fmt.Errorf("expected HTTPS production record")
	}
	if name, custom := strings.CutPrefix(strings.TrimSpace(u.License), "LicenseRef-"); custom && (blank(name) || blank(u.LicenseText)) {
		return fmt.Errorf("custom license needs a name and full text")
	}
	for _, m := range u.Methods {
		switch m {
		case "draw":
		case "ai":
			if len(u.Models) == 0 {
				return fmt.Errorf("AI requires a model")
			}
		case "adapt":
			if len(u.Sources) == 0 {
				return fmt.Errorf("adaptation requires a source")
			}
		default:
			return fmt.Errorf("unknown method %s", m)
		}
	}
	for _, s := range u.Sources {
		if blank(s.Ref) || blank(s.Terms) {
			return fmt.Errorf("missing source or terms")
		}
	}
	return nil
}

func readFile(files fs.FS, name string) ([]byte, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) {
		return nil, fmt.Errorf("invalid pack path %s", name)
	}
	info, err := fs.Stat(files, name)
	if err != nil {
		return nil, err
	}
	const limit = 16 << 20
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("expected regular file up to 16 MiB: %s", name)
	}
	f, err := files.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if len(data) > limit {
		return nil, fmt.Errorf("oversized file %s", name)
	}
	return data, err
}

// CheckPack returns the IDs that the manifest does not list.
func CheckPack(dir string) ([]string, error) {
	list, err := readManifest()
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	p, err := loadPack(root.FS(), list.shapes())
	return p.unknown, err
}

type loadedPack struct {
	pack
	images  map[string]Image
	unknown []string
}

// loadPack checks every file of a pack; shapes holds the known IDs.
func loadPack(files fs.FS, shapes map[string]Shape) (loadedPack, error) {
	p := loadedPack{images: map[string]Image{}}
	data, err := readFile(files, "pack.json")
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(data, &p.pack, json.RejectUnknownMembers(true)); err != nil {
		return p, err
	}
	if p.Format != 1 || !identifier.MatchString(p.ID) || blank(p.Name) || blank(p.Version) || len(p.Units) == 0 || len(p.Images) == 0 {
		return p, fmt.Errorf("expected format 1, id, name, version, units and images")
	}
	for id, u := range p.Units {
		if !identifier.MatchString(id) {
			return p, fmt.Errorf("invalid unit ID %s", id)
		}
		if err := u.validate(); err != nil {
			return p, fmt.Errorf("unit %s: %w", id, err)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.Images)) {
		img := p.Images[id]
		if !identifier.MatchString(id) {
			return p, fmt.Errorf("invalid image ID %s", id)
		}
		if _, ok := p.Units[img.Unit]; !ok {
			return p, fmt.Errorf("%s: missing unit %s", id, img.Unit)
		}
		shape, known := shapes[id]
		if !known {
			p.unknown = append(p.unknown, id)
		}
		b, err := readFile(files, img.File)
		if err == nil {
			err = checkImage(img.File, b, shape)
		}
		if err != nil {
			return p, fmt.Errorf("%s (%s): %w", id, img.File, err)
		}
		sum := fmt.Sprintf("%x", sha256.Sum256(b))
		p.images[id] = Image{Files: files, Name: img.File, ETag: `"` + sum + `"`, Version: sum[:12]}
	}
	return p, nil
}
