# AGENTS.md

Rules for everyone who changes this repository, agents and people alike. The tests in `internal/architecture` enforce many more, and their messages tell how to fix what they find.

## Always

- The present code and its tests define the game. A result that looks odd but has a test is meant: it changes only when an Issue decides it.
- Never copy code, text, images or sound from the original Party2. Write names, dialogue and narration anew; [Style](docs/style.md) tells how.
- Never use names that belong to a particular game, film or brand. Use an ordinary word instead.
- Make the smallest change that fully does the job, with what the repository already has. Delete what it replaces.
- When the work shows an open question about the game, a public contract or the structure, ask or file an Issue instead of guessing.

## Issues and pull requests

- Follow the [kickoff](.agents/skills/kickoff/SKILL.md) steps to work on an Issue, and the [issue-create](.agents/skills/issue-create/SKILL.md) steps to file one.
- Substantial work has an Issue. Search the open ones first, and use the templates in `.github/`.
- Title: `[<Type>] <Domain>: <what>`. Give one size label: `size/small` follows a known pattern, `size/medium` spans several cases, `size/large` has an open design or a wide effect.
- One Issue is one goal that can be reviewed by itself. A PR may close several related ones: say why, and write `Closes #<number>` for each.
- `status/needs-spec` waits for a decision. Express order and grouping with GitHub's blocked-by and sub-issue links.
- When a change makes an open Issue misleading, correct its body.
- Give a PR the type label of its Issue (`feature`, `bug`, `UIUX` ...): the release notes are sorted by it.
- Branch from an up-to-date `main` as `<type>/<issue>-<short-name>`. PRs are squash-merged under a Conventional Commits title, and the branch is deleted.
- Before opening a PR, check every acceptance criterion of each Issue it closes. Report only what you ran, and say what you did not check.
- A maintainer approves every merge, after CI has passed on the PR's last commit. Point out changes to authorization, secrets, input checks, rate limits or logging of personal data.

## Tests

[Development](docs/development/README.md) has the commands.

- Write tests with the code. Run the focused test while working, then the affected packages and `make fmt`; CI runs everything. For `web/`, run the browser tests too, since the pre-push hook does not.
- Tests share one database. Change only rows the test created, and never reset or wipe it while others use it. When a test needs the whole database, give it its own and never fall back to the shared one.
- A change to something several characters share or trade needs a concurrency test (`testutil.RunConcurrentStressTest`) that finds no deadlock and no lost or doubled asset.
- A decision about the game gets a test that fails when the decision is undone, with the reason in a comment where the result looks odd. Do not describe it in a document.
- Take expected values from the rule, not from the output of the code under test. Never narrow production behavior to make a test pass.
- Do not assert speed in functional tests; time limits there only catch a hang.

## Structure

- One process, in modules. `internal/core` knows no feature. Features do not import each other or `internal/database`; they define the interfaces they need, and `cmd/party2` connects them.
- Domain packages return data. `internal/api/http` words and formats it, and holds no game rules.
- Browser and agents play through the same Gateway commands. Offer a choice from the domain that validates it.
- Use a direct call when two steps must succeed together, and a hook only for an optional reaction. The scheduler knows no feature rules.
- Name a package by its one responsibility, never `util` or `common`. Share code at the third copy; share security checks at once.
- Constructors take a typed config; only its loader reads the environment.
- Where a failure can leave work half done, define how it converges: safe to repeat, from stored facts, never paying or charging twice. Never guess a lost value or reset assets silently.

## Data

- MariaDB holds everything that must last. Valkey holds only what may expire or can be rebuilt. The server needs both: a connection error fails the operation, without a fallback. Add a cache only for a measured slow query.
- Read, decide and write in one transaction, with an atomic `UPDATE` or `SELECT ... FOR UPDATE`. Never save a value read outside it, and never delete and reinsert a whole collection.
- Take row locks in this order, and rows of one table by ascending ID (rank 6 has no table today):

  | Rank | Rows |
  | --- | --- |
  | 0 | shared rows: listings, sales, shop and town capacity, contest and lottery rounds |
  | 1 | `players` |
  | 2 | `characters` |
  | 3 | `inventory_items`, `equipment_slots` |
  | 4 | `character_jobs`, `character_job_masteries` |
  | 5 | `character_depots`, `depot_items` |
  | 7 | `guilds`, `guild_members` |
  | 8 | other feature rows of a character |
  | 9 | `character_activity`, then `character_presence_snapshots` |

- SQL that changes something owned names the owner in `WHERE`. A change of state checks the old state there, and zero changed rows is a conflict.
- Every Valkey key has a TTL or a defined removal. Use Lua only for a short atomic step with bounded work, on keys that share a `{...}` hash tag.
- Migrations: never edit a file on `main`; add the next `NNN_<change>.sql`. Write plain SQL without `DELIMITER` or `-- +migrate` sections, and leave `schema_migrations` to the server. Use one DDL statement per file or repeatable ones, because a failed file runs again from its start. `001_baseline.sql` is rewritten only at a major version.

## Security

- HTTP authenticates; the service checks again that the player owns the character.
- Passwords use `bcrypt` at the production cost, also in tests of registration and login. Compare secrets in constant time.
- Services check text with the profiles in `internal/validation`, and links with `ValidateSafeLink`, so that every caller gets the same check.
- Before adding a dependency, state why it is needed and check its license and known vulnerabilities.

## Documents

- Write down only what code, tests and generated files cannot show: a reason behind the structure, or steps to follow. Say it in one place; when in doubt, delete.
- Update documents in the PR that makes them wrong. Open work belongs in Issues and history in Git, not in documents.
- `docs/api/base.json` and `docs/api/paths/` are the API's source. Run `make openapi-sync`; never edit the generated `openapi.json`.
