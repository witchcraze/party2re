package main

import "github.com/witchcraze/party2re/internal/playercontext"

func newContextActivities(cmbt *cmbtServices, misc *miscServices) playercontext.ActivityHub {
	return playercontext.ActivityHub{
		Runs:    cmbt.runHosts().ObserveRun,
		Sources: playercontext.ActivitySources{cmbt.party, cmbt.pvp, cmbt.gvg, misc.casino},
		Public: playercontext.PublicActivitySources{
			playercontext.PublicActivitySourceFunc(cmbt.normal.HasActiveRun),
			cmbt.party, cmbt.pvp, cmbt.gvg,
		},
		HiddenPublic: playercontext.PublicActivitySources{misc.casino},
	}
}
