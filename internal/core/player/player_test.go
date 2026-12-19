package player

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPlayerNew(t *testing.T) {
	now := time.Now()
	p, err := New("  bob  ", "correct-horse-battery-staple", now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.ID == "" {
		t.Error("expected non-empty player ID")
	}
	if p.Username != "bob" {
		t.Errorf("expected trimmed username 'bob', got %q", p.Username)
	}
	if !strings.HasPrefix(p.PasswordHash, "$2a$") && !strings.HasPrefix(p.PasswordHash, "$2b$") {
		t.Errorf("expected bcrypt hash prefix, got %q", p.PasswordHash)
	}
	if p.CreatedAt.Location() != time.UTC {
		t.Errorf("expected UTC location for CreatedAt, got %v", p.CreatedAt.Location())
	}

	// Validation errors
	if _, err := New("", "pass", now); !errors.Is(err, ErrInvalidPlayer) {
		t.Errorf("expected ErrInvalidPlayer, got %v", err)
	}
	if _, err := New("   ", "pass", now); !errors.Is(err, ErrInvalidPlayer) {
		t.Errorf("expected ErrInvalidPlayer for whitespace username, got %v", err)
	}
	if _, err := New("alice", "", now); !errors.Is(err, ErrInvalidPassword) {
		t.Errorf("expected ErrInvalidPassword, got %v", err)
	}
}

func TestPlayerStoresOnlyPasswordHashAndAuthenticates(t *testing.T) {
	value, err := New(" alice ", "secret", time.Unix(100, 0))
	if err != nil {
		t.Fatal(err)
	}
	if value.Username != "alice" || value.PasswordHash == "secret" || !value.Authenticate("secret") || value.Authenticate("wrong") {
		t.Fatalf("player = %#v", value)
	}
	if !strings.HasPrefix(value.PasswordHash, "$2a$") && !strings.HasPrefix(value.PasswordHash, "$2b$") {
		t.Fatalf("expected bcrypt hash prefix, got %q", value.PasswordHash)
	}
}

func TestPlayerAuthenticate(t *testing.T) {
	p, err := New("alice", "correct-password", time.Now())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !p.Authenticate("correct-password") {
		t.Error("expected Authenticate to succeed with correct password")
	}
	if p.Authenticate("wrong-password") {
		t.Error("expected Authenticate to fail with wrong password")
	}

	// Corrupted or invalid hash
	corruptPlayer := Player{ID: "p1", Username: "alice", PasswordHash: "invalid-hash"}
	if corruptPlayer.Authenticate("correct-password") {
		t.Error("expected Authenticate to fail with corrupted hash")
	}

	// Empty hash
	emptyHashPlayer := Player{ID: "p1", Username: "alice", PasswordHash: ""}
	if emptyHashPlayer.Authenticate("correct-password") {
		t.Error("expected Authenticate to fail with empty hash")
	}
}

func TestPlayerAuthenticateEmptyPassword(t *testing.T) {
	p, err := New("alice", "correct-password", time.Now())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if p.Authenticate("") {
		t.Error("expected Authenticate to return false for empty password without error")
	}
}

func TestSessionExpiresAndCanBeRevoked(t *testing.T) {
	now := time.Unix(100, 0)
	value, err := NewSession("player-1", now, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !value.Active(now.Add(30*time.Minute)) || value.Active(now.Add(time.Hour)) {
		t.Fatalf("session activity = %#v", value)
	}
	revoked := now.Add(time.Minute)
	value.RevokedAt = &revoked
	if value.Active(now) {
		t.Fatal("revoked session is active")
	}

	// Edge cases
	if _, err := NewSession("", now, time.Hour); !errors.Is(err, ErrInvalidSession) {
		t.Errorf("expected ErrInvalidSession for empty playerID, got %v", err)
	}
	if _, err := NewSession("player-1", now, 0); !errors.Is(err, ErrInvalidSession) {
		t.Errorf("expected ErrInvalidSession for zero duration, got %v", err)
	}
	if _, err := NewSession("player-1", now, -time.Hour); !errors.Is(err, ErrInvalidSession) {
		t.Errorf("expected ErrInvalidSession for negative duration, got %v", err)
	}
}

func TestPlayerBan(t *testing.T) {
	now := time.Now()
	p, err := New("alice", "secret", now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.IsBanned() {
		t.Fatal("expected player to not be banned initially")
	}

	banTime := now.Add(time.Hour)
	p.Ban(banTime)
	if !p.IsBanned() {
		t.Fatal("expected player to be banned after Ban()")
	}
	if p.BannedAt == nil || !p.BannedAt.Equal(banTime) {
		t.Fatalf("expected BannedAt to be %v, got %v", banTime, p.BannedAt)
	}
	if !p.UpdatedAt.Equal(banTime) {
		t.Fatalf("expected UpdatedAt to be %v, got %v", banTime, p.UpdatedAt)
	}
}

func TestHashAndVerifyPassword(t *testing.T) {
	if _, err := HashPassword(""); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("empty HashPassword = %v, want ErrInvalidPassword", err)
	}
	max72 := strings.Repeat("a", 72)
	h, err := HashPassword(max72)
	if err != nil {
		t.Fatalf("72-byte HashPassword: %v", err)
	}
	if ok, err := VerifyPassword(max72, h); err != nil || !ok {
		t.Fatalf("VerifyPassword(72 bytes) = (%v, %v), want (true, nil)", ok, err)
	}
	tooLong := strings.Repeat("a", 73)
	if _, err := HashPassword(tooLong); !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("73-byte HashPassword = %v, want ErrPasswordTooLong", err)
	}
	if ok, err := VerifyPassword(tooLong, h); err != nil || ok {
		t.Fatalf("VerifyPassword(73 bytes) = (%v, %v), want (false, nil)", ok, err)
	}
	if ok, err := VerifyPassword("wrong", h); err != nil || ok {
		t.Fatalf("VerifyPassword(wrong) = (%v, %v), want (false, nil)", ok, err)
	}
	// Legacy SHA-256 hex or malformed verifier must fail closed and report ErrAuthentication.
	legacySHA256 := strings.Repeat("a", 64)
	if ok, err := VerifyPassword("anything", legacySHA256); !errors.Is(err, ErrAuthentication) || ok {
		t.Fatalf("VerifyPassword(legacy sha256) = (%v, %v), want (false, ErrAuthentication)", ok, err)
	}
}

func BenchmarkHashPassword(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_, err := HashPassword("my-secret-password-12345")
		if err != nil {
			b.Fatalf("HashPassword failed: %v", err)
		}
	}
}

