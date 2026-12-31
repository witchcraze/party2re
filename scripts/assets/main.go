// Command assets generates the production checklist and checks unpacked packs.
package main

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"log"
	"os"

	"github.com/witchcraze/party2re/internal/assets"
)

const manifestPath = "internal/assets/manifest.json"

type manifest assets.Manifest

func (m manifest) json() ([]byte, error) {
	data, err := json.Marshal(m, json.Deterministic(true), jsontext.WithIndent("  "))
	return append(data, '\n'), err
}

func main() {
	log.SetFlags(0)
	args := os.Args[1:]
	switch {
	case len(args) == 1 && args[0] == "generate":
		m, err := catalog()
		if err != nil {
			log.Fatal(err)
		}
		data, err := m.json()
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(manifestPath, data, 0644); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%d images in %s\n", len(m.Images), manifestPath)
	case len(args) == 2 && args[0] == "check":
		unknown, err := assets.CheckPack(args[1])
		if err != nil {
			log.Fatal(err)
		}
		for _, id := range unknown {
			log.Printf("warning: unknown asset ID %s", id)
		}
	default:
		log.Fatal("usage: go run ./scripts/assets generate | check PACK_DIR")
	}
}
