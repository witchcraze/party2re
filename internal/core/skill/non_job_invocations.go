package skill

import corebattle "github.com/witchcraze/party2re/internal/core/battle"

// NonJobInvocationEntry binds a tool or gem to its invocation. A tool's durable
// consumption is consumer-owned.
type NonJobInvocationEntry struct {
	ID         string
	Invocation corebattle.CallbackInvocation
}

// NonJobInvocationEntries covers ff97fc5:_data.cgi:1255–1267,2171,2174–2180.
// Metadata is not permission: InvocationAction admits the complete descendants.
func NonJobInvocationEntries() []NonJobInvocationEntry {
	return []NonJobInvocationEntry{
		{"tool-84", corebattle.CallbackInvocation{Kind: "tool-84"}},
		{"tool-85", corebattle.CallbackInvocation{Kind: "random"}},
		{"gem_metronome", corebattle.CallbackInvocation{Kind: "random"}},
		{"gem_secret_art_sky", corebattle.CallbackInvocation{Kind: "gem_secret_art_sky"}},
		{"gem_call_summon", corebattle.CallbackInvocation{Kind: "gem_call_summon"}},
		{"gem_order_flee", corebattle.CallbackInvocation{Kind: "gem_order_flee"}},
		{"gem_order_attack", corebattle.CallbackInvocation{Kind: "gem_order_attack"}},
		{"gem_order_finisher", corebattle.CallbackInvocation{Kind: "gem_order_finisher"}},
		{"gem_order_defend", corebattle.CallbackInvocation{Kind: "gem_order_defend"}},
		{"gem_order_special_sky", corebattle.CallbackInvocation{Kind: "gem_order_special_sky"}},
	}
}

// RegisterNonJobInvocations binds the concrete wrappers to the existing engine.
// Rebuild child catalogs/ports after reload; missing bodies remain admission gates.
func (d *BattleDefinitions) RegisterNonJobInvocations() {
	inv := d.invocations()
	for _, entry := range NonJobInvocationEntries() {
		inv.Entries[entry.ID] = corebattle.CallbackDefinition{Invocation: entry.Invocation}
	}
}