func TestPlayerChangePassword(t *testing.T) {
	const current = "current-password-1"
	p, err := New("alice", current, time.Unix(100, 0))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, current, next string
		want                error
	}{
		{"wrong current", "wrong-password-12", "another-password-1", ErrAuthentication},
		{"shorter than 15 code points", current, "パスワード一二三四五六七八九", ErrInvalidPassword},
		{"player name", current, "alice", ErrInvalidPassword},
		{"over 72 bytes", current, strings.Repeat("あ", 25), ErrPasswordTooLong},
	} {
		changed := p
		if err := changed.ChangePassword(tc.current, tc.next, time.Unix(200, 0)); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
		if changed != p {
			t.Errorf("%s: rejected change mutated the player", tc.name)
		}
	}

	next := "パスワード一二三四五六七八九十" // 15 code points, Japanese accepted
	if err := p.ChangePassword(current, next, time.Unix(200, 0)); err != nil {
		t.Fatal(err)
	}
	if !p.Authenticate(next) || p.Authenticate(current) || !p.UpdatedAt.Equal(time.Unix(200, 0)) {
		t.Fatalf("after change: new=%v old=%v updated=%v", p.Authenticate(next), p.Authenticate(current), p.UpdatedAt)
	}
}

func TestIsReservedPlayerID(t *testing.T) {
	t.Parallel()
	for _, id := range []string{SystemPlayerID, "SYSTEM", " system ", "\tSyStEm\n"} {
		if !IsReservedPlayerID(id) {
			t.Errorf("IsReservedPlayerID(%q) = false, want true", id)
		}
	}
	for _, id := range []string{"", " ", "system-1", "sys", "alice"} {
		if IsReservedPlayerID(id) {
			t.Errorf("IsReservedPlayerID(%q) = true, want false", id)
		}
	}
}
