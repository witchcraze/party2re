package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	valkeygo "github.com/valkey-io/valkey-go"
	apihttp "github.com/witchcraze/party2re/internal/api/http"
	"github.com/witchcraze/party2re/internal/assets"
	"github.com/witchcraze/party2re/internal/character"
	coreplayer "github.com/witchcraze/party2re/internal/core/player"
	core_scheduling "github.com/witchcraze/party2re/internal/core/scheduling"
	"github.com/witchcraze/party2re/internal/core/timer"
	"github.com/witchcraze/party2re/internal/database"
	"github.com/witchcraze/party2re/internal/depot"
	"github.com/witchcraze/party2re/internal/home"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/logging"
	"github.com/witchcraze/party2re/internal/lottery"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/player"
	"github.com/witchcraze/party2re/internal/scheduling"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/openapitest"
)

// Gameplay scenarios drive the production composition (wireApp) through its
// router with real MariaDB, Valkey and authentication. Nothing is a double, so
// a scenario acts only on what registration, context and outcomes return.
type scenarioApp struct {
	t             *testing.T
	db            *sql.DB
	valkey        valkeygo.Client
	router        http.Handler
	worker        *scheduling.Worker
	adminKey      string
	maxPlayers    int
	placeLogLimit int
	rescuePenalty time.Duration
	kickWait      time.Duration
	configure     func(*Config)
	remoteAddr    string
}

func newScenarioApp(t *testing.T) *scenarioApp {
	t.Helper()
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("requires MariaDB and Valkey")
	}
	db := database.OpenTestDB(t)
	client := newIsolatedValkeyClient(t)
	return newScenarioAppWithDB(t, db, client)
}

var scenarioBaseTables = sync.OnceValues(func() ([]string, error) {
	dbCfg, err := database.ConfigFromEnvironment()
	if err != nil {
		return nil, err
	}
	source, err := database.OpenWithConfig(dbCfg)
	if err != nil {
		return nil, err
	}
	defer source.Close() //lint:ignore error-swallow test schema lookup read completed
	rows, err := source.QueryContext(context.Background(), "SHOW FULL TABLES WHERE Table_type = 'BASE TABLE'")
	if err != nil {
		return nil, err
	}
	defer rows.Close() //lint:ignore error-swallow test schema lookup read completed
	var tables []string
	for rows.Next() {
		var name, tableType string
		if err := rows.Scan(&name, &tableType); err != nil {
			return nil, err
		}
		tables = append(tables, name)
	}
	return tables, rows.Err()
})

// newIsolatedScenarioApp runs wireApp against a dedicated MariaDB database and
// a test-unique Valkey key prefix so singleton schedules never affect or observe
// other parallel tests.
func newIsolatedScenarioApp(t *testing.T) *scenarioApp {
	t.Helper()
	if os.Getenv("PARTY2_DB_DSN") == "" || os.Getenv("PARTY2_VALKEY_ADDR") == "" {
		t.Skip("requires MariaDB and Valkey")
	}
	tables, err := scenarioBaseTables()
	if err != nil {
		t.Fatal(err)
	}
	db := database.CreateTestDatabase(t, tables...)
	client := newIsolatedValkeyClient(t)
	return newScenarioAppWithDB(t, db, client)
}

type prefixedValkeyClient struct {
	valkeygo.Client
	prefix string
	mu     sync.Mutex
	keys   map[string]struct{}
}

type prefixedDedicatedValkeyClient struct {
	valkeygo.DedicatedClient
	parent *prefixedValkeyClient
}

func newIsolatedValkeyClient(t *testing.T) *prefixedValkeyClient {
	t.Helper()
	raw := testutil.OpenValkey(t)
	p := &prefixedValkeyClient{
		Client: raw,
		prefix: "party2:test:scn:" + id.New() + ":",
		keys:   make(map[string]struct{}),
	}
	t.Cleanup(func() { p.cleanup(t) })
	return p
}

func (p *prefixedValkeyClient) Do(ctx context.Context, cmd valkeygo.Completed) valkeygo.ValkeyResult {
	return p.Client.Do(ctx, p.rewriteCommand(cmd))
}

func (p *prefixedValkeyClient) DoMulti(ctx context.Context, multi ...valkeygo.Completed) []valkeygo.ValkeyResult {
	rewritten := make([]valkeygo.Completed, len(multi))
	for i, cmd := range multi {
		rewritten[i] = p.rewriteCommand(cmd)
	}
	return p.Client.DoMulti(ctx, rewritten...)
}

func (p *prefixedValkeyClient) Dedicated(fn func(valkeygo.DedicatedClient) error) error {
	return p.Client.Dedicated(func(dc valkeygo.DedicatedClient) error {
		return fn(&prefixedDedicatedValkeyClient{DedicatedClient: dc, parent: p})
	})
}

func (p *prefixedValkeyClient) Dedicate() (valkeygo.DedicatedClient, func()) {
	dc, cancel := p.Client.Dedicate()
	return &prefixedDedicatedValkeyClient{DedicatedClient: dc, parent: p}, cancel
}

func (d *prefixedDedicatedValkeyClient) Do(ctx context.Context, cmd valkeygo.Completed) valkeygo.ValkeyResult {
	return d.DedicatedClient.Do(ctx, d.parent.rewriteCommand(cmd))
}

func (d *prefixedDedicatedValkeyClient) DoMulti(ctx context.Context, multi ...valkeygo.Completed) []valkeygo.ValkeyResult {
	rewritten := make([]valkeygo.Completed, len(multi))
	for i, cmd := range multi {
		rewritten[i] = d.parent.rewriteCommand(cmd)
	}
	return d.DedicatedClient.DoMulti(ctx, rewritten...)
}

