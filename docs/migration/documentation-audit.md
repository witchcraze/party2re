# Unresolved documentation and reconstruction gaps

Legacy Party2 defines gameplay. Go behavior, passing tests and closed issues
cannot override a conflicting legacy rule. This is a navigation table of known
differences, not certification of unlisted behavior; task history belongs to GitHub.

## Implementation differences requiring follow-up

These differences require source-backed reconciliation in the owning design
documents or focused implementation Issues.

| Finding | Legacy / intended behavior | Current evidence and next review |
|---|---|---|
| Accessory elixir eligibility | `lib/accessory.cgi:175` requires held item 180 | `internal/shop/synthesis.go` scans all inventory items; reconcile eligibility with the held-item rule. The integer-rate probability comparisons themselves give the same success percentage |
| Dungeon events and limits | `lib/vs_dungeon.cgi:73–105` dispatches map-owned events; each map file owns `$max_round` | Restored maps and their findings: [Dungeon maps](../design/dungeon.md#map-events-and-restoration-units); other maps have their own Issues |
| Async events in ambient transactions | Optional effects should follow the actual outer commit when that guarantee is required | `economy/runner.go` publishes after inner `RunInTx` returns; `database/tx.go` reuses an ambient transaction, so no outer-commit guarantee exists |
| Cluster readiness | Multi-key scripts need common hash-slot placement for Cluster | Current Party lobby scripts use untagged keys; standalone execution does not prove Cluster compatibility |
