package gvg

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"strconv"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/runhost"
)

// errHandedOff reports a round-0 roster write that found the first かいし committed.
var errHandedOff = errors.New("gvg room was handed to the run host")

// lobbyFacts are the room counters the first かいし freezes into the admission.
type lobbyFacts struct {
	TargetWins int                   `json:"target_wins"`
	Pool       int                   `json:"pool"`
	Colors     map[string]string     `json:"colors"`
	Guilds     map[string]MatchGuild `json:"guilds"`
}

// matchLobby is the run host's lobby port over the round-0 GvG room.
type matchLobby struct{ s *RunService }

// WithRoster is the first かいし (vs_guild.cgi:46–58). Under the room lock and
// the run host's waiting-admission transaction it reconciles committed
// departures, checks the room and starts enrollment. The pool is a counter,
// not escrow, so the admission carries it and no asset moves.
// Transaction: WithWaitingLobby. Lock Order: runs(0) -> gvg_exit_claims(0) -> characters(2).
func (l matchLobby) WithRoster(ctx context.Context, actor, roomID string, start func(context.Context, runhost.Admission) error) error {
	lobby := l.s.cfg.Lobby
	return lobby.withRoomLock(ctx, roomID, func(ctx context.Context) error {
		var handedKicks []kickPublication
		err := lobby.withWaitingLobby(ctx, roomID, func(ctx context.Context) error {
			detail, err := lobby.repo.GetRoom(ctx, roomID)
			if err != nil {
				return err
			}
			if detail.Room.Status != StatusRecruiting || detail.Room.Round > 0 {
				return ErrMatchAlreadyStarted
			}
			if _, err := lobby.recoverCommittedDepartures(ctx, &detail, ""); err != nil {
				return err
			}
			if err := checkFirstKaishi(detail, actor); err != nil {
				return err
			}
			handedKicks = detail.Room.pendingKicks
			a, err := handoffAdmission(detail, actor)
			if err != nil {
				return err
			}
			return start(ctx, a)
		})
		if errors.Is(err, errHandedOff) {
			return ErrMatchAlreadyStarted
		}
		if err != nil {
			return err
		}
		lobby.markKicksPublicLogged(ctx, roomID, handedKicks)
		return nil
	})
}

// checkFirstKaishi applies the first かいし's checks in legacy order: two
// colors, then the leader. Joining sets every color (vs_guild.cgi:46–58).
func checkFirstKaishi(d RoomDetail, actor string) error {
	if _, ok := findMember(d.Members, actor); !ok {
		return ErrCharacterNotInRoom
	}
	colors := map[string]bool{}
	for _, m := range d.Members {
		colors[m.GuildColor] = true
	}
	if len(colors) <= 1 {
		return ErrNeedAtLeastTwoGuilds
	}
	if d.Room.LeaderCharacterID != actor {
		return ErrNotRoomLeader
	}
	return nil
}

// recordGuild keeps the last guild recorded for a color, including joins rejected after the guild check (quest.cgi:964–968,1082–1096).
func (r *GvGRoom) recordGuild(g guild.Guild) {
	if r.GuildColors == nil {
		r.GuildColors = map[string]MatchGuild{}
	}
	r.GuildColors[g.Color] = MatchGuild{ID: g.ID, Name: g.Name}
}

// handoffAdmission freezes the room: the actor first, then members in room
// order, with the room's guild.cgi. A color the room never recorded, as in
// lobbies saved before guild.cgi was kept, takes its last listed member's guild.
func handoffAdmission(d RoomDetail, actor string) (runhost.Admission, error) {
	facts := lobbyFacts{TargetWins: d.Room.TargetWins, Pool: d.Room.PrizePool, Colors: map[string]string{}, Guilds: maps.Clone(d.Room.GuildColors)}
	if facts.Guilds == nil {
		facts.Guilds = map[string]MatchGuild{}
	}
	ids := []string{actor}
	actors := make([]corebattle.LifetimeActor, 1, len(d.Members))
	fallback := map[string]MatchGuild{}
	for _, m := range d.Members {
		var row corebattle.LifetimeActor
		if m.battleActor != nil {
			row = *m.battleActor
		}
		if m.CharacterID == actor {
			actors[0] = row
		} else {
			ids = append(ids, m.CharacterID)
			actors = append(actors, row)
		}
		facts.Colors[m.CharacterID] = m.GuildColor
		fallback[m.GuildColor] = MatchGuild{ID: m.GuildID, Name: m.GuildName}
	}
	for color, g := range fallback {
		if _, ok := facts.Guilds[color]; !ok {
			facts.Guilds[color] = g
		}
	}
	raw, err := json.Marshal(facts)
	if err != nil {
		return runhost.Admission{}, err
	}
	var waitingRows []runhost.LogRow
	for _, k := range d.Room.pendingKicks {
		waitingRows = append(waitingRows, runhost.KickLogRow(k.Until.Add(-KickActionWait), k.LeaderID, k.Result.LeaderName, k.Result.LeaderColor, k.Result.TargetName))
	}
	return runhost.Admission{
		Generation: "party:" + d.Room.ID, PartyID: d.Room.ID, ActorID: actor, CharacterIDs: ids, Actors: actors,
		StageID: strconv.Itoa(d.Room.Stage), Speed: d.Room.Speed, Name: d.Room.Name, Lobby: raw,
		MaxMembers: d.Room.MaxMembers, NeedJoin: d.Room.NeedJoin,
		AllowSpectators: d.Room.AllowSpectators, PasswordHash: d.Room.PasswordHash,
		WaitingRows: waitingRows,
	}, nil
}

