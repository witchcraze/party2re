package main

import (
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/valkey"
)

func TestConfigFromEnv(t *testing.T) {
	origDB := os.Getenv("PARTY2_DB_DSN")
	origAdmin := os.Getenv("PARTY2_ADMIN_API_KEY")
	origCORS := os.Getenv("PARTY2_CORS_ORIGINS")
	origAddr := os.Getenv("PARTY2_ADDR")
	origPort := os.Getenv("PORT")
	origTrusted := os.Getenv("PARTY2_TRUSTED_PROXIES")
	origMaxPlayers := os.Getenv("PARTY2_MAX_PLAYERS")
	defer func() {
		restoreEnv("PARTY2_DB_DSN", origDB)
		restoreEnv("PARTY2_ADMIN_API_KEY", origAdmin)
		restoreEnv("PARTY2_CORS_ORIGINS", origCORS)
		restoreEnv("PARTY2_ADDR", origAddr)
		restoreEnv("PORT", origPort)
		restoreEnv("PARTY2_TRUSTED_PROXIES", origTrusted)
		restoreEnv("PARTY2_MAX_PLAYERS", origMaxPlayers)
	}()

	t.Run("missing DB DSN returns error", func(t *testing.T) {
		_ = os.Unsetenv("PARTY2_DB_DSN")
		_, err := ConfigFromEnv()
		if err == nil {
			t.Fatal("expected error when PARTY2_DB_DSN is unset, got nil")
		}
	})

	t.Run("valid configuration loaded successfully", func(t *testing.T) {
		_ = os.Setenv("PARTY2_DB_DSN", "test:test@tcp(127.0.0.1:3306)/test_db")
		_ = os.Setenv("PARTY2_ADMIN_API_KEY", "super-admin-key")
		_ = os.Setenv("PARTY2_CORS_ORIGINS", "http://localhost:3000,http://app.party2.test")
		_ = os.Setenv("PARTY2_ADDR", ":8888")
		_ = os.Setenv("PARTY2_TRUSTED_PROXIES", "127.0.0.1/32,10.0.0.0/8")

		cfg, err := ConfigFromEnv()
		if err != nil {
			t.Fatalf("unexpected error loading config: %v", err)
		}

		if cfg.DB.DSN != "test:test@tcp(127.0.0.1:3306)/test_db" {
			t.Errorf("expected DSN test:test@tcp(127.0.0.1:3306)/test_db, got %s", cfg.DB.DSN)
		}
		if cfg.Admin.APIKey != "super-admin-key" {
			t.Errorf("expected admin key super-admin-key, got %s", cfg.Admin.APIKey)
		}
		if cfg.CORS.AllowedOrigins != "http://localhost:3000,http://app.party2.test" {
			t.Errorf("expected CORS origins http://localhost:3000,http://app.party2.test, got %s", cfg.CORS.AllowedOrigins)
		}
		if cfg.Server.Addr != ":8888" {
			t.Errorf("expected server addr :8888, got %s", cfg.Server.Addr)
		}
		if cfg.Server.TrustedProxies != "127.0.0.1/32,10.0.0.0/8" {
			t.Errorf("expected trusted proxies 127.0.0.1/32,10.0.0.0/8, got %s", cfg.Server.TrustedProxies)
		}
		if cfg.Player.MaxPlayers != 999 {
			t.Errorf("expected default max players 999, got %d", cfg.Player.MaxPlayers)
		}
	})

	t.Run("PARTY2_MAX_PLAYERS parsing", func(t *testing.T) {
		_ = os.Setenv("PARTY2_DB_DSN", "test:test@tcp(127.0.0.1:3306)/test_db")

		testCases := []struct {
			name        string
			envVal      string
			setEnv      bool
			expected    int
			expectError bool
		}{
			{
				name:        "unset defaults to 999",
				setEnv:      false,
				expected:    999,
				expectError: false,
			},
			{
				name:        "empty defaults to 999",
				envVal:      "   ",
				setEnv:      true,
				expected:    999,
				expectError: false,
			},
			{
				name:        "custom positive value 500",
				envVal:      "500",
				setEnv:      true,
				expected:    500,
				expectError: false,
			},
			{
				name:        "zero interpreted as unlimited",
				envVal:      "0",
				setEnv:      true,
				expected:    0,
				expectError: false,
			},
			{
				name:        "negative interpreted as unlimited",
				envVal:      "-1",
				setEnv:      true,
				expected:    -1,
				expectError: false,
			},
			{
				name:        "invalid non-integer returns error",
				envVal:      "abc",
				setEnv:      true,
				expectError: true,
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				if tc.setEnv {
					_ = os.Setenv("PARTY2_MAX_PLAYERS", tc.envVal)
				} else {
					_ = os.Unsetenv("PARTY2_MAX_PLAYERS")
				}

				cfg, err := ConfigFromEnv()
				if tc.expectError {
					if err == nil {
						t.Fatal("expected error, got nil")
					}
					return
				}
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if cfg.Player.MaxPlayers != tc.expected {
					t.Errorf("expected max players %d, got %d", tc.expected, cfg.Player.MaxPlayers)
				}
			})
		}
	})

	t.Run("PARTY2_ASSET_PACKS parsing", func(t *testing.T) {
		for raw, want := range map[string][]string{
			"": nil, " ": nil, "/packs/a": {"/packs/a"}, "/packs/b, /packs/a": {"/packs/b", "/packs/a"}, "/packs/a,": {"/packs/a", ""},
		} {
			if got := parseAssetPacks(raw); !slices.Equal(got, want) {
				t.Errorf("parseAssetPacks(%q) = %q, want %q", raw, got, want)
			}
		}
	})

	t.Run("PARTY2_PACK_HOURS parsing", func(t *testing.T) {
		for raw, want := range map[string][]assets.Hour{
			"": nil, " ": nil, "16:lantern": {{From: 16, Pack: "lantern"}},
			"19:moonflower, 4:dewdrop ,0:a": {{From: 0, Pack: "a"}, {From: 4, Pack: "dewdrop"}, {From: 19, Pack: "moonflower"}},
		} {
			if got, err := parsePackHours(raw); err != nil || !slices.Equal(got, want) {
				t.Errorf("parsePackHours(%q) = %v, %v, want %v", raw, got, err, want)
			}
		}
		t.Setenv("PARTY2_MAX_PLAYERS", "")
		for _, raw := range []string{"24:a", "-1:a", "x:a", "4", "4:", ":a", "4:a,", "4:a,04:b"} {
			if got, err := parsePackHours(raw); err == nil {
				t.Errorf("parsePackHours(%q) = %v, want an error", raw, got)
			}
			t.Setenv("PARTY2_PACK_HOURS", raw)
			if _, err := ConfigFromEnv(); err == nil || !strings.Contains(err.Error(), "PARTY2_PACK_HOURS") {
				t.Errorf("startup with %q: %v", raw, err)
			}
		}
	})

	t.Run("PARTY2_PUBLIC_BASE_URL parsing", func(t *testing.T) {
		for raw, want := range map[string]string{
			"":                           "",
			"https://game.example/":      "https://game.example",
			"https://game.example:8443/": "https://game.example:8443",
			"https://[::1]:8443":         "https://[::1]:8443",
			"https://[::1]":              "https://[::1]",
			"https://game.example:1":     "https://game.example:1",
			"https://game.example:65535": "https://game.example:65535",
			"https://game.example/a%27b": "https://game.example/a%27b",
			"https://xn--r8jz45g.jp":     "https://xn--r8jz45g.jp",
			"https://game.example/api":   "https://game.example/api",
			"https://game.example/家":     "https://game.example/%E5%AE%B6",
		} {
			if got, err := parsePublicBaseURL(raw); err != nil || got != want {
				t.Errorf("%q: %q, %v", raw, got, err)
			}
		}
		for _, raw := range []string{
			"/", "http://game.example", "http://game.example:8443", "game.example", "https://", "https://:443", "https://u:p@game.example",
			"https://*", "https://*.example", "https://sub.*.example", "https://game.example:", "https://[::1]:", "https://例え.jp",
			"https://game.example/?a=b", "https://game.example/#x", "javascript:alert(1)",
			" https://game.example", "https://game.example/ ", "https://game.example/a b",
			"https://game.example/a\u3000b", "https://game.example/a;b", "https://game.example/a,b",
			"https://game.example:0", "https://game.example:65536", "https://game.example:99999", "https://game.example:99999999999999999999",
			"https://[::1%25eth0]", "https://[::1%25eth0]:8443", "https://game.example/a'b",
		} {
			if got, err := parsePublicBaseURL(raw); err == nil {
				t.Errorf("%q accepted as %q", raw, got)
			}
		}
	})

	t.Run("PARTY2_HOME_COMPANION_PHRASE_LIMIT parsing", func(t *testing.T) {
		t.Setenv("PARTY2_DB_DSN", "test:test@tcp(127.0.0.1:3306)/test_db")
		t.Setenv("PARTY2_MAX_PLAYERS", "")
		t.Setenv("PARTY2_TRUSTED_PROXIES", "")

		for _, tc := range []struct {
			envVal   string
			expected int
		}{
			{"", 30}, {"abc", 30}, {"0", 30}, {"-1", 30}, {"1.5", 30},
			{"99999999999999999999", 30}, {"1", 1}, {"999", 999}, {" 50 ", 50},
		} {
			t.Run(tc.envVal, func(t *testing.T) {
				t.Setenv("PARTY2_HOME_COMPANION_PHRASE_LIMIT", tc.envVal)
				cfg, err := ConfigFromEnv()
				if err != nil {
					t.Fatalf("invalid limit must not fail startup: %v", err)
				}
				if cfg.Home.CompanionPhraseLimit != tc.expected {
					t.Errorf("expected limit %d, got %d", tc.expected, cfg.Home.CompanionPhraseLimit)
				}
			})
		}
	})

	t.Run("mail and place limit parsing", func(t *testing.T) {
		t.Setenv("PARTY2_DB_DSN", "test:test@tcp(127.0.0.1:3306)/test_db")
		t.Setenv("PARTY2_MAX_PLAYERS", "")
		t.Setenv("PARTY2_TRUSTED_PROXIES", "")

		for _, setting := range []struct {
			name string
			def  int
			get  func(Config) int
		}{
			{"PARTY2_HOME_LETTER_LOG_LIMIT", 30, func(c Config) int { return c.Home.LetterLogLimit }},
			{"PARTY2_HOME_LETTER_MAX_LENGTH", 500, func(c Config) int { return c.Home.LetterMaxLength }},
			{"PARTY2_ACTION_WAIT_SECONDS", 4, func(c Config) int { return int(c.ActionWait / time.Second) }},
			{"PARTY2_PLACE_LOG_LIMIT", 30, func(c Config) int { return c.PlaceLog.Limit }},
			{"PARTY2_PLACE_LOG_TTL_HOURS", 168, func(c Config) int { return int(c.PlaceLog.TTL / time.Hour) }},
			{"PARTY2_PLACE_MEMBER_SECONDS", 300, func(c Config) int { return int(c.PlaceMemberTTL / time.Second) }},
			{"PARTY2_KICK_WAIT_SECONDS", 60, func(c Config) int { return int(c.KickWait / time.Second) }},
			{"PARTY2_ROOM_IDLE_SECONDS", 1800, func(c Config) int { return int(c.RoomIdle.Timeout / time.Second) }},
			{"PARTY2_ROOM_IDLE_SLEEP_SECONDS", 3600, func(c Config) int { return int(c.RoomIdle.Sleep / time.Second) }},
			{"PARTY2_HOME_LETTER_WAIT_SECONDS", 30, func(c Config) int { return int(c.Home.LetterWait / time.Second) }},
			{"PARTY2_EXILE_GUILTY_SLEEP_SECONDS", 3600, func(c Config) int { return int(c.Exile.GuiltySleep / time.Second) }},
			{"PARTY2_EXILE_ACQUITTAL_SLEEP_SECONDS", 432000, func(c Config) int { return int(c.Exile.AcquittalSleep / time.Second) }},
			{"PARTY2_EXILE_CANCEL_WAIT_SECONDS", 10800, func(c Config) int { return int(c.Exile.CancelWait / time.Second) }},
		} {
			zero := setting.def
			if setting.name == "PARTY2_ACTION_WAIT_SECONDS" {
				zero = 0 // the one period that can be turned off
			}
			for _, tc := range []struct {
				envVal   string
				expected int
			}{
				{"", setting.def}, {"abc", setting.def}, {"0", zero}, {"-1", setting.def},
				{"99999999999999999999", setting.def}, {"1", 1}, {" 999 ", 999},
			} {
				t.Run(setting.name+"="+tc.envVal, func(t *testing.T) {
					t.Setenv(setting.name, tc.envVal)
					cfg, err := ConfigFromEnv()
					if err != nil {
						t.Fatalf("invalid limit must not fail startup: %v", err)
					}
					if got := setting.get(cfg); got != tc.expected {
						t.Errorf("expected %d, got %d", tc.expected, got)
					}
				})
			}
		}
	})

	t.Run("invalid trusted proxies returns error", func(t *testing.T) {
		_ = os.Setenv("PARTY2_DB_DSN", "test:test@tcp(127.0.0.1:3306)/test_db")
		_ = os.Setenv("PARTY2_TRUSTED_PROXIES", "invalid-cidr/999")

		_, err := ConfigFromEnv()
		if err == nil {
			t.Fatal("expected error for invalid PARTY2_TRUSTED_PROXIES, got nil")
		}
	})
}

