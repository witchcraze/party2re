package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/character"
	"github.com/witchcraze/party2re/internal/customskill"
	"github.com/witchcraze/party2re/internal/guild"
	"github.com/witchcraze/party2re/internal/playercontext"
)

type inspectSources struct {
	guild         guild.Guild
	guildErr      error
	gems          []customskill.ResolvedGem
	gemsErr       error
	state         character.PresenceState
	stateErr      error
	saved         time.Time
	savedErr      error
	location      playercontext.PublicLocation
	locationErr   error
	locationCalls int
}

func (s *inspectSources) InspectLocation(_ context.Context, id string) (playercontext.PublicLocation, error) {
	s.locationCalls++
	if id != "peer" {
		return playercontext.PublicLocation{}, errors.New("location read for wrong character")
	}
	return s.location, s.locationErr
}

func (s *inspectSources) Inspect(_ context.Context, _, targetID, targetName string) (character.InspectResult, error) {
	if targetID != "" || targetName != "相手" {
		return character.InspectResult{}, errors.New("unexpected inspect target")
	}
	return character.InspectResult{CharacterID: "peer", Name: "相手"}, nil
}
func (s *inspectSources) FindByCharacter(context.Context, string) (guild.Guild, guild.Member, bool, error) {
	if s.guildErr != nil {
		return guild.Guild{}, guild.Member{}, false, s.guildErr
	}
	if s.guild.ID == "" {
		return guild.Guild{}, guild.Member{}, false, nil
	}
	return s.guild, guild.Member{}, true, nil
}
func (s *inspectSources) GetEquippedGems(context.Context, string) ([]customskill.ResolvedGem, error) {
	return s.gems, s.gemsErr
}
func (s *inspectSources) State(context.Context, string) (character.PresenceState, error) {
	return s.state, s.stateErr
}

func (s *inspectSources) LastSave(context.Context, string) (time.Time, error) {
	return s.saved, s.savedErr
}

func TestPlayerInspectAdapter(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	adapter := func(s *inspectSources) playerInspectAdapter {
		return playerInspectAdapter{status: s, guild: s, skills: s, presence: s, activity: s, location: s, now: func() time.Time { return now }}
	}

	s := &inspectSources{guild: guild.Guild{ID: "g1", Name: "ギルド"}, gems: []customskill.ResolvedGem{{ID: "gem-1", Name: "名前:gem-1"}, {ID: "gem-3", Name: "名前:gem-3"}},
		state: character.PresenceState{LoginMessage: "やあ", SampledAt: now.Add(-10 * time.Minute)}, saved: now.Add(-time.Minute), location: playercontext.PublicLocation{Kind: "quest"}}
	got, err := adapter(s).InspectPlayer(context.Background(), "hero", "相手")
	if err != nil || got.CharacterID != "peer" || got.GuildName != "ギルド" || len(got.Gems) != 2 || got.Gems[1] != "gem-3" ||
		got.LoginMessage != "やあ" || !got.Online || got.LastUpdatedAt == nil || !got.LastUpdatedAt.Equal(now.Add(-time.Minute)) || got.Location == nil || got.Location.Kind != "quest" ||
		len(got.GemNames) != 2 || got.GemNames[1] != "名前:gem-3" {
		t.Fatalf("%+v %v", got, err)
	}

	// Exact inclusive boundary (lib/system.cgi:335) delegates to PresenceState.Online.
	s = &inspectSources{state: character.PresenceState{SampledAt: now.Add(-character.PresenceWindowSeconds * time.Second)}, location: playercontext.PublicLocation{Kind: "quest"}}
	got, err = adapter(s).InspectPlayer(context.Background(), "hero", "相手")
	if err != nil || !got.Online || got.Location == nil || s.locationCalls != 1 {
		t.Fatalf("inclusive boundary: %+v %v calls=%d", got, err, s.locationCalls)
	}

	// Online target with omitted public location leaves Location nil.
	s = &inspectSources{state: character.PresenceState{SampledAt: now}}
	got, err = adapter(s).InspectPlayer(context.Background(), "hero", "相手")
	if err != nil || !got.Online || got.Location != nil || s.locationCalls != 1 {
		t.Fatalf("online without location: %+v %v calls=%d", got, err, s.locationCalls)
	}

	// No guild, skill, recent sample or known save are empty facts, not failures.
	s = &inspectSources{state: character.PresenceState{SampledAt: now.Add(-time.Hour)}}
	got, err = adapter(s).InspectPlayer(context.Background(), "hero", "相手")
	if err != nil || got.GuildID != "" || got.Gems == nil || len(got.Gems) != 0 || got.GemNames == nil || got.Online || got.LastUpdatedAt != nil || got.Location != nil || s.locationCalls != 0 {
		t.Fatalf("%+v %v", got, err)
	}

	storage := errors.New("storage down")
	for name, s := range map[string]*inspectSources{
		"guild": {guildErr: storage}, "skill": {gemsErr: storage},
		"presence": {stateErr: storage},
		"activity": {savedErr: storage},
		"location": {state: character.PresenceState{SampledAt: now}, locationErr: storage},
	} {
		if _, err := adapter(s).InspectPlayer(context.Background(), "hero", "相手"); !errors.Is(err, storage) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	s = &inspectSources{gemsErr: customskill.ErrGemNotFound}
	if _, err := adapter(s).InspectPlayer(context.Background(), "hero", "相手"); !errors.Is(err, customskill.ErrGemNotFound) {
		t.Fatalf("unresolved gem: %v", err)
	}
}
