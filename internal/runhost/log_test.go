package runhost

import (
	"slices"
	"testing"
	"time"

	"github.com/witchcraze/party2re/internal/battle"
	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/testutil/randomtest"
)

// A private row reaches only its sender and recipient; rows come newest first
// (system.cgi:618–633).
func TestVisibleLogFiltersPrivateRows(t *testing.T) {
	public := LogRow{Entry: placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "a", Name: "public"}}
	private := LogRow{Entry: placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "a", Name: "private", RecipientCharacterID: "b"}}
	r := State{Log: []LogRow{public, private}}
	for viewer, want := range map[string][]string{"a": {"private", "public"}, "b": {"private", "public"}, "c": {"public"}, "": {"public"}} {
		got := r.visibleLog(viewer)
		names := make([]string, len(got))
		for i, row := range got {
			names[i] = row.Name
		}
		if !slices.Equal(names, want) {
			t.Fatalf("viewer %q sees %v, want %v", viewer, names, want)
		}
	}
}

// Narration facts carry the names the room showed when the effect ran; an
// NPC keeps its `@` marker for rendering.
func TestLoggedNarrationNamesFactsFromTheBattle(t *testing.T) {
	gear := &corebattle.BattleGearStats{}
	state := corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{
		{Participant: corebattle.Participant{ID: "p", Name: "アリス", TeamID: "a", HP: 100, MaxHP: 100, Gear: gear}, Tension: 1},
		{Participant: corebattle.Participant{ID: "n", Name: "スライム", TeamID: "b", HP: 100, MaxHP: 100, Gear: gear}, NPC: true, Tension: 1},
	}}
	c := corebattle.DamageContext{EffectContext: corebattle.EffectContext{TargetContext: corebattle.TargetContext{ActorID: "p", PartyIDs: []string{"p"}, EnemyIDs: []string{"n"}}}}
	if _, err := state.ApplyToolDamage(&c, "n", 50, true, true, randomtest.NewDeterministic(1)); err != nil {
		t.Fatal(err)
	}
	got := loggedNarration(&state, nil, nil)
	if len(got) != 1 || got[0].Kind != corebattle.NarrateDamage || *got[0].Target != (LoggedName{Name: "スライム", NPC: true}) || got[0].Amount <= 0 {
		t.Fatalf("%+v", got)
	}
	if loggedNarration(&state, nil, nil) != nil {
		t.Fatal("facts must be taken once")
	}
}

// A player's helper keeps its summoner's side in the facts of the operation
// that dismisses it; a member the operation adds is named from the result.
func TestLoggedNarrationKeepsTheRoomsNamesForDismissedHelpers(t *testing.T) {
	gear, level := &corebattle.BattleGearStats{}, 70
	state := corebattle.LifetimeState{Actors: []corebattle.LifetimeActor{
		{Participant: corebattle.Participant{ID: "p", Name: "アリス", TeamID: "a", HP: 100, MaxHP: 100, Gear: gear}, Tension: 1},
		{Participant: corebattle.Participant{ID: "h", Name: "援護者", TeamID: "a", HP: 100, MaxHP: 100, Gear: gear}, RosterIdentity: "calling-59", Tension: 1},
		{Participant: corebattle.Participant{ID: "n", Name: "スライム", TeamID: "b", HP: 100, MaxHP: 100, Gear: gear}, NPC: true, Tension: 1},
	}}
	c := corebattle.RosterContext{DamageContext: corebattle.DamageContext{EffectContext: corebattle.EffectContext{TargetContext: corebattle.TargetContext{ActorID: "p", PartyIDs: []string{"p", "h"}, EnemyIDs: []string{"n"}}, RequesterLevel: &level}}, EnemyTeamID: "b"}
	names := roomNames(&state)
	if _, err := state.ApplyRoster(&c, "job-59-dismiss", "", randomtest.NewDeterministic(1)); err != nil {
		t.Fatal(err)
	}
	if !state.Actors[1].NPC {
		t.Fatal("dismissal no longer moves the helper to the NPC side; this test is moot")
	}
	got := loggedNarration(&state, names, nil)
	if len(got) != 1 || got[0].Kind != corebattle.NarrateHelperFled || *got[0].Target != (LoggedName{Name: "援護者"}) {
		t.Fatalf("%+v", got)
	}
	state.Actors = slices.Delete(state.Actors, 1, 2)
	c.PartyIDs = []string{"p"}
	if _, err := state.ApplyRoster(&c, "job-59-summon", "", randomtest.NewDeterministic(1)); err != nil {
		t.Fatal(err)
	}
	if got := loggedNarration(&state, names, nil); len(got) != 1 || got[0].Target == nil || got[0].Target.Name != "援護者" || got[0].Target.NPC {
		t.Fatalf("%+v", got)
	}
}

