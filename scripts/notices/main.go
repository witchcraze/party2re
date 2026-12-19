// Command notices verifies reviewed Go license files and prints distribution notices.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
)

// SHA-256 of each module's complete, ordered notice section (excluding version).
var reviewed = map[string]string{
	"github.com/go-sql-driver/mysql": "d0381f85639216a22f5010f64e5c98e0756a303efef923b44a3f9bb500f87867",
	"github.com/google/uuid":         "d04a3724320a01c9099ddc0d03cf0fcec1ca309eaae724351c4d477086477357",
	"github.com/valkey-io/valkey-go": "378106800dd50d39d7af377d2d291913358fefb837492662a35befbde86f91c8",
	"golang.org/x/crypto":            "42eb367cb510cd0b8b319dbf83d1391232e334c12c58d23113b8dd811c793131",
	"golang.org/x/text":              "42eb367cb510cd0b8b319dbf83d1391232e334c12c58d23113b8dd811c793131",
	"filippo.io/edwards25519":        "7635d2e92422d6e440c9c2c1570eca3727c18b3241516506b7854c2b5c3f993b",
	"github.com/klauspost/compress":  "4baede287f84027529665e906de243bf4fc6c2e11878bafa37b00ffa7249eb7b",
	"golang.org/x/sys":               "42eb367cb510cd0b8b319dbf83d1391232e334c12c58d23113b8dd811c793131",
}

var legalFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|copyright|patents)([._-].*)?$`)

func notices(dir string) ([]byte, string, error) {
	var section bytes.Buffer
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !legalFile.MatchString(entry.Name()) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		fmt.Fprintf(&section, "\n--- %s ---\n%s\n", filepath.ToSlash(name), data)
		return nil
	})
	return section.Bytes(), fmt.Sprintf("%x", sha256.Sum256(section.Bytes())), err
}

func goOutput(args ...string) []byte {
	cmd := exec.Command("go", args...)
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		log.Fatal(err)
	}
	return data
}

type module struct {
	Path, Version, Dir string
	Replace            *module
}

func (m module) verify(approved map[string]string) ([]byte, error) {
	if m.Replace != nil || m.Dir == "" {
		return nil, fmt.Errorf("%s: replacement or missing module directory", m.Path)
	}
	section, digest, err := notices(m.Dir)
	if err != nil {
		return nil, err
	}
	if approved[m.Path] != digest {
		return nil, fmt.Errorf("%s: unreviewed notices %s", m.Path, digest)
	}
	return section, nil
}

func main() {
	var mod struct{ Require []struct{ Path string } }
	if err := json.Unmarshal(goOutput("mod", "edit", "-json"), &mod); err != nil {
		log.Fatal(err)
	}
	args := []string{"list", "-m", "-json"}
	for _, m := range mod.Require {
		args = append(args, m.Path)
	}
	dec := json.NewDecoder(bytes.NewReader(goOutput(args...)))
	for range mod.Require {
		var m module
		if err := dec.Decode(&m); err != nil {
			log.Fatal(err)
		}
		section, err := m.verify(reviewed)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("\n=== %s %s ===\n", m.Path, m.Version)
		if m.Path == "github.com/go-sql-driver/mysql" {
			fmt.Printf("Copyright 2012–2026 The Go-MySQL-Driver Authors. All rights reserved.\nUnmodified MPL-2.0 source: https://github.com/go-sql-driver/mysql/tree/%s\n", m.Version)
		}
		if _, err := os.Stdout.Write(section); err != nil {
			log.Fatal(err)
		}
	}
	if len(mod.Require) != len(reviewed) {
		log.Fatalf("stale license reviews: %d entries for %d requirements", len(reviewed), len(mod.Require))
	}
}
