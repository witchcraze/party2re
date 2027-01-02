package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/casino"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/exile"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/rescue"
	"github.com/witchcraze/party2re/internal/runhost"
	"github.com/witchcraze/party2re/internal/validation"
	"github.com/witchcraze/party2re/internal/valkey"
)

// Config centralizes all application configuration and environment parameter parsing.
type Config struct {
	DB     database.Config
	Valkey valkey.Config
	Server struct {
		Addr           string
		TrustedProxies string
		PublicBaseURL  string
	}
	Admin struct {
		APIKey string
	}
	CORS struct {
		AllowedOrigins string
	}
	Player struct {
		MaxPlayers int
	}
	Home struct {
		CompanionPhraseLimit int
		LetterLogLimit       int
		LetterMaxLength      int
		LetterWait           time.Duration
		SleepBase            time.Duration
	}
	Exile    exile.Waits
	PlaceLog placelog.Config
	// PlaceMemberTTL is the legacy $limit_member_time.
	PlaceMemberTTL time.Duration
	// ActionWait is the legacy $act_time applied after successful commands; zero lets the next one follow at once.
	ActionWait time.Duration
	// KickWait is the action wait a kick imposes.
	KickWait time.Duration
	// RoomIdle bounds idle rooms and runs.
	RoomIdle timer.RoomIdle
	// BattleSpeeds and CasinoSpeeds are the waits of the legacy %speeds options, keyed by option.
	BattleSpeeds map[int]time.Duration
	CasinoSpeeds map[casino.RoomSpeed]time.Duration
	// RescuePenalty is the sleep a rescue adds.
	RescuePenalty time.Duration
	// AssetPacks are the directories of image packs, the first with the highest priority.
	AssetPacks []string
	// PackHours are the packs the top page shows first by the hour, in the order of the hours.
	PackHours []assets.Hour
	// InactivityRetention is the legacy $auto_delete_day; zero disables inactivity deletion.
	InactivityRetention time.Duration
}

