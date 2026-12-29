package http

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/exile"
	"github.com/witchcraze/party2re/internal/playercontext"
	"github.com/witchcraze/party2re/internal/testutil/contexttest"
	"github.com/witchcraze/party2re/internal/testutil/timertest"
)

type exileGatewayFixture struct {
	*gatewayFixture
	calls []string
	vote  exile.VoteResult
}

func (f *exileGatewayFixture) GetBoard(_ context.Context, actor string) (exile.Board, error) {
	if actor != f.char.ID {
		f.t.Fatal("wrong board reader")
	}
	return exile.Board{Eligible: true, Petitions: []exile.Petition{{ID: "p1", TargetName: "Bad", Votes: []exile.Vote{}}}}, nil
}

func (f *exileGatewayFixture) Petition(_ context.Context, actor, target, reason string, now time.Time) (exile.Petition, error) {
	f.executions++
	f.calls = append(f.calls, fmt.Sprintf("petition %s %s %s %v", actor, target, reason, now.Location() == time.UTC))
	return exile.Petition{ID: "p2", TargetName: target, Reason: reason, Votes: []exile.Vote{}}, f.executionErr
}

func (f *exileGatewayFixture) Vote(_ context.Context, actor, target string, approve bool, _ time.Time) (exile.VoteResult, error) {
	f.executions++
	f.calls = append(f.calls, fmt.Sprintf("vote %s %s %v", actor, target, approve))
	return f.vote, f.executionErr
}

func exileGatewayRouter(t *testing.T, destination string, options ...Option) (*exileGatewayFixture, http.Handler) {
	t.Helper()
	f := &exileGatewayFixture{gatewayFixture: newGatewayFixture(t), vote: exile.VoteResult{Withdrawn: []exile.Petition{}, Petition: &exile.Petition{TargetName: "Bad", Votes: []exile.Vote{}}, Approvals: 2}}
	store := &gatewayNavigationStore{selection: playercontext.Selection{Destination: destination}}
	pc := contexttest.NewService(f.gatewayFixture, f.gatewayFixture, timertest.NewMemoryService(), testNavigation(store,
		playercontext.SceneDefinition{ID: "town"}, playercontext.SceneDefinition{ID: "exile", Parent: "town"}, playercontext.SceneDefinition{ID: "bank", Parent: "town"}))
	h, err := NewTestHandler(f.gatewayFixture, f.gatewayFixture, &struct{ AdventureService }{}, &struct{ ShopService }{},
		append([]Option{WithExile(f), WithPlayerContext(pc), func(h *Handler) { h.homes = f.gatewayFixture }}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	return f, h.Router()
}

func TestExileGatewayObservationAndCommands(t *testing.T) {
	f, router := exileGatewayRouter(t, "exile")
	status, observed := navigationGET(t, router)
	data := decodeSceneData[ExileSceneData](t, observed)
	if status != 200 || data.Parent != "town" || !data.Board.Eligible || len(data.Board.Petitions) != 1 || observed.Scene.Support.Observation != "details" || f.executions != 0 {
		t.Fatalf("missing exile board: %d %+v", status, observed)
	}
	for _, id := range []string{"exile_petition", "exile_approve", "exile_oppose"} {
		if !slices.ContainsFunc(observed.AvailableActions, func(a ContextAction) bool { return a.Action == id }) {
			t.Fatalf("missing %s: %+v", id, observed.AvailableActions)
		}
	}
	for _, body := range []string{
		`{"action":"exile_petition","params":{"target_name":"Bad","reason":"暴言"}}`,
		`{"action":"exile_approve","params":{"target_name":"Bad"}}`,
		`{"action":"exile_oppose","params":{"target_name":"Bad"}}`,
	} {
		if status, got := gatewayRequest(t, router, "hero", "session", "application/json", body, nil); status != 200 {
			t.Fatalf("%s: %d %s", body, status, got)
		}
	}
	want := []string{"petition hero Bad 暴言 true", "vote hero Bad true", "vote hero Bad false"}
	if !slices.Equal(f.calls, want) {
		t.Fatalf("calls %v", f.calls)
	}
}

func TestExileGatewayRejections(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{exile.ErrCancelLocked, 409, "EXILE_WITHDRAWAL_LOCKED"},
		{exile.ErrJobLevelTooLow, 409, "EXILE_JOB_LEVEL_TOO_LOW"},
		{exile.ErrPetitionLimit, 409, "EXILE_PETITION_LIMIT"},
		{exile.ErrPetitionNotFound, 404, "EXILE_PETITION_NOT_FOUND"},
		{fmt.Errorf("%w: too long", exile.ErrInvalidReason), 422, "EXILE_INVALID_REASON"},
	} {
		f, router := exileGatewayRouter(t, "exile")
		f.executionErr = tc.err
		status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"exile_oppose","params":{"target_name":"Bad"}}`, nil)
		if status != tc.status {
			t.Fatalf("%v: %d %s", tc.err, status, got)
		}
		assertGatewayError(t, got, tc.code)
	}
	for _, params := range []string{`{}`, `{"target_name":1}`, `{"target_name":"Bad","reason":"x"}`} {
		f, router := exileGatewayRouter(t, "exile")
		status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"exile_approve","params":`+params+`}`, nil)
		if status != 400 || f.executions != 0 {
			t.Fatalf("invalid params %s: %d %s", params, status, got)
		}
		assertGatewayError(t, got, "INVALID_ACTION_PARAMS")
	}
	f, router := exileGatewayRouter(t, "bank")
	if status, got := gatewayRequest(t, router, "hero", "session", "application/json", `{"action":"exile_approve","params":{"target_name":"Bad"}}`, nil); status != 409 || f.executions != 0 {
		t.Fatalf("voted outside the board: %d %s", status, got)
	}
}