func (p *prefixedValkeyClient) rewriteCommand(cmd valkeygo.Completed) valkeygo.Completed {
	args := cmd.Commands()
	if len(args) == 0 {
		return cmd
	}
	var keyIdx []int
	switch strings.ToUpper(args[0]) {
	case "PING", "MULTI", "EXEC", "DISCARD", "UNWATCH", "FLUSHDB", "FLUSHALL":
		return cmd
	case "EVAL", "EVALSHA", "EVAL_RO", "EVALSHA_RO":
		if len(args) >= 3 {
			if n, err := strconv.Atoi(args[2]); err == nil && n > 0 && 3+n <= len(args) {
				for i := 3; i < 3+n; i++ {
					keyIdx = append(keyIdx, i)
				}
				// update_party.lua derives member/lobby keys inside Lua from ARGV[3..4].
				if argBase := 3 + n; len(args) >= argBase+4 && args[argBase+2] == party.DefaultCharacterKeyPrefix && args[argBase+3] == party.DefaultLobbyKeyPrefix {
					keyIdx = append(keyIdx, argBase+2, argBase+3)
				}
			}
		}
	case "DEL", "UNLINK", "EXISTS", "MGET", "WATCH":
		for i := 1; i < len(args); i++ {
			keyIdx = append(keyIdx, i)
		}
	case "RENAME", "RENAMENX", "COPY":
		if len(args) >= 3 {
			keyIdx = append(keyIdx, 1, 2)
		}
	case "MSET", "MSETNX":
		for i := 1; i < len(args); i += 2 {
			keyIdx = append(keyIdx, i)
		}
	default:
		if len(args) >= 2 {
			keyIdx = append(keyIdx, 1)
		}
	}
	if len(keyIdx) == 0 {
		return cmd
	}
	cloned := slices.Clone(args)
	p.mu.Lock()
	for _, idx := range keyIdx {
		key := cloned[idx]
		if !strings.HasPrefix(key, p.prefix) {
			key = p.prefix + key
			cloned[idx] = key
		}
		p.keys[key] = struct{}{}
	}
	p.mu.Unlock()
	return p.Client.B().Arbitrary(cloned...).Build()
}

func (p *prefixedValkeyClient) cleanup(t *testing.T) {
	p.mu.Lock()
	keys := make([]string, 0, len(p.keys))
	for k := range p.keys {
		keys = append(keys, k)
	}
	p.mu.Unlock()
	if len(keys) == 0 {
		return
	}
	if err := p.Client.Do(context.Background(), p.Client.B().Del().Key(keys...).Build()).Error(); err != nil {
		t.Errorf("cleanup valkey prefix %s: %v", p.prefix, err)
	}
}

func newScenarioAppWithDB(t *testing.T, db *sql.DB, client valkeygo.Client) *scenarioApp {
	t.Helper()
	uid := id.New()
	// Give each scenario run its own documentation IP so repeated runs do not
	// share Valkey's per-IP public auth rate-limit bucket (192.0.2.1).
	remoteAddr := fmt.Sprintf("[2001:db8:%s:%s:%s:%s]:1234", uid[0:4], uid[4:8], uid[8:12], uid[12:16])
	a := &scenarioApp{t: t, db: db, valkey: client, remoteAddr: remoteAddr}
	a.restart()
	return a
}

// restart rebuilds every service over the same stores, as a new process would.
func (a *scenarioApp) restart() {
	a.t.Helper()
	cfg, err := ConfigFromEnv()
	if err != nil {
		a.t.Fatal(err)
	}
	// Only isolated scenarios can opt into a population limit.
	cfg.Player.MaxPlayers = a.maxPlayers
	cfg.Server.PublicBaseURL = "https://party2.example"
	if a.adminKey != "" {
		cfg.Admin.APIKey = a.adminKey
	}
	if a.placeLogLimit > 0 {
		cfg.PlaceLog.Limit = a.placeLogLimit
	}
	if a.rescuePenalty > 0 {
		cfg.RescuePenalty = a.rescuePenalty
	}
	if a.kickWait > 0 {
		cfg.KickWait = a.kickWait
	}
	if a.configure != nil {
		a.configure(&cfg)
	}
	library, err := assets.Open(nil)
	if err != nil {
		a.t.Fatal(err)
	}
	app, err := wireApp(a.db, a.valkey, library, cfg, logging.Nop())
	if err != nil {
		a.t.Fatal(err)
	}
	a.router = app.handler.Router()
	a.worker = app.worker
}

func (a *scenarioApp) call(token, method, path, body string, wantStatus int, out any) {
	a.t.Helper()
	a.callWithHeaders(token, method, path, body, nil, wantStatus, out)
}

func (a *scenarioApp) callWithHeaders(token, method, path, body string, headers map[string]string, wantStatus int, out any) {
	a.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if a.remoteAddr != "" {
		r.RemoteAddr = a.remoteAddr
	}
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, r)
	if w.Code != wantStatus {
		a.t.Fatalf("%s %s %s: want status %d, got %d: %s", method, path, body, wantStatus, w.Code, w.Body.String())
	}
	openapitest.AssertGatewayResponse(a.t, readOpenAPISpec(a.t), r, w, body)
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			a.t.Fatalf("%s %s: %v: %s", method, path, err, w.Body.String())
		}
	}
}

// Non-registration scenarios use a prehashed test account.
func (a *scenarioApp) register() (token, characterID string) {
	a.t.Helper()
	_, _, token, characterID = a.registerAccount(true)
	return token, characterID
}

func (a *scenarioApp) registerAccount(autoCleanup bool) (playerID, name, token, characterID string) {
	a.t.Helper()
	ctx := context.Background()
	name = "s" + id.New()[:7]
	hero, err := database.CreateTestCharacter(ctx, a.db, name)
	if err != nil {
		a.t.Fatal(err)
	}
	sess, err := coreplayer.NewSession(hero.PlayerID, time.Now().UTC(), player.SessionDuration)
	if err != nil {
		a.t.Fatal(err)
	}
	if err := player.NewValkeySessionRepository(a.valkey).Save(ctx, sess); err != nil {
		a.t.Fatal(err)
	}
	if autoCleanup {
		a.t.Cleanup(func() {
			a.resetRateLimits(sess.ID) // a failed journey may have spent the window
			a.call(sess.ID, http.MethodDelete, "/players/me", `{"password":"testpassword123"}`, http.StatusOK, nil)
		})
	}
	return hero.PlayerID, hero.Name, sess.ID, hero.ID
}