// ConfigFromEnv loads the complete configuration from environment variables.
func ConfigFromEnv() (Config, error) {
	dbCfg, err := database.ConfigFromEnvironment()
	if err != nil {
		return Config{}, err
	}

	adminKey := os.Getenv("PARTY2_ADMIN_API_KEY")
	if adminKey == "" {
		adminKey = os.Getenv("ADMIN_API_KEY")
	}

	trustedProxies := strings.TrimSpace(os.Getenv("PARTY2_TRUSTED_PROXIES"))
	if trustedProxies != "" {
		if _, err := http.ParseTrustedProxies(trustedProxies); err != nil {
			return Config{}, fmt.Errorf("invalid PARTY2_TRUSTED_PROXIES: %w", err)
		}
	}

	publicBaseURL, err := parsePublicBaseURL(os.Getenv("PARTY2_PUBLIC_BASE_URL"))
	if err != nil {
		return Config{}, err
	}

	const defaultMaxPlayers = 999
	maxPlayers := defaultMaxPlayers
	if val := strings.TrimSpace(os.Getenv("PARTY2_MAX_PLAYERS")); val != "" {
		parsed, err := strconv.Atoi(val)
		if err != nil {
			return Config{}, fmt.Errorf("invalid PARTY2_MAX_PLAYERS: %w", err)
		}
		maxPlayers = parsed
	}

	sleepBase, err := parseSleepSeconds("PARTY2_HOME_SLEEP_BASE_SECONDS", os.Getenv("PARTY2_HOME_SLEEP_BASE_SECONDS"), home.DefaultBaseSleepDuration, home.MaxBaseSleepDuration)
	if err != nil {
		return Config{}, err
	}
	rescuePenalty, err := parseSleepSeconds("PARTY2_RESCUE_SLEEP_SECONDS", os.Getenv("PARTY2_RESCUE_SLEEP_SECONDS"), rescue.DefaultPenalty, rescue.MaxPenalty)
	if err != nil {
		return Config{}, err
	}

	inactivityRetention, err := parseInactivityRetention(os.Getenv("PARTY2_INACTIVITY_DELETE_ENABLED"), os.Getenv("PARTY2_INACTIVITY_RETENTION_DAYS"))
	if err != nil {
		return Config{}, err
	}

	packHours, err := parsePackHours(os.Getenv("PARTY2_PACK_HOURS"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid PARTY2_PACK_HOURS: %w", err)
	}

	return Config{
		DB:     dbCfg,
		Valkey: valkey.ConfigFromEnvironment(),
		Server: struct {
			Addr           string
			TrustedProxies string
			PublicBaseURL  string
		}{
			Addr:           resolveServerAddr(),
			TrustedProxies: trustedProxies,
			PublicBaseURL:  publicBaseURL,
		},
		Admin: struct{ APIKey string }{
			APIKey: strings.TrimSpace(adminKey),
		},
		CORS: struct{ AllowedOrigins string }{
			AllowedOrigins: os.Getenv("PARTY2_CORS_ORIGINS"),
		},
		Player: struct{ MaxPlayers int }{
			MaxPlayers: maxPlayers,
		},
		Home: struct {
			CompanionPhraseLimit int
			LetterLogLimit       int
			LetterMaxLength      int
			LetterWait           time.Duration
			SleepBase            time.Duration
		}{
			CompanionPhraseLimit: resolvePositiveInt("PARTY2_HOME_COMPANION_PHRASE_LIMIT", os.Getenv("PARTY2_HOME_COMPANION_PHRASE_LIMIT"), home.DefaultCompanionPhraseLimit),
			LetterLogLimit:       resolvePositiveInt("PARTY2_HOME_LETTER_LOG_LIMIT", os.Getenv("PARTY2_HOME_LETTER_LOG_LIMIT"), home.DefaultLetterLogLimit),
			LetterMaxLength:      resolvePositiveInt("PARTY2_HOME_LETTER_MAX_LENGTH", os.Getenv("PARTY2_HOME_LETTER_MAX_LENGTH"), home.DefaultLetterMaxLength),
			LetterWait:           resolvePeriod("PARTY2_HOME_LETTER_WAIT_SECONDS", os.Getenv("PARTY2_HOME_LETTER_WAIT_SECONDS"), home.DefaultLetterWait, time.Second),
			SleepBase:            sleepBase,
		},
		Exile: exile.Waits{
			GuiltySleep:    resolvePeriod("PARTY2_EXILE_GUILTY_SLEEP_SECONDS", os.Getenv("PARTY2_EXILE_GUILTY_SLEEP_SECONDS"), exile.DefaultWaits().GuiltySleep, time.Second),
			AcquittalSleep: resolvePeriod("PARTY2_EXILE_ACQUITTAL_SLEEP_SECONDS", os.Getenv("PARTY2_EXILE_ACQUITTAL_SLEEP_SECONDS"), exile.DefaultWaits().AcquittalSleep, time.Second),
			CancelWait:     resolvePeriod("PARTY2_EXILE_CANCEL_WAIT_SECONDS", os.Getenv("PARTY2_EXILE_CANCEL_WAIT_SECONDS"), exile.DefaultWaits().CancelWait, time.Second),
		},
		ActionWait: resolveActionWait(os.Getenv("PARTY2_ACTION_WAIT_SECONDS")),
		KickWait:   resolvePeriod("PARTY2_KICK_WAIT_SECONDS", os.Getenv("PARTY2_KICK_WAIT_SECONDS"), timer.DefaultKickWait, time.Second),
		RoomIdle: timer.RoomIdle{
			Timeout: resolvePeriod("PARTY2_ROOM_IDLE_SECONDS", os.Getenv("PARTY2_ROOM_IDLE_SECONDS"), timer.DefaultIdleTimeout, time.Second),
			Sleep:   resolvePeriod("PARTY2_ROOM_IDLE_SLEEP_SECONDS", os.Getenv("PARTY2_ROOM_IDLE_SLEEP_SECONDS"), timer.DefaultIdleSleep, time.Second),
		},
		BattleSpeeds: resolveSpeeds("PARTY2_BATTLE_SPEED_SECONDS", os.Getenv("PARTY2_BATTLE_SPEED_SECONDS"), runhost.SpeedOptions),
		CasinoSpeeds: resolveSpeeds("PARTY2_CASINO_SPEED_SECONDS", os.Getenv("PARTY2_CASINO_SPEED_SECONDS"), [3]casino.RoomSpeed{casino.SpeedFast, casino.SpeedNormal, casino.SpeedSlow}),
		PlaceLog: placelog.Config{
			Limit: resolvePositiveInt("PARTY2_PLACE_LOG_LIMIT", os.Getenv("PARTY2_PLACE_LOG_LIMIT"), placelog.DefaultLimit),
			TTL:   resolvePeriod("PARTY2_PLACE_LOG_TTL_HOURS", os.Getenv("PARTY2_PLACE_LOG_TTL_HOURS"), placelog.DefaultTTL, time.Hour),
		},
		PlaceMemberTTL:      resolvePeriod("PARTY2_PLACE_MEMBER_SECONDS", os.Getenv("PARTY2_PLACE_MEMBER_SECONDS"), placelog.DefaultMemberTTL, time.Second),
		RescuePenalty:       rescuePenalty,
		InactivityRetention: inactivityRetention,
		AssetPacks:          parseAssetPacks(os.Getenv("PARTY2_ASSET_PACKS")),
		PackHours:           packHours,
	}, nil
}

// parseAssetPacks keeps an empty entry, which no directory matches, so that a stray comma stops startup.
func parseAssetPacks(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	dirs := strings.Split(raw, ",")
	for i, dir := range dirs {
		dirs[i] = strings.TrimSpace(dir)
	}
	return dirs
}

// parsePackHours reads pairs such as 4:dewdrop,16:lantern and sorts them by the hour.
func parsePackHours(raw string) ([]assets.Hour, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var hours []assets.Hour
	for pair := range strings.SplitSeq(raw, ",") {
		from, pack, _ := strings.Cut(pair, ":")
		hour, err := strconv.Atoi(strings.TrimSpace(from))
		pack = strings.TrimSpace(pack)
		if err != nil || hour < 0 || hour > 23 || pack == "" {
			return nil, fmt.Errorf("expected an hour from 0 to 23, a colon and a pack ID, got %s", pair)
		}
		if slices.ContainsFunc(hours, func(h assets.Hour) bool { return h.From == hour }) {
			return nil, fmt.Errorf("hour %d is given twice", hour)
		}
		hours = append(hours, assets.Hour{From: hour, Pack: pack})
	}
	slices.SortFunc(hours, func(a, b assets.Hour) int { return a.From - b.From })
	return hours, nil
}

// parsePublicBaseURL returns the URL without a trailing slash; empty disables share pages.
func parsePublicBaseURL(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	port := 443
	if err == nil && u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
	}
	// The preview URL must remain a single CSP host-source.
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.HasSuffix(u.Host, ":") || port < 1 || port > 65535 ||
		strings.ContainsFunc(u.Host, func(r rune) bool { return r == '*' || r == '%' || r > unicode.MaxASCII }) ||
		strings.ContainsAny(raw, "?#'"+validation.CSPDelimiters) || validation.ContainsWhitespace(raw) {
		return "", errors.New("PARTY2_PUBLIC_BASE_URL must be an absolute https URL with an ASCII non-wildcard host, no IPv6 zone and a port of 1-65535 if any, and without credentials, query, fragment, whitespace, single quotes, semicolons or commas")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// parseInactivityRetention never falls back to a default period: deletion is permanent.
func parseInactivityRetention(rawEnabled, rawDays string) (time.Duration, error) {
	val := strings.TrimSpace(rawEnabled)
	if val == "" {
		return 0, nil
	}
	enabled, err := strconv.ParseBool(val)
	if err != nil {
		return 0, fmt.Errorf("invalid PARTY2_INACTIVITY_DELETE_ENABLED %q: want true or false", val)
	}
	if !enabled {
		return 0, nil
	}
	const day = 24 * time.Hour
	days, err := strconv.ParseInt(strings.TrimSpace(rawDays), 10, 64)
	if err != nil || days <= 0 || days > math.MaxInt64/int64(day) {
		return 0, fmt.Errorf("invalid PARTY2_INACTIVITY_RETENTION_DAYS %q: inactivity deletion needs a positive integer number of days", rawDays)
	}
	return time.Duration(days) * day, nil
}

// parseSleepSeconds fails startup on invalid input (#1123) because sleep timers must stay representable.
func parseSleepSeconds(name, raw string, def, limit time.Duration) (time.Duration, error) {
	val := strings.TrimSpace(raw)
	if val == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(val, 10, 64)
	if err != nil || n <= 0 || n > int64(limit/time.Second) {
		return 0, fmt.Errorf("invalid %s %q: want a positive integer number of seconds up to %d", name, val, int64(limit/time.Second))
	}
	return time.Duration(n) * time.Second, nil
}

// resolvePositiveInt falls back to the default instead of failing startup, as approved in #1125 and #1126.
func resolvePositiveInt(name, raw string, def int) int {
	val := strings.TrimSpace(raw)
	if val == "" {
		return def
	}
	parsed, err := strconv.Atoi(val)
	if err != nil || parsed <= 0 {
		slog.Warn("invalid "+name+"; using default", slog.String("value", val), slog.Int("default", def))
		return def
	}
	return parsed
}

// maxPeriod keeps configured periods representable as durations and as absolute deadlines.
const maxPeriod = math.MaxInt32 * time.Second

// resolvePeriod is resolvePositiveInt for a period in whole units up to maxPeriod.
func resolvePeriod(name, raw string, def, unit time.Duration) time.Duration {
	n := resolvePositiveInt(name, raw, int(def/unit))
	if n > int(maxPeriod/unit) {
		slog.Warn("invalid "+name+"; using default", slog.Int("value", n), slog.Int("default", int(def/unit)))
		return def
	}
	return time.Duration(n) * unit
}

// resolveActionWait is resolvePeriod, except that 0 turns the wait off.
func resolveActionWait(raw string) time.Duration {
	if strings.TrimSpace(raw) == "0" {
		return 0
	}
	return resolvePeriod("PARTY2_ACTION_WAIT_SECONDS", raw, playercontext.DefaultActionWait, time.Second)
}

// resolveSpeeds reads the seconds of the three speed options in order. It returns
// nil, which makes each option wait its own number of seconds, unless every value is valid.
func resolveSpeeds[K ~int](name, raw string, options [3]K) map[K]time.Duration {
	val := strings.TrimSpace(raw)
	if val == "" {
		return nil
	}
	fields := strings.Split(val, ",")
	speeds := make(map[K]time.Duration, len(options))
	for i, field := range fields {
		n, err := strconv.Atoi(strings.TrimSpace(field))
		if err != nil || n <= 0 || n > int(maxPeriod/time.Second) || len(fields) != len(options) {
			slog.Warn("invalid "+name+"; using default", slog.String("value", val), slog.Any("default", options))
			return nil
		}
		speeds[options[i]] = time.Duration(n) * time.Second
	}
	return speeds
}

func configureLogging(w io.Writer, rawLevel string) logging.Logger {
	raw := strings.TrimSpace(rawLevel)
	logLevel, valid := resolveLogLevel(raw)
	logger, handler := logging.NewJSONWithHandler(w, logLevel)
	slog.SetDefault(slog.New(handler))
	if !valid {
		slog.Warn("invalid PARTY2_LOG_LEVEL; using default", slog.String("value", raw), slog.String("default", logLevel.String()))
	}
	return logger
}

func resolveLogLevel(raw string) (slog.Level, bool) {
	level := slog.LevelInfo
	if val := strings.TrimSpace(raw); val != "" {
		if err := level.UnmarshalText([]byte(val)); err != nil {
			return level, false
		}
	}
	return level, true
}

func resolveServerAddr() string {
	if addr := os.Getenv("PARTY2_ADDR"); addr != "" {
		return addr
	}
	if addr := os.Getenv("ADDR"); addr != "" {
		return addr
	}
	port := os.Getenv("PARTY2_PORT")
	if port == "" {
		port = os.Getenv("PORT")
	}
	if port == "" {
		port = "8080"
	}
	if !strings.HasPrefix(port, ":") {
		return ":" + port
	}
	return port
}
