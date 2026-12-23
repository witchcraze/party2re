package dungeon

var (
	// The crystal rock that X and mining spawn through get_monster_data is worth
	// one crystal on the main floor (1.cgi:85–104) and three on _1 (_1.cgi:126–145).
	nm16MainCrystal   = nativeMonster("nm16-crystal-rock")
	nm16SpringCrystal = nativeMonster("nm16-crystal-rock-spring")

	// nm16MainPool is _data.cgi's @monsters with @appears. Distinctive names are
	// replaced with the shared catalog's replacements (rule 00 §3); its boss is
	// never used.
	nm16MainPool = nativePool("nm16-main")
	// nm16SpringPool is __data.cgi's @monsters with @appears, used on _1.
	nm16SpringPool = nativePool("nm16-spring")
	// nm16SealedPool is ___data.cgi's @monsters, which summons on __1 draw
	// (___data.cgi:75–95).
	nm16SealedPool = nativePool("nm16-sealed")

	// nm16Knights is __data.cgi's @bosses, which Y spawns on a Sunday draw of 0
	// because get_boss_data leaves them in place (_1.cgi:43,72–76).
	nm16Knights = nativePool("nm16-knights").Bosses
	// nm16GemBosses are get_boss_data's six single rosters, keyed by kind
	// (_1.cgi:147–294).
	nm16GemBosses = map[string]DungeonMonster{
		"i": nativeMonster("nm16-gibeon-demon"),
		"j": nativeMonster("nm16-ruby-demon"),
		"k": nativeMonster("nm16-sapphire-demon"),
		"l": nativeMonster("nm16-emerald-demon"),
		"m": nativeMonster("nm16-topaz-demon"),
		"n": nativeMonster("nm16-amethyst-demon"),
	}
	// nm16Morion is __2's get_boss_data_1, which V spawns once all six kinds are
	// recorded (__2.cgi:50–76).
	nm16Morion = nativeMonster("nm16-morion-demon")
	// nm16Ghosts is __2's get_boss_data_2, which V spawns with fewer kinds
	// (__2.cgi:78–154).
	nm16Ghosts = nativePool("nm16-ghosts").Bosses
	// nm16Hydras is ___data.cgi's @bosses, which Z spawns. The small hydras
	// repeat sp, so the later 9 is theirs (___data.cgi:10–71).
	nm16Hydras = nativePool("nm16-hydras").Bosses
)