// registerAccountViaHTTP exercises the public POST /players and POST /sessions
// routes (including bcrypt hashing/verification) for account-lifecycle scenarios.
func (a *scenarioApp) registerAccountViaHTTP(autoCleanup bool) (playerID, name, token, characterID string) {
	a.t.Helper()
	return a.registerNamedAccount("s"+id.New()[:7], autoCleanup)
}

func (a *scenarioApp) registerNamedAccount(name string, autoCleanup bool) (playerID, username, token, characterID string) {
	a.t.Helper()
	credentials := fmt.Sprintf(`{"username":%q,"password":"scenario-pass-1"}`, name)
	registration := fmt.Sprintf(`{"username":%q,"password":"scenario-pass-1","job_id":"job-01","gender":"m"}`, name)
	var account struct{ ID, Username string }
	a.call("", http.MethodPost, "/players", registration, http.StatusCreated, &account)
	var session struct {
		ID       string `json:"id"`
		PlayerID string `json:"player_id"`
	}
	var character struct{ ID string }
	a.call("", http.MethodPost, "/sessions", credentials, http.StatusCreated, &session)
	if autoCleanup {
		a.t.Cleanup(func() {
			a.resetRateLimits(session.ID) // a failed journey may have spent the window
			a.call(session.ID, http.MethodDelete, "/players/me", `{"password":"scenario-pass-1"}`, http.StatusOK, nil)
		})
	}
	a.call(session.ID, http.MethodGet, "/players/me/character", "", http.StatusOK, &character)
	if session.PlayerID != account.ID || account.Username != name {
		a.t.Fatalf("registration mismatch: account=%+v session owner=%s", account, session.PlayerID)
	}
	return session.PlayerID, name, session.ID, character.ID
}

// questPartyRow is a recruiting lobby in the quest scene.
type questPartyRow struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Kind         string         `json:"kind"`
	StageName    string         `json:"stage_name"`
	MaxMembers   int            `json:"max_members"`
	NeedJoin     string         `json:"need_join"`
	MemberNames  []string       `json:"member_names"`
	SelectParams map[string]any `json:"select_params"`
}

type scenarioDestination struct {
	ID          string          `json:"id"`
	EnterParams json.RawMessage `json:"enter_params"`
}

type scenarioNav struct {
	Parent       string                `json:"parent"`
	Destinations []scenarioDestination `json:"destinations"`
	Page         struct {
		Next json.RawMessage `json:"next"`
	} `json:"page"`
}

func (n scenarioNav) hasNext() bool {
	return len(n.Page.Next) != 0 && string(n.Page.Next) != "null"
}

type scenarioContext struct {
	Character apihttp.CharacterSnapshot `json:"character"`
	Scene     struct {
		Kind       string                `json:"kind"`
		LocationID string                `json:"location_id"`
		Title      string                `json:"title"`
		Data       json.RawMessage       `json:"data"`
		Support    apihttp.SceneSupport  `json:"support"`
		Members    []apihttp.PlaceMember `json:"members"`
	} `json:"scene"`
	AvailableActions []apihttp.ContextAction         `json:"available_actions"`
	OngoingActions   []apihttp.OngoingActionSnapshot `json:"ongoing_actions"`
}

func sceneData[T any](t testing.TB, c scenarioContext) T {
	t.Helper()
	var data T
	if len(c.Scene.Data) == 0 || string(c.Scene.Data) == "null" {
		return data
	}
	if err := json.Unmarshal(c.Scene.Data, &data); err != nil {
		t.Fatalf("decode %s scene data: %v: %s", c.Scene.LocationID, err, c.Scene.Data)
	}
	return data
}

func (c scenarioContext) nav(t testing.TB) scenarioNav {
	t.Helper()
	return sceneData[scenarioNav](t, c)
}

func (c scenarioContext) offers(action string) bool {
	_, ok := c.template(action)
	return ok
}

// template returns the inputs the observation fixes for an offered command.
func (c scenarioContext) template(action string) (map[string]any, bool) {
	for _, a := range c.AvailableActions {
		if a.Action == action {
			params := map[string]any{}
			for k, v := range a.ParamsTemplate {
				params[k] = v
			}
			return params, true
		}
	}
	return nil, false
}

type scenarioOutcome struct {
	Result json.RawMessage `json:"result"`
	Error  struct {
		Code string `json:"code"`
	} `json:"error"`
	Context scenarioContext `json:"context"`
}

func (a *scenarioApp) context(token, characterID string) scenarioContext {
	a.t.Helper()
	var c scenarioContext
	a.call(token, http.MethodGet, "/api/v1/characters/"+characterID+"/context", "", http.StatusOK, &c)
	return c
}

func (a *scenarioApp) command(token, characterID, action string, params any, wantStatus int) scenarioOutcome {
	a.t.Helper()
	body, err := json.Marshal(map[string]any{"action": action, "params": params})
	if err != nil {
		a.t.Fatal(err)
	}
	var out scenarioOutcome
	a.call(token, http.MethodPost, "/api/v1/characters/"+characterID+"/actions", string(body), wantStatus, &out)
	return out
}

// offered issues a command the observation offers, with its fixed inputs and
// the caller's remaining ones.
func (a *scenarioApp) offered(token, characterID string, observed scenarioContext, action string, inputs map[string]any, wantStatus int) scenarioOutcome {
	a.t.Helper()
	params, ok := observed.template(action)
	if !ok {
		a.t.Fatalf("%s is not offered: %+v", action, observed.AvailableActions)
	}
	for k, v := range inputs {
		params[k] = v
	}
	return a.command(token, characterID, action, params, wantStatus)
}

// questName is unique because live quests share one namespace and tests share the database.
func questName(prefix string) string { return prefix + "-" + id.New()[:8] }

// elapseActionWait expires the legacy action wait without a wall-clock sleep.
func (a *scenarioApp) elapseActionWait(characterID string) {
	a.t.Helper()
	if err := timer.NewService(a.valkey).ReleaseLock(context.Background(), timer.CategoryActionWait, characterID); err != nil {
		a.t.Fatal(err)
	}
}

