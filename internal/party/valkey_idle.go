package party

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/valkey-io/valkey-go"
)

func (r *ValkeyRepository) DueLobbies(ctx context.Context, now time.Time, limit int) ([]string, error) {
	before := "(" + strconv.FormatInt(now.UnixMilli(), 10)
	cmd := r.client.B().Zrangebyscore().Key(r.lobbiesIndexKey).Min("-inf").Max(before).Limit(0, int64(limit)).Build()
	return r.client.Do(ctx, cmd).AsStrSlice()
}

type lobbyTimeoutPayload struct {
	DefaultMS int64            `json:"default_ms"`
	MembersMS map[string]int64 `json:"members_ms,omitempty"`
}

func (r *ValkeyRepository) BeginLobbyTimeout(ctx context.Context, id string, now time.Time, memberDeadlines map[string]time.Time) ([]Member, map[string]time.Time, error) {
	payload := lobbyTimeoutPayload{DefaultMS: now.Add(lobbyIdleSleep).UnixMilli()}
	if len(memberDeadlines) > 0 {
		payload.MembersMS = make(map[string]int64, len(memberDeadlines))
		for charID, until := range memberDeadlines {
			payload.MembersMS[charID] = until.UTC().UnixMilli()
		}
	}
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, err
	}
	data, err := r.mutateLobby(ctx, "timeout", id, string(rawPayload), now).AsBytes()
	if valkey.IsValkeyNil(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, mapLuaError(err)
	}
	var state storedLobbyState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, nil, err
	}
	members := make([]Member, 0, len(state.Members))
	deadlines := make(map[string]time.Time, len(state.Members))
	defaultUntil := time.UnixMilli(state.SleepUntil).UTC()
	for _, member := range state.Members {
		members = append(members, member.Member)
		if ms, ok := state.SleepUntils[member.CharacterID]; ok {
			deadlines[member.CharacterID] = time.UnixMilli(ms).UTC()
		} else {
			deadlines[member.CharacterID] = defaultUntil
		}
	}
	return members, deadlines, nil
}

func (r *ValkeyRepository) RetryLobbyTimeout(ctx context.Context, id string, now time.Time) error {
	// XX GT moves a failed candidate behind older work without touching a
	// deadline renewed by a command or recreating a removed index entry.
	cmd := r.client.B().Zadd().Key(r.lobbiesIndexKey).Xx().Gt().ScoreMember().ScoreMember(float64(now.UnixMilli()), id).Build()
	return r.client.Do(ctx, cmd).Error()
}

// RenewLobby moves a waiting lobby's idle deadline to now plus the timeout for
// a member, or for anyone when it allows spectators.
func (r *ValkeyRepository) RenewLobby(ctx context.Context, id, characterID string, now time.Time) error {
	return mapLuaError(r.mutateLobby(ctx, "renew", id, characterID, now).Error())
}
