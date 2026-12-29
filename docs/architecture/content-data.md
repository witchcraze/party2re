# Content Data

Use validated JSON for catalog entries that can change without changing
how the game processes them. Keep small, closed sets such as blessing types
and PvP team colours in Go when adding a member requires a new code path or
protocol value.

Apply the same test to individual fields. A skill's cost belongs in JSON
even when its effect requires a Go callback. Keep eligibility, calculations
and execution in Go so content changes can be reviewed independently.
Exclude executable expressions, legacy source structure and copied assets from
catalogs.

## Appearance references

**Decision (2026-12-20, [#4086](https://github.com/witchcraze/party2re/issues/4086)):
code, catalogs and saved data name an image by its asset ID**, `<category>_<subject>`
such as `chr_012`, never by a path, file extension, theme or URL. Where the original
numbers its images, the subject is that number, because some items draw one at random.
Facilities and wallpapers for homes, shops and guilds share one background ID,
`bg_<name>` (for example `bg_farm`), so the same painting is supplied once.
Only the asset layer turns an ID into a URL. The [pack contract](../assets/packs.md)
defines how a server chooses the image.
Identify a monster or job by its own ID, never by parsing an appearance; the image
follows from the ID, as species `monster-190` shows `mon_190`.

Rejected: bare numbers mapped in HTTP, because saved columns mix characters, monsters
and jobs; and waiting for the manifest, because new code would keep adding paths.

## Display names

Review each name under [rule 00 §3](../../.agents/rules/00-migration-constraints.md#3-asset-and-intellectual-property-rules).
Keep ordinary words, descriptive phrases, loanwords and mythological names.
Use a neutral replacement for each distinctive term. One Japanese name serves
[both browser locales](client-agent-api.md#browser-contract).

**Decision (2026-12-20, [#4084](https://github.com/witchcraze/party2re/issues/4084)):
a name is defined once, beside the definition it names**, and domain results may
carry it. This covers catalog entries, Gateway and run commands, PvP team colours
and raffle balls. HTTP composes the text around names and words the codes that
have none, such as stats, statuses and outcomes
([rule 03 §5](../../.agents/rules/03-architecture.md#5-ui-and-api-layer-boundary)).
Run logs and tallies save the names as shown, so a later rename leaves past rows
unchanged. Rejected: saving IDs and naming them in HTTP, because custom skills
and NPC custom commands have names but no catalog ID, and a second table could drift.

Match on IDs or source-name keys, never on a display name. Fixed run commands
keep their legacy words, which are also their keys.

## Catalog validation

Tests cover every loaded definition for required fields, valid ranges,
unique identifiers and resolvable references. Use table-driven boundary
tests for shared rules. The loader must reject unregistered special rules and
unknown fields ([check](../../internal/architecture/catalog_decode_lint_test.go)).
Each selected rule needs a matching test.
