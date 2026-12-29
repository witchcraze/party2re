# Documentation map

During Version 1.0 reconstruction, the original Party2 project defines game behavior. The Go implementation describes what currently runs; a passing test or a document that matches Go is not evidence of behavioral parity. Approved modernization of transport, storage, and presentation must preserve the game rules unless a change is explicitly agreed.

| Location | Owns | How to verify |
| --- | --- | --- |
| [`AGENTS.md`](../AGENTS.md), [agent rules](../.agents/rules/) | Mandatory constraints and decision criteria | Check applicable rules before edits |
| [`architecture/`](architecture/) | Component boundaries and persistence contracts | Composition roots, public interfaces, migrations |
| [`design/README.md`](design/README.md) | Game rules, formulas, and state transitions | Original CGI behavior and explicitly approved changes |
| [`development/`](development/) | Repository workflows and validation | Makefile, scripts, hooks, CI |
| [`operations/`](operations/) | Deploying, upgrading, backing up and restoring the published image | Publish workflow, Dockerfile, migrations, a started example |
| [`migration/legacy-cgi-mapping.md`](migration/legacy-cgi-mapping.md) | Navigation from legacy behavior to reconstruction targets | Legacy script, current source, and owning design documents |
| [`migration/feature-inventory.md`](migration/feature-inventory.md) | Frozen reconstruction snapshot at its stated date/revision | Historical evidence; consult open Issues for current gaps |
| GitHub Issues, labels and milestones | Current gaps, limitations and planned work | Open ticket state and native dependencies |
| GitHub PRs and Git history | Detailed change history | Merged PRs and commits |
| [`assets/`](assets/) | Image packs, generated manifest and placeholder provenance | Pack checker and manifest test |
| [`api/base.json`](api/base.json), [`api/paths/`](api/paths/) | Current transport specification sources | Registered routes and `make openapi-check` |
| [`.arch/`](../.arch/) | Partial source navigation and transaction coordinates | Referenced symbols plus manual semantic review |

`api/openapi.json` and `internal/api/http/openapi.json` are generated bundles. Keep both because one is distributed as documentation and the other is embedded in the server; edit their modular sources.

Authentication and logging contracts live in [architecture/interfaces.md](architecture/interfaces.md)
and scheduling lifecycles in [architecture/valkey-keyspace.md](architecture/valkey-keyspace.md#scheduled-work-lifecycle).
[development/testing.md](development/testing.md) owns local/CI verification and benchmarking;
[development/environment-variables.md](development/environment-variables.md) owns runtime settings;
[assets/packs.md](assets/packs.md) defines image packs and links to the manifest.
[assets/required-images.md](assets/required-images.md) owns placeholder provenance.

Use the [documentation maintenance rule](../.agents/rules/02-documentation-sync.md) for updates, additions and scoped consolidation. Permanent documents explain contracts and decisions; Issues/PRs and Git preserve detailed work history. Keep meaningful evidence and unresolved gaps with their owning explanation or linked Issue. A frozen inventory is not current coverage certification.

When auditing documents, inventory files and references first, then compare statements with the appropriate authority above. Preserve correct legacy rules when Go differs and record the implementation gap with its source evidence. Label proposed contracts as planned, and obsolete designs as historical. Consolidate duplicate API tables and implementation inventories into their existing source of truth rather than maintaining multiple independent copies.

Relative Markdown link and anchor checks ([`markdown_links_lint_test.go`](../internal/architecture/markdown_links_lint_test.go)) and `.arch` symbol checks detect only structural drift. They do not validate gameplay formulas, every lock acquisition, or complete legacy action coverage. Verification and any unresolved specification gaps should be recorded in the maintenance issue or PR.