func TestResolvePeriodCap(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		unit time.Duration
		want time.Duration
	}{
		{"2147483647", time.Second, 2147483647 * time.Second},
		{"2147483648", time.Second, 24 * time.Hour},
		{"10000000000", time.Second, 24 * time.Hour}, // would overflow a Duration
		{"596523", time.Hour, 596523 * time.Hour},
		{"596524", time.Hour, 24 * time.Hour},
	} {
		if got := resolvePeriod("TEST", tc.raw, 24*time.Hour, tc.unit); got != tc.want {
			t.Errorf("%s x %v = %v, want %v", tc.raw, tc.unit, got, tc.want)
		}
	}
}

func TestConfigSpeeds(t *testing.T) {
	t.Setenv("PARTY2_DB_DSN", "test:test@tcp(127.0.0.1:3306)/test_db")
	t.Setenv("PARTY2_TRUSTED_PROXIES", "")
	set := func(raw string) Config {
		t.Helper()
		t.Setenv("PARTY2_BATTLE_SPEED_SECONDS", raw)
		t.Setenv("PARTY2_CASINO_SPEED_SECONDS", raw)
		cfg, err := ConfigFromEnv()
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	cfg := set(" 1, 2 ,2147483647")
	if want := (map[int]time.Duration{3: time.Second, 18: 2 * time.Second, 25: 2147483647 * time.Second}); !maps.Equal(cfg.BattleSpeeds, want) {
		t.Errorf("battle speeds %v, want %v", cfg.BattleSpeeds, want)
	}
	if want := (map[casino.RoomSpeed]time.Duration{12: time.Second, 18: 2 * time.Second, 28: 2147483647 * time.Second}); !maps.Equal(cfg.CasinoSpeeds, want) {
		t.Errorf("casino speeds %v, want %v", cfg.CasinoSpeeds, want)
	}
	// Without an override each option waits its own number of seconds.
	for _, raw := range []string{"", " ", "1", "1,2", "1,2,3,4", "1,2,", "1,0,3", "1,-2,3", "1,x,3", "1,2,2147483648"} {
		if cfg := set(raw); cfg.BattleSpeeds != nil || cfg.CasinoSpeeds != nil {
			t.Errorf("%q: %v, %v; want the defaults", raw, cfg.BattleSpeeds, cfg.CasinoSpeeds)
		}
	}
}

func TestConfigStructParallelCreation(t *testing.T) {
	t.Parallel()

	// Verify that Config structs can be constructed in-memory without mutating process env
	cfg := Config{
		DB:     database.DefaultConfig("user:pass@tcp(127.0.0.1:3306)/party2"),
		Valkey: valkey.DefaultConfig("127.0.0.1:6379"),
		Server: struct {
			Addr           string
			TrustedProxies string
			PublicBaseURL  string
		}{Addr: ":8080", TrustedProxies: "127.0.0.1/32"},
		Admin:  struct{ APIKey string }{APIKey: "test-admin-key"},
		CORS:   struct{ AllowedOrigins string }{AllowedOrigins: "http://example.com"},
		Player: struct{ MaxPlayers int }{MaxPlayers: 999},
	}

	if cfg.DB.DSN != "user:pass@tcp(127.0.0.1:3306)/party2" {
		t.Errorf("unexpected DSN: %s", cfg.DB.DSN)
	}
	if cfg.Valkey.Address != "127.0.0.1:6379" {
		t.Errorf("unexpected valkey addr: %s", cfg.Valkey.Address)
	}
	if cfg.Valkey.DialTimeout != 5*time.Second {
		t.Errorf("unexpected valkey dial timeout: %v", cfg.Valkey.DialTimeout)
	}
	if cfg.Server.TrustedProxies != "127.0.0.1/32" {
		t.Errorf("unexpected trusted proxies: %s", cfg.Server.TrustedProxies)
	}
	if cfg.Admin.APIKey != "test-admin-key" {
		t.Errorf("unexpected admin api key: %s", cfg.Admin.APIKey)
	}
	if cfg.CORS.AllowedOrigins != "http://example.com" {
		t.Errorf("unexpected cors allowed origins: %s", cfg.CORS.AllowedOrigins)
	}
	if cfg.Player.MaxPlayers != 999 {
		t.Errorf("unexpected player max players: %d", cfg.Player.MaxPlayers)
	}
}

func TestConfigHomeSleepBase(t *testing.T) {
	t.Setenv("PARTY2_DB_DSN", "test:test@tcp(127.0.0.1:3306)/test_db")
	t.Setenv("PARTY2_TRUSTED_PROXIES", "")
	for _, tc := range []struct {
		raw  string
		want time.Duration
	}{{"", 300 * time.Second}, {" ", 300 * time.Second}, {"120", 120 * time.Second}, {"3074457345", 3074457345 * time.Second}} {
		t.Setenv("PARTY2_HOME_SLEEP_BASE_SECONDS", tc.raw)
		if cfg, err := ConfigFromEnv(); err != nil || cfg.Home.SleepBase != tc.want {
			t.Errorf("%q: got %v, %v; want %v", tc.raw, cfg.Home.SleepBase, err, tc.want)
		}
	}
	for _, raw := range []string{"0", "-5", "1.5", "5m", "abc", "3074457346", "99999999999999999999"} {
		t.Setenv("PARTY2_HOME_SLEEP_BASE_SECONDS", raw)
		if _, err := ConfigFromEnv(); err == nil {
			t.Errorf("%q: expected startup error", raw)
		}
	}
}

func TestConfigRescuePenalty(t *testing.T) {
	t.Setenv("PARTY2_DB_DSN", "test:test@tcp(127.0.0.1:3306)/test_db")
	t.Setenv("PARTY2_TRUSTED_PROXIES", "")
	for _, tc := range []struct {
		raw  string
		want time.Duration
	}{{"", 600 * time.Second}, {" ", 600 * time.Second}, {"5", 5 * time.Second}, {"2147483647", 2147483647 * time.Second}} {
		t.Setenv("PARTY2_RESCUE_SLEEP_SECONDS", tc.raw)
		if cfg, err := ConfigFromEnv(); err != nil || cfg.RescuePenalty != tc.want {
			t.Errorf("%q: got %v, %v; want %v", tc.raw, cfg.RescuePenalty, err, tc.want)
		}
	}
	for _, raw := range []string{"0", "-5", "1.5", "5m", "abc", "2147483648", "99999999999999999999"} {
		t.Setenv("PARTY2_RESCUE_SLEEP_SECONDS", raw)
		if _, err := ConfigFromEnv(); err == nil {
			t.Errorf("%q: expected startup error", raw)
		}
	}
}

func TestConfigInactivityRetention(t *testing.T) {
	const day = 24 * time.Hour
	for _, tc := range []struct {
		enabled, days string
		want          time.Duration
		fails         bool
	}{
		{"", "", 0, false}, {" ", "30", 0, false}, {"false", "bad", 0, false}, {"0", "", 0, false},
		{"true", " 30 ", 30 * day, false}, {"1", "106751", 106751 * day, false},
		{"yes", "30", 0, true}, {"true", "", 0, true}, {"true", "0", 0, true}, {"true", "-1", 0, true},
		{"true", "1.5", 0, true}, {"true", "30d", 0, true}, {"true", "106752", 0, true}, {"true", "99999999999999999999", 0, true},
	} {
		t.Setenv("PARTY2_DB_DSN", "test:test@tcp(127.0.0.1:3306)/test_db")
		t.Setenv("PARTY2_TRUSTED_PROXIES", "")
		t.Setenv("PARTY2_INACTIVITY_DELETE_ENABLED", tc.enabled)
		t.Setenv("PARTY2_INACTIVITY_RETENTION_DAYS", tc.days)
		cfg, err := ConfigFromEnv()
		if (err != nil) != tc.fails || cfg.InactivityRetention != tc.want {
			t.Errorf("enabled %q, days %q: got %v, %v; want %v, failure %t", tc.enabled, tc.days, cfg.InactivityRetention, err, tc.want, tc.fails)
		}
	}
}

func TestResolveLogLevel(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		want  slog.Level
		valid bool
	}{
		{"", slog.LevelInfo, true},
		{" debug ", slog.LevelDebug, true},
		{"ERROR", slog.LevelError, true},
		{"verbose", slog.LevelInfo, false},
	} {
		if got, valid := resolveLogLevel(tc.raw); got != tc.want || valid != tc.valid {
			t.Errorf("resolveLogLevel(%q) = (%v, %t), want (%v, %t)", tc.raw, got, valid, tc.want, tc.valid)
		}
	}
}
