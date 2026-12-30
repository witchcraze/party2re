// Package assets validates an unpacked image pack without fetching its sources.
package assets

import (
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

// Pack is pack.json.
type Pack struct {
	Format  int              `json:"format"`
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Version string           `json:"version"`
	Units   map[string]Unit  `json:"units"`
	Images  map[string]Image `json:"images"`
}

// Image is one asset ID's file and the unit it was made in.
type Image struct {
	File string `json:"file"`
	Unit string `json:"unit"`
}

// Unit is work done in one way under one license.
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

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)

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
			return fmt.Errorf("unknown method %q", m)
		}
	}
	for _, s := range u.Sources {
		if blank(s.Ref) || blank(s.Terms) {
			return fmt.Errorf("missing source or terms")
		}
	}
	return nil
}

func readFile(root *os.Root, name string) ([]byte, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) {
		return nil, fmt.Errorf("invalid pack path %q", name)
	}
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	const limit = 16 << 20
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("expected regular file up to 16 MiB: %q", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if len(data) > limit {
		return nil, fmt.Errorf("oversized file %q", name)
	}
	return data, err
}

// CheckPack returns unknown IDs as warnings. The manifest supplies width/height by ID.
func CheckPack(dir string, ratios map[string]int) ([]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := readFile(root, "pack.json")
	if err != nil {
		return nil, err
	}
	var p Pack
	if err := json.Unmarshal(data, &p, json.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	if p.Format != 1 || !identifier.MatchString(p.ID) || blank(p.Name) || blank(p.Version) || len(p.Units) == 0 || len(p.Images) == 0 {
		return nil, fmt.Errorf("expected format 1, id, name, version, units and images")
	}
	for id, u := range p.Units {
		if !identifier.MatchString(id) {
			return nil, fmt.Errorf("invalid unit ID %q", id)
		}
		if err := u.validate(); err != nil {
			return nil, fmt.Errorf("unit %q: %w", id, err)
		}
	}
	var unknown []string
	for _, id := range slices.Sorted(maps.Keys(p.Images)) {
		img := p.Images[id]
		if !identifier.MatchString(id) {
			return nil, fmt.Errorf("invalid image ID %q", id)
		}
		if _, ok := p.Units[img.Unit]; !ok {
			return nil, fmt.Errorf("%s: missing unit %q", id, img.Unit)
		}
		ratio, known := ratios[id]
		if !known {
			unknown = append(unknown, id)
		}
		b, err := readFile(root, img.File)
		if err == nil {
			err = checkImage(img.File, b, ratio)
		}
		if err != nil {
			return nil, fmt.Errorf("%s (%q): %w", id, img.File, err)
		}
	}
	return unknown, nil
}
