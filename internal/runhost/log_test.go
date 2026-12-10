package runhost

import (
	"slices"
	"testing"
	"time"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	corecharacter "github.com/witchcraze/party2re/internal/core/character"
	"github.com/witchcraze/party2re/internal/core/random"
	"github.com/witchcraze/party2re/internal/placelog"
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
	if _, err := state.ApplyToolDamage(&c, "n", 50, true, true, random.NewDeterministic(1)); err != nil {
		t.Fatal(err)
	}
	got := loggedNarration(&state, nil)
	if len(got) != 1 || got[0].Kind != corebattle.NarrateDamage || *got[0].Target != (LoggedName{Name: "スライム", NPC: true}) || got[0].Amount <= 0 {
		t.Fatalf("%+v", got)
	}
	if loggedNarration(&state, nil) != nil {
		t.Fatal("facts must be taken once")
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
	r.logCommand(time.Unix(0, 0), corecharacter.Character{ID: "p", Name: "アリス"}, op, fx, nil, false)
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
