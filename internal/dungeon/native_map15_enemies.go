package dungeon

import "strings"

var (
	// nm15Pool is __data.cgi's @monsters with @appears; _1 and _2 use it too.
	nm15Pool = nativePool("nm15-fortress")
	// nm15SummonPool is _data.cgi's @monsters with @appears, which _add_enemy
	// summons from on every map15 floor (lib/_skill.cgi:9832–9861).
	nm15SummonPool = nativePool("nm15-summon")
)

// nm15Letter names one of identical roster members by its source suffix.
func nm15Letter(m DungeonMonster, letter string) DungeonMonster {
	m.ID, m.Name = m.ID+"-"+strings.ToLower(letter), m.Name+letter
	return m
}

func nm15Trio(key string) []DungeonMonster {
	m := nativeMonster(key)
	return []DungeonMonster{nm15Letter(m, "A"), nm15Letter(m, "B"), nm15Letter(m, "C")}
}

// nm15Flanked is a leader between identical A and B members.
func nm15Flanked(flankKey, leaderKey string) []DungeonMonster {
	flank := nativeMonster(flankKey)
	return []DungeonMonster{nm15Letter(flank, "A"), nativeMonster(leaderKey), nm15Letter(flank, "B")}
}

var (
	// nm15Main2 are the main floor's outcome 2 rosters (1.cgi:58–192): an
	// inferno leader with blaze flanks, or the reverse.
	nm15Main2 = [2][]DungeonMonster{
		nm15Flanked("nm15-blaze", "nm15-inferno-leader"),
		nm15Flanked("nm15-inferno", "nm15-blaze-leader"),
	}
	// nm15Bombs is the main floor's outcome 3 (1.cgi:194–239); _1's outcome 6
	// (_1.cgi:69–116) adds magic immunity.
	nm15Bombs         = nm15Trio("nm15-bomb")
	nm15ShieldedBombs = nm15Trio("nm15-shielded-bomb")
	// nm15Hazard is _1's outcome 5 (__data.cgi's @bosses); nm15Core is __1's X
	// (_data.cgi's @bosses).
	nm15Hazard = nm15Flanked("nm15-cyber-armor", "nm15-grand-hazard")
	nm15Core   = nm15Flanked("nm15-triangle-shield", "nm15-core")
	// _2's J/K groups 1–4 and Y's group 5 (_2.cgi:66–363); group 4 has one member.
	nm15SouthGroups = [4][]DungeonMonster{
		nm15Flanked("nm15-gia-hollow", "nm15-grand-hazard-2"),
		nm15Flanked("nm15-inferno-2", "nm15-blaze-2"),
		nativePool("nm15-south-3").Bosses,
		{nativeMonster("nm15-sky-slaughter-2")},
	}
	nm15Panzer = nm15Flanked("nm15-triangle-shield-2", "nm15-devil-panzer")
)
