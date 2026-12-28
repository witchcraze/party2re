package player

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

const testPlayerPassword = "testpassword123"

// prehashedPlayerTemplate hashes testPlayerPassword once at production bcrypt cost
// for stub unit tests that need a valid player fixture without testing hash generation.
var prehashedPlayerTemplate = sync.OnceValues(func() (coreplayer.Player, error) {
	return coreplayer.New("template", testPlayerPassword, time.Now())
})

func newPrehashedTestPlayer(t *testing.T, username string, now time.Time) coreplayer.Player {
	t.Helper()
	p, err := prehashedPlayerTemplate()
	if err != nil {
		t.Fatal(err)
	}
	p.ID = id.New()
	p.Username = username
	p.CreatedAt = now
	p.UpdatedAt = now
	p.BannedAt = nil
	return p
}

type playerRepositoryStub struct {
	mu                 sync.Mutex
	value              coreplayer.Player
	players            []coreplayer.Player
	saveErr            error
	usernameErr        error
	findByIDErr        error
	deleteErr          error
	listErr            error
	banErr             error
	countActiveErr     error
	activeCount        *int
	lockErr            error
	passwordErr        error
	loginIP            string
	loginAt            time.Time
	updateLastLoginErr error
	onUpdateLastLogin  func()
}

func (r *playerRepositoryStub) Save(_ context.Context, p coreplayer.Player) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.saveErr != nil {
		return r.saveErr
	}
	r.players = append(r.players, p)
	return nil
}

func (r *playerRepositoryStub) CountActive(context.Context) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.countActiveErr != nil {
		return 0, r.countActiveErr
	}
	if r.activeCount != nil {
		return *r.activeCount, nil
	}
	count := 0
	for _, p := range r.players {
		if p.BannedAt == nil {
			count++
		}
	}
	if r.value.ID != "" && r.value.BannedAt == nil {
		count++
	}
	return count, nil
}

func (r *playerRepositoryStub) LockRegistrationForUpdate(context.Context) error {
	return r.lockErr
}

func (r *playerRepositoryStub) FindByUsername(context.Context, string) (coreplayer.Player, error) {
	if r.usernameErr != nil {
		return coreplayer.Player{}, r.usernameErr
	}
	if r.value.ID == "" && r.value.Username == "" {
		return coreplayer.Player{}, coreplayer.ErrPlayerNotFound
	}
	return r.value, nil
}

func (r *playerRepositoryStub) FindByID(context.Context, string) (coreplayer.Player, error) {
	if r.findByIDErr != nil {
		return coreplayer.Player{}, r.findByIDErr
	}
	return r.value, nil
}

func (r *playerRepositoryStub) FindByIDForUpdate(ctx context.Context, id string) (coreplayer.Player, error) {
	return r.FindByID(ctx, id)
}

func (r *playerRepositoryStub) Delete(context.Context, string) error {
	if r.deleteErr != nil {
		return r.deleteErr
	}
	r.value = coreplayer.Player{}
	return nil
}

func (r *playerRepositoryStub) List(ctx context.Context, sort string) ([]coreplayer.Player, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}
	if len(r.players) > 0 {
		return r.players, nil
	}
	if r.value.ID != "" {
		return []coreplayer.Player{r.value}, nil
	}
	return nil, nil
}

func (r *playerRepositoryStub) UpdateBannedAt(ctx context.Context, id string, bannedAt *time.Time) error {
	if r.banErr != nil {
		return r.banErr
	}
	if r.value.ID == id {
		r.value.BannedAt = bannedAt
	}
	return nil
}

func (r *playerRepositoryStub) UpdateLastLogin(ctx context.Context, id string, ip string, at time.Time) error {
	r.loginIP = ip
	r.loginAt = at
	if r.value.ID == id {
		r.value.LastIP = ip
		r.value.UpdatedAt = at
	}
	if r.onUpdateLastLogin != nil {
		r.onUpdateLastLogin()
	}
	return r.updateLastLoginErr
}

func (r *playerRepositoryStub) UpdatePasswordHash(_ context.Context, id, hash string) error {
	if r.passwordErr != nil {
		return r.passwordErr
	}
	if r.value.ID == id {
		r.value.PasswordHash = hash
	}
	return nil
}

type sessionRepositoryStub struct {
	value         coreplayer.Session
	saveErr       error
	findErr       error
	revokeErr     error
	revokeCalled  bool
	deleteByIDErr error
	kept          []string // keepID of each RevokeOthers call
}

func (r *sessionRepositoryStub) Save(_ context.Context, s coreplayer.Session) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.value = s
	return nil
}

func (r *sessionRepositoryStub) FindByID(context.Context, string) (coreplayer.Session, error) {
	if r.findErr != nil {
		return coreplayer.Session{}, r.findErr
	}
	if r.value.ID == "" {
		return coreplayer.Session{}, coreplayer.ErrInvalidSession
	}
	return r.value, nil
}

func (r *sessionRepositoryStub) Revoke(context.Context, string) error {
	r.revokeCalled = true
	return r.revokeErr
}

func TestLogoutRejectsPATBeforeRevoke(t *testing.T) {
	sessions := &sessionRepositoryStub{}
	svc, err := NewService(&playerRepositoryStub{}, sessions, WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"p2_sk_example", "  p2_sk_example  "} {
		if err := svc.Logout(t.Context(), token); !errors.Is(err, coreplayer.ErrInvalidSession) || sessions.revokeCalled {
			t.Fatalf("Logout error = %v, revoke called = %t", err, sessions.revokeCalled)
		}
	}
}

func (r *sessionRepositoryStub) DeleteByPlayerID(context.Context, string) error {
	if r.deleteByIDErr != nil {
		return r.deleteByIDErr
	}
	r.value = coreplayer.Session{}
	return nil
}

func (r *sessionRepositoryStub) RevokeOthers(_ context.Context, _, keepID string) error {
	r.kept = append(r.kept, keepID)
	return r.revokeErr
}

func TestRegisterLogsStructuredSafeOperation(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	logger := logging.NewJSON(&output, slog.LevelInfo)
	service, err := NewService(&playerRepositoryStub{}, &sessionRepositoryStub{}, WithCharacterService(&charServiceStub{}), WithTransactionProvider(&txProviderStub{}), WithLogger(logger))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := service.Register(context.Background(), "alice", "password-value!", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"}); err != nil {
		t.Fatal(err)
	}

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("decode log output: %v", err)
	}
	if record["operation"] != "player.register" {
		t.Fatalf("operation = %#v", record["operation"])
	}
	if record["username"] != "alice" {
		t.Fatalf("username = %#v", record["username"])
	}
	if strings.Contains(output.String(), "password-value!") {
		t.Fatalf("log contains password: %s", output.String())
	}
}

func TestLoginFailureDoesNotLogAuthenticationValues(t *testing.T) {
	t.Parallel()
	value := newPrehashedTestPlayer(t, "alice", time.Now())
	var output bytes.Buffer
	logger := logging.NewJSON(&output, slog.LevelInfo)
	service, err := NewService(&playerRepositoryStub{value: value}, &sessionRepositoryStub{}, WithLogger(logger), WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := service.Login(context.Background(), "alice", "wrong-password"); !errors.Is(err, coreplayer.ErrAuthentication) {
		t.Fatalf("login error = %v", err)
	}
	logOutput := output.String()
	if !strings.Contains(logOutput, `"operation":"player.login"`) {
		t.Fatalf("log does not contain operation: %s", logOutput)
	}
	for _, secret := range []string{"wrong-password", testPlayerPassword} {
		if strings.Contains(logOutput, secret) {
			t.Fatalf("log contains authentication value %q: %s", secret, logOutput)
		}
	}
	if strings.Contains(logOutput, "session") && strings.Contains(logOutput, "session_id") {
		t.Fatalf("log contains session field: %s", logOutput)
	}
}

func TestLoginLookupErrors(t *testing.T) {
	t.Parallel()
	lookupErr := errors.New("database unavailable")
	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"missing owner", fmt.Errorf("lookup: %w", coreplayer.ErrPlayerNotFound), coreplayer.ErrAuthentication},
		{"failed lookup", lookupErr, lookupErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sessions := &sessionRepositoryStub{}
			svc, err := NewService(&playerRepositoryStub{usernameErr: tc.err}, sessions, WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.Login(context.Background(), "alice", testPlayerPassword); !errors.Is(err, tc.want) || sessions.value.ID != "" {
				t.Fatalf("Login error = %v, want %v; saved session = %t", err, tc.want, sessions.value.ID != "")
			}
		})
	}
}

