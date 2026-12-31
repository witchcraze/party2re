package eventplaza

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/valkey-io/valkey-go"
	"github.com/witchcraze/party2re/internal/core/random"
)

const (
	// ValkeyPresenceKey has no expiry: each visit to the plaza removes old rows.
	ValkeyPresenceKey         = "party2:eventplaza:presence"
	defaultPresenceRetryLimit = 64
	maxPresenceRetryShift     = 8
)

// ValkeyPresenceTracker owns ordered presence records scored by their time markers.
// WATCH protects snapshot selection and cleanup against concurrent crowd/heartbeat writes.
type ValkeyPresenceTracker struct {
	client     valkey.Client
	key        string
	retryLimit int
}

func NewValkeyPresenceTracker(client valkey.Client) (*ValkeyPresenceTracker, error) {
	if client == nil {
		return nil, ErrNilDependency
	}
	return &ValkeyPresenceTracker{client: client, key: ValkeyPresenceKey, retryLimit: defaultPresenceRetryLimit}, nil
}

// Visit selects the merchant from the stored rows plus visitors, then cleans up.
func (t *ValkeyPresenceTracker) Visit(ctx context.Context, visitors int, now time.Time) (int, error) {
	var stored int
	err := t.update(ctx, func(rows []Presence) []Presence {
		rows, stored = visitRows(rows, visitors, now)
		return rows
	})
	if err != nil {
		return 0, err
	}
	return stored, nil
}

func (t *ValkeyPresenceTracker) AppendCrowd(ctx context.Context, crowd []Presence) error {
	return t.update(ctx, func(rows []Presence) []Presence { return append(rows, crowd...) })
}

// Rows returns every stored row in insertion order, expired ones included.
func (t *ValkeyPresenceTracker) Rows(ctx context.Context) ([]Presence, error) {
	return t.read(ctx, t.client)
}

type valkeyReader interface {
	B() valkey.Builder
	Do(ctx context.Context, cmd valkey.Completed) valkey.ValkeyResult
}

func (t *ValkeyPresenceTracker) read(ctx context.Context, client valkeyReader) ([]Presence, error) {
	values, err := client.Do(ctx, client.B().Zrange().Key(t.key).Min("0").Max("-1").Withscores().Build()).AsZScores()
	if err != nil {
		return nil, err
	}
	// Member prefixes preserve insertion order independently of the marker scores.
	slices.SortStableFunc(values, func(a, b valkey.ZScore) int { return strings.Compare(a.Member, b.Member) })
	rows := make([]Presence, 0, len(values))
	for _, value := range values {
		name, err := parsePresenceMember(value.Member)
		if err != nil {
			return nil, err
		}
		name, icon, _ := strings.Cut(name, "|")
		rows = append(rows, Presence{Name: name, Icon: icon, Marker: time.Unix(int64(value.Score), 0).UTC()})
	}
	return rows, nil
}

func (t *ValkeyPresenceTracker) update(ctx context.Context, change func([]Presence) []Presence) error {
	retryLimit := t.retryLimit
	if retryLimit <= 0 {
		retryLimit = defaultPresenceRetryLimit
	}
	return t.client.Dedicated(func(client valkey.DedicatedClient) error {
		defer func() {
			// A cancelled request must not return a still-watched socket to the pool.
			if err := client.Do(ctx, client.B().Unwatch().Build()).Error(); err != nil {
				client.Close()
			}
		}()
		for attempt := 0; attempt < retryLimit; attempt++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := client.Do(ctx, client.B().Watch().Key(t.key).Build()).Error(); err != nil {
				return err
			}
			rows, err := t.read(ctx, client)
			if err != nil {
				return err
			}
			rows = change(rows)
			commands := []valkey.Completed{client.B().Multi().Build(), client.B().Del().Key(t.key).Build()}
			if len(rows) > 0 {
				add := client.B().Zadd().Key(t.key).ScoreMember()
				for i, row := range rows {
					member := fmt.Sprintf("v1:%020d:%s", i, row.Name)
					if row.Icon != "" {
						member += "|" + row.Icon
					}
					add = add.ScoreMember(float64(row.Marker.Unix()), member)
				}
				commands = append(commands, add.Build())
			}
			commands = append(commands, client.B().Exec().Build())
			results := client.DoMulti(ctx, commands...)
			for _, result := range results[:len(results)-1] {
				if err := result.Error(); err != nil {
					return err
				}
			}
			committed, err := results[len(results)-1].ToArray()
			if valkey.IsValkeyNil(err) {
				// Back off contending writers instead of exhausting retries in a tight loop.
				delay := time.Duration(1+random.Intn(1<<min(attempt, maxPresenceRetryShift))) * time.Millisecond
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(delay):
				}
				continue
			}
			if err != nil {
				return err
			}
			for _, result := range committed {
				if err := result.Error(); err != nil {
					return err
				}
			}
			return nil
		}
		return fmt.Errorf("plaza presence changed concurrently after %d attempts; retry request", retryLimit)
	})
}

func parsePresenceMember(member string) (string, error) {
	rest, ok := strings.CutPrefix(member, "v1:")
	if !ok {
		return "", fmt.Errorf("invalid plaza presence member %q", member)
	}
	ordinal, name, ok := strings.Cut(rest, ":")
	if !ok || ordinal == "" || name == "" {
		return "", fmt.Errorf("invalid plaza presence member %q", member)
	}
	if _, err := strconv.ParseUint(ordinal, 10, 64); err != nil {
		return "", fmt.Errorf("invalid plaza presence member %q", member)
	}
	return name, nil
}