func (a *scenarioApp) holdActionWait(characterID string) int64 {
	a.t.Helper()
	if err := timer.NewService(a.valkey).ImposeLockUntil(context.Background(), timer.CategoryActionWait, characterID, time.Now().Add(time.Minute)); err != nil {
		a.t.Fatal(err)
	}
	return a.actionWaitDeadline(characterID)
}

func (a *scenarioApp) actionWaitDeadline(characterID string) int64 {
	a.t.Helper()
	key := timer.PrefixTimer + timer.CategoryActionWait + ":" + characterID
	deadline, err := a.valkey.Do(context.Background(), a.valkey.B().Pexpiretime().Key(key).Build()).AsInt64()
	if err != nil {
		a.t.Fatal(err)
	}
	return deadline
}

// resetRateLimits expires the client IP's and the sessions' HTTP rate-limit
// buckets, so a journey spanning several windows needs no wall-clock wait.
func (a *scenarioApp) resetRateLimits(tokens ...string) {
	a.t.Helper()
	ip, _, err := net.SplitHostPort(a.remoteAddr)
	if err != nil {
		a.t.Fatal(err)
	}
	keys := []string{"http:ip:" + ip, "http:public:" + ip + ":/sessions", "http:public:" + ip + ":/players"}
	for _, token := range tokens {
		sum := sha256.Sum256([]byte(token))
		keys = append(keys, "http:auth:"+hex.EncodeToString(sum[:]))
	}
	for _, key := range keys {
		if err := a.valkey.Do(context.Background(), a.valkey.B().Expire().Key("party2:ratelimit:"+key).Seconds(0).Build()).Error(); err != nil {
			a.t.Fatal(err)
		}
	}
}

// homeNotices observes the owner's uncleared delivery notices in their Home,
// then returns through town to returnTo so the caller keeps its scene.
func (a *scenarioApp) homeNotices(token, characterID string, town scenarioContext, returnTo string) []home.DeliveryNotice {
	a.t.Helper()
	a.elapseActionWait(characterID)
	observed := a.enter(token, characterID, town, "home")
	view := sceneData[struct {
		View home.HomeView `json:"view"`
	}](a.t, observed).View
	if view.Private == nil {
		a.t.Fatalf("own home lacks private facts: %+v", observed.Scene)
	}
	back := a.command(token, characterID, "scene_back", map[string]any{}, http.StatusOK).Context
	a.enter(token, characterID, back, returnTo)
	return view.Private.Notices
}

// enter follows a destination the current observation offers, paging hubs when needed.
func (a *scenarioApp) enter(token, characterID string, observed scenarioContext, destination string) scenarioContext {
	a.t.Helper()
	if observed.Character.ActionWaitMS > 0 {
		a.elapseActionWait(characterID)
		observed = a.context(token, characterID)
	}
	for {
		if !observed.offers("scene_enter") {
			a.t.Fatalf("scene_enter is not offered: %+v", observed.AvailableActions)
		}
		nav := observed.nav(a.t)
		for _, d := range nav.Destinations {
			if d.ID == destination {
				out := a.command(token, characterID, "scene_enter", d.EnterParams, http.StatusOK).Context
				if out.Character.ActionWaitMS > 0 {
					a.elapseActionWait(characterID)
					return a.context(token, characterID)
				}
				return out
			}
		}
		if !nav.hasNext() {
			a.t.Fatalf("destination %s is not offered: %+v", destination, nav.Destinations)
		}
		if !observed.offers("scene_page") {
			a.t.Fatalf("scene_page is not offered: %+v", observed.AvailableActions)
		}
		a.elapseActionWait(characterID)
		observed = a.command(token, characterID, "scene_page", nav.Page.Next, http.StatusOK).Context
	}
}

func TestRegistrationValidationPrecedesConflicts(t *testing.T) {
	t.Parallel()
	a := newIsolatedScenarioApp(t)
	taken, err := database.CreateTestCharacter(t.Context(), a.db, "Taken")
	if err != nil {
		t.Fatal(err)
	}
	check := func(name, conflict string) {
		t.Helper()
		register := func(job, gender string, status int, out any) {
			t.Helper()
			body := fmt.Sprintf(`{"username":%q,"password":"scenario-pass-1","job_id":%q,"gender":%q}`, name, job, gender)
			a.call("", http.MethodPost, "/players", body, status, out)
		}
		for _, tc := range []struct{ job, gender, want string }{
			{"job-13", "m", "INVALID_STARTER_JOB"},
			{"job-01", "x", "INVALID_GENDER"},
			{"job-13", "x", "INVALID_GENDER"},
		} {
			var response apihttp.StructuredErrorResponse
			register(tc.job, tc.gender, http.StatusUnprocessableEntity, &response)
			if response.Error.Code != tc.want {
				t.Fatalf("%s: got %q, want %s", name, response.Error.Code, tc.want)
			}
		}
		var response apihttp.StructuredErrorResponse
		register("job-01", "m", http.StatusConflict, &response)
		if response.Error.Code != conflict {
			t.Fatalf("%s: got %q, want %s", name, response.Error.Code, conflict)
		}
	}
	check(taken.Name, "NAME_TAKEN")
	a.maxPlayers = 1
	a.restart()
	check("New", "REGISTRATION_LIMIT_REACHED")
}

func TestGameplayScenario_RegistrationIgnoresUnrelatedPopulation(t *testing.T) {
	t.Setenv("PARTY2_MAX_PLAYERS", "1")
	a := newScenarioApp(t)
	ctx := context.Background()
	unrelated, err := database.CreateTestPlayer(ctx, a.db)
	if err != nil {
		t.Fatal(err)
	}
	players, err := database.NewPlayerRepository(a.db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := players.Delete(ctx, unrelated.ID); err != nil {
			t.Error(err)
		}
	})
	a.registerAccountViaHTTP(true)
	if _, err := players.FindByID(ctx, unrelated.ID); err != nil {
		t.Fatalf("scenario changed an unrelated player: %v", err)
	}
}

