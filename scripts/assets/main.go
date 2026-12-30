// Command assets generates the production checklist and builds and checks unpacked packs.
package main

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"log"
	"os"

	"github.com/witchcraze/party2re/internal/assets"
)

const manifestPath = "docs/assets/manifest.json"

type display struct {
	Narrow      string `json:"below_64rem"`
	Wide        string `json:"from_64rem"`
	Ratio       string `json:"ratio"`
	Recommended int    `json:"recommended_width_px"`
}
type entry struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Display     string `json:"display"`
	BossDisplay string `json:"boss_display,omitempty"`
}
type manifest struct {
	Format   int                `json:"format"`
	Displays map[string]display `json:"displays"`
	Images   map[string]entry   `json:"images"`
}

func (m manifest) json() ([]byte, error) {
	data, err := json.Marshal(m, json.Deterministic(true), jsontext.WithIndent("  "))
	return append(data, '\n'), err
}

// check prints a warning for each ID that this commit does not know.
func check(m manifest, dir string) error {
	ratios := make(map[string]int, len(m.Images))
	for id, a := range m.Images {
		switch m.Displays[a.Display].Ratio {
		case "1:1":
			ratios[id] = 1
		case "3:1":
			ratios[id] = 3
		default:
			return fmt.Errorf("invalid display for %s", id)
		}
	}
	unknown, err := assets.CheckPack(dir, ratios)
	if err != nil {
		return err
	}
	for _, id := range unknown {
		log.Printf("warning: unknown asset ID %s", id)
	}
	return nil
}

func main() {
	log.SetFlags(0)
	args := os.Args[1:]
	m, err := catalog()
	if err != nil {
		log.Fatal(err)
	}
	switch {
	case len(args) == 1 && args[0] == "generate":
		data, err := m.json()
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(manifestPath, data, 0644); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%d images in %s\n", len(m.Images), manifestPath)
	case len(args) == 2 && args[0] == "check":
		if err := check(m, args[1]); err != nil {
			log.Fatal(err)
		}
	case len(args) == 3 && args[0] == "build":
		if err := build(m, args[1], args[2]); err != nil {
			log.Fatal(err)
		}
	default:
		log.Fatal("usage: go run ./scripts/assets generate | check PACK_DIR | build SOURCE_DIR PACK_DIR")
	}
}
