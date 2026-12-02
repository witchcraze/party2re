package main

import "context"

// combatAdmission is the entry gate every run host, lobby and sleep consults:
// another activity, sleep, scheduled work, a PvP/GvG room or a run.
type combatAdmission struct {
	busy func(context.Context, string) error
}
