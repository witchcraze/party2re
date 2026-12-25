package party_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/adventure"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/id"
	"github.com/witchcraze/party2re/internal/party"
	"github.com/witchcraze/party2re/internal/testutil"
	"github.com/witchcraze/party2re/internal/testutil/txtest"
)

func liveLobbyRepository(t *testing.T, partyIDs, actors []string) (valkey.Client, *party.ValkeyRepository, string) {
	t.Helper()
	client := testutil.OpenValkey(t)
	prefix := "party2:test:party-lobby:" + id.New() + ":"
	t.Cleanup(func() {
		ctx := context.Background()
		keys := []string{prefix + "lobbies"}
		for _, id := range partyIDs {
			keys = append(keys, prefix+"lobby:"+id)
		}
		for _, actor := range actors {
			keys = append(keys, prefix+"character:"+actor)
		}
		for _, key := range keys {
			if err := client.Do(ctx, client.B().Del().Key(key).Build()).Error(); err != nil {
				t.Error(err)
			}
		}
	})
	repo := party.NewValkeyRepository(client, party.WithLobbyKeyPrefix(prefix+"lobby:"),
		party.WithCharacterKeyPrefix(prefix+"character:"), party.WithLobbiesIndexKey(prefix+"lobbies"))
	return client, repo, prefix
}

