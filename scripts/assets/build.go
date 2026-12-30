package main

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/witchcraze/party2re/internal/assets"
)

// recipe is a source folder's source.json.
type recipe struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	// Records is the published address of the records folder in this version.
	Records string `json:"records"`
	// Licenses holds the custom licenses' texts, relative to the source folder.
	Licenses string `json:"licenses"`
}

// made is the JSON block of a record: a pack's unit, and the pictures made in it.
type made struct {
	Images      []string `json:"images"`
	assets.Unit `json:",inline"`
}

// build turns pictures as they were made into a checked pack at out, which must not exist yet.
func build(m manifest, in, out string) (err error) {
	if _, err := os.Lstat(out); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s exists or cannot be read: choose a new folder", out)
	}
	var r recipe
	data, err := os.ReadFile(filepath.Join(in, "source.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &r, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("source.json: %w", err)
	}
	pack := assets.Pack{Format: 1, ID: r.ID, Name: r.Name, Version: r.Version, Units: map[string]assets.Unit{}, Images: map[string]assets.Image{}}
	if err := readRecords(&pack, r, in); err != nil {
		return err
	}
	files, err := pictures(filepath.Join(in, "images"))
	if err != nil {
		return err
	}
	for id := range files {
		if _, ok := pack.Images[id]; !ok {
			return fmt.Errorf("%s: no record names it", id)
		}
	}
	work, err := os.MkdirTemp(filepath.Dir(out), ".pack-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	if err := os.Mkdir(filepath.Join(work, "images"), 0o755); err != nil {
		return err
	}
	for id, img := range pack.Images {
		file, ok := files[id]
		if !ok {
			return fmt.Errorf("%s: a record names it, but there is no picture", id)
		}
		a, ok := m.Images[id]
		if !ok {
			return fmt.Errorf("%s: unknown asset ID", id)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		ext := filepath.Ext(file)
		if ext != ".svg" {
			if data, ext, err = finish(data, a.Display == "background", max(m.Displays[a.Display].Recommended, m.Displays[a.BossDisplay].Recommended)); err != nil {
				return fmt.Errorf("%s: %w", id, err)
			}
		}
		img.File = "images/" + id + ext
		pack.Images[id] = img
		if err := os.WriteFile(filepath.Join(work, img.File), data, 0o644); err != nil {
			return err
		}
	}
	data, err = json.Marshal(pack, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(work, "pack.json"), append(data, '\n'), 0o644); err != nil {
		return err
	}
	if err := check(m, work); err != nil {
		return err
	}
	if err := os.Chmod(work, 0o755); err != nil {
		return err
	}
	return os.Rename(work, out)
}

// readRecords makes a unit of each record that names pictures.
func readRecords(pack *assets.Pack, r recipe, in string) error {
	files, err := filepath.Glob(filepath.Join(in, "records", "*.md"))
	if err != nil {
		return err
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		_, block, found := bytes.Cut(data, []byte("```json\n"))
		if !found {
			continue // about something that is no part of the pack, such as its concept
		}
		block, _, _ = bytes.Cut(block, []byte("\n```"))
		name := filepath.Base(file)
		var one made
		if err := json.Unmarshal(block, &one, json.RejectUnknownMembers(true)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		unit := strings.TrimSuffix(name, ".md")
		one.Record = r.Records + name
		if strings.HasPrefix(one.License, "LicenseRef-") {
			text, err := os.ReadFile(filepath.Join(in, r.Licenses, filepath.Base(one.License)+".txt"))
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			one.LicenseText = string(text)
		}
		pack.Units[unit] = one.Unit
		for _, id := range one.Images {
			if other, ok := pack.Images[id]; ok {
				return fmt.Errorf("%s: named by both %s and %s", id, other.Unit, unit)
			}
			pack.Images[id] = assets.Image{Unit: unit}
		}
	}
	return nil
}

// pictures finds one file for each asset ID.
func pictures(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	for _, found := range entries {
		name := found.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		ext := filepath.Ext(name)
		id := strings.TrimSuffix(name, ext)
		if !found.Type().IsRegular() {
			return nil, fmt.Errorf("%s: not a file", name)
		}
		if _, ok := files[id]; ok {
			return nil, fmt.Errorf("%s: more than one picture", id)
		}
		files[id] = filepath.Join(dir, name)
	}
	return files, nil
}
