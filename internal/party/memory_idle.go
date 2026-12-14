package party

import (
	"context"
	"sort"
	"time"
)

func (r *MemoryRepository) DueLobbies(_ context.Context, now time.Time, limit int) ([]string, error) { //lint:ignore production-deadcode tracked in #3408
	r.mu.RLock()
	defer r.mu.RUnlock()
	var ids []string
	for id, score := range r.memLobbyDue {
		if score < now.UnixMilli() {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		if r.memLobbyDue[ids[i]] == r.memLobbyDue[ids[j]] {
			return ids[i] < ids[j]
		}
		return r.memLobbyDue[ids[i]] < r.memLobbyDue[ids[j]]
	})
	return ids[:min(limit, len(ids))], nil
}

func (r *MemoryRepository) BeginLobbyTimeout(_ context.Context, id string, now time.Time, memberDeadlines map[string]time.Time) ([]Member, map[string]time.Time, error) { //lint:ignore production-deadcode tracked in #3408
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.memLobbies[id]
	if !ok || !r.clock().Before(r.memLobbyExp[id]) {
		r.deleteLobbyLocked(id)
		return nil, nil, nil
	}
	if p.Status != StatusRecruiting {
		return nil, nil, ErrPartyNotRecruiting
	}
	if p.idleAt >= now.UnixMilli() {
		return nil, nil, nil
	}
	starting := p.sleepUntil == 0
	if starting {
		p.sleepUntil = now.Add(lobbyIdleSleep).UnixMilli()
		if len(memberDeadlines) > 0 {
			p.sleepUntils = make(map[string]int64, len(memberDeadlines))
			for charID, until := range memberDeadlines {
				p.sleepUntils[charID] = until.UTC().UnixMilli()
			}
		}
		r.memLobbies[id] = p
		r.memLobbyExp[id] = r.clock().Add(r.lobbyTTL)
	}
	members := make([]Member, 0, len(r.memMembers[id]))
	deadlines := make(map[string]time.Time, len(r.memMembers[id]))
	defaultUntil := time.UnixMilli(p.sleepUntil).UTC()
	for actor, member := range r.memMembers[id] {
		if r.hasOtherLobbyLocked(id, actor) {
			delete(r.memMembers[id], actor)
			continue
		}
		if starting {
			r.memCharParty[actor] = id
		}
		members = append(members, member)
		if ms, ok := p.sleepUntils[actor]; ok {
			deadlines[actor] = time.UnixMilli(ms).UTC()
		} else {
			deadlines[actor] = defaultUntil
		}
	}
	sort.Slice(members, func(i, j int) bool {
		return members[i].JoinedAt.Before(members[j].JoinedAt)
	})
	return members, deadlines, nil
}

func (r *MemoryRepository) RetryLobbyTimeout(ctx context.Context, id string, now time.Time) error { //lint:ignore production-deadcode tracked in #3408
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if score, ok := r.memLobbyDue[id]; ok && score < now.UnixMilli() {
		r.memLobbyDue[id] = now.UnixMilli()
	}
	return nil
}

func (r *MemoryRepository) RenewLobby(_ context.Context, id, characterID string, now time.Time) error { //lint:ignore production-deadcode tracked in #3408
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.memLobbies[id]
	if !ok || !r.clock().Before(r.memLobbyExp[id]) {
		return ErrNotFound
	}
	if p.Status != StatusRecruiting || p.sleepUntil != 0 {
		return ErrPartyNotRecruiting
	}
	if _, member := r.memMembers[id][characterID]; !member && !p.AllowSpectators {
		return ErrCharacterNotInParty
	}
	p.idleAt = now.Add(lobbyIdleTimeout).UnixMilli()
	r.touchLocked(p, false)
	return nil
}
