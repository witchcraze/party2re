# Testing and Verification Strategy

## 1. Purpose & Priorities

Tests specify and protect game behavior. The most valuable tests are those that remain valid when implementation details change.

Avoid tests tightly coupled to private data structures; a refactor preserving behavior should require minimal test churn.

### 1.1 Layers and the Cases Each Owns

Verify a case once, at the lowest layer that can detect its defect. A lower layer runs faster, fails closer to the cause and has one place to change when the rule changes. A higher layer checks only what first exists at its level. Coverage means every case has an owning layer, not that every case passes through every layer.

| Layer | Real | Owns | Leaves to | Why here |
| --- | --- | --- | --- | --- |
| Domain and pure unit | Rules and calculations | Every branch, boundary value and state transition of a game rule | Persistence and transport | Only this layer can afford every branch, and a failure names the rule |
| Service with repository | One feature's service, SQL and Valkey | Transaction boundaries, locks, rollback, and every rejection of that feature with its effect on stored state | Rule arithmetic, to the domain layer | A partial write is visible only in the real store |
| Concurrency harness | Real commits from independent workers | Exactly-once effects and conserved assets under contention | Single-actor outcomes, to the service layer | Races need concurrent transactions |
| Feature command over HTTP | One feature behind the Gateway; authentication and navigation doubled | Parameter validation, each rejection's status and code, outcome shape, the scene in which the command is offered | The rule behind a rejection, to the service layer | The transport contract is per command, and doubles keep every rejection reachable |
| Dispatcher fixture | Dispatcher and context refresh; stores doubled | Injected storage or refresh failures, known outcomes that survive them, recovery by GET | Anything that needs a real store | A failure can be injected only through a double |
| Composition | Production service groups and adapters | Each hook and adapter reaches the service it is meant to | Feature behavior, to the feature's own layers | Wiring defects exist only in the composition root |
| [Gameplay scenario](#55-gameplay-scenarios) | Everything behind the router | Journeys and rejections that exist only when everything is composed | Feature-specific cases, injected failures and numeric boundaries | Sessions, ownership, restart and state carried between features cannot be assembled lower |
| Client contract | OpenAPI schemas, the browser client's type check over its [scene views](../../web/src/scenes/index.ts), labels and result views, and the server's [input source](../../internal/api/http/openapi_source_test.go) and [error dictionary](../../internal/api/http/error_locale_test.go) tests | Every command input declares a source the browser can render; every published scene has a view or an explicit controls-only designation; every command, input and word-valued choice has labels in both locales; every command chooses what its result shows; displayed error codes have both translations and HTTP error codes are upper snake case with English messages | What a view shows, to browser tests | Holds for commands and scenes that no play or test reaches |
| Browser | The built client in Chromium at desktop and mobile sizes; the API [stubbed per case](../../web/tests/support.ts) | The [browser contract](../architecture/client-agent-api.md#browser-contract) as each page applies it, plus what the contract leaves to the page: safe rendering of player text, layout, client-side input limits, and locale selection and switching | Rules, rejections and server-side parameter validation, to the server layers; completeness over every command, to the client contract; agreement with what the server actually sends, to the real-server run | Only a page shows what the player sees and sends |
| [Real-server browser run](../../web/server-tests/core-loop.spec.ts) | The production image with MariaDB and Valkey, driven through the browser by the [image smoke check](../../scripts/docker_smoke.sh) | That the client completes the core loop with what the real server sends | Feature cases, to browser tests and the client contract: runs per feature would need fixtures for every condition and still miss paths no one plays | Stubs are written by hand and share the client's assumptions |
| [Architecture checks](#6-mechanical-ast-static-analysis-linters) | Source | Structural rules | Runtime behavior | A structural rule holds for code no test executes |
| [Benchmarks](#7-continuous-performance-verification--benchmarking) | Timing | Throughput and latency regressions | Correctness | Wall-clock assertions are unstable in functional tests |

[Battle test selection](#53-battle-test-selection) subdivides the domain and service layers for combat.

Gameplay scenarios and stubbed browser tests both follow journeys, on opposite sides of the Gateway. A scenario owns what the server does across requests and features; a browser test owns what the page shows and sends for a given observation or outcome. Only the real-server browser run joins the two, and only for the core loop.

A reproducible bug receives a failing regression test before the fix, at the lowest layer that can detect it. When a higher layer caught a defect that a lower layer could have detected, add the missing case there; a defect that exists only through composition keeps its test at the higher layer.

---

## 2. Tiered Verification Strategy

Verification is scoped by change type:

- **Pure / Unit changes** (domain logic, battle calculations, algorithms, or pure helpers without database/cache dependencies): do not require starting local backing services or running all packages. Execute focused tests (`go test -count=1 ./<package> -run '<test>'`) or affected-package tests directly on host Go.
- **DB / Valkey changes**: require live services (`make up`) and applied schema migrations (`make db-migrate`). Run affected-package tests with connection settings (`PARTY2_DB_DSN`, `PARTY2_TEST_DB_ADMIN_DSN`, `PARTY2_VALKEY_ADDR`). Tests requiring dedicated database isolation must have an admin account configured (`PARTY2_TEST_DB_ADMIN_DSN`; see [Dedicated Database Setup](#52-dedicated-database-setup)).
- **Browser client or Gateway schema changes** (anything under `web/`, or `docs/api/` sources that change the generated bindings): after editing `docs/api/` sources, run `make openapi-sync` first, because the client generator and browser tests read the generated `docs/api/openapi.json`. Run `npm --prefix web ci` once, then `npm --prefix web run build`, which regenerates the bindings and type-checks the client against them. Browser tests serve the built `dist/`, so rebuild after any change to the client or the API definition; iterate with `npx playwright test tests/<feature>.spec.ts` from `web/`, then run `npm --prefix web test` before the PR. Install Chromium once with `npx playwright install chromium` (add `--with-deps` where the system libraries are missing). When `web/scripts` or npm dependencies change, also run `node --test scripts/notices.test.mjs` from `web/`. No backing services are needed, because the API is stubbed.
- **Documentation-only changes**: inspect changed requirements, local links/anchors, and examples against their sources. Backing services and full runtime test suites are not required solely for prose; a bounded existing test or fault-injection experiment can substantiate a testing-policy claim. Configured pre-push hooks and CI will run their automated checks.

| Stage | Verification |
| --- | --- |
| TDD iteration | `go test -count=1 ./<package> -run '<test>'` |
| Change ready | `go test -count=1 ./<package>` for affected packages |
| Browser client or Gateway schema change ready | `make openapi-sync` for `docs/api/` changes, `npm --prefix web run build`, then `npm --prefix web test` |
| Optional check of dependents | `make check-changed` |
| Push | The [pre-push hook](../../.githooks/pre-push) checks formatting, `go vet` and OpenAPI synchronization, then runs [`make check-changed`](#21-testing-only-what-a-change-can-affect) |
| Ready to merge | CI passes on the PR head: full suite on shards and the smoke image |
| Optional full local run | `make check` (roughly 6–15 minutes), for example after migration or shared test-infrastructure changes |
| Clean database verification needed | `make check-clean` resets the database and forces full verification |

`make test-integration` supplies local connection settings and tests all packages; start services via `make up` and apply migrations via `make db-migrate`. `make test` runs all packages on host without supplying connection settings; DB-backed tests skip automatically when connection variables are absent.

`make check` runs formatting, static analysis, OpenAPI/architecture checks, migrations, the full test suite and a smoke image build. It calls `scripts/verify.sh`, which reuses a successful result for an unchanged working tree. The verified tree hash is captured after code formatting and OpenAPI sync; if working tree files change before verification completes, the run exits non-zero without updating the stamp, ensuring subsequent runs verify the modified contents. Do not start duplicate checks concurrently or repeat a successful check solely for session end. If the verification environment changes, use `FORCE_VERIFY=1 make check`.

### 2.1 Testing Only What a Change Can Affect

`make check-changed` tests the packages a change can affect; unlike `make check`, it skips the smoke image build and records no verified tree.

Changes are the difference from the merge base with the local `origin/main` ref, which is not fetched, plus staged, unstaged and untracked files. They select packages as follows:

| Changed path | Selected tests |
| --- | --- |
| Go file in a package | That package and every package whose code or tests depend on it, directly or transitively |
| Other file at or below a package directory, including `go:embed` inputs and `testdata/` | Every package in an ancestor directory and their dependents, plus packages naming the file in a string literal |
| Root `*.md` or `docs/**/*.md` file | Packages whose Go source has a string literal naming that file, and their dependents |
| Other file in `.agents/`, `.arch/`, `.github/`, `.githooks/`, `assets/` or `docs/` | Packages whose Go source has a string literal naming that directory or file, and their dependents |
| Anything else, including `go.mod`, `go.sum`, `migrations/`, `compose.yaml`, `Makefile`, Dockerfiles and the selection logic | Full suite, with the reason printed |

The full suite also runs when `origin/main`, the merge base or package data is unavailable. `internal/architecture` and `internal/core` run on every invocation because they read source across packages. A new test with that behavior belongs in `internal/architecture`; one placed elsewhere must be added to [`scripts/check_changed.sh`](../../scripts/check_changed.sh).

The target always starts healthy services and applies migrations through `scripts/migrate.sh`, then uses the same connection settings as `make check`, so selected DB-backed tests run rather than skip. Because literal matching cannot see a test that computes a path without naming its directory or file, `make check-changed` does not replace CI's full suite.

---

## 3. Canonical Commands

The [Makefile](../../Makefile) owns local verification and service targets. Non-obvious lifecycle and cache behavior:

- `make down` also stops the [test stack](#4-container-roles) and discards its tmpfs data.
- `make check` clears Go's test cache only when `migrations/*.sql` or `compose.test.yaml` changes; pulled image updates under an unchanged tag are exercised only by CI or `make check-clean`. Because `make check` rewrites generated OpenAPI files on every run and Go caches file reads per package, keep tests reading source or generated files in `internal/architecture` away from slow DB packages.

CI always runs the browser client's own checks in [`web/`](../../web/package.json);
[§2](#2-tiered-verification-strategy) gives the same steps for a local run.

Environment reset/disposal is described in [development-environment.md](development-environment.md#database-initialization-and-migration).

`make test-stress` runs [`scripts/stress_test.sh`](../../scripts/stress_test.sh) with `PARTY2_STRESS_ENABLED=1`, raising the concurrency load defined in [`internal/testutil.GetStressConfig`](../../internal/testutil/testutil.go) across the full Go suite (including ordinary tests). It starts local MariaDB/Valkey, applies migrations, preserves connection environment overrides (the admin account must permit dedicated database creation/deletion, with no shared-database fallback), and fails on setup errors, test failures, or an empty/all-skipped selection (checked by [`scripts/stresscheck`](../../scripts/stresscheck/main.go)).

For a focused deep run, pass standard Go test arguments directly to the script (omitting all arguments defaults to `./...`):

```sh
./scripts/stress_test.sh -run 'TestRunPairedKaishiAppliesOnce|TestActionPublication_ConcurrentWagers' ./internal/gvg ./internal/casino
```

Because empty-selection detection does not verify that every requested subtest or regex alternative matched, use `go test -list '<pattern>' ./...` to inspect selection separately. With `-json`, stdout contains only Go test JSON Lines and setup, migration, and progress messages go to stderr; normal runs and `-json=false` keep human-readable stdout.

Test connections use the pool defaults in [`internal/database/database.go`](../../internal/database/database.go); worker count is independent of pool size, so workers can queue for connections. Override environment-configured pools with `PARTY2_DB_MAX_OPEN_CONNS` and `PARTY2_DB_MAX_IDLE_CONNS` (preserved by `scripts/stress_test.sh`), accounting for all concurrently running packages and pools against the MariaDB connection limit in [`compose.yaml`](../../compose.yaml) and [`compose.test.yaml`](../../compose.test.yaml).

For local resource pressure, `GOFLAGS=-p=2 make check` limits concurrent package
builds and test binaries using Go's standard flag. It preserves each concurrency
test's worker count and assertions without changing temporary-directory settings.
The package deadline and its overrides are described under [execution budgets](#54-execution-budgets-and-stop-detection).

## 4. Container Roles

[`compose.test.yaml`](../../compose.test.yaml) runs the separate `party2re-test` test stack on tmpfs, so stopping it discards test data without touching the development volumes in [`compose.yaml`](../../compose.yaml). `make check`, `make check-changed`, and CI use this stack; the first two start it on demand and leave it running until `make down`. Override its local host ports with `PARTY2_TEST_DB_PORT` and `PARTY2_TEST_VALKEY_PORT`. When the test stack cannot start locally (for example occupied ports or missing tmpfs support), `make check` and `make check-changed` warn and fall back to the development services in [`compose.yaml`](../../compose.yaml). `make test-integration`, `make test-docker`, `make test-stress`, and `make bench` keep using the development services.

---

## 5. Test Setup and Fixtures

When adding a third copy across packages, or fixing support code that has copies,
search for the existing setup before adding or changing it. Share copies when
they differ only in parameters and a correctness or lifecycle fix would need to
reach each one. Similar-looking stubs with different failure, state or call-recording
behavior stay local; do not build a framework to accommodate those differences.

Keep helpers used within one package in its `_test.go` files. Shared database
fixtures live in [`internal/database/testing.go`](../../internal/database/testing.go) and entity factories in [`internal/database/testing_factories.go`](../../internal/database/testing_factories.go);
use those factories for unique identities and valid entity names. Other shared
test support lives in [`internal/testutil`](../../internal/testutil), including
the environment-configured Valkey fixture. When consolidating, preserve each
caller's skip/failure conditions, isolation boundary and cleanup ordering.

**Explicit Setup over Magic**: Keep the case's input values, backend choice,
owned records/keys, failure injection and assertions visible in the test;
helpers may own connection disposal, but must leave clients open until fixture
cleanup finishes. For exact outcomes, inject controlled RNG and clock inputs;
randomized tests report their seed for replay.

### 5.1 Database Ownership and Isolation

The [workflow rule](../../.agents/rules/01-development-workflow.md#test-database-ownership-and-isolation) defines mandatory constraints. Ordinary DB-backed tests share the database selected by `PARTY2_DB_DSN` within one environment.

SQL rows and Valkey keys can persist between verification runs or appear while tests run concurrently. Use the [reset procedure](development-environment.md#database-initialization-and-migration) to reclaim storage between runs.

Choose the smallest isolation boundary that preserves the behavior being verified:

| Verification need | Approach |
| --- | --- |
| Assertions can identify the test's own records | Shared DB; use unique fixture identifiers and scope assertions and cleanup to those records and their dependents |
| SQL/migration assertions fit entirely within a connection-local temporary table or a guaranteed rollback transaction | Keep that existing isolation when it cannot change unrelated data or compromise concurrent tests |
| Global counts, capacity limits, resets or lifecycle operations cannot be checked reliably alongside unrelated data | Dedicated DB; freely create, update, delete or reset data inside it |
| A global limit is outside the behavior under test | Explicitly disable that limit in the test configuration; keep its boundary coverage in dedicated tests |
| Real commits or independent worker transactions are part of the behavior | Retain those boundaries; use a dedicated DB if interference would otherwise prevent accurate verification |

Rankings and paged lists must locate owned records across pages, or use a dedicated DB when exact totals/order are asserted. Shared-log tests use unique place/key identities when asserting contents; tests using real facility logs cannot assume they are empty. Valkey fixtures use unique owned keys or an exclusively owned keyspace when exact global contents matter. Keep clients and connections open until fixture cleanup finishes and report cleanup failures.

Cleanup such as `DELETE ... WHERE character_id = ?` is appropriate when the character and affected dependent rows belong to that fixture. A common town ID, a test-like name prefix, absence of `t.Parallel()` or a cooperating test mutex does not establish ownership of all matching data. Go packages can run concurrently even when individual tests are sequential. Deleting shared rows and later restoring them can erase another test's writes.

### 5.2 Dedicated Database Setup

Use [`database.CreateTestDatabase`](../../internal/database/testing.go) with the
required table names for a dedicated fixture. `PARTY2_TEST_DB_ADMIN_DSN` must
permit database creation/deletion (provided by Compose, `make test-integration`
and `make check`; for direct host tests use
`root:root@tcp(127.0.0.1:3306)/?parseTime=true`).

### 5.3 Battle Test Selection

[Battle Test Selection](../../.agents/rules/01-development-workflow.md#battle-test-selection)
owns the mandatory criteria; [Battle design](../design/battle.md) owns gameplay
and admission contracts. Verify expected behavior against the original or
approved specification under the [migration rules](../../.agents/rules/00-migration-constraints.md).

#### Layer responsibilities

| Layer | Evidence it provides | Evidence it cannot replace |
| --- | --- | --- |
| Formula/boundary | Hand-derived specification vectors for truncation, caps, thresholds and RNG endpoints | Target resolution, ordered side effects or correct registration |
| Effect helper | Resolved target/returned facts, counters, skipped tails, local state and RNG contract | Complete producer behavior and later operations |
| Enclosing operation | Execution of ordered single/area/repeated/custom effects, their continuation, and the state restored after an error | Concrete entry discovery/binding and caller hydration |
| Concrete entry/registry | Correct identity, arguments, SP/MP/CMP metadata, discovery and execution through affected direct/custom/random/delegated routes | Completeness of other entries sharing the helper |
| Adapter/consumer | Raw gear, job/history/requester facts and owner hooks survive hydration/save/reload; external error/rollback behavior | HTTP command availability, authorization and durable end-to-end lifecycle |

#### Combat-specific pitfalls

- Prove arithmetic once at its owner, then check caller-specific wiring and observable results at connections rather than repeating every formula vector through every adapter.
- Separate zero power, no-effect at a cap, and nonlethal vs lethal cases: equal final HP can hide different counters, target tuples, or consumed defenses. Do not assume healing is monotonic or that HP > MaxHP is malformed.
- Take independent snapshots of mutable graphs; shallow copies (`before := context`) alias live pointers, slices, and maps. Supplement JSON snapshots with explicit assertions for unexported fields and runtime hooks.
- Use exact draw-order tapes with exhaustion checks at source-defined RNG boundaries. Save/reload equivalence requires rebuilt context and the same remaining draw tape; roster permutation is not invariant when turn order, fallback, or area iteration matters.
- Test execution-time rejections at the operation boundary with battle state and callback context restored and nothing committed.
- Note protected contracts and residual gaps rather than treating test counts or coverage percentages as proof of complete battle support.

### 5.4 Execution Budgets and Stop Detection

Repository full-suite test entrypoints (`make check`, `make test`, `make test-integration`,
`make test-docker`, CI) enforce an explicit default package-wide deadline of 30
minutes (`-timeout=30m`), replacing Go's implicit 10-minute timeout. This aggregate
budget is a package-level dead-man limit for complete package execution across heavy
setup fixtures and numerous subtests (such as candidate generation in Guild tests);
it does not relax individual test timeouts. Callers can override the package budget
via `TEST_TIMEOUT=<duration>` or `GOFLAGS="-timeout=<duration>"`. Unrelated `GOFLAGS`
(such as `GOFLAGS=-p=2`) remain effective.

A DB integration test's context covers fixture preparation and business operations;
normally allow 60 seconds so package concurrency and `-race` have headroom.
Character/guild creation consumes that budget even when a fixture helper uses its
own context. This budget is a cancellation safety net, not a latency assertion.

Keep separate bounds for intentional lock waits and isolated stuck-worker checks;
the workflow rule's 2–5 second dead-man guidance applies to those checks, not the
whole DB scenario. When verifying an intentional timeout-failure path (such as a
stuck-worker diagnostic in an isolated test fixture), inject an explicit fixture timeout
while still joining the worker before cleanup rather than relaxing normal deadlock bounds
or adding wall-clock performance assertions; overlap legitimate multi-second lock/TTL
boundary waits with unique-ID `t.Parallel()` isolation instead of weakening
real Valkey `EX` expiry or caller-deadline checks. Do not relax SQL lock-wait settings or suppress deadline,
deadlock or cancellation errors. The test entrypoints already set the lock wait to MariaDB's own 50 seconds instead of
the [server's 8](environment-variables.md#required-variables): workers queueing for one row while all packages run
outlast it without any fault. Wait for barriers/state observations rather than
fixed sleeps, make channel waits cancellation-aware, and join all workers before
assertions and fixture cleanup. Existing concurrency helpers join workers; their
callbacks must honor cancellation themselves.

### 5.5 Gameplay Scenarios

A gameplay scenario plays one continuous journey through the public routes of `wireApp`, as in [`cmd/party2/gameplay_scenario_test.go`](../../cmd/party2/gameplay_scenario_test.go). Its place among the [layers](#11-layers-and-the-cases-each-owns) fixes what it contains:

- **Normal cases**: a representative journey per mode, not every branch. Prefer journeys that move assets or cannot be undone.
- **Abnormal cases**: only rejections that arise from composition, namely real sessions and ownership, the action wait, sleep and unfinished work, and continuation after restart. One case per kind and per entry path is enough: the action dispatcher is one path, and each route outside it is its own. Assert that the rejection left state unchanged.
- **Excluded**: parameter validation, rejections specific to one feature, injected failures and numeric boundaries. When their owning layer lacks the case, add it there.

Scenarios follow these rules:

- Use public registration and login for account lifecycle and first-save scenarios. Others may seed a character, prehashed account and Valkey session.
- Use only destinations and commands offered by the preceding observation or outcome. For successful commands, select list values from that offer and fail if a required ID is missing. Supply free text directly and keep deliberate rejection inputs explicit.
- Take expected values from legacy rules and invariants such as asset conservation and ownership, not from the response under test.
- State that no connected command can produce yet may be written to the store as explicit setup. Such setup does not certify the command that will produce it, and a mode without Gateway commands has no scenario until its owner connects them.
- Expire game timers through their store rather than sleeping or disabling them, so the wait itself stays under test.
- Keep one mode per scenario, and remove its accounts through account deletion.
- Run deterministic journeys in the existing DB suite. A client seed cannot reproduce server draws, and an offered value can legitimately fail validation.

The Issue that connects a mode's commands to the Gateway adds or extends that mode's scenario.

## 6. Mechanical AST Static Analysis Linters

In-tree Go tests under [internal/architecture](../../internal/architecture/) and
Core enforce architectural boundaries, transaction/lock usage, authentication wrappers, mutation encapsulation,
error propagation and unused-definition checks. `make arch-lint`, `make lock-lint`
and `make check` run the relevant suites. Their source owns the exact scope and
exceptions; passing AST checks do not certify runtime locks or legacy parity.

New checks use Go AST or isolated pinned Go analysis tools, synthetic positive/negative cases, and
actionable file/line diagnostics. Avoid duplicating the checks' implementation in prose.

## 7. Continuous Performance Verification & Benchmarking

Functional test timeout constraints are owned by the [workflow rule](../../.agents/rules/01-development-workflow.md#unit--integration-test-time-budget-policy-vs-benchmarking).
Measure performance separately with `testing.B`: `make bench` runs
[scripts/benchmark.sh](../../scripts/benchmark.sh) and compares the result with the
baseline recorded by `./scripts/benchmark.sh --record`, reporting a slowdown over 30%.
Both files stay in `.benchmarks/`, which Git ignores.

### 7.1 Valkey Cache Adoption

The [storage rule](../../.agents/rules/05-database-and-caching.md#3-storage-authority) allows a cache only for a measured SQL bottleneck.
This procedure decides whether public data has one. Keeping the current read path is a valid result.

**Measure.** Compare the current path with the candidate on one synthetic dataset in a
[dedicated database](#52-dedicated-database-setup) and an isolated Valkey keyspace. Record no player data or credentials.
[`BenchmarkPublishedBoards`](../../internal/ranking/snapshot_read_bench_test.go) shows the measurement for SQL and
in-process reads; add the candidate's paths beside them. Run it against the [test stack](#4-container-roles) with
`PARTY2_DB_DSN` and `PARTY2_TEST_DB_ADMIN_DSN` set, and also `PARTY2_VALKEY_ADDR` once a path uses Valkey:

```bash
go test -run='^$' -bench=PublishedBoards -benchtime=200x -count=5 ./internal/ranking
```

| Condition | Value |
| --- | --- |
| Data | The most rows production can hold: `PARTY2_MAX_PLAYERS` defaults to 999 |
| Simultaneous requests | 20 for normal load, 100 for a peak |
| Trials | 5 per path, 200 bursts each, on an otherwise idle machine |
| Error | The range of the 5 trials. Paths whose ranges overlap do not differ |
| Paths | SQL, cache hit, cache absent or expired, and first read after an update |
| Results | SQL calls and time per burst, pool wait included (per request where simultaneous reads do not share one query), p50 and p95 per request, key count, `MEMORY USAGE` per key, and the time of one cache write beside the SQL write |

A benchmark loop fixes its own hit rate. Estimate the real one from the expected requests per key and TTL, and
weigh the SQL time it saves against the cost and frequency of cache writes. Include the time Valkey spends in a
script (`INFO commandstats`), because it blocks every other key.

**Decline** the cache when any of these holds:

- SQL is not the bottleneck: at 100 simultaneous requests, the p95 without the cache is under 100 ms, or the measured SQL time is less than half of the p50.
- The gain is within the error, or the p95 improves by less than 30%.
- The key limit times the largest entry exceeds 4 MiB, so that all public caches together stay near a tenth of a 256 MiB Valkey.
- Readers could see data that an update has replaced for longer than the feature allows, or data they may not view.
- A query or index change, or a copy inside the single server process, achieves the same gain.

**Adopt** only after tests show all of these:

- Deleting the key restores the same result from MariaDB.
- Every entry has a TTL. An update replaces or removes the entry only after its transaction commits; a rollback leaves it unchanged.
- A reader that loaded old rows before an update cannot store them after it.
- The number of keys has a fixed limit that no request parameter can raise.
- A Valkey error fails the read. The application requires both stores, so a cache never falls back to SQL on a connection failure; only an absent key reads SQL.
- Removing the cache from the wiring returns the same results without a migration, and leftover keys expire.

Keep the results and the decision in the PR. An adopted key joins the [key inventory](../architecture/valkey-keyspace.md#current-key-inventory).

## 8. Continuous Integration and Delivery

The [CI workflow](../../.github/workflows/ci.yml) owns the CI jobs, package sharding ([scripts/ci_shard.sh](../../scripts/ci_shard.sh)), and image smoke check ([scripts/docker_smoke.sh](../../scripts/docker_smoke.sh)); it does not currently run the race detector, and tests run with `-count=1` so restored Go build caches never replay earlier test results. Each GitHub-hosted runner is disposable per job, while tests inside a job still follow the database ownership/isolation rules above.

CI runs on pushes to main and PR opening/synchronization/reopening against main.
After retargeting a PR, use a supported trigger and confirm a passing run for the
final head; an absent check is not a passing check. Before merge, verify native
closing-Issue linkage (`gh pr view <number> --json closingIssuesReferences`);
`Closes #...` links natively when the base is the default branch. Merge completion
and related-ticket synchronization follow the [workflow rule](../../.agents/rules/01-development-workflow.md#2-issue-and-pr-workflow).

Investigate a CI failure against the pre-change baseline in isolated checkouts
under matching conditions. Record revisions, commands and reproducible seed/input;
preserve behavioral assertions when fixing an unstable fixture. Headless
gameplay coverage remains distinct from the container smoke check.
