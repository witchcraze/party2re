package battle

import "testing"

// _skill.cgi:1347–1353 runs the area instant death before the actor's defeat,
// whose item212 strike (_battle.cgi:102–111) may then find every enemy fallen.
func TestDeathSacrificeStrikesAfterAreaDeaths(t *testing.T) {
	s, c := revivalFixture()
	s.Actors, c.EnemyIDs = s.Actors[:4], []string{"enemy"}
	c.Defeat = nativeDefeatContext(c.TargetContext)
	c.Deaths = deathStatus(c.TargetContext)
	s.actor("self").Gear.AccessoryID = "item-212"
	s.actor("self").ItemDefinitionIDs = []string{"item-212"}
	if _, err := s.ApplyRevival(&c, "job-7-entry-8", "", fixedFloatRNG{0}); err != nil || s.actor("self").HP != 0 || s.actor("enemy").HP != 0 {
		t.Fatal(err, s)
	}
}