func TestGameplayScenario_NoviceDepositPurchaseEquip(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	token, hero := a.register()

	town := a.context(token, hero)
	const startingGold = 200 // legacy new-character money
	if town.Character.Gold != startingGold || town.Scene.LocationID != "town" || town.offers("bank_deposit") || town.offers("shop_purchase") ||
		town.Character.Held != (character.HeldItems{}) {
		t.Fatalf("unexpected first observation: %+v", town)
	}

	type bankData struct {
		Deposit int64 `json:"deposit"`
	}
	bank := a.enter(token, hero, town, "bank")
	if !bank.offers("bank_deposit") {
		t.Fatalf("bank does not offer deposit: %+v", bank.AvailableActions)
	}
	deposited := a.command(token, hero, "bank_deposit", map[string]any{"amount": 10}, http.StatusOK).Context
	if deposited.Character.Gold != startingGold-10 || sceneData[bankData](t, deposited).Deposit != 10 {
		t.Fatalf("deposit did not conserve assets: %+v", deposited)
	}

	// The production action wait rejects the next command without changing assets.
	waiting := a.command(token, hero, "bank_deposit", map[string]any{"amount": 10}, http.StatusConflict)
	if waiting.Error.Code != "ACTION_WAIT" || waiting.Context.Character.Gold != startingGold-10 || sceneData[bankData](t, waiting.Context).Deposit != 10 {
		t.Fatalf("action wait did not reject cleanly: %+v", waiting)
	}

	// Another account cannot observe or command this character.
	stranger, _ := a.register()
	a.call(stranger, http.MethodGet, "/api/v1/characters/"+hero+"/context", "", http.StatusForbidden, nil)
	a.call(stranger, http.MethodPost, "/api/v1/characters/"+hero+"/actions", `{"action":"bank_withdraw","params":{"amount":10}}`, http.StatusForbidden, nil)

	a.elapseActionWait(hero)
	// Facilities sit under town, so the town observation still lists them after a restart.
	a.restart()
	if recovered := a.context(token, hero); recovered.Scene.LocationID != "bank" || recovered.Character.Gold != startingGold-10 || sceneData[bankData](t, recovered).Deposit != 10 {
		t.Fatalf("restart lost session, scene or assets: %+v", recovered)
	}
	// The town hub pages its destinations only while it is the current scene.
	a.command(token, hero, "scene_back", map[string]any{}, http.StatusOK)
	a.elapseActionWait(hero)
	town = a.context(token, hero)
	type shopData struct {
		Items []struct {
			ID          string `json:"id"`
			RetailPrice int    `json:"retail_price"`
		} `json:"items"`
		SaleOffer *struct {
			ItemInstanceID   string `json:"item_instance_id"`
			ItemDefinitionID string `json:"item_definition_id"`
		} `json:"sale_offer"`
	}
	shop := a.enter(token, hero, town, "shop_weapon")
	shopState := sceneData[shopData](t, shop)
	if !shop.offers("shop_purchase") || len(shopState.Items) == 0 || shopState.SaleOffer != nil {
		t.Fatalf("unexpected weapon shop: %+v", shop)
	}
	item := shopState.Items[0]
	params := shopPurchaseParams(t, shop)

	gold := startingGold - 10
	// Legacy purchase: the first item goes to the empty hand, later ones to the Depot.
	for _, wantDepot := range []bool{false, true} {
		a.elapseActionWait(hero)
		bought := a.command(token, hero, "shop_purchase", params, http.StatusOK)
		var result struct {
			TotalCost          int  `json:"total_cost"`
			TransferredToDepot bool `json:"transferred_to_depot"`
		}
		if err := json.Unmarshal(bought.Result, &result); err != nil {
			t.Fatal(err)
		}
		gold -= item.RetailPrice
		offer := sceneData[shopData](t, bought.Context).SaleOffer
		if result.TotalCost != item.RetailPrice || result.TransferredToDepot != wantDepot || bought.Context.Character.Gold != gold ||
			offer == nil || offer.ItemDefinitionID != item.ID {
			t.Fatalf("purchase (depot=%t) lost price, destination or equipped item: %s %+v", wantDepot, bought.Result, bought.Context)
		}
		// The refreshed and GET headers show the first purchase in the weapon hand.
		for _, c := range []scenarioContext{bought.Context, a.context(token, hero)} {
			if h := c.Character.Held; h.Weapon == nil || h.Weapon.DefinitionID != item.ID || h.Weapon.Quantity != 1 || h.Armor != nil || h.Item != nil {
				t.Fatalf("purchase (depot=%t) header hands: %+v", wantDepot, h)
			}
		}
	}

	// The Depot itself holds exactly the second purchase; the first stayed in the hand.
	a.elapseActionWait(hero)
	type depotData struct {
		ItemCount int `json:"item_count"`
		Items     []struct {
			DefinitionID string `json:"definition_id"`
			Quantity     int    `json:"quantity"`
		} `json:"items"`
	}
	stored := func(c scenarioContext) bool {
		d := sceneData[depotData](t, c)
		return c.Character.Gold == gold && d.ItemCount == 1 && len(d.Items) == 1 && d.Items[0].DefinitionID == item.ID && d.Items[0].Quantity == 1
	}
	if depot := a.enter(token, hero, town, "depot"); !stored(depot) {
		t.Fatalf("depot does not hold the purchase: %+v", depot)
	}
	// GET observes without mutating: repeated reads agree with the last outcome.
	for range 2 {
		if final := a.context(token, hero); !stored(final) {
			t.Fatalf("observation drifted: %+v", final)
		}
	}
}

func shopPurchaseParams(t testing.TB, shop scenarioContext) map[string]any {
	t.Helper()
	type shopItems struct {
		Items []struct {
			PurchaseParams map[string]any `json:"purchase_params"`
		} `json:"items"`
	}
	items := sceneData[shopItems](t, shop).Items
	if len(items) == 0 {
		t.Fatalf("shop has no items: %s", shop.Scene.Data)
	}
	params, ok := shop.template("shop_purchase")
	if !ok {
		params = map[string]any{}
	}
	for k, v := range items[0].PurchaseParams {
		params[k] = v
	}
	return params
}

