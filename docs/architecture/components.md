# Components

Party2 grows by adding game systems. A small core and explicit feature contracts
keep those additions local. Running the modules in one Go process keeps deployment
simple while leaving component implementations replaceable. Shared services own
common work such as combat and scheduling. Features own settlement and use
explicit calls for mandatory work and [events](cross-domain-primitives.md) for
optional reactions. The [clean-room rules](../../.agents/rules/00-migration-constraints.md)
govern use of the original game as a behavioral reference.

## Core Components

### Player

Owns account identity, credentials, and bans. MariaDB owns accounts and
[personal access token digests](interfaces.md#personal-access-tokens-and-dual-authentication).
Ban, deletion and password change end the account's [Valkey sessions](valkey-keyspace.md#current-key-inventory)
after committing their MariaDB changes; a password change keeps the caller's.

### Character

**Responsibility:** The player's in-game character identity, fundamental attributes, wallet, crystal currency, vitality, fatigue, customization, and public trajectory log (`corecharacter.MemoryRecorder`), linked to `Player` via `player_id`.
Direct mutations on currency (`Money`, `SmallMedals`, `Crystal`), progression, and resource fields are mechanically prohibited outside Core and database mappers via Go AST static analysis.

### Progression

**Responsibility:** Level, cumulative experience, stat growth, SP awards, skill learning, and celestial OverLevel limit breaks, consuming job growth definitions.
Direct field mutation of `Experience`, `Level`, and `SP` is mechanically prohibited by AST linters.

### Job

**Responsibility:** Job catalog definitions (loaded and validated at startup from `internal/core/job/data/`), job-change rules and transactions, mastery tracking, saved-SP / job-memory exchange and future snapshots, milestone counters, and CMP tier rating.

### Item

**Responsibility:** Item definitions, category resolution, and item instances, enforcing stackability invariants across inventory and storage systems.

### Inventory

**Responsibility:** Ownership and storage of active character item instances with quantity validation.
Direct mutations of `Inventory.Items` outside Core and database mapping are prohibited via AST static analysis.

### Equipment

**Responsibility:** Slot assignments across equipment slots with suitability and ownership checks.

### Currency

**Responsibility:** Generic ownership and movement invariants of game currencies across gold, small medals, casino coins, and crystal currencies.

### PlayerContext

PlayerContext composes uncached facts for the owned character and evaluates
current [action eligibility](../design/action-preconditions.md).
The HTTP [Action Gateway](client-agent-api.md) authenticates callers, composes
observations and dispatches commands to feature services. Feature services own
game rules and persistence.

### Game Time / Scheduling

Scheduling owns delayed dispatch to registered feature handlers. Feature services
own eligibility and settlement. PlayerContext uses scheduling's read-only actor
query to observe unfinished actions. See the [scheduled work lifecycle](valkey-keyspace.md#scheduled-work-lifecycle).

### Domain Events

**Responsibility:** Publish meaningful domain facts to decouple optional consumers via a two-phase in-memory dispatcher (`internal/core/event`). Async publication has no durable delivery guarantee and no ambient outer-commit hook; see [runtime primitives](cross-domain-primitives.md).

---

## Shared Components

### Battle

**Responsibility:** Explicit combat operations and post-battle state application, independent of callers (adventures, arena, GvG, bosses, dungeons, challenges):
- **Explicit operations (`internal/core/battle`, `internal/core/skill`)**: Core runs a single player submission or selected NPC response against serializable battle facts. The NPC operation returns ordered defeats, new item consumption and a response seed scoped to the current request. The consumer supplies fresh callback ports and owns actor selection, rotation, reward settlement and durable writes.
- **Battle Adapter (`internal/battle`)**: Standardized integration service bridging Character/Party entities to combat models. Calculates equipment stats, binds passive triggers, and provides atomic `ApplyPostBattleResult` enforcing the [deterministic lock hierarchy](../../.agents/rules/05-database-and-caching.md#1-transactions-and-locking), item consumption persistence, recipient-targeted drop distribution, milestone counter updates, progression error propagation, and depot overflow fallback.
- **AST Guard**: Prohibits direct construction of un-adapted participants in feature modules (`battle_adapter_lint_test.go`).
- **Stage data (`internal/stagedata`)**: The legacy stage transcription (enemy templates with battle payloads, `@appears`, boss rosters, `@treasures`) and shared `add_monster` encounter roll used by Adventure, Challenge, and Dungeon, so no feature owns another's content.

### Run host

`internal/runhost` owns the mode-neutral durable run lifecycle (enrollment,
combat execution, receipts, recipient ledgers, individual exit and idle cleanup)
and the cross-feature combat admission gate. Room libraries supply mode rules
through its room and combat ports; persistence and recovery live in the
[durable run boundary](transient-run-state.md#run-host-durable-command-boundary-1325).

**Ownership decisions (#4089):** `internal/runhost` composes feature busy checks
into the combat admission gate—skipping a caller's own lobby kind at handoff and
returning `runhost.ErrBusy`—so `cmd/party2` stays wiring-only and read-only
`PlayerContext` does not enter write transactions. `internal/home` owns merging
durable sleep-penalty sources (latest deadline and OR'd pending flag) with the
sleep timer, and each penalty-applying package writes the sleep timer category
directly.

### Adventure / Quest

Adventure supplies stage rules for normal runs. Party owns waiting lobbies,
resolves each lobby kind's handoff boundary, and takes stage facts through lobby
ports wired at startup. The run host owns durable execution after the
[lobby handoff](transient-run-state.md#authority-and-ownership).

### Common Foundation Packages

- **ID Generation (`internal/id`)**: Centralized cryptographically secure identifiers and deterministic pair sorting.
- **Pagination (`internal/pagination`)**: Reusable offset and keyset cursor containers and token encoding/decoding.
- **Validation (`internal/validation`)**: Legacy input normalization, field-agnostic text safety and prohibited-character profiles. The Gateway normalizes and checks every string parameter before decoding; services choose each field's profile at their boundary ([security rule §6](../../.agents/rules/06-security.md#6-text-input-validation)).
- **Wallpaper catalog (`internal/wallpaper`)**: The legacy wallpaper prices that Guild and Store both charge from; each feature keeps its own stored form.
- **Random Number Generation (`internal/core/random`)**: Centralized thread-safe pseudo-random generator and deterministic seeded generator for reproducible tests ([architecture rule §7](../../.agents/rules/03-architecture.md#7-shared-components)).
- **Concurrency & Cancellation**: Cooperative context cancellation across services ([architecture rule §12](../../.agents/rules/03-architecture.md#12-cancellation)).
- **Database Infrastructure (`internal/database`)**: Ambient transaction propagation and connection pool lifecycle management.

---

## Feature Modules

Each feature owns its specific domain logic and state. Cross-feature imports and direct `internal/database` imports from feature packages are mechanically prohibited by AST static analysis.

A feature owns its rules, state, persistence and public application contract.
Choose only the layers needed by that feature; feature modules do not imply a
runtime plugin framework. Optional reactions can use domain events; mandatory
cross-feature work uses an explicit public contract or application orchestrator.
Delayed feature rewards require one atomic claim-and-apply persistence operation.
Costume owns rented appearance state independently of player-store transactions.

Game rules and legacy action mappings are indexed in [design/README.md](../design/README.md).
Transport schemas belong to [OpenAPI](../api/openapi.json), SQL definitions to
[migrations](../../migrations/), and complex transaction navigation to [.arch](../../.arch/).
These sources replace a manually maintained package/table inventory here.

---

## Transaction Orchestration & Persistence Tiers

Transactions, ambient context propagation, lock-ordering enforcement (`make lock-lint`), and cross-domain transaction boundaries follow [runtime primitives](../../.agents/rules/03-architecture.md#10-runtime-primitives), [transactions and locking](../../.agents/rules/05-database-and-caching.md#1-transactions-and-locking), and [cross-domain primitives](cross-domain-primitives.md).

The [database rules](../../.agents/rules/05-database-and-caching.md#3-storage-authority)
own persistence selection, storage-tier authority, and lock requirements;
[Valkey keyspace and lifetimes](valkey-keyspace.md) indexes current Valkey keys
and lifetimes. A queue or lease does not establish cross-store rollback,
crash recovery or exactly-once settlement.

---

## Component Configuration Lifecycle and Composition Root

The composition root (`cmd/party2`) injects typed settings under the
[configuration rules](../../.agents/rules/03-architecture.md#8-configuration)
and satisfies the [startup and teardown rules](../../.agents/rules/05-database-and-caching.md#7-startup-and-teardown).

Full application startup registers worker handlers and restores recurring
reservations before starting the worker. Domain hooks can be wired independently.
