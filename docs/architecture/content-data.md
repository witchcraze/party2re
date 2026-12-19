# Content Data

Use validated JSON for catalog entries that can change without changing
how the game processes them. Keep small, closed sets such as blessing types
and PvP team colours in Go when adding a member requires a new code path or
protocol value.

Apply the same test to individual fields. A skill's cost belongs in JSON
even when its effect requires a Go callback. Keep eligibility, calculations
and execution in Go so content changes can be reviewed independently.
Exclude executable expressions, legacy source structure, legacy image paths
and copied assets from catalogs.

## Display names

Review each name under [rule 00 §3](../../.agents/rules/00-migration-constraints.md#3-asset-and-intellectual-property-rules).
Keep ordinary words, descriptive phrases, loanwords and mythological names.
Use one neutral Japanese replacement consistently for each distinctive term.

Look up combat labels by native entry ID. Use source-name keys for equality
so renaming a label cannot change command matching. Fixed run actions retain
their legacy text.

## Catalog validation

Tests cover every loaded definition for required fields, valid ranges,
unique identifiers and resolvable references. Use table-driven boundary
tests for shared rules. The loader must reject unregistered special rules.
Each selected rule needs a matching test.