func TestLogoutDoesNotLogSessionValue(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	logger := logging.NewJSON(&output, slog.LevelInfo)
	service, err := NewService(&playerRepositoryStub{}, &sessionRepositoryStub{}, WithLogger(logger), WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	if err := service.Logout(context.Background(), "session-value"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "session-value") {
		t.Fatalf("log contains session value: %s", output.String())
	}
}

func TestLoginSuccessCreatesActiveSession(t *testing.T) {
	t.Parallel()
	player := newPrehashedTestPlayer(t, "bob", time.Now())
	sessions := &sessionRepositoryStub{}
	service, err := NewService(&playerRepositoryStub{value: player}, sessions, WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	session, err := service.Login(context.Background(), "bob", testPlayerPassword)
	if err != nil {
		t.Fatalf("Login() unexpected error: %v", err)
	}
	if session.ID == "" || session.PlayerID != player.ID {
		t.Fatalf("Login() session = %#v", session)
	}
}

func TestAuthenticateReturnsPlayerForActiveSession(t *testing.T) {
	t.Parallel()
	player := newPrehashedTestPlayer(t, "carol", time.Now())
	sessions := &sessionRepositoryStub{}
	service, err := NewService(&playerRepositoryStub{value: player}, sessions, WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	// Login to create a real active session.
	session, err := service.Login(context.Background(), "carol", testPlayerPassword)
	if err != nil {
		t.Fatal(err)
	}

	got, err := service.Authenticate(context.Background(), session.ID)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if got.ID != player.ID {
		t.Fatalf("Authenticate() player = %#v, want %#v", got, player)
	}
}

func TestAuthenticateRejectsExpiredSession(t *testing.T) {
	t.Parallel()
	player := newPrehashedTestPlayer(t, "dave", time.Now())
	sessions := &sessionRepositoryStub{}
	service, err := NewService(&playerRepositoryStub{value: player}, sessions, WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	// Manually insert an already-expired session by manipulating stub.
	expiredSession, _ := coreplayer.NewSession(player.ID, time.Now().Add(-8*24*time.Hour), SessionDuration)
	sessions.value = expiredSession

	if _, err := service.Authenticate(context.Background(), expiredSession.ID); !errors.Is(err, coreplayer.ErrAuthentication) {
		t.Fatalf("Authenticate(expired) error = %v, want %v", err, coreplayer.ErrAuthentication)
	}
}

type charServiceStub struct {
	char      *corecharacter.Character
	createErr error
	findErr   error
	deleteErr error
	deleted   []string
}

func (c *charServiceStub) CreateWithOptions(context.Context, string, string, corecharacter.CreationOptions) (corecharacter.Character, error) {
	if c.createErr != nil {
		return corecharacter.Character{}, c.createErr
	}
	return corecharacter.Character{}, nil
}

func (c *charServiceStub) GetForPlayer(ctx context.Context, playerID string) (corecharacter.Character, error) {
	if c.findErr != nil {
		return corecharacter.Character{}, c.findErr
	}
	if c.char == nil {
		return corecharacter.Character{}, corecharacter.ErrNotFound
	}
	return *c.char, nil
}

func (c *charServiceStub) DeleteByPlayerID(ctx context.Context, playerID string, confirm func(context.Context, string) error) (string, error) {
	if c.deleteErr != nil {
		return "", c.deleteErr
	}
	if c.char != nil {
		c.deleted = append(c.deleted, c.char.ID)
		return c.char.ID, nil
	}
	return "", nil
}

type guildMembershipCleanerStub struct {
	removed []string
	err     error
}

func (s *guildMembershipCleanerStub) RemoveFromGuilds(ctx context.Context, characterIDs ...string) error {
	if s.err != nil {
		return s.err
	}
	s.removed = append(s.removed, characterIDs...)
	return nil
}

type txProviderStub struct {
	committed bool
	called    bool
	err       error
}

func (t *txProviderStub) RunInTx(ctx context.Context, fn func(ctx context.Context) error) error {
	t.called = true
	if t.err != nil {
		return t.err
	}
	err := fn(ctx)
	t.committed = err == nil
	return err
}

func TestDeleteAccount(t *testing.T) {
	t.Parallel()
	player := newPrehashedTestPlayer(t, "eve", time.Now())
	players := &playerRepositoryStub{value: player}
	sessions := &sessionRepositoryStub{
		value: coreplayer.Session{ID: "sess-eve", PlayerID: player.ID},
	}

	service, err := NewService(players, sessions, WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("rejects deletion with empty password", func(t *testing.T) {
		err := service.DeleteAccount(context.Background(), player.ID, "")
		if !errors.Is(err, coreplayer.ErrAuthentication) {
			t.Fatalf("expected ErrAuthentication, got %v", err)
		}
		if players.value.ID == "" || sessions.value.ID == "" {
			t.Fatalf("empty password must not delete player or sessions")
		}
	})

	t.Run("rejects deletion with invalid password", func(t *testing.T) {
		err := service.DeleteAccount(context.Background(), player.ID, "wrongpassword")
		if !errors.Is(err, coreplayer.ErrAuthentication) {
			t.Fatalf("expected ErrAuthentication, got %v", err)
		}
		if players.value.ID == "" || sessions.value.ID == "" {
			t.Fatalf("invalid password must not delete player or sessions")
		}
	})

	t.Run("successfully deletes account with correct password", func(t *testing.T) {
		err := service.DeleteAccount(context.Background(), player.ID, testPlayerPassword)
		if err != nil {
			t.Fatalf("DeleteAccount failed: %v", err)
		}
		if players.value.ID != "" {
			t.Errorf("expected player to be cleared from repository")
		}
		if sessions.value.ID != "" {
			t.Errorf("expected player sessions to be cleared from repository")
		}
	})
}

type apiTokenRepositoryStub struct {
	tokens         map[string]coreplayer.APIToken // by player
	lastUsedCalls  map[string]time.Time
	deletedPlayers []string
	saveErr        error
	findErr        error
	deleteErr      error
}

func newAPITokenRepositoryStub() *apiTokenRepositoryStub {
	return &apiTokenRepositoryStub{
		tokens:        make(map[string]coreplayer.APIToken),
		lastUsedCalls: make(map[string]time.Time),
	}
}

func (r *apiTokenRepositoryStub) Save(_ context.Context, t coreplayer.APIToken) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.tokens[t.PlayerID] = t
	return nil
}

func (r *apiTokenRepositoryStub) FindByTokenHash(_ context.Context, hash string) (coreplayer.APIToken, error) {
	if r.findErr != nil {
		return coreplayer.APIToken{}, r.findErr
	}
	for _, t := range r.tokens {
		if t.TokenHash == hash {
			return t, nil
		}
	}
	return coreplayer.APIToken{}, coreplayer.ErrAPITokenNotFound
}

func (r *apiTokenRepositoryStub) FindByPlayerID(_ context.Context, playerID string) (coreplayer.APIToken, error) {
	if t, ok := r.tokens[playerID]; ok {
		return t, nil
	}
	return coreplayer.APIToken{}, coreplayer.ErrAPITokenNotFound
}

func (r *apiTokenRepositoryStub) TouchLastUsed(_ context.Context, hash string, lastUsed time.Time) error {
	r.lastUsedCalls[hash] = lastUsed
	return nil
}

func (r *apiTokenRepositoryStub) DeleteByPlayerID(_ context.Context, playerID string) error {
	if r.deleteErr != nil {
		return r.deleteErr
	}
	r.deletedPlayers = append(r.deletedPlayers, playerID)
	delete(r.tokens, playerID)
	return nil
}

func TestAPITokenServiceLifecycleAndDualAuthentication(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)
	player := newPrehashedTestPlayer(t, "bob", now)
	players := &playerRepositoryStub{value: player}
	sessions := &sessionRepositoryStub{
		value: coreplayer.Session{ID: "sess-bob", PlayerID: player.ID, ExpiresAt: now.Add(24 * time.Hour)},
	}
	tokenRepo := newAPITokenRepositoryStub()

	var logs bytes.Buffer
	service, err := NewService(players, sessions, WithAPITokenRepository(tokenRepo), WithLogger(logging.NewJSON(&logs, slog.LevelInfo)), WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return now }

	ctx := context.Background()

	// 1. Create Token
	token, plaintext, err := service.IssueAPIToken(ctx, player.ID, nil)
	if err != nil {
		t.Fatalf("IssueAPIToken error: %v", err)
	}
	if !strings.HasPrefix(plaintext, "p2_sk_") {
		t.Errorf("expected plaintext to start with p2_sk_, got %q", plaintext)
	}
	if !strings.Contains(logs.String(), player.ID) || strings.Contains(logs.String(), plaintext) || strings.Contains(logs.String(), token.TokenHash) {
		t.Errorf("token log must hold the player and neither the secret nor its digest: %s", logs.String())
	}

	// 2. Dual Authenticate with API Token
	authPlayer, err := service.Authenticate(ctx, plaintext)
	if err != nil {
		t.Fatalf("Authenticate with API token failed: %v", err)
	}
	if authPlayer.ID != player.ID {
		t.Errorf("Authenticate player ID mismatch: got %q, want %q", authPlayer.ID, player.ID)
	}
	if _, ok := tokenRepo.lastUsedCalls[token.TokenHash]; !ok {
		t.Error("expected TouchLastUsed to be called for active API token")
	}

	// 3. Dual Authenticate with Interactive Session Token
	authSessionPlayer, err := service.Authenticate(ctx, "sess-bob")
	if err != nil {
		t.Fatalf("Authenticate with session token failed: %v", err)
	}
	if authSessionPlayer.ID != player.ID {
		t.Errorf("Authenticate session player ID mismatch: got %q, want %q", authSessionPlayer.ID, player.ID)
	}

	// 4. Authenticate with invalid API token
	if _, err := service.Authenticate(ctx, "p2_sk_invalidtokenstring"); !errors.Is(err, coreplayer.ErrAuthentication) {
		t.Errorf("expected ErrAuthentication for invalid token, got %v", err)
	}

	// 5. Authenticate with expired API token
	expires := now.Add(time.Minute)
	expired, expiredPlaintext, err := coreplayer.NewAPIToken("expired-owner", &expires, now)
	if err != nil {
		t.Fatal(err)
	}
	tokenRepo.tokens[expired.PlayerID] = expired
	service.now = func() time.Time { return expires }
	if _, err := service.Authenticate(ctx, expiredPlaintext); !errors.Is(err, coreplayer.ErrAuthentication) {
		t.Errorf("expected ErrAuthentication for expired token, got %v", err)
	}
	service.now = func() time.Time { return now }

	// 6. A failed issue keeps the held token; a successful one replaces it
	tokenRepo.saveErr = errors.New("storage")
	if _, _, err := service.IssueAPIToken(ctx, player.ID, nil); err == nil {
		t.Fatal("issue succeeded without storage")
	}
	tokenRepo.saveErr = nil
	if _, err := service.Authenticate(ctx, plaintext); err != nil {
		t.Fatalf("a failed issue ended the held token: %v", err)
	}
	second, secondPlaintext, err := service.IssueAPIToken(ctx, player.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, plaintext); !errors.Is(err, coreplayer.ErrAuthentication) {
		t.Errorf("replaced token still authenticates: %v", err)
	}
	if got, err := service.GetAPIToken(ctx, player.ID); err != nil || got.TokenHash != second.TokenHash {
		t.Errorf("GetAPIToken = %+v, %v; want the new token", got, err)
	}

	// 7. Revoke, also when no token is left
	for range 2 {
		if err := service.RevokeAPIToken(ctx, player.ID); err != nil {
			t.Fatalf("RevokeAPIToken failed: %v", err)
		}
	}
	if _, err := service.Authenticate(ctx, secondPlaintext); !errors.Is(err, coreplayer.ErrAuthentication) {
		t.Errorf("expected ErrAuthentication after revocation, got %v", err)
	}

	// 8. DeleteAccount deletes the player row (SQL also removes its tokens) and then its sessions
	if err := service.DeleteAccount(ctx, player.ID, testPlayerPassword); err != nil {
		t.Fatalf("DeleteAccount failed: %v", err)
	}
	if players.value.ID != "" || sessions.value.ID != "" {
		t.Errorf("expected player and sessions deleted, got player %q session %q", players.value.ID, sessions.value.ID)
	}
}

func TestNewServiceValidation(t *testing.T) {
	t.Parallel()
	players := &playerRepositoryStub{}
	sessions := &sessionRepositoryStub{}

	t.Run("nil players repository returns error", func(t *testing.T) {
		svc, err := NewService(nil, sessions)
		if err == nil || svc != nil {
			t.Fatalf("expected error for nil players, got svc=%v, err=%v", svc, err)
		}
	})

	t.Run("nil sessions repository returns error", func(t *testing.T) {
		svc, err := NewService(players, nil)
		if err == nil || svc != nil {
			t.Fatalf("expected error for nil sessions, got svc=%v, err=%v", svc, err)
		}
	})

	t.Run("nil transaction provider returns error", func(t *testing.T) {
		svc, err := NewService(players, sessions)
		if err == nil || svc != nil {
			t.Fatalf("expected error for nil transaction provider, got svc=%v, err=%v", svc, err)
		}
	})

	t.Run("handles nil and non-nil options cleanly", func(t *testing.T) {
		tx := &txProviderStub{}
		chars := &charServiceStub{}
		tokens := newAPITokenRepositoryStub()

		svc, err := NewService(players, sessions,
			nil,
			WithLogger(nil),
			WithTransactionProvider(tx),
			WithCharacterService(chars),
			WithAPITokenRepository(tokens),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if svc.txProvider != tx {
			t.Errorf("txProvider not set")
		}
		if svc.characters != chars {
			t.Errorf("characters not set")
		}
		if svc.apiTokens != tokens {
			t.Errorf("apiTokens not set")
		}
	})
}

func TestInvalidRegistrationOptionsSkipPlayerCreation(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	tx := &txProviderStub{}
	svc, err := NewService(&playerRepositoryStub{}, &sessionRepositoryStub{},
		WithCharacterService(&charServiceStub{}), WithTransactionProvider(tx),
		WithLogger(logging.NewJSON(&output, slog.LevelInfo)),
		WithNow(func() time.Time {
			t.Fatal("started player creation")
			return time.Time{}
		}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Register(t.Context(), "alice", "password-value!", corecharacter.CreationOptions{Gender: "m"})
	if !errors.Is(err, corecharacter.ErrInvalidStarterJob) || tx.called {
		t.Fatalf("err=%v transaction=%v", err, tx.called)
	}
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil || record["level"] != "WARN" || record["reason"] != "invalid_request" {
		t.Fatalf("unexpected registration log: %s", output.String())
	}
}

func TestRegistrationCredentials(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, password string
		want           error
	}{
		{"alice", strings.Repeat("あ", 14), coreplayer.ErrInvalidPassword},
		{"alice" + strings.Repeat("\n", 10), "alice" + strings.Repeat("\n", 10), coreplayer.ErrInvalidPassword},
		{"alice", strings.Repeat("あ", 14) + "!", nil},
		{"alice", strings.Repeat("あ", 24), nil},
		{"alice", strings.Repeat("あ", 24) + "!", coreplayer.ErrPasswordTooLong},
		{"0", "validpassword12", corecharacter.ErrInvalidName},
		{"123456789", "validpassword12", corecharacter.ErrInvalidName},
	} {
		players := &playerRepositoryStub{}
		svc, err := NewService(players, &sessionRepositoryStub{}, WithCharacterService(&charServiceStub{}), WithTransactionProvider(&txProviderStub{}))
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.Register(t.Context(), tc.name, tc.password, corecharacter.CreationOptions{JobID: "job-01", Gender: "m"})
		if !errors.Is(err, tc.want) || (err != nil && len(players.players) != 0) {
			t.Fatalf("name %q, password bytes %d: err %v, want %v, saved %d", tc.name, len(tc.password), err, tc.want, len(players.players))
		}
	}
}

func TestRegisterErrorBranches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("invalid username returns error", func(t *testing.T) {
		svc, _ := NewService(&playerRepositoryStub{}, &sessionRepositoryStub{}, WithCharacterService(&charServiceStub{}), WithTransactionProvider(&txProviderStub{}))
		_, err := svc.Register(ctx, "", "validpassword12", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"})
		if err == nil {
			t.Fatal("expected error for empty username, got nil")
		}
	})

	t.Run("players.Save returns error", func(t *testing.T) {
		expectedErr := errors.New("db save error")
		players := &playerRepositoryStub{saveErr: expectedErr}
		svc, _ := NewService(players, &sessionRepositoryStub{}, WithCharacterService(&charServiceStub{}), WithTransactionProvider(&txProviderStub{}))
		_, err := svc.Register(ctx, "valid", "validpassword12", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"})
		if !errors.Is(err, expectedErr) {
			t.Fatalf("expected error %v, got %v", expectedErr, err)
		}
	})

	t.Run("population limit threshold reached returns ErrRegistrationLimitReached", func(t *testing.T) {
		players := &playerRepositoryStub{}
		svc, _ := NewService(players, &sessionRepositoryStub{}, WithCharacterService(&charServiceStub{}), WithTransactionProvider(&txProviderStub{}), WithMaxPlayers(2))

		// 1st registration succeeds (0 -> 1)
		p1, err := svc.Register(ctx, "player1", "password1234567", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"})
		if err != nil {
			t.Fatalf("expected player1 to register successfully, got %v", err)
		}
		if p1.Username != "player1" {
			t.Errorf("expected username player1, got %s", p1.Username)
		}

		// 2nd registration succeeds (1 -> 2)
		p2, err := svc.Register(ctx, "player2", "password1234567", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"})
		if err != nil {
			t.Fatalf("expected player2 to register successfully, got %v", err)
		}
		if p2.Username != "player2" {
			t.Errorf("expected username player2, got %s", p2.Username)
		}

		// 3rd registration fails (2 -> reaches limit 2)
		_, err = svc.Register(ctx, "player3", "password1234567", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"})
		if !errors.Is(err, ErrRegistrationLimitReached) {
			t.Fatalf("expected ErrRegistrationLimitReached, got %v", err)
		}

		// Soft-ban player1 frees slot (2 active -> 1 active)
		banTime := time.Now()
		players.players[0].Ban(banTime)

		// Now registration of player3 succeeds (1 -> 2)
		p3, err := svc.Register(ctx, "player3", "password1234567", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"})
		if err != nil {
			t.Fatalf("expected player3 to register after soft-ban freed slot, got %v", err)
		}
		if p3.Username != "player3" {
			t.Errorf("expected username player3, got %s", p3.Username)
		}
	})

	t.Run("population limit 0 or negative is unlimited", func(t *testing.T) {
		activeCount := 1000
		players := &playerRepositoryStub{activeCount: &activeCount}

		// limit 0
		svc0, _ := NewService(players, &sessionRepositoryStub{}, WithCharacterService(&charServiceStub{}), WithTransactionProvider(&txProviderStub{}), WithMaxPlayers(0))
		if _, err := svc0.Register(ctx, "unlim1", "password1234567", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"}); err != nil {
			t.Fatalf("expected limit 0 to be unlimited, got %v", err)
		}

		// limit -1
		svcNeg, _ := NewService(players, &sessionRepositoryStub{}, WithCharacterService(&charServiceStub{}), WithTransactionProvider(&txProviderStub{}), WithMaxPlayers(-1))
		if _, err := svcNeg.Register(ctx, "unlim2", "password1234567", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"}); err != nil {
			t.Fatalf("expected negative limit to be unlimited, got %v", err)
		}
	})

	t.Run("lock or count error is propagated", func(t *testing.T) {
		lockErr := errors.New("lock timeout")
		svcLock, _ := NewService(&playerRepositoryStub{lockErr: lockErr}, &sessionRepositoryStub{}, WithCharacterService(&charServiceStub{}), WithTransactionProvider(&txProviderStub{}), WithMaxPlayers(10))
		if _, err := svcLock.Register(ctx, "user1", "password1234567", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"}); !errors.Is(err, lockErr) {
			t.Fatalf("expected lockErr, got %v", err)
		}

		countErr := errors.New("count failed")
		svcCount, _ := NewService(&playerRepositoryStub{countActiveErr: countErr}, &sessionRepositoryStub{}, WithCharacterService(&charServiceStub{}), WithTransactionProvider(&txProviderStub{}), WithMaxPlayers(10))
		if _, err := svcCount.Register(ctx, "user2", "password1234567", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"}); !errors.Is(err, countErr) {
			t.Fatalf("expected countErr, got %v", err)
		}
	})
}

func TestRegisterPopulationLimit_ConcurrentStress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	initialPlayers := []coreplayer.Player{
		{ID: "p1", Username: "existing1"},
		{ID: "p2", Username: "existing2"},
		{ID: "p3", Username: "existing3"},
	}
	players := &playerRepositoryStub{players: initialPlayers}
	// Limit is 5, currently 3 active players, room for exactly M = 2 more!
	svc, err := NewService(players, &sessionRepositoryStub{}, WithCharacterService(&charServiceStub{}), WithTransactionProvider(&txProviderStub{}), WithMaxPlayers(5))
	if err != nil {
		t.Fatal(err)
	}

	cfg := testutil.ConcurrencyStressConfig{
		Workers:      10,
		OpsPerWorker: 2,
	}

	res := testutil.RunConcurrentStressTest(t, cfg, func(workerID, op int) error {
		username := fmt.Sprintf("w%dop%d", workerID, op)
		_, err := svc.Register(ctx, username, "password1234567", corecharacter.CreationOptions{JobID: "job-01", Gender: "m"})
		return err
	})

	if res.Deadlocks != 0 {
		t.Fatalf("expected 0 deadlocks, got %d", res.Deadlocks)
	}
	// Exactly M = 2 registrations must succeed
	if res.Successes != 2 {
		t.Fatalf("expected exactly 2 successful registrations, got %d (failures: %d)", res.Successes, res.Failures)
	}
	// All remaining 18 must fail
	if res.Failures != 18 {
		t.Fatalf("expected 18 failures, got %d", res.Failures)
	}

	// Final active count must be conserved at exactly 5
	activeCount, err := players.CountActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if activeCount != 5 {
		t.Fatalf("expected final active count 5, got %d", activeCount)
	}
}

func TestLoginErrorBranches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	player := newPrehashedTestPlayer(t, "alice", time.Now())

	t.Run("sessions.Save returns error", func(t *testing.T) {
		t.Parallel()
		expectedErr := errors.New("valkey save error")
		players := &playerRepositoryStub{value: player}
		sessions := &sessionRepositoryStub{saveErr: expectedErr}
		svc, _ := NewService(players, sessions, WithTransactionProvider(txtest.Passthrough{}))

		_, err := svc.Login(ctx, "alice", testPlayerPassword)
		if !errors.Is(err, expectedErr) {
			t.Fatalf("expected error %v, got %v", expectedErr, err)
		}
	})

	t.Run("session creation error when player id is empty", func(t *testing.T) {
		t.Parallel()
		emptyIDPlayer := player
		emptyIDPlayer.ID = ""
		players := &playerRepositoryStub{value: emptyIDPlayer}
		svc, _ := NewService(players, &sessionRepositoryStub{}, WithTransactionProvider(txtest.Passthrough{}))

		_, err := svc.Login(ctx, "alice", testPlayerPassword)
		if !errors.Is(err, coreplayer.ErrInvalidSession) {
			t.Fatalf("expected ErrInvalidSession, got %v", err)
		}
	})
}

func TestLogoutErrorBranches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	expectedErr := errors.New("valkey revoke error")
	sessions := &sessionRepositoryStub{revokeErr: expectedErr}
	svc, _ := NewService(&playerRepositoryStub{}, sessions, WithTransactionProvider(txtest.Passthrough{}))

	err := svc.Logout(ctx, "session-id")
	if !errors.Is(err, expectedErr) {
		t.Fatalf("expected error %v, got %v", expectedErr, err)
	}
}

func TestAuthenticateErrorBranches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Now()

	t.Run("empty or whitespace token returns ErrAuthentication", func(t *testing.T) {
		svc, _ := NewService(&playerRepositoryStub{}, &sessionRepositoryStub{}, WithTransactionProvider(txtest.Passthrough{}))
		for _, tok := range []string{"", "   ", "\t\n"} {
			_, err := svc.Authenticate(ctx, tok)
			if !errors.Is(err, coreplayer.ErrAuthentication) {
				t.Fatalf("expected ErrAuthentication for token %q, got %v", tok, err)
			}
		}
	})

	t.Run("api token prefix with nil apiTokens repo returns ErrAuthentication", func(t *testing.T) {
		svc, _ := NewService(&playerRepositoryStub{}, &sessionRepositoryStub{}, WithTransactionProvider(txtest.Passthrough{}))
		_, err := svc.Authenticate(ctx, coreplayer.APITokenPrefix+"somekey")
		if !errors.Is(err, coreplayer.ErrAuthentication) {
			t.Fatalf("expected ErrAuthentication, got %v", err)
		}
	})
	t.Run("missing and revoked sessions are invalid", func(t *testing.T) {
		sessions := &sessionRepositoryStub{}
		svc, err := NewService(&playerRepositoryStub{}, sessions, WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		svc.now = func() time.Time { return now }
		if _, err := svc.Authenticate(ctx, "unknown"); !errors.Is(err, coreplayer.ErrAuthentication) {
			t.Errorf("missing session: %v", err)
		}
		sessions.value = coreplayer.Session{ID: "revoked", PlayerID: "player-1", ExpiresAt: now.Add(time.Hour), RevokedAt: &now}
		if _, err := svc.Authenticate(ctx, "revoked"); !errors.Is(err, coreplayer.ErrAuthentication) {
			t.Errorf("revoked session: %v", err)
		}
	})

	lookupErr := errors.New("storage unavailable")
	for _, tc := range []struct {
		name          string
		credentialErr error
		ownerErr      error
		banned        bool
		want          error
	}{
		{name: "credential lookup failed", credentialErr: lookupErr, want: lookupErr},
		{name: "owner lookup failed", ownerErr: lookupErr, want: lookupErr},
		{name: "owner not found", ownerErr: fmt.Errorf("lookup: %w", coreplayer.ErrPlayerNotFound), want: coreplayer.ErrAuthentication},
		{name: "owner banned", banned: true, want: coreplayer.ErrPlayerBanned},
	} {
		t.Run(tc.name, func(t *testing.T) {
			players := &playerRepositoryStub{value: coreplayer.Player{ID: "player-1"}, findByIDErr: tc.ownerErr}
			if tc.banned {
				players.value.Ban(now)
			}
			tokens := newAPITokenRepositoryStub()
			tok, plaintext, err := coreplayer.NewAPIToken("player-1", nil, now)
			if err != nil {
				t.Fatal(err)
			}
			if err := tokens.Save(ctx, tok); err != nil {
				t.Fatal(err)
			}
			tokens.findErr = tc.credentialErr
			sessions := &sessionRepositoryStub{
				value:   coreplayer.Session{ID: "sess-1", PlayerID: "player-1", ExpiresAt: now.Add(time.Hour)},
				findErr: tc.credentialErr,
			}
			svc, err := NewService(players, sessions, WithAPITokenRepository(tokens), WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			svc.now = func() time.Time { return now }
			for _, credential := range []string{"sess-1", plaintext} {
				if got, err := svc.Authenticate(ctx, credential); !errors.Is(err, tc.want) || got.ID != "" {
					t.Errorf("Authenticate error = %v, want %v; returned player = %t", err, tc.want, got.ID != "")
				}
			}
			if len(tokens.lastUsedCalls) != 0 {
				t.Error("rejected authentication updated PAT usage")
			}
		})
	}
}

func TestAPITokenServiceErrorBranches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("methods return error when repository is nil", func(t *testing.T) {
		svc, _ := NewService(&playerRepositoryStub{}, &sessionRepositoryStub{}, WithTransactionProvider(txtest.Passthrough{}))

		_, _, err := svc.IssueAPIToken(ctx, "p1", nil)
		if err == nil || !strings.Contains(err.Error(), "not configured") {
			t.Fatalf("expected not configured error, got %v", err)
		}

		_, err = svc.GetAPIToken(ctx, "p1")
		if err == nil || !strings.Contains(err.Error(), "not configured") {
			t.Fatalf("expected not configured error, got %v", err)
		}

		err = svc.RevokeAPIToken(ctx, "p1")
		if err == nil || !strings.Contains(err.Error(), "not configured") {
			t.Fatalf("expected not configured error, got %v", err)
		}
	})

	t.Run("RevokeAPIToken repository revoke error", func(t *testing.T) {
		expectedErr := errors.New("revoke 'secret-value'")
		tokens := newAPITokenRepositoryStub()
		tokens.deleteErr = expectedErr
		var logs bytes.Buffer
		svc, _ := NewService(&playerRepositoryStub{}, &sessionRepositoryStub{}, WithAPITokenRepository(tokens), WithLogger(logging.NewJSON(&logs, slog.LevelInfo)), WithTransactionProvider(txtest.Passthrough{}))

		err := svc.RevokeAPIToken(ctx, "p1")
		if !errors.Is(err, expectedErr) {
			t.Fatalf("expected %v, got %v", expectedErr, err)
		}
		if !strings.Contains(logs.String(), `"player_id":"p1"`) || strings.Contains(logs.String(), "secret-value") {
			t.Errorf("revoke log must hold the player and not the error text: %s", logs.String())
		}
	})
}

func TestDeleteAccountErrorBranches(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	player := newPrehashedTestPlayer(t, "eve", time.Now())

	t.Run("empty playerID returns error", func(t *testing.T) {
		t.Parallel()
		svc, _ := NewService(&playerRepositoryStub{}, &sessionRepositoryStub{}, WithTransactionProvider(txtest.Passthrough{}))
		err := svc.DeleteAccount(ctx, "   ", testPlayerPassword)
		if err == nil || !strings.Contains(err.Error(), "player ID is required") {
			t.Fatalf("expected player ID required error, got %v", err)
		}
	})

	t.Run("players.FindByID returns error", func(t *testing.T) {
		t.Parallel()
		expectedErr := errors.New("player not found in db")
		players := &playerRepositoryStub{findByIDErr: expectedErr}
		svc, _ := NewService(players, &sessionRepositoryStub{}, WithTransactionProvider(txtest.Passthrough{}))

		err := svc.DeleteAccount(ctx, "player-1", testPlayerPassword)
		if !errors.Is(err, expectedErr) {
			t.Fatalf("expected %v, got %v", expectedErr, err)
		}
	})

	t.Run("character deletion failure returns error", func(t *testing.T) {
		t.Parallel()
		players := &playerRepositoryStub{value: player}
		expectedErr := errors.New("char delete failed")
		chars := &charServiceStub{
			char:      &corecharacter.Character{ID: "c1", Name: "Hero"},
			deleteErr: expectedErr,
		}
		sessions := &sessionRepositoryStub{value: coreplayer.Session{ID: "s1", PlayerID: player.ID}}
		svc, _ := NewService(players, sessions, WithCharacterService(chars), WithTransactionProvider(txtest.Passthrough{}))

		err := svc.DeleteAccount(ctx, player.ID, testPlayerPassword)
		if !errors.Is(err, expectedErr) {
			t.Fatalf("expected %v, got %v", expectedErr, err)
		}
		if players.value.ID == "" || sessions.value.ID == "" {
			t.Fatal("a failed character deletion must not delete the player or invalidate sessions")
		}
	})

	t.Run("session invalidation errors after commit are logged but not blocking", func(t *testing.T) {
		t.Parallel()
		players := &playerRepositoryStub{value: player}
		sessions := &sessionRepositoryStub{deleteByIDErr: errors.New("valkey del 'secret-value'")}
		chars := &charServiceStub{
			char: &corecharacter.Character{ID: "c1", Name: "Hero"},
		}

		var logs bytes.Buffer
		svc, _ := NewService(players, sessions, WithCharacterService(chars), WithLogger(logging.NewJSON(&logs, slog.LevelInfo)), WithTransactionProvider(txtest.Passthrough{}))

		err := svc.DeleteAccount(ctx, player.ID, testPlayerPassword)
		if err != nil {
			t.Fatalf("expected success despite non-fatal warnings, got %v", err)
		}
		if err := svc.BanPlayer(ctx, player.ID); err != nil {
			t.Fatalf("ban must not fail on session removal: %v", err)
		}
		if strings.Count(logs.String(), `"cause":"valkey del '[REDACTED]'"`) != 2 {
			t.Errorf("each session failure must be logged redacted: %s", logs.String())
		}
		if len(chars.deleted) != 1 || chars.deleted[0] != "c1" {
			t.Errorf("expected char c1 deleted, got %v", chars.deleted)
		}
	})

	t.Run("players.Delete in transaction returns error", func(t *testing.T) {
		t.Parallel()
		expectedErr := errors.New("tx player delete failed")
		players := &playerRepositoryStub{value: player, deleteErr: expectedErr}
		tx := &txProviderStub{}
		sessions := &sessionRepositoryStub{value: coreplayer.Session{ID: "s1", PlayerID: player.ID}}
		svc, _ := NewService(players, sessions, WithTransactionProvider(tx))

		err := svc.DeleteAccount(ctx, player.ID, testPlayerPassword)
		if !errors.Is(err, expectedErr) {
			t.Fatalf("expected %v, got %v", expectedErr, err)
		}
		if !tx.called {
			t.Error("expected txProvider to be called")
		}
		if sessions.value.ID == "" {
			t.Error("sessions must survive a rolled-back deletion")
		}
	})
}

func TestService_BanPlayer_And_BannedLogin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Now()
	p := newPrehashedTestPlayer(t, "bob", now)

	players := &playerRepositoryStub{value: p}
	sessions := &sessionRepositoryStub{}
	tokens := newAPITokenRepositoryStub()
	chars := &charServiceStub{
		char: &corecharacter.Character{ID: "char-1"},
	}
	guildCleaner := &guildMembershipCleanerStub{}

	svc, err := NewService(players, sessions,
		WithAPITokenRepository(tokens),
		WithCharacterService(chars),
		WithGuildCleaner(guildCleaner),
		WithNow(func() time.Time { return now }),
		WithTransactionProvider(txtest.Passthrough{}),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Successful login with IP
	sess, err := svc.Login(ctx, "bob", testPlayerPassword, "127.0.0.1")
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if sess.PlayerID != p.ID {
		t.Fatalf("expected player ID %s, got %s", p.ID, sess.PlayerID)
	}
	if players.loginIP != "127.0.0.1" {
		t.Errorf("expected loginIP 127.0.0.1, got %q", players.loginIP)
	}

	// Create API Token for testing banned authentication
	token, rawKey, err := svc.IssueAPIToken(ctx, p.ID, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Authenticate succeeds before ban
	sessions.value = sess
	authPlayer, err := svc.Authenticate(ctx, sess.ID)
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	if authPlayer.ID != p.ID {
		t.Errorf("expected player ID %s, got %s", p.ID, authPlayer.ID)
	}

	// Ban the player
	if err := svc.BanPlayer(ctx, p.ID); err != nil {
		t.Fatalf("BanPlayer failed: %v", err)
	}
	if players.value.BannedAt == nil {
		t.Fatal("expected player to be banned in repository")
	}
	if sessions.value.ID != "" {
		t.Fatal("expected active session to be deleted upon ban")
	}
	if len(tokens.tokens) != 0 {
		t.Fatal("expected active API tokens to be deleted upon ban")
	}
	if len(guildCleaner.removed) != 1 || guildCleaner.removed[0] != "char-1" {
		t.Fatalf("expected guild cleaner to be called for character char-1, got %v", guildCleaner.removed)
	}

	// Ban non-playable account (no character) succeeds without calling guild cleaner
	chars.char = nil
	guildCleaner.removed = nil
	if err := svc.BanPlayer(ctx, p.ID); err != nil {
		t.Fatalf("BanPlayer without character failed: %v", err)
	}
	if len(guildCleaner.removed) != 0 {
		t.Fatalf("expected no guild cleaner calls without character, got %v", guildCleaner.removed)
	}

	// Ban empty ID returns error
	if err := svc.BanPlayer(ctx, ""); err == nil {
		t.Fatal("expected error banning empty player ID")
	}

	// Ban nonexistent ID returns error
	players.findByIDErr = errors.New("player not found")
	if err := svc.BanPlayer(ctx, "unknown"); err == nil {
		t.Fatal("expected error banning unknown player")
	}
	players.findByIDErr = nil

	// Login rejected with ErrPlayerBanned
	if _, err := svc.Login(ctx, "bob", testPlayerPassword); !errors.Is(err, coreplayer.ErrPlayerBanned) {
		t.Fatalf("expected ErrPlayerBanned, got %v", err)
	}

	// Active session for banned player rejected with ErrPlayerBanned
	sessions.value = sess
	if _, err := svc.Authenticate(ctx, sess.ID); !errors.Is(err, coreplayer.ErrPlayerBanned) {
		t.Fatalf("expected ErrPlayerBanned on session authenticate, got %v", err)
	}

	// Active PAT for banned player rejected with ErrPlayerBanned
	tokens.Save(ctx, token)
	if _, err := svc.Authenticate(ctx, rawKey); !errors.Is(err, coreplayer.ErrPlayerBanned) {
		t.Fatalf("expected ErrPlayerBanned on PAT authenticate, got %v", err)
	}
}

func TestService_BanPlayerFailsWithoutInvalidatingSessions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newPrehashedTestPlayer(t, "bob", time.Now())
	cleanupErr := errors.New("guild cleanup failed")
	for name, deps := range map[string]struct {
		chars   *charServiceStub
		cleaner *guildMembershipCleanerStub
		want    error
	}{
		"guild cleanup": {&charServiceStub{char: &corecharacter.Character{ID: "c1"}}, &guildMembershipCleanerStub{err: cleanupErr}, cleanupErr},
		"lookup":        {&charServiceStub{findErr: cleanupErr}, &guildMembershipCleanerStub{}, cleanupErr},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tx := &txProviderStub{}
			sessions := &sessionRepositoryStub{value: coreplayer.Session{ID: "s1", PlayerID: p.ID}}
			svc, _ := NewService(&playerRepositoryStub{value: p}, sessions,
				WithCharacterService(deps.chars), WithGuildCleaner(deps.cleaner), WithTransactionProvider(tx),
				WithPlaceLeave(func(context.Context, string) error {
					t.Error("place membership must survive a rolled-back ban")
					return nil
				}))
			if err := svc.BanPlayer(ctx, p.ID); !errors.Is(err, deps.want) || !tx.called {
				t.Fatalf("BanPlayer() = %v (tx %v), want %v inside a transaction", err, tx.called, deps.want)
			}
			if sessions.value.ID == "" {
				t.Fatal("sessions must survive a rolled-back ban")
			}
		})
	}
}

func TestService_ListPlayers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Now()
	p1 := newPrehashedTestPlayer(t, "alice", now)
	p2 := newPrehashedTestPlayer(t, "bob", now)

	players := &playerRepositoryStub{players: []coreplayer.Player{p1, p2}}
	svc, err := NewService(players, &sessionRepositoryStub{}, WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}

	list, err := svc.ListPlayers(ctx, "name")
	if err != nil {
		t.Fatalf("ListPlayers failed: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 players, got %d", len(list))
	}

	// Repository error propagates
	expectedErr := errors.New("db error")
	players.listErr = expectedErr
	if _, err := svc.ListPlayers(ctx, "addr"); !errors.Is(err, expectedErr) {
		t.Fatalf("expected %v, got %v", expectedErr, err)
	}
}

func TestChangePassword(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const next = "new-password-for-eve"
	original := newPrehashedTestPlayer(t, "eve", time.Now())

	t.Run("rejections change nothing", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, current, next string
			want                error
		}{
			{"wrong current password", "wrong-password-12", next, coreplayer.ErrAuthentication},
			{"invalid new password", testPlayerPassword, "short", coreplayer.ErrInvalidPassword},
		} {
			players := &playerRepositoryStub{value: original}
			sessions := &sessionRepositoryStub{}
			service, err := NewService(players, sessions, WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			if err := service.ChangePassword(ctx, original.ID, "caller", tc.current, tc.next); !errors.Is(err, tc.want) {
				t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
			}
			if players.value.PasswordHash != original.PasswordHash || len(sessions.kept) != 0 {
				t.Errorf("%s: hash changed=%v, revocations=%v", tc.name, players.value.PasswordHash != original.PasswordHash, sessions.kept)
			}
		}
	})

	t.Run("only the new password logs in and the caller's session is kept", func(t *testing.T) {
		t.Parallel()
		players := &playerRepositoryStub{value: original}
		sessions := &sessionRepositoryStub{}
		service, err := NewService(players, sessions, WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		if err := service.ChangePassword(ctx, original.ID, "caller", testPlayerPassword, next); err != nil {
			t.Fatal(err)
		}
		if len(sessions.kept) != 1 || sessions.kept[0] != "caller" {
			t.Fatalf("RevokeOthers keep = %v, want [caller]", sessions.kept)
		}
		if _, err := service.Login(ctx, "eve", testPlayerPassword); !errors.Is(err, coreplayer.ErrAuthentication) {
			t.Fatalf("old password login err = %v", err)
		}
		if _, err := service.Login(ctx, "eve", next); err != nil {
			t.Fatalf("new password login: %v", err)
		}
	})

	t.Run("storage failures are reported", func(t *testing.T) {
		t.Parallel()
		storeErr := errors.New("store down")
		for _, tc := range []struct {
			name     string
			players  *playerRepositoryStub
			sessions *sessionRepositoryStub
		}{
			{"lookup", &playerRepositoryStub{findByIDErr: storeErr}, &sessionRepositoryStub{}},
			{"hash update", &playerRepositoryStub{value: original, passwordErr: storeErr}, &sessionRepositoryStub{}},
			{"session revocation", &playerRepositoryStub{value: original}, &sessionRepositoryStub{revokeErr: storeErr}},
		} {
			service, err := NewService(tc.players, tc.sessions, WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			if err := service.ChangePassword(ctx, original.ID, "caller", testPlayerPassword, next); !errors.Is(err, storeErr) {
				t.Errorf("%s: err = %v, want %v", tc.name, err, storeErr)
			}
		}
	})
}

type trackingSessionMapStub struct {
	mu       sync.Mutex
	sessions map[string]coreplayer.Session
	savedIDs []string
}

func newTrackingSessionMapStub() *trackingSessionMapStub {
	return &trackingSessionMapStub{sessions: make(map[string]coreplayer.Session)}
}

func (r *trackingSessionMapStub) Save(_ context.Context, s coreplayer.Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessions[s.ID] = s
	r.savedIDs = append(r.savedIDs, s.ID)
	return nil
}

func (r *trackingSessionMapStub) FindByID(_ context.Context, id string) (coreplayer.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sessions[id]
	if !ok {
		return coreplayer.Session{}, coreplayer.ErrInvalidSession
	}
	return s, nil
}

func (r *trackingSessionMapStub) Revoke(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.sessions[id]; !ok {
		return coreplayer.ErrInvalidSession
	}
	delete(r.sessions, id)
	return nil
}

func (r *trackingSessionMapStub) DeleteByPlayerID(_ context.Context, playerID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, s := range r.sessions {
		if s.PlayerID == playerID {
			delete(r.sessions, id)
		}
	}
	return nil
}

func (r *trackingSessionMapStub) RevokeOthers(_ context.Context, playerID, keepID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, s := range r.sessions {
		if s.PlayerID == playerID && id != keepID {
			delete(r.sessions, id)
		}
	}
	return nil
}

func TestLoginConcurrentPasswordChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const next = "new-password-for-eve"

	t.Run("revokes session opened with old password during concurrent ChangePassword", func(t *testing.T) {
		t.Parallel()
		player := newPrehashedTestPlayer(t, "eve", time.Now())
		players := &playerRepositoryStub{value: player}
		sessions := newTrackingSessionMapStub()
		apiTokens := newAPITokenRepositoryStub()
		svc, err := NewService(players, sessions, WithAPITokenRepository(apiTokens), WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}

		// 1. Owner logs in with old password and holds an API token.
		ownerSession, err := svc.Login(ctx, "eve", testPlayerPassword)
		if err != nil {
			t.Fatalf("owner login: %v", err)
		}
		_, plaintextToken, err := svc.IssueAPIToken(ctx, player.ID, nil)
		if err != nil {
			t.Fatalf("issue api token: %v", err)
		}

		// 2. Interleave ChangePassword after the second login verifies the old password and before sessions.Save.
		var changeErr error
		players.onUpdateLastLogin = func() {
			players.onUpdateLastLogin = nil
			changeErr = svc.ChangePassword(ctx, player.ID, ownerSession.ID, testPlayerPassword, next)
		}

		secondSession, err := svc.Login(ctx, "eve", testPlayerPassword, "127.0.0.1")
		if changeErr != nil {
			t.Fatalf("interleaved ChangePassword: %v", changeErr)
		}
		if !errors.Is(err, coreplayer.ErrAuthentication) || secondSession.ID != "" {
			t.Fatalf("second login = %#v, %v; want empty session and ErrAuthentication", secondSession, err)
		}
		if len(sessions.savedIDs) != 2 {
			t.Fatalf("expected 2 saved sessions, got %d", len(sessions.savedIDs))
		}
		leakedSessionID := sessions.savedIDs[1]
		if _, err := svc.Authenticate(ctx, leakedSessionID); !errors.Is(err, coreplayer.ErrAuthentication) {
			t.Fatalf("authenticate with revoked second session = %v, want ErrAuthentication", err)
		}

		// 3. Owner session and API token survive; ordinary login with new password works.
		if _, err := svc.Authenticate(ctx, ownerSession.ID); err != nil {
			t.Fatalf("owner session should survive: %v", err)
		}
		if _, err := svc.Authenticate(ctx, plaintextToken); err != nil {
			t.Fatalf("api token should survive: %v", err)
		}
		freshSession, err := svc.Login(ctx, "eve", next)
		if err != nil {
			t.Fatalf("ordinary login with new password: %v", err)
		}
		if _, err := svc.Authenticate(ctx, freshSession.ID); err != nil {
			t.Fatalf("authenticate with fresh session: %v", err)
		}
	})

	t.Run("revokes session opened during concurrent BanPlayer", func(t *testing.T) {
		t.Parallel()
		player := newPrehashedTestPlayer(t, "eve", time.Now())
		players := &playerRepositoryStub{value: player}
		sessions := newTrackingSessionMapStub()
		svc, err := NewService(players, sessions, WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		var banErr error
		players.onUpdateLastLogin = func() { banErr = svc.BanPlayer(ctx, player.ID) }

		sess, err := svc.Login(ctx, "eve", testPlayerPassword, "127.0.0.1")
		if banErr != nil {
			t.Fatalf("interleaved BanPlayer: %v", banErr)
		}
		if !errors.Is(err, coreplayer.ErrPlayerBanned) || sess.ID != "" {
			t.Fatalf("Login = %#v, %v; want empty session and ErrPlayerBanned", sess, err)
		}
		if len(sessions.savedIDs) != 1 {
			t.Fatalf("expected 1 saved session, got %d", len(sessions.savedIDs))
		}
		if _, err := sessions.FindByID(ctx, sessions.savedIDs[0]); !errors.Is(err, coreplayer.ErrInvalidSession) {
			t.Fatalf("saved session should have been revoked, FindByID err = %v", err)
		}
	})

	t.Run("revokes session and returns error when post-save FindByID fails", func(t *testing.T) {
		t.Parallel()
		storeErr := errors.New("database unavailable")
		for _, tc := range []struct {
			name        string
			findByIDErr error
			wantErr     error
		}{
			{"storage error", storeErr, storeErr},
			{"missing player", coreplayer.ErrPlayerNotFound, coreplayer.ErrAuthentication},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				player := newPrehashedTestPlayer(t, "eve", time.Now())
				players := &playerRepositoryStub{value: player, findByIDErr: tc.findByIDErr}
				sessions := newTrackingSessionMapStub()
				svc, err := NewService(players, sessions, WithTransactionProvider(txtest.Passthrough{}))
				if err != nil {
					t.Fatal(err)
				}

				sess, err := svc.Login(ctx, "eve", testPlayerPassword)
				if !errors.Is(err, tc.wantErr) || sess.ID != "" {
					t.Fatalf("Login = %#v, %v; want empty session and %v", sess, err, tc.wantErr)
				}
				if len(sessions.savedIDs) != 1 {
					t.Fatalf("expected 1 saved session, got %d", len(sessions.savedIDs))
				}
				if _, err := sessions.FindByID(ctx, sessions.savedIDs[0]); !errors.Is(err, coreplayer.ErrInvalidSession) {
					t.Fatalf("saved session should have been revoked, FindByID err = %v", err)
				}
			})
		}
	})

	t.Run("revokes session with detached context when caller ctx is canceled before post-save FindByID", func(t *testing.T) {
		t.Parallel()
		player := newPrehashedTestPlayer(t, "eve", time.Now())
		loginCtx, cancel := context.WithCancel(ctx)
		players := &playerRepositoryStub{
			value:             player,
			findByIDErr:       context.Canceled,
			onUpdateLastLogin: cancel,
		}
		sessions := newTrackingSessionMapStub()
		svc, err := NewService(players, sessions, WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}

		sess, err := svc.Login(loginCtx, "eve", testPlayerPassword, "127.0.0.1")
		if !errors.Is(err, context.Canceled) || sess.ID != "" {
			t.Fatalf("Login = %#v, %v; want empty session and context.Canceled", sess, err)
		}
		if len(sessions.savedIDs) != 1 {
			t.Fatalf("expected 1 saved session, got %d", len(sessions.savedIDs))
		}
		if _, err := sessions.FindByID(ctx, sessions.savedIDs[0]); !errors.Is(err, coreplayer.ErrInvalidSession) {
			t.Fatalf("saved session should have been revoked despite canceled caller ctx, FindByID err = %v", err)
		}
	})
}

func TestAccountPostCommitCleanup(t *testing.T) {
	for _, action := range []string{"delete", "expire", "ban"} {
		t.Run(action, func(t *testing.T) {
			tx := &txProviderStub{}
			chars := &charServiceStub{char: &corecharacter.Character{ID: "visitor"}}
			ctx, disconnect := context.WithCancel(t.Context())
			defer disconnect()
			var left, cleared []string
			clearState := func(ctx context.Context, id string) error {
				if ctx.Err() != nil {
					t.Error("cleanup stopped with the caller")
				}
				cleared = append(cleared, id)
				return errors.New("Valkey unavailable")
			}
			leave := func(_ context.Context, id string) error {
				disconnect()
				if !tx.committed {
					t.Error("left before commit")
				}
				left = append(left, id)
				return errors.New("Valkey unavailable")
			}
			p := newPrehashedTestPlayer(t, "account", time.Now())
			svc, err := NewService(&playerRepositoryStub{value: p}, &sessionRepositoryStub{}, WithTransactionProvider(tx), WithCharacterService(chars), WithPlaceLeave(leave), WithCharacterStateCleaner(clearState))
			if err != nil {
				t.Fatal(err)
			}
			switch action {
			case "delete":
				err = svc.DeleteAccount(ctx, p.ID, testPlayerPassword)
			case "expire":
				err = svc.ExpireAccount(ctx, p.ID, func(context.Context, string) error { return nil })
			case "ban":
				err = svc.BanPlayer(ctx, p.ID)
			}
			if err != nil || len(left) != 1 || left[0] != "visitor" {
				t.Fatalf("left = %v, error = %v", left, err)
			}
			want := []string{"visitor"}
			if action == "ban" {
				want = nil // a ban keeps the character
			}
			if !slices.Equal(cleared, want) {
				t.Fatalf("cleared = %v, want %v", cleared, want)
			}
		})
	}
}

func TestService_RejectsSystemPrincipalMutations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, targetID := range []string{coreplayer.SystemPlayerID, " system ", "SYSTEM"} {
		t.Run(targetID, func(t *testing.T) {
			t.Parallel()
			players := &playerRepositoryStub{value: coreplayer.Player{ID: coreplayer.SystemPlayerID}}
			sessions := &sessionRepositoryStub{value: coreplayer.Session{ID: "s1", PlayerID: coreplayer.SystemPlayerID}}
			tokens := newAPITokenRepositoryStub()
			tokens.tokens[coreplayer.SystemPlayerID] = coreplayer.APIToken{PlayerID: coreplayer.SystemPlayerID}
			chars := &charServiceStub{char: &corecharacter.Character{ID: "c1"}}
			guildCleaner := &guildMembershipCleanerStub{}
			tx := &txProviderStub{}
			confirmCalled := false

			svc, err := NewService(players, sessions,
				WithAPITokenRepository(tokens),
				WithCharacterService(chars),
				WithGuildCleaner(guildCleaner),
				WithTransactionProvider(tx),
			)
			if err != nil {
				t.Fatal(err)
			}

			if err := svc.DeleteAccount(ctx, targetID, testPlayerPassword); !errors.Is(err, coreplayer.ErrPlayerNotFound) {
				t.Fatalf("DeleteAccount(%q) = %v, want ErrPlayerNotFound", targetID, err)
			}
			if err := svc.BanPlayer(ctx, targetID); !errors.Is(err, coreplayer.ErrPlayerNotFound) {
				t.Fatalf("BanPlayer(%q) = %v, want ErrPlayerNotFound", targetID, err)
			}
			if err := svc.ExpireAccount(ctx, targetID, func(context.Context, string) error {
				confirmCalled = true
				return nil
			}); !errors.Is(err, coreplayer.ErrPlayerNotFound) {
				t.Fatalf("ExpireAccount(%q) = %v, want ErrPlayerNotFound", targetID, err)
			}

			if players.value.ID != coreplayer.SystemPlayerID || players.value.BannedAt != nil {
				t.Fatalf("system player was mutated or deleted: %+v", players.value)
			}
			if sessions.value.ID == "" || len(tokens.tokens) != 1 {
				t.Fatalf("sessions or tokens were cleared: session=%+v tokens=%d", sessions.value, len(tokens.tokens))
			}
			if len(chars.deleted) != 0 || len(guildCleaner.removed) != 0 || confirmCalled || tx.called {
				t.Fatalf("unexpected side effects: deletedChars=%v removedGuilds=%v confirmCalled=%t txCalled=%t",
					chars.deleted, guildCleaner.removed, confirmCalled, tx.called)
			}
		})
	}
}

func TestService_RejectsSystemPrincipalAuthAndCredentials(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)

	for _, targetID := range []string{coreplayer.SystemPlayerID, " system ", "SYSTEM"} {
		t.Run(targetID, func(t *testing.T) {
			t.Parallel()
			sysPlayer := newPrehashedTestPlayer(t, "legacy-char", now)
			sysPlayer.ID = targetID
			origHash := sysPlayer.PasswordHash

			players := &playerRepositoryStub{value: sysPlayer}
			sessions := &sessionRepositoryStub{
				value: coreplayer.Session{
					ID:        "sys-session",
					PlayerID:  targetID,
					CreatedAt: now,
					ExpiresAt: now.Add(time.Hour),
				},
			}
			tokens := newAPITokenRepositoryStub()
			apiToken, plaintext, err := coreplayer.NewAPIToken(targetID, nil, now)
			if err != nil {
				t.Fatal(err)
			}
			tokens.tokens[targetID] = apiToken

			svc, err := NewService(players, sessions, WithAPITokenRepository(tokens), WithTransactionProvider(txtest.Passthrough{}))
			if err != nil {
				t.Fatal(err)
			}
			svc.now = func() time.Time { return now }

			if _, err := svc.Login(ctx, sysPlayer.Username, testPlayerPassword); !errors.Is(err, coreplayer.ErrAuthentication) {
				t.Fatalf("Login(%q) = %v, want ErrAuthentication", targetID, err)
			}
			if _, err := svc.Authenticate(ctx, "sys-session"); !errors.Is(err, coreplayer.ErrAuthentication) {
				t.Fatalf("Authenticate(session %q) = %v, want ErrAuthentication", targetID, err)
			}
			if _, err := svc.Authenticate(ctx, plaintext); !errors.Is(err, coreplayer.ErrAuthentication) {
				t.Fatalf("Authenticate(PAT %q) = %v, want ErrAuthentication", targetID, err)
			}
			if _, _, err := svc.IssueAPIToken(ctx, targetID, nil); !errors.Is(err, coreplayer.ErrPlayerNotFound) {
				t.Fatalf("IssueAPIToken(%q) = %v, want ErrPlayerNotFound", targetID, err)
			}
			if _, err := svc.GetAPIToken(ctx, targetID); !errors.Is(err, coreplayer.ErrPlayerNotFound) {
				t.Fatalf("GetAPIToken(%q) = %v, want ErrPlayerNotFound", targetID, err)
			}
			if err := svc.RevokeAPIToken(ctx, targetID); !errors.Is(err, coreplayer.ErrPlayerNotFound) {
				t.Fatalf("RevokeAPIToken(%q) = %v, want ErrPlayerNotFound", targetID, err)
			}
			if err := svc.ChangePassword(ctx, targetID, "sys-session", testPlayerPassword, "brand-new-password-123"); !errors.Is(err, coreplayer.ErrPlayerNotFound) {
				t.Fatalf("ChangePassword(%q) = %v, want ErrPlayerNotFound", targetID, err)
			}

			if len(tokens.tokens) != 1 {
				t.Fatalf("stored tokens changed: got %d, want 1", len(tokens.tokens))
			}
			if players.value.PasswordHash != origHash {
				t.Fatal("ChangePassword unexpectedly mutated system password hash")
			}
			if sessions.value.ID != "sys-session" {
				t.Fatalf("session state unexpectedly mutated: %+v", sessions.value)
			}
		})
	}
}

func TestRegisterRecordsClientIP(t *testing.T) {
	t.Parallel()
	opts := corecharacter.CreationOptions{JobID: "job-01", Gender: corecharacter.GenderMale}

	t.Run("stores client IP on creation", func(t *testing.T) {
		t.Parallel()
		players := &playerRepositoryStub{}
		svc, err := NewService(players, &sessionRepositoryStub{}, WithCharacterService(&charServiceStub{}), WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		got, err := svc.Register(t.Context(), "alice", testPlayerPassword, opts, "203.0.113.42")
		if err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		if got.LastIP != "203.0.113.42" {
			t.Fatalf("returned LastIP = %q, want %q", got.LastIP, "203.0.113.42")
		}
		if len(players.players) != 1 || players.players[0].LastIP != "203.0.113.42" {
			t.Fatalf("saved LastIP = %+v, want %q", players.players, "203.0.113.42")
		}
	})

	t.Run("omitted client IP leaves LastIP empty", func(t *testing.T) {
		t.Parallel()
		players := &playerRepositoryStub{}
		svc, err := NewService(players, &sessionRepositoryStub{}, WithCharacterService(&charServiceStub{}), WithTransactionProvider(txtest.Passthrough{}))
		if err != nil {
			t.Fatal(err)
		}
		got, err := svc.Register(t.Context(), "bob", testPlayerPassword, opts)
		if err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		if got.LastIP != "" || len(players.players) != 1 || players.players[0].LastIP != "" {
			t.Fatalf("LastIP = %q (saved=%+v), want empty", got.LastIP, players.players)
		}
	})
}

func TestRegisterDuplicateNameLogsWarn(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	svc, err := NewService(
		&playerRepositoryStub{},
		&sessionRepositoryStub{},
		WithCharacterService(&charServiceStub{createErr: corecharacter.ErrNameAlreadyTaken}),
		WithTransactionProvider(txtest.Passthrough{}),
		WithLogger(logging.NewJSON(&output, slog.LevelInfo)),
	)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Register(t.Context(), "alice", testPlayerPassword, corecharacter.CreationOptions{JobID: "job-01", Gender: corecharacter.GenderMale})
	if !errors.Is(err, corecharacter.ErrNameAlreadyTaken) {
		t.Fatalf("Register() error = %v, want ErrNameAlreadyTaken", err)
	}
	var entry map[string]any
	if err := json.Unmarshal(output.Bytes(), &entry); err != nil {
		t.Fatalf("invalid log JSON %q: %v", output.String(), err)
	}
	if entry["level"] != "WARN" || entry["msg"] != "player.register" || entry["reason"] != "name_already_taken" {
		t.Fatalf("unexpected log entry: %+v", entry)
	}
}

func TestLoginLogsWarnOnUpdateLastLoginError(t *testing.T) {
	t.Parallel()
	player := newPrehashedTestPlayer(t, "alice", time.Now())
	players := &playerRepositoryStub{
		value:              player,
		updateLastLoginErr: errors.New("db write timeout"),
	}
	var output bytes.Buffer
	svc, err := NewService(
		players,
		newTrackingSessionMapStub(),
		WithTransactionProvider(txtest.Passthrough{}),
		WithLogger(logging.NewJSON(&output, slog.LevelInfo)),
	)
	if err != nil {
		t.Fatal(err)
	}
	session, err := svc.Login(t.Context(), "alice", testPlayerPassword, "203.0.113.10")
	if err != nil || session.ID == "" {
		t.Fatalf("Login() = %+v, %v; want valid session despite UpdateLastLogin error", session, err)
	}
	var foundWarn bool
	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("invalid log JSON %q: %v", line, err)
		}
		if entry["level"] == "WARN" && entry["msg"] == "player.login.update_last_login" {
			if entry["player_id"] != player.ID || entry["error"] != "db write timeout" {
				t.Fatalf("unexpected warn log fields: %+v", entry)
			}
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Fatalf("expected WARN log for player.login.update_last_login, got:\n%s", output.String())
	}
}
