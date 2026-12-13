package runhost

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRoomPasswordVerifierContract(t *testing.T) {
	// Empty and whitespace-only passwords produce no verifier (unprotected room).
	for _, blank := range []string{"", " ", "\t\r\n"} {
		h, err := HashPassword(blank)
		if err != nil || h != "" {
			t.Fatalf("HashPassword(%q) = (%q, %v), want (\"\", nil)", blank, h, err)
		}
	}
	if !PasswordMatches("", "") || !PasswordMatches("", "anything") {
		t.Fatal("empty verifier must allow access")
	}

	// Protected rooms use salted bcrypt cost 12 and trim surrounding whitespace.
	h1, err := HashPassword("  pw  ")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	h2, err := HashPassword("pw")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(h1, "$2a$12$") && !strings.HasPrefix(h1, "$2b$12$") {
		t.Fatalf("expected bcrypt cost 12 hash, got %q", h1)
	}
	if h1 == h2 {
		t.Fatal("expected distinct salted hashes for identical passwords")
	}
	if !PasswordMatches(h1, "pw") || !PasswordMatches(h1, " pw ") {
		t.Fatal("expected trimmed matching password to pass")
	}
	for _, bad := range []string{"", " ", "wrong", strings.Repeat("a", 73)} {
		if PasswordMatches(h1, bad) {
			t.Fatalf("PasswordMatches should reject %q", bad)
		}
	}

	// Over-length passwords (>72 bytes) fail cleanly.
	if _, err := HashPassword(strings.Repeat("a", 73)); !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("73-byte HashPassword = %v, want ErrPasswordTooLong", err)
	}

	// Legacy SHA-256 hex or malformed verifiers fail closed and are never treated as passwordless.
	for _, legacy := range []string{strings.Repeat("a", 64), "not-a-bcrypt-hash"} {
		if PasswordMatches(legacy, "") || PasswordMatches(legacy, "pw") {
			t.Fatalf("non-bcrypt verifier %q must fail closed", legacy)
		}
	}
}

func TestEnrollPropagatesPasswordLengthError(t *testing.T) {
	s := &Service[testRun, *testRun]{cfg: Config[testRun]{Common: Common{Characters: stubChars{player: "p1"}}}}
	_, err := s.Enroll(context.Background(), "p1", "solo-key", Admission{
		ActorID:  "a1",
		Password: strings.Repeat("a", 73),
	})
	if !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("Enroll(>72 bytes) = %v, want ErrPasswordTooLong", err)
	}
}