// CleanupLobby publishes the committed handoff: the room, then its members' mappings.
func (l matchLobby) CleanupLobby(ctx context.Context, a runhost.Admission) error {
	lobby := l.s.cfg.Lobby
	return lobby.withRoomLock(ctx, a.PartyID, func(ctx context.Context) error {
		return lobby.removeHandedOffRoom(ctx, a.PartyID, a.CharacterIDs)
	})
}

// CheckSoloAdmission rejects solo runs: a match always comes from a lobby.
func (matchLobby) CheckSoloAdmission(context.Context, string) error { return runhost.ErrForbidden }

// withWaitingLobby serializes a round-0 roster write with the one-way SQL
// handoff, even when the Valkey room lease expires. A committed first かいし
// is published instead and reported as errHandedOff.
func (s *Service) withWaitingLobby(ctx context.Context, roomID string, fn func(context.Context) error) error {
	if s.handoff == nil {
		return s.txProvider.RunInTx(ctx, fn)
	}
	ran := false
	err := s.handoff(ctx, roomID, func(ctx context.Context) error {
		ran = true
		return fn(ctx)
	})
	var handed runhost.HandedOffError
	if ran || !errors.As(err, &handed) {
		return err
	}
	// The admission names every enrolled member, so mappings left by an
	// interrupted publication go even after the room body has.
	if err := s.removeHandedOffRoom(ctx, roomID, handed.Admission.CharacterIDs); err != nil {
		return err
	}
	return errHandedOff
}

// removeHandedOffRoom deletes a handed-off room, then the mappings of its
// members and of ids that still name it.
func (s *Service) removeHandedOffRoom(ctx context.Context, roomID string, ids []string) error {
	d, err := s.repo.GetRoom(ctx, roomID)
	if err != nil && !errors.Is(err, ErrRoomNotFound) {
		return err
	}
	if err == nil {
		for _, m := range d.Members {
			ids = append(ids, m.CharacterID)
		}
		if err := s.repo.DeleteRoom(ctx, roomID); err != nil {
			return err
		}
	}
	for _, id := range ids {
		if err := s.repo.DeleteCharacterRoom(ctx, id, roomID); err != nil {
			return err
		}
	}
	return nil
}

// RenewRoom validates waiting-room admission under the room lock and handoff
// guard, runs publish (when provided) to append the room log, and then extends
// the room deadline: legacy times rooms out by their log's last write
// (quest.cgi:86–91). A failed publish leaves the deadline unchanged; after a
// committed publish, renewal retries once and falls back to a bounded warning
// so callers do not blindly resubmit the same chat row.
// Transaction: WithWaitingLobby. Lock Order: runs(0) -> gvg_exit_claims(0) -> characters(2).
func (s *Service) RenewRoom(ctx context.Context, roomID, characterID string, publish func(context.Context) error) error {
	err := s.withRoomLock(ctx, roomID, func(lockedCtx context.Context) error {
		return s.withWaitingLobby(lockedCtx, roomID, func(ctx context.Context) error {
			detail, err := s.repo.GetRoom(ctx, roomID)
			if err != nil {
				return err
			}
			if _, err := s.recoverCommittedDepartures(ctx, &detail, ""); err != nil {
				return err
			}
			if len(detail.Members) == 0 {
				return ErrRoomNotFound
			}
			if detail.Room.Status != StatusRecruiting || detail.Room.Round > 0 {
				return ErrMatchAlreadyStarted
			}
			if _, member := findMember(detail.Members, characterID); !member && !detail.Room.AllowSpectators {
				return ErrCharacterNotInRoom
			}
			if publish != nil {
				if err := publish(ctx); err != nil {
					return err
				}
			}
			detail.Room.UpdatedAt = s.now()
			err = s.repo.SaveRoom(ctx, detail.Room, detail.Members)
			if err == nil {
				return nil
			}
			if publish == nil {
				return err
			}
			if ctx.Err() == nil {
				err = s.repo.SaveRoom(ctx, detail.Room, detail.Members)
			}
			if err != nil {
				slog.WarnContext(ctx, "waiting gvg room renewal failed after speech log append",
					slog.String("room_id", roomID), slog.String("character_id", characterID), slog.String("error", err.Error()))
			}
			return nil
		})
	})
	if errors.Is(err, errHandedOff) {
		return ErrMatchAlreadyStarted
	}
	return err
}
