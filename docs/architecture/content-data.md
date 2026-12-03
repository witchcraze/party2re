# Content Data

Game content that changes independently of algorithms is data, not
application code, so it can be reviewed without changing control flow.
Content data must not contain executable code, legacy source structure,
legacy image paths, or copied legacy assets. Dynamic rules are modeled as
explicit behavior with tests rather than encoded as unevaluated expressions in
JSON.

## Display names

Displayed content names (jobs, items, combat operation labels) follow a
per-name review under [rule 00 §3](../../.agents/rules/00-migration-constraints.md#3-asset-and-intellectual-property-rules)
rather than discarding all reference terminology. Ordinary words stay
verbatim, including descriptive hiragana phrases, ordinary loanwords and
mythological names (`まわしげり`, `ファイア`, `バハムート`). Coined terms and
proper names of another work are replaced with neutral Japanese names that keep
the meaning (`赤魔道士` → `赤魔術師`, `チョコボ` → `駆鳥`, `ホイミ` → `治癒`).
One replacement is reused wherever the same term appears.

Combat operation labels are keyed by native entry ID beside the operations'
source-equality keys in
[`operation_names.json`](../../internal/core/skill/operation_names.json). The
run scene shows them as each operation's `name`. Fixed run actions show their
legacy text, and command inputs stay native operation IDs.

## Catalog validation

Catalog-wide validation is part of the test contract. Every loaded definition
is checked for required fields, valid ranges, unique identifiers and
resolvable references. Shared rules use table-driven boundary tests. A
definition that selects a special rule must name a registered rule, which the
loader checks, and have a matching special-rule test.
