package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLicenseChangesRequireReview(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("LICENSE", "MIT")
	_, approved, err := notices(dir)
	if err != nil {
		t.Fatal(err)
	}
	write("LICENSE", "GNU GENERAL PUBLIC LICENSE")
	_, changed, err := notices(dir)
	if err != nil || changed == approved {
		t.Fatalf("changed license: %s, %v", changed, err)
	}
	write("LICENSE", "MIT")
	write("COPYING.txt", "GNU GENERAL PUBLIC LICENSE")
	_, changed, err = notices(dir)
	if err != nil || changed == approved {
		t.Fatalf("additional license: %s, %v", changed, err)
	}
}

func TestModuleReview(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "LICENSE"), []byte("reviewed"), 0600); err != nil {
		t.Fatal(err)
	}
	_, digest, err := notices(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := module{Path: "example.org/pkg", Dir: dir}
	approved := map[string]string{m.Path: digest}
	if _, err := m.verify(approved); err != nil {
		t.Fatal(err)
	}
	if _, err := m.verify(nil); err == nil {
		t.Fatal("accepted unknown module")
	}
	m.Replace = new(module)
	if _, err := m.verify(approved); err == nil {
		t.Fatal("accepted replacement")
	}
}