func TestLiveLobbyRenewalKeepsAllLookups(t *testing.T) {
	client, repo, prefix := liveLobbyRepository(t, []string{"original", "other"}, []string{"leader", "ally", "peer"})
	ctx := t.Context()
	p := sampleTestParty("original", "leader", "Original")
	seedIdleLobby(t, repo, p)
	other := sampleTestParty("other", "peer", "Other")
	seedIdleLobby(t, repo, other)

	originalExpiry := time.Now().Add(2 * time.Second)
	lobbyKey := prefix + "lobby:" + p.ID
	actorKey := func(actor string) string { return prefix + "character:" + actor }
	for _, key := range []string{lobbyKey, actorKey("leader")} {
		if err := client.Do(ctx, client.B().Pexpireat().Key(key).MillisecondsTimestamp(originalExpiry.UnixMilli()).Build()).Error(); err != nil {
			t.Fatal(err)
		}
	}
	ally := party.Member{PartyID: p.ID, CharacterID: "ally", JoinedAt: p.CreatedAt.Add(time.Second)}
	if err := repo.AddMember(ctx, ally); err != nil {
		t.Fatal(err)
	}

	expiry := func(key string) int64 {
		t.Helper()
		n, err := client.Do(ctx, client.B().Pexpiretime().Key(key).Build()).AsInt64()
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := expiry(lobbyKey); got <= originalExpiry.UnixMilli() ||
		got != expiry(actorKey("leader")) || got != expiry(actorKey("ally")) {
		t.Fatalf("lobby and members did not renew together, lobby deadline %d", got)
	}
	timer := time.NewTimer(time.Until(originalExpiry))
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for _, actor := range []string{"leader", "ally"} {
		got, _, err := repo.GetActivePartyByCharacter(ctx, actor)
		if err != nil || got.ID != p.ID {
			t.Fatalf("%s lost membership after initial expiry: %v, %v", actor, got.ID, err)
		}
	}

	chars := &liveTestCharRepo{chars: map[string]corecharacter.Character{
		"leader": {ID: "leader", Stats: corecharacter.Stats{HP: 50, MaxHP: 50}},
	}}
	service, err := party.NewService(repo, chars, liveTestStageProvider{}, adventure.CalculateExitFatigue, party.WithStubs(), party.WithTransactionProvider(txtest.Passthrough{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.JoinParty(ctx, other.ID, "leader", ""); !errors.Is(err, party.ErrAlreadyInParty) {
		t.Fatalf("join another lobby = %v", err)
	}
	if _, err := service.CreateParty(ctx, "leader", party.CreatePartyRequest{Name: "Duplicate", StageID: "stage-1", Speed: 3}); !errors.Is(err, party.ErrAlreadyInParty) {
		t.Fatalf("create another lobby = %v", err)
	}
	if err := repo.RemoveMember(ctx, p.ID, "leader"); err != nil {
		t.Fatal(err)
	}
	handover, member, err := repo.GetActivePartyByCharacter(ctx, "ally")
	if err != nil || handover.LeaderCharacterID != "ally" || !member.IsLeader {
		t.Fatalf("leader handover = %+v, %+v, %v", handover, member, err)
	}
	if expiry(lobbyKey) != expiry(actorKey("ally")) {
		t.Fatal("handover did not renew the remaining mapping")
	}
	// Shorten the mapping so only a renewal that republishes it can realign the deadlines.
	if err := client.Do(ctx, client.B().Pexpire().Key(actorKey("ally")).Milliseconds(60_000).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if err := repo.RenewLobby(ctx, handover.ID, "ally", time.Now()); err != nil {
		t.Fatal(err)
	}
	if expiry(lobbyKey) != expiry(actorKey("ally")) {
		t.Fatal("talk renewal did not renew the remaining mapping")
	}

	// A later lobby owns the mapping while the old roster still refers to it.
	if err := client.Do(ctx, client.B().Set().Key(actorKey("ally")).Value(other.ID).ExSeconds(600).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if err := repo.RemoveMember(ctx, p.ID, "ally"); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteParty(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := client.Do(ctx, client.B().Get().Key(actorKey("ally")).Build()).ToString(); err != nil || got != other.ID {
		t.Fatalf("cleanup removed the other lobby's mapping: %q, %v", got, err)
	}
}

func TestLiveLobbyIndexFailureLeavesNoPublication(t *testing.T) {
	client, repo, prefix := liveLobbyRepository(t, []string{"new", "other"}, []string{"leader", "peer"})
	ctx := t.Context()
	p := sampleTestParty("new", "leader", "New")
	leader := party.Member{PartyID: p.ID, CharacterID: p.LeaderCharacterID, IsLeader: true, JoinedAt: p.CreatedAt}
	indexKey := prefix + "lobbies"
	if err := client.Do(ctx, client.B().Set().Key(indexKey).Value("wrong type").Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveParty(ctx, p, leader); err == nil {
		t.Fatal("publication succeeded with an unwritable index")
	}
	for _, key := range []string{prefix + "lobby:" + p.ID, prefix + "character:" + leader.CharacterID} {
		if result := client.Do(ctx, client.B().Get().Key(key).Build()); !valkey.IsValkeyNil(result.Error()) {
			t.Fatalf("failed publication left %s: %v", key, result.Error())
		}
	}
	if err := client.Do(ctx, client.B().Del().Key(indexKey).Build()).Error(); err != nil {
		t.Fatal(err)
	}
	other := sampleTestParty("other", "peer", "Other")
	seedIdleLobby(t, repo, other)
	if err := repo.SaveParty(ctx, p, leader); err != nil {
		t.Fatal(err)
	}
	if parties, total, err := repo.ListParties(ctx, party.StatusRecruiting, 10, 0); err != nil || total != 2 || len(parties) != total {
		t.Fatalf("recruiting list after retry = %+v, %d, %v", parties, total, err)
	}
	for actor, want := range map[string]string{leader.CharacterID: p.ID, other.LeaderCharacterID: other.ID} {
		if got, _, err := repo.GetActivePartyByCharacter(ctx, actor); err != nil || got.ID != want {
			t.Fatalf("mapping for %s = %s, %v", actor, got.ID, err)
		}
	}
}

func TestLiveLobbyUnknownOperationRejected(t *testing.T) {
	client, repo, prefix := liveLobbyRepository(t, []string{"existing", "missing"}, []string{"leader", "ally"})
	ctx := t.Context()

	p := sampleTestParty("existing", "leader", "Existing")
	leader := party.Member{PartyID: p.ID, CharacterID: "leader", IsLeader: true, JoinedAt: p.CreatedAt}
	ally := party.Member{PartyID: p.ID, CharacterID: "ally", JoinedAt: p.CreatedAt.Add(time.Second)}
	if err := repo.SaveParty(ctx, p, leader, ally); err != nil {
		t.Fatal(err)
	}

	lobbyKey := prefix + "lobby:" + p.ID
	indexKey := prefix + "lobbies"
	actorKey := func(actor string) string { return prefix + "character:" + actor }

	// Shorten expiries to a distinct deadline so any accidental republish changes PEXPIRETIME.
	shortExpiry := time.Now().Add(90 * time.Second).UnixMilli()
	for _, key := range []string{lobbyKey, actorKey("leader"), actorKey("ally")} {
		if err := client.Do(ctx, client.B().Pexpireat().Key(key).MillisecondsTimestamp(shortExpiry).Build()).Error(); err != nil {
			t.Fatal(err)
		}
	}

	getString := func(key string) string {
		t.Helper()
		s, err := client.Do(ctx, client.B().Get().Key(key).Build()).ToString()
		if err != nil {
			t.Fatalf("GET %s: %v", key, err)
		}
		return s
	}
	getExpiry := func(key string) int64 {
		t.Helper()
		n, err := client.Do(ctx, client.B().Pexpiretime().Key(key).Build()).AsInt64()
		if err != nil {
			t.Fatalf("PEXPIRETIME %s: %v", key, err)
		}
		return n
	}
	getScore := func(member string) float64 {
		t.Helper()
		score, err := client.Do(ctx, client.B().Zscore().Key(indexKey).Member(member).Build()).AsFloat64()
		if err != nil {
			t.Fatalf("ZSCORE %s %s: %v", indexKey, member, err)
		}
		return score
	}

	beforePayload := getString(lobbyKey)
	beforeScore := getScore(p.ID)
	beforeLobbyExpiry := getExpiry(lobbyKey)
	beforeLeaderExpiry := getExpiry(actorKey("leader"))
	beforeAllyExpiry := getExpiry(actorKey("ally"))
	beforeLeaderMapping := getString(actorKey("leader"))
	beforeAllyMapping := getString(actorKey("ally"))

	later := time.Now().Add(10 * time.Minute)
	sentinels := []error{
		party.ErrNotFound,
		party.ErrPartyNotRecruiting,
		party.ErrAlreadyInParty,
		party.ErrPartyFull,
		party.ErrCharacterNotInParty,
	}

	for _, op := range []string{"update", "bogus", ""} {
		t.Run("existing/"+op, func(t *testing.T) {
			err := repo.MutateLobbyForTest(ctx, op, p.ID, `{"id":"tampered"}`, later)
			if err == nil {
				t.Fatalf("expected error for unknown op %q on existing lobby, got nil", op)
			}
			if !strings.Contains(err.Error(), "ERR_UNKNOWN_OP") {
				t.Fatalf("unknown op %q error = %v, want ERR_UNKNOWN_OP", op, err)
			}
			for _, sentinel := range sentinels {
				if errors.Is(err, sentinel) {
					t.Fatalf("unknown op %q error %v should not map to sentinel %v", op, err, sentinel)
				}
			}
			if got := getString(lobbyKey); got != beforePayload {
				t.Fatalf("lobby payload changed after unknown op %q:\ngot:  %s\nwant: %s", op, got, beforePayload)
			}
			if got := getScore(p.ID); got != beforeScore {
				t.Fatalf("index score changed after unknown op %q: got %v, want %v", op, got, beforeScore)
			}
			if got := getExpiry(lobbyKey); got != beforeLobbyExpiry {
				t.Fatalf("lobby expiry changed after unknown op %q: got %d, want %d", op, got, beforeLobbyExpiry)
			}
			if got := getExpiry(actorKey("leader")); got != beforeLeaderExpiry {
				t.Fatalf("leader mapping expiry changed after unknown op %q: got %d, want %d", op, got, beforeLeaderExpiry)
			}
			if got := getExpiry(actorKey("ally")); got != beforeAllyExpiry {
				t.Fatalf("ally mapping expiry changed after unknown op %q: got %d, want %d", op, got, beforeAllyExpiry)
			}
			if got := getString(actorKey("leader")); got != beforeLeaderMapping {
				t.Fatalf("leader mapping changed after unknown op %q: got %q, want %q", op, got, beforeLeaderMapping)
			}
			if got := getString(actorKey("ally")); got != beforeAllyMapping {
				t.Fatalf("ally mapping changed after unknown op %q: got %q, want %q", op, got, beforeAllyMapping)
			}
		})

		t.Run("missing/"+op, func(t *testing.T) {
			err := repo.MutateLobbyForTest(ctx, op, "missing", `{"id":"missing"}`, later)
			if err == nil {
				t.Fatalf("expected error for unknown op %q on missing lobby, got nil", op)
			}
			if !strings.Contains(err.Error(), "ERR_UNKNOWN_OP") {
				t.Fatalf("unknown op %q on missing lobby error = %v, want ERR_UNKNOWN_OP", op, err)
			}
			for _, sentinel := range sentinels {
				if errors.Is(err, sentinel) {
					t.Fatalf("unknown op %q on missing lobby error %v should not map to sentinel %v", op, err, sentinel)
				}
			}
			if res := client.Do(ctx, client.B().Get().Key(prefix+"lobby:missing").Build()); !valkey.IsValkeyNil(res.Error()) {
				t.Fatalf("unknown op %q created missing lobby key: %v", op, res.Error())
			}
			if res := client.Do(ctx, client.B().Zscore().Key(indexKey).Member("missing").Build()); !valkey.IsValkeyNil(res.Error()) {
				t.Fatalf("unknown op %q indexed missing lobby: %v", op, res.Error())
			}
		})
	}
}
