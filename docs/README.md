# Documentation map

The present code and its tests define the game; documents keep the decisions and contracts that they do not show.

| Location | Owns | How to verify |
| --- | --- | --- |
| [`AGENTS.md`](../AGENTS.md), [agent rules](../.agents/rules/) | Mandatory constraints and decision criteria | Check applicable rules before edits |
| [`architecture/`](architecture/) | Component boundaries and persistence contracts | Composition roots, public interfaces, migrations |
| [`design/README.md`](design/README.md) | Game rules, formulas, and state transitions | Code, tests and explicitly approved changes |
| [`development/`](development/) | Repository workflows and validation | Makefile, scripts, hooks, CI |
| [`operations/`](operations/) | Deploying, upgrading, backing up and restoring the published image | Publish workflow, Dockerfile, migrations, a started example |
| GitHub Issues, labels and milestones | Current gaps, limitations and planned work | Open ticket state and native dependencies |
| GitHub PRs and Git history | Detailed change history | Merged PRs and commits |
| [`assets/`](assets/) | Image pack contract | Pack checker and manifest test |
| [`api/base.json`](api/base.json), [`api/paths/`](api/paths/) | Current transport specification sources | Registered routes and `make openapi-check` |

`api/openapi.json` and `internal/api/http/openapi.json` are generated bundles. Keep both because one is distributed as documentation and the other is embedded in the server; edit their modular sources.

Authentication and logging contracts live in [architecture/interfaces.md](architecture/interfaces.md)
and scheduling lifecycles in [architecture/valkey-keyspace.md](architecture/valkey-keyspace.md#scheduled-work-lifecycle).
[development/testing.md](development/testing.md) owns local/CI verification and benchmarking;
[development/environment-variables.md](development/environment-variables.md) owns runtime settings;
[development/releases.md](development/releases.md) owns version numbers and release steps;
[assets/packs.md](assets/packs.md) defines image packs and links to the manifest.

Use the [documentation maintenance rule](../.agents/rules/02-documentation-sync.md) for updates, additions and scoped consolidation. Permanent documents explain contracts and decisions; Issues/PRs and Git preserve detailed work history. Keep meaningful evidence and unresolved gaps with their owning explanation or linked Issue.

Relative Markdown link and anchor checks ([`markdown_links_lint_test.go`](../internal/architecture/markdown_links_lint_test.go)) detect only structural drift. They do not validate gameplay formulas or every lock acquisition. Verification and any unresolved specification gaps should be recorded in the maintenance issue or PR.