// Exile commands log the typed command and the knight's $npc_com (exile.cgi:110,146-205).
func TestExileCommandsEcho(t *testing.T) {
	older, newer := time.Unix(1, 0), time.Unix(2, 0)
	voted := func(at time.Time) *exile.Petition {
		return &exile.Petition{TargetName: "Bad", ApplicantName: "Alice", CreatedAt: at, Votes: []exile.Vote{}}
	}
	none := []exile.Petition{}
	own := []exile.Petition{{TargetName: "First", CreatedAt: older, Votes: []exile.Vote{}}, {TargetName: "Mine", CreatedAt: newer, Votes: []exile.Vote{}}}
	for _, tc := range []struct {
		vote exile.VoteResult
		echoCase
	}{
		{exile.VoteResult{}, echoCase{"exile_petition", `{"target_name":"Bad","reason":"暴言"}`, "＠ついほう>Bad＠りゆう>暴言", "Badの件は受理した。追放するかは投票で決めるぞ。"}},
		{exile.VoteResult{Withdrawn: none, Petition: voted(older), Approvals: 2, Oppositions: 1}, echoCase{"exile_approve", `{"target_name":"Bad"}`, "＠さんせい>Bad", "Badの追放に賛成だな。現在、賛成2票、反対1票だ。"}},
		{exile.VoteResult{Withdrawn: none, Petition: voted(older), Approvals: 10, Oppositions: 1, Verdict: exile.VerdictGuilty}, echoCase{"exile_approve", `{"target_name":"Bad"}`, "＠さんせい>Bad", "賛成10票、反対1票。判決を言い渡す。Badを有罪とし、追放する！"}},
		{exile.VoteResult{Withdrawn: none, Petition: voted(older), Approvals: 1, Oppositions: 2}, echoCase{"exile_oppose", `{"target_name":"Bad"}`, "＠はんたい>Bad", "Badの追放に反対だな。現在、賛成1票、反対2票だ。"}},
		{exile.VoteResult{Withdrawn: none, Petition: voted(older), Approvals: 1, Oppositions: 10, Verdict: exile.VerdictAcquitted, ApplicantSleep: 90 * time.Minute}, echoCase{"exile_oppose", `{"target_name":"Bad"}`, "＠はんたい>Bad", "賛成1票、反対10票。判決を言い渡す。Badは無罪だ。申請したAliceに1時間30分間の眠りを命じる！"}},
		{exile.VoteResult{Withdrawn: own}, echoCase{"exile_oppose", `{"target_name":"Mine"}`, "＠はんたい>Mine", "Mineに対する申請の取り下げを認める。"}},
		{exile.VoteResult{Withdrawn: own, Petition: voted(older), Oppositions: 1}, echoCase{"exile_oppose", `{"target_name":"Bad"}`, "＠はんたい>Bad", "Mineに対する申請の取り下げを認める。"}},
		{exile.VoteResult{Withdrawn: own[:1], Petition: voted(newer), Oppositions: 1}, echoCase{"exile_oppose", `{"target_name":"Bad"}`, "＠はんたい>Bad", "Badの追放に反対だな。現在、賛成0票、反対1票だ。"}},
	} {
		log := &fakePlaceLog{}
		f, router := exileGatewayRouter(t, "exile", WithPlaceLog(log))
		f.vote = tc.vote
		status, raw := gatewayRequest(t, router, "hero", "session", "application/json", saleGatewayBody(tc.action, tc.params), nil)
		assertEcho(t, log, status, raw, tc.echoCase)
		if log.rows[0].Name != "@追放騎士" {
			t.Fatalf("speaker %q", log.rows[0].Name)
		}
	}
}
