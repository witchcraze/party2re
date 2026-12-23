package dungeon

var (
	// nm17Outer is __data.cgi's @monsters with @appears; distinctive names are
	// replaced (rule 00 §3). The source lists the stinger's old_sp twice; Perl
	// keeps the later 40 (__data.cgi:129–130).
	nm17Outer = nativePool("nm17-outer")
	// nm17Inner is ___data.cgi's @monsters with @appears.
	nm17Inner = nativePool("nm17-inner")

	// The underground groups (_1.cgi:108–254).
	nm17Robber      = nativeMonster("nm17-robber")
	nm17RobberChief = nativeMonster("nm17-robber-chief")
	nm17Mimic       = nativeMonster("nm17-mimic")
	nm17Box         = nativeMonster("nm17-calamity-box")
	nm17Mask        = nativeMonster("nm17-mask")
	nm17GreatMask   = nativeMonster("nm17-great-mask")

	// nm17Pharaohs is ___data.cgi's @bosses, fought at Z.
	nm17Pharaohs = nativePool("nm17-pharaohs").Bosses
	// nm17Necro is w's boss (1.cgi:179–200). Its max HP 12000 is preset, so it
	// starts below full; add_boss leaves a preset maximum unscaled.
	nm17Necro = nativeMonster("nm17-necro-pharaoh")
	// nm17Guardians is __data.cgi's @bosses, fought at B.
	nm17Guardians = nativePool("nm17-guardians").Bosses
)
