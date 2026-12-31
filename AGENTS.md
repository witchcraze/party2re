# AGENTS.md

Rules for everyone who changes this repository, agents and people alike.

## Always

- The present code and its tests define the game. A rule of the game changes only when an Issue decides it.
- Never copy code, text, images or sound from the original Party2. Write names, dialogue and narration anew; [Japanese game prose](docs/design/japanese-game-prose.md) tells how.
- Never use names that belong to a particular game, film or brand. Use an ordinary word instead.

## Rules by subject

Read the first before any change, and the others when the work touches their subject:

- [Development workflow](.agents/rules/01-development-workflow.md): branches, Issues, PRs, tests, test databases, definition of done
- [Documentation](.agents/rules/02-documentation-sync.md): what is worth writing down, and where
- [Architecture](.agents/rules/03-architecture.md): packages, layers, configuration, runtime primitives
- [Domain modeling](.agents/rules/04-domain-modeling.md): characters, items, jobs, battle, scheduled work
- [Database and caching](.agents/rules/05-database-and-caching.md): transactions, lock order, migrations, Valkey
- [Security](.agents/rules/06-security.md): authorization, credentials, input

Where documents are and what they own: [docs/README.md](docs/README.md). GitHub Issues hold what is open or planned, and Git holds the history.