func (a *scenarioApp) assertRejectedTransport(token, method, path, body string, wantStatus int, wantCode string) {
	a.t.Helper()
	var errResp apihttp.StructuredErrorResponse
	a.call(token, method, path, body, wantStatus, &errResp)
	if errResp.Error.Code == "" || errResp.Error.Message == "" {
		a.t.Fatalf("%s %s: expected coded error detail, got %+v", method, path, errResp.Error)
	}
	if wantCode != "" && errResp.Error.Code != wantCode {
		a.t.Fatalf("%s %s: want error code %q, got %+v", method, path, wantCode, errResp.Error)
	}
}

func (a *scenarioApp) assertRejectedSession(token, charID string) {
	a.t.Helper()
	a.assertRejectedTransport(token, http.MethodGet, "/api/v1/characters/"+charID+"/context", "", http.StatusUnauthorized, "INVALID_SESSION")
	a.assertRejectedTransport(token, http.MethodPost, "/api/v1/characters/"+charID+"/actions", `{"action":"presence_refresh","params":{}}`, http.StatusUnauthorized, "INVALID_SESSION")
}

func (a *scenarioApp) assertRowCount(query string, arg any, want int) {
	a.t.Helper()
	var count int
	if err := a.db.QueryRowContext(context.Background(), query, arg).Scan(&count); err != nil {
		a.t.Fatalf("%s: %v", query, err)
	}
	if count != want {
		a.t.Fatalf("%s (%v): want %d rows, got %d", query, arg, want, count)
	}
}

func TestGameplayScenario_AccountLogoutBanDeletion(t *testing.T) {
	t.Parallel()
	a := newScenarioApp(t)
	a.adminKey = "scenario-admin-" + id.New()[:8]
	a.restart()

	// Account A holds a bank deposit and a Depot item before logout and self-deletion.
	type bankData struct {
		Deposit int64 `json:"deposit"`
	}
	type shopData struct {
		Items []json.RawMessage `json:"items"`
	}
	type depotData struct {
		ItemCount int `json:"item_count"`
	}
	playerA, nameA, tokenA, charA := a.registerAccountViaHTTP(false)
	townA := a.context(tokenA, charA)
	a.enter(tokenA, charA, townA, "bank")
	deposited := a.command(tokenA, charA, "bank_deposit", map[string]any{"amount": 10}, http.StatusOK).Context
	if sceneData[bankData](t, deposited).Deposit != 10 {
		t.Fatalf("expected bank deposit 10, got %s", deposited.Scene.Data)
	}
	a.elapseActionWait(charA)
	a.command(tokenA, charA, "scene_back", map[string]any{}, http.StatusOK)
	a.elapseActionWait(charA)
	townA = a.context(tokenA, charA)
	shopA := a.enter(tokenA, charA, townA, "shop_weapon")
	if !shopA.offers("shop_purchase") || len(sceneData[shopData](t, shopA).Items) == 0 {
		t.Fatalf("unexpected weapon shop: %+v", shopA)
	}
	buyParams := shopPurchaseParams(t, shopA)
	for range 2 {
		a.elapseActionWait(charA)
		a.command(tokenA, charA, "shop_purchase", buyParams, http.StatusOK)
	}
	a.elapseActionWait(charA)
	if depot := a.enter(tokenA, charA, townA, "depot"); sceneData[depotData](t, depot).ItemCount != 1 {
		t.Fatalf("expected 1 depot item before deletion, got %s", depot.Scene.Data)
	}

	// Logout invalidates the session for both observation and commands; a new login succeeds.
	a.call(tokenA, http.MethodDelete, "/sessions", "", http.StatusNoContent, nil)
	a.assertRejectedSession(tokenA, charA)

	credsA := `{"username":"` + nameA + `","password":"scenario-pass-1"}`
	var reloginResp struct {
		ID string `json:"id"`
	}
	a.call("", http.MethodPost, "/sessions", credsA, http.StatusCreated, &reloginResp)
	if reloginResp.ID == "" || reloginResp.ID == tokenA {
		t.Fatalf("expected fresh session token on relogin, got %+v", reloginResp)
	}
	tokenA = reloginResp.ID
	if recovered := a.context(tokenA, charA); recovered.Scene.LocationID != "depot" || sceneData[depotData](t, recovered).ItemCount != 1 {
		t.Fatalf("relogin did not preserve depot state: %+v", recovered)
	}

	// Register Account B (to ban) and Account C (unaffected observer).
	playerB, nameB, tokenB, charB := a.registerAccountViaHTTP(false)
	t.Cleanup(func() {
		ctx := context.Background()
		charRepo, err := database.NewCharacterRepository(a.db)
		if err != nil {
			t.Error(err)
			return
		}
		playerRepo, err := database.NewPlayerRepository(a.db)
		if err != nil {
			t.Error(err)
			return
		}
		if err := charRepo.Delete(ctx, charB); err != nil {
			t.Error(err)
		}
		if err := playerRepo.Delete(ctx, playerB); err != nil {
			t.Error(err)
		}
	})
	tokenC, charC := a.register()
	a.context(tokenB, charB)

	// Banning Account B with the configured admin key revokes its existing session (401)
	// and blocks new logins (403) while leaving Account C unaffected.
	a.callWithHeaders("", http.MethodPost, "/admin/players/"+playerB+"/ban", "", map[string]string{"X-Admin-Key": a.adminKey}, http.StatusOK, nil)
	a.assertRejectedSession(tokenB, charB)
	credsB := `{"username":"` + nameB + `","password":"scenario-pass-1"}`
	a.assertRejectedTransport("", http.MethodPost, "/sessions", credsB, http.StatusForbidden, "PLAYER_BANNED")

	a.context(tokenC, charC)
	a.command(tokenC, charC, "presence_refresh", map[string]any{}, http.StatusOK)

	// Before deletion, public reads return charA and its assets exist.
	var profile struct {
		Character struct {
			Name string `json:"name"`
		} `json:"character"`
	}
	a.call("", http.MethodGet, "/characters/"+charA+"/profile", "", http.StatusOK, &profile)
	if profile.Character.Name != nameA {
		t.Fatalf("want profile name %q, got %q", nameA, profile.Character.Name)
	}
	a.call("", http.MethodGet, "/characters/"+charA+"/trajectory", "", http.StatusOK, nil)
	a.call("", http.MethodGet, "/homes/"+charA, "", http.StatusOK, nil)
	a.assertRowCount(`SELECT COUNT(*) FROM characters WHERE id = ? AND deposit = 10`, charA, 1)
	a.assertRowCount(`SELECT COUNT(*) FROM character_depots WHERE character_id = ?`, charA, 1)
	a.assertRowCount(`SELECT COUNT(*) FROM depot_items WHERE character_id = ?`, charA, 1)

	// Self-deletion invalidates the session, removes owned rows/public reads, and frees the character name.
	var deleted struct {
		Deleted  bool   `json:"deleted"`
		PlayerID string `json:"player_id"`
	}
	a.call(tokenA, http.MethodDelete, "/players/me", `{"password":"scenario-pass-1"}`, http.StatusOK, &deleted)
	if !deleted.Deleted || deleted.PlayerID != playerA {
		t.Fatalf("unexpected delete response: %+v", deleted)
	}

	a.assertRejectedSession(tokenA, charA)
	a.assertRejectedTransport("", http.MethodPost, "/sessions", credsA, http.StatusUnauthorized, "AUTHENTICATION_FAILED")

	a.assertRejectedTransport("", http.MethodGet, "/characters/"+charA+"/profile", "", http.StatusNotFound, "CHARACTER_NOT_FOUND")
	a.assertRejectedTransport("", http.MethodGet, "/characters/"+charA+"/trajectory", "", http.StatusNotFound, "CHARACTER_NOT_FOUND")
	a.assertRejectedTransport("", http.MethodGet, "/homes/"+charA, "", http.StatusNotFound, "CHARACTER_NOT_FOUND")
	a.assertRejectedTransport(tokenC, http.MethodGet, "/characters/"+charA, "", http.StatusNotFound, "CHARACTER_NOT_FOUND")

	a.assertRowCount(`SELECT COUNT(*) FROM characters WHERE id = ?`, charA, 0)
	a.assertRowCount(`SELECT COUNT(*) FROM character_depots WHERE character_id = ?`, charA, 0)
	a.assertRowCount(`SELECT COUNT(*) FROM depot_items WHERE character_id = ?`, charA, 0)
	a.assertRowCount(`SELECT COUNT(*) FROM players WHERE id = ?`, playerA, 0)

	// Legacy frees the character name upon directory deletion (new_entry.cgi, delete.cgi).
	_, _, _, reused := a.registerNamedAccount(nameA, true)
	a.call("", http.MethodGet, "/characters/"+reused+"/profile", "", http.StatusOK, &profile)
	if profile.Character.Name != nameA {
		t.Fatalf("want reused profile name %q, got %q", nameA, profile.Character.Name)
	}
}

