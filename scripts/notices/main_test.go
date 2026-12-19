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
