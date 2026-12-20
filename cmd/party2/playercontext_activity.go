package main

import "github.com/witchcraze/party2re/internal/playercontext"

func newContextActivities(cmbt *cmbtServices, misc *miscServices) playercontext.ActivityHub {
	var hub playercontext.ActivityHub
	if cmbt != nil {
		if runs := cmbt.runHosts(); len(runs) > 0 {
			hub.Runs = runs.ObserveRun
		}
		if cmbt.normal != nil {
			hub.Public = append(hub.Public, playercontext.PublicActivitySourceFunc(cmbt.normal.HasActiveRun))
		}
		if cmbt.party != nil {
			hub.Sources = append(hub.Sources, cmbt.party)
			hub.Public = append(hub.Public, cmbt.party)
		}
		if cmbt.pvp != nil {
			hub.Sources = append(hub.Sources, cmbt.pvp)
			hub.Public = append(hub.Public, cmbt.pvp)
		}
		if cmbt.gvg != nil {
			hub.Sources = append(hub.Sources, cmbt.gvg)
			hub.Public = append(hub.Public, cmbt.gvg)
		}
	}
	if misc != nil && misc.casino != nil {
		hub.Sources = append(hub.Sources, misc.casino)
		hub.Public = append(hub.Public, misc.casino)
	}
	return hub
}