func TestGameplayScenario_TakarakujiDraw(t *testing.T) {
	a := newIsolatedScenarioApp(t)
	ctx := context.Background()

	token, hero := a.register()
	// Fund the ticket cost directly (starting gold is 200G; no fast Gateway gold source exists).
	if _, err := a.db.ExecContext(ctx, `UPDATE characters SET money = ? WHERE id = ?`, lottery.TakarakujiCostGold, hero); err != nil {
		t.Fatal(err)
	}

	type takarakujiData struct {
		RoundID   int                           `json:"round_id"`
		SoldCount int                           `json:"sold_count"`
		DrawDate  time.Time                     `json:"draw_date"`
		Purchased bool                          `json:"purchased"`
		Prizes    []lottery.TakarakujiPrizeItem `json:"prizes"`
	}
	type depotData struct {
		ItemCount int `json:"item_count"`
		Items     []struct {
			DefinitionID string `json:"definition_id"`
			Quantity     int    `json:"quantity"`
		} `json:"items"`
	}
	town := a.context(token, hero)
	takScene := a.enter(token, hero, town, "takarakuji")
	if !takScene.offers("takarakuji_buy") {
		t.Fatalf("takarakuji scene did not offer takarakuji_buy: %+v", takScene.AvailableActions)
	}
	tak := sceneData[takarakujiData](t, takScene)
	roundID := tak.RoundID
	if roundID <= 0 || tak.Purchased || len(tak.Prizes) != 3 {
		t.Fatalf("unexpected initial takarakuji scene: %+v", tak)
	}
	wantPrizeID := tak.Prizes[0].ItemID
	if !slices.Contains(lottery.IttoPrizeCandidates, wantPrizeID) {
		t.Fatalf("1st prize item = %s, want one of %v", wantPrizeID, lottery.IttoPrizeCandidates)
	}
	wantPrizeName := tak.Prizes[0].ItemName
	wantNoticeMsg := fmt.Sprintf("%sからの品物「%s」を預かり所で受け取れます。", lottery.TakarakujiNPCName, wantPrizeName)

	a.elapseActionWait(hero)
	bought := a.command(token, hero, "takarakuji_buy", map[string]any{}, http.StatusOK)
	var buyResult struct {
		Purchased     bool `json:"purchased"`
		RemainingGold int  `json:"remaining_gold"`
		Ticket        struct {
			RoundID     int    `json:"round_id"`
			CharacterID string `json:"character_id"`
		} `json:"ticket"`
	}
	if err := json.Unmarshal(bought.Result, &buyResult); err != nil {
		t.Fatal(err)
	}
	if !buyResult.Purchased || buyResult.RemainingGold != 0 || buyResult.Ticket.RoundID != roundID || buyResult.Ticket.CharacterID != hero {
		t.Fatalf("unexpected buy result: %s", bought.Result)
	}

	// Expire both the SQL round deadline and the scheduled Valkey action through their stores.
	// One 1st prize per pool slot makes the hero win for every draw.
	past := time.Now().UTC().Add(-2 * time.Minute)
	if _, err := a.db.ExecContext(ctx, `UPDATE takarakuji_rounds SET draw_date = ?, prize_1_amount = ? WHERE round_id = ?`, past, lottery.TakarakujiMaxTickets, roundID); err != nil {
		t.Fatal(err)
	}
	schedRepo := scheduling.NewValkeyRepository(a.valkey)
	pendingBefore, err := schedRepo.FindPendingByActorID(ctx, "system")
	if err != nil {
		t.Fatal(err)
	}
	var drawAction core_scheduling.ScheduledAction
	foundAction := false
	for _, act := range pendingBefore {
		if act.ActionType == lottery.ActionTypeTakarakujiDraw {
			act.ExecuteAt = past
			if err := schedRepo.Schedule(ctx, act); err != nil {
				t.Fatal(err)
			}
			drawAction = act
			foundAction = true
			break
		}
	}
	if !foundAction {
		t.Fatalf("expected wireApp to schedule %s action under system actor", lottery.ActionTypeTakarakujiDraw)
	}

	// Before the worker runs, GET shows the purchase and settles nothing even past the deadline.
	beforeWorker := sceneData[takarakujiData](t, a.context(token, hero))
	if beforeWorker.RoundID != roundID || !beforeWorker.Purchased || beforeWorker.SoldCount != 1 {
		t.Fatalf("GET before worker unexpectedly settled or lost purchase: %+v", beforeWorker)
	}
	noticesBefore := a.homeNotices(token, hero, town, "takarakuji")
	if len(noticesBefore) != 0 {
		t.Fatalf("expected 0 delivery notices before worker runs, got %+v", noticesBefore)
	}

	// Trigger settlement strictly through the production worker returned by wireApp.
	dueActions, err := schedRepo.FetchDue(ctx, time.Now().UTC(), 50)
	if err != nil {
		t.Fatal(err)
	}
	var dueDraw core_scheduling.ScheduledAction
	foundDue := false
	for _, act := range dueActions {
		if act.ID == drawAction.ID {
			dueDraw = act
			foundDue = true
			break
		}
	}
	if !foundDue {
		t.Fatalf("expired takarakuji draw action %s not returned by FetchDue", drawAction.ID)
	}

	beforeRun := time.Now().UTC()
	a.worker.ProcessAction(ctx, dueDraw)
	afterRun := time.Now().UTC()

	// Observe the settled draw and next round through Gateway GET.
	afterWorker := sceneData[takarakujiData](t, a.context(token, hero))
	nextRoundID := afterWorker.RoundID
	if nextRoundID != roundID+1 || afterWorker.Purchased || afterWorker.SoldCount != 0 {
		t.Fatalf("expected settled round and clean next round in GET context, got %+v", afterWorker)
	}
	wantNextA := lottery.NextDrawDateJST(beforeRun)
	wantNextB := lottery.NextDrawDateJST(afterRun)
	gotNext := afterWorker.DrawDate
	if !gotNext.Equal(wantNextA) && !gotNext.Equal(wantNextB) {
		t.Fatalf("next round DrawDate = %v, want %v (or %v)", gotNext, wantNextA, wantNextB)
	}
	jst := time.FixedZone("JST", 9*60*60)
	gotNextJST := gotNext.In(jst)
	if (gotNextJST.Day() != 1 && gotNextJST.Day() != 11 && gotNextJST.Day() != 21) ||
		gotNextJST.Hour() != 0 || gotNextJST.Minute() != 0 || gotNextJST.Second() != 0 || !gotNext.After(beforeRun) {
		t.Fatalf("next round DrawDate %v is not a future 1st/11th/21st 00:00 JST", gotNextJST)
	}

	// Verify the prize landed in Depot and produced one @クラゲ Home delivery notice.
	a.elapseActionWait(hero)
	depotCtx := sceneData[depotData](t, a.enter(token, hero, town, "depot"))
	if depotCtx.ItemCount != 1 || len(depotCtx.Items) != 1 ||
		depotCtx.Items[0].DefinitionID != wantPrizeID || depotCtx.Items[0].Quantity != 1 {
		t.Fatalf("expected 1 prize %s in depot, got %+v", wantPrizeID, depotCtx)
	}
	noticesAfter := a.homeNotices(token, hero, town, "depot")
	if len(noticesAfter) != 1 || noticesAfter[0].NoticeType != depot.NoticeItemTransfer || noticesAfter[0].Message != wantNoticeMsg {
		t.Fatalf("expected 1 notice %q, got %+v", wantNoticeMsg, noticesAfter)
	}

	// Re-processing the same action through the worker must credit prize and notice only once.
	a.worker.ProcessAction(ctx, dueDraw)

	depotAgain := sceneData[depotData](t, a.context(token, hero))
	if depotAgain.ItemCount != 1 || len(depotAgain.Items) != 1 ||
		depotAgain.Items[0].DefinitionID != wantPrizeID || depotAgain.Items[0].Quantity != 1 {
		t.Fatalf("re-processing worker action duplicated depot prize: %+v", depotAgain)
	}
	noticesAgain := a.homeNotices(token, hero, town, "depot")
	if len(noticesAgain) != 1 {
		t.Fatalf("re-processing worker action duplicated delivery notice: %+v", noticesAgain)
	}

	// Verify the next round draw action remains scheduled in Valkey.
	pendingAfter, err := schedRepo.FindPendingByActorID(ctx, "system")
	if err != nil {
		t.Fatal(err)
	}
	var nextActionFound bool
	for _, act := range pendingAfter {
		if act.ActionType == lottery.ActionTypeTakarakujiDraw && act.State == core_scheduling.StatePending && act.ExecuteAt.Equal(gotNext) {
			nextActionFound = true
			break
		}
	}
	if !nextActionFound {
		t.Fatalf("expected pending next takarakuji draw action at %v in Valkey, got %+v", gotNext, pendingAfter)
	}
}
