package dungeon

// DefaultDungeonCatalog contains the native map definitions, including maps suspended for new runs.
func DefaultDungeonCatalog() []Dungeon {
	map17 := nativeMap17()
	map17.suspended = true // Reopen when job 505 can respond (#3477).
	return []Dungeon{nativeMap0(), nativeMap1(), nativeMap2(), nativeMap3(), nativeMap4(), nativeMap5(), nativeMap6(), nativeMap7(), nativeMap8(), nativeMap9(), nativeMap10(), nativeMap11(), nativeMap12(), nativeMap13(), nativeMap14(), nativeMap15(), nativeMap16(), map17}
}
