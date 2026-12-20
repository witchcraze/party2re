package replay_test

import (
	"errors"
	"strings"
	"testing"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
	"github.com/witchcraze/party2re/internal/placelog"
	"github.com/witchcraze/party2re/internal/replay"
	"github.com/witchcraze/party2re/internal/runhost"
)

const (
	ally  = "allies"
	enemy = "enemies"
)

func baseFacts(actors ...corebattle.LifetimeActor) runhost.SceneFacts {
	return runhost.SceneFacts{RunID: "run", CommandID: "cmd", ActorID: "actor", Team: ally, Actors: actors,
		SceneView: runhost.SceneView{Title: "洞窟", Floor: 1, Background: "cave", Color: "#FFCC00"}}
}

func member(name, team string, hp, maxHP int) corebattle.LifetimeActor {
	return corebattle.LifetimeActor{Participant: corebattle.Participant{Name: name, TeamID: team, HP: hp, MaxHP: maxHP, Icon: "icon"}, Tension: 1}
}

func project(t *testing.T, f runhost.SceneFacts) (replay.Scene, string) {
	t.Helper()
	s, err := replay.Project(f)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := replay.EncodeScene(s)
	if err != nil {
		t.Fatal(err)
	}
	return s, encoded
}

func TestProjectMasksHPIndependentlyAndOmitsHiddenNumbers(t *testing.T) {
	s, encoded := project(t, baseFacts(member("勇者", ally, 500, 1500), member("竜", enemy, 1234, 5678), member("猫", ally, 999, 999)))
	if m := s.Members[0]; m.HP == nil || *m.HP != 500 || m.MaxHP != nil || m.HPPercent != 33 {
		t.Fatalf("partially masked member = %+v", m)
	}
	if m := s.Members[1]; m.HP != nil || m.MaxHP != nil || m.HPPercent != 21 {
		t.Fatalf("fully masked member = %+v", m)
	}
	if m := s.Members[2]; m.HP == nil || *m.HP != 999 || m.MaxHP == nil || *m.MaxHP != 999 {
		t.Fatalf("boundary 999 must stay visible: %+v", m)
	}
	for _, hidden := range []string{"1500", "1234", "5678"} {
		if strings.Contains(encoded, hidden) {
			t.Fatalf("hidden value %s persisted: %s", hidden, encoded)
		}
	}
}

func TestProjectAppliesActorViewToDefeatedMembers(t *testing.T) {
	substitute := member("@身代わり", ally, 0, 100)
	substitute.NPC = true
	helper := member("Helper", ally, 0, 100)
	helper.RosterIdentity = "guardian"
	prefixed := member("@Decoy", ally, 0, 100)
	for team, want := range map[string]string{ally: "倒れた仲間,敵", enemy: "倒れた敵,敵", "": "敵"} {
		f := baseFacts(member("倒れた仲間", ally, 0, 100), member("倒れた敵", enemy, 0, 100), substitute, helper, prefixed, member("敵", enemy, 10, 100))
		f.Team = team
		s, _ := project(t, f)
		var names []string
		for _, m := range s.Members {
			names = append(names, m.Name)
			if m.Fallen != (m.Name != "敵") || (m.Icon == "") != m.Fallen {
				t.Fatalf("%q view member = %+v", team, m)
			}
		}
		if got := strings.Join(names, ","); got != want {
			t.Fatalf("%q view = %s, want %s", team, got, want)
		}
	}
}

func TestProjectStateSupersedesTension(t *testing.T) {
	high := func(edit func(*corebattle.LifetimeActor)) corebattle.LifetimeActor {
		a := member("a", ally, 1, 1)
		a.Tension = 1.7
		edit(&a)
		return a
	}
	s, _ := project(t, baseFacts(
		high(func(a *corebattle.LifetimeActor) { a.Status = corebattle.StatusPoison }),
		high(func(a *corebattle.LifetimeActor) { a.Extended, a.ExtendedTurns = "ext", 3 }),
		high(func(*corebattle.LifetimeActor) {}),
		member("rest", ally, 1, 1),
	))
	if m := s.Members[0]; m.Status != corebattle.StatusPoison || m.Tension != 0 {
		t.Fatalf("state member = %+v", m)
	}
	if m := s.Members[1]; m.Extended != "ext" || m.ExtendedTurns != 3 || m.Tension != 0 {
		t.Fatalf("extended member = %+v", m)
	}
	if m := s.Members[2]; m.Tension != 1.7 {
		t.Fatalf("tension member = %+v", m)
	}
	if m := s.Members[3]; m.Tension != 0 {
		t.Fatalf("resting member = %+v", m)
	}
}

func TestProjectKeepsThreeNewestNonWhisperComments(t *testing.T) {
	row := func(text, recipient string) runhost.LogRow {
		return runhost.LogRow{Entry: placelog.Entry{SpeakerKind: placelog.SpeakerCharacter, SpeakerCharacterID: "speaker-id", Name: "a", Text: text, RecipientCharacterID: recipient}}
	}
	f := baseFacts()
	f.Log = []runhost.LogRow{row("4", ""), row("secret", "other"), row("3\nnext", ""), row("2 <3 a > b", ""), row("1", "")}
	s, encoded := project(t, f)
	if len(s.Comments) != 3 || s.Comments[0].Text != "4" || s.Comments[1].Text != "3\nnext" || s.Comments[2].Text != "2 <3 a > b" {
		t.Fatalf("comments = %+v", s.Comments)
	}
	if strings.Contains(encoded, "secret") || strings.Contains(encoded, "speaker-id") || !strings.Contains(encoded, "<3") {
		t.Fatalf("encoding = %s", encoded)
	}
}

func TestProjectRejectsMissingMemberFacts(t *testing.T) {
	for name, a := range map[string]corebattle.LifetimeActor{"max hp": member("a", ally, 1, 0), "name": member("", ally, 1, 1)} {
		if _, err := replay.Project(baseFacts(a)); !errors.Is(err, replay.ErrInvalidScene) {
			t.Fatalf("missing %s err = %v", name, err)
		}
	}
}

func TestEncodeSceneIsStableUTF8(t *testing.T) {
	f := baseFacts()
	f.Field = "mist"
	want := `{"v":1,"title":"洞窟","floor":1,"background":"cave","field":"mist","color":"#FFCC00","members":[],"comments":[]}`
	if _, encoded := project(t, f); encoded != want {
		t.Fatalf("encoding = %s", encoded)
	}
}

func TestProjectMarksLivingHelpersAndDecoysAsNPC(t *testing.T) {
	hero := member("勇者", ally, 50, 100)
	helper := member("Helper", ally, 50, 100)
	helper.RosterIdentity = "guardian"
	decoy := member("@Decoy", ally, 50, 100)
	npc := member("案内人", ally, 50, 100)
	npc.NPC = true

	s, _ := project(t, baseFacts(hero, helper, decoy, npc))
	if len(s.Members) != 4 {
		t.Fatalf("members = %+v", s.Members)
	}
	wantNPC := []bool{false, true, true, true}
	for i, want := range wantNPC {
		if s.Members[i].NPC != want {
			t.Fatalf("member %q NPC = %v, want %v", s.Members[i].Name, s.Members[i].NPC, want)
		}
	}
}