// The actor row carries its narration; the responding NPC's row carries its
// operation line and narration (_npc_action.cgi:89–155).
func TestLogCommandAttachesNarrationToActorAndNPCRows(t *testing.T) {
	var r State
	mine := []LoggedNarration{{Kind: corebattle.NarrateCritical}}
	theirs := []LoggedNarration{{Kind: corebattle.NarrateMiss, Target: &LoggedName{Name: "アリス"}}}
	op := &LoggedOperation{First: LoggedStep{Name: "こうげき"}}
	fx := Effects{Narration: mine, Responder: "スライム", Response: op, ResponseNarration: theirs}
	r.logCommand(0, time.Unix(0, 0), corecharacter.Character{ID: "p", Name: "アリス"}, op, fx, nil, false)
	if len(r.Log) != 2 || !slices.Equal(r.Log[0].Narration, mine) || r.Log[1].Operation != op || len(r.Log[1].Narration) != 1 || r.Log[1].Narration[0].Kind != corebattle.NarrateMiss {
		t.Fatalf("%+v", r.Log)
	}
}

// An NPC's absorption names the requester's accessory, as legacy $m{ite} does.
func TestNameRequesterAccessory(t *testing.T) {
	facts := func() []LoggedNarration {
		return []LoggedNarration{{Kind: corebattle.NarrateAbsorbed}, {Kind: corebattle.NarrateAbsorbed, Item: "特攻ハチマキ"}}
	}
	requester := &corebattle.LifetimeActor{Participant: corebattle.Participant{Gear: &corebattle.BattleGearStats{AccessoryID: "item-164"}}}
	got := nameRequesterAccessory(facts(), requester)
	if got[0].Item != itemName("item-164") || got[0].Item == "item-164" || got[1].Item != "特攻ハチマキ" {
		t.Fatal(got)
	}
	if got := nameRequesterAccessory(facts(), &corebattle.LifetimeActor{Participant: corebattle.Participant{Gear: &corebattle.BattleGearStats{}}}); got[0].Item != "なし" {
		t.Fatal(got)
	}
}

func TestWriteLogRespectsConfiguredLimit(t *testing.T) {
	var r State
	for i := range 42 {
		r.writeLog(40, LogRow{Entry: placelog.Entry{OccurredAt: time.Unix(int64(i), 0)}})
	}
	if len(r.Log) != 40 || !r.Log[0].OccurredAt.Equal(time.Unix(2, 0)) || !r.Log[39].OccurredAt.Equal(time.Unix(41, 0)) {
		t.Fatalf("custom limit log: len=%d first=%v last=%v", len(r.Log), r.Log[0].OccurredAt, r.Log[len(r.Log)-1].OccurredAt)
	}

	var def State
	for i := range placelog.DefaultLimit + 3 {
		def.writeLog(0, LogRow{Entry: placelog.Entry{OccurredAt: time.Unix(int64(i), 0)}})
	}
	if len(def.Log) != placelog.DefaultLimit || !def.Log[0].OccurredAt.Equal(time.Unix(3, 0)) {
		t.Fatalf("default limit log: len=%d first=%v", len(def.Log), def.Log[0].OccurredAt)
	}
}

// The full depot, the accepted ending and the monster book's notices follow their own monster, in order.
func TestConcludeTamesFollowsEachRisenMonster(t *testing.T) {
	rose := func(name string) LoggedNarration {
		return LoggedNarration{Kind: corebattle.NarrateMonsterRose, Name: name}
	}
	got := concludeTames([]LoggedNarration{rose("a"), rose("b"), rose("c"), {Kind: corebattle.NarrateLevelUp}}, []battle.MonsterTameResult{{Success: true}, {BoxFull: true}, {Success: true, Registered: true, Completed: true}})
	var lines []string
	for _, f := range got {
		lines = append(lines, string(f.Kind)+f.Name)
	}
	if want := []string{"monster_rosea", "monster_joineda", "monster_roseb", "monster_turned_awayb", "monster_rosec", "monster_joinedc", "monster_book_completedc", "monster_book_registeredc", "level_up"}; !slices.Equal(lines, want) {
		t.Fatalf("got %v, want %v", lines, want)
	}
}
