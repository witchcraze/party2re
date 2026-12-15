# Architecture Guidance Layer (.arch/)

`.arch/` is a navigation index for transaction boundaries, dependencies, and
shared-table callers. Source references identify the current Go implementation;
the original Party2 remains authoritative for game behavior. Neither this index
nor a passing AST test certifies legacy parity.

## Dependency topology

```mermaid
flowchart TB
    HTTP[HTTP handlers] --> Features[Feature application services]
    Features --> Core[Core domain and battle contracts]
    Features --> Contracts[Consumer-owned persistence and transaction interfaces]
    SQL[MariaDB adapters] -. implement .-> Contracts
    Valkey[Feature-owned Valkey adapters] -. implement .-> Contracts
    Wire[cmd/party2 composition] --> HTTP
    Wire --> SQL
    Wire --> Valkey
```

Core does not import database adapters. Features receive persistence contracts
through composition; `internal/depot` owns item/money mailing, and Tavern owns
meal reservations. There is no `internal/delivery` package. Adventure resolves
immediately and delegates battle settlement rather than scheduling a claim.
The versioned client context/action Gateway is registered; its contract is defined in [client-agent-api.md](client-agent-api.md).

## Selection and index layout

The mandatory [guidance rules](../../.agents/rules/07-guidance-layer.md) select
modules by transaction depth, deterministic locks, shared/P2P state, and
scheduling. A dedicated module index requires at least two qualifying criteria;
Tier 1 modules (`tavern`, `guild`, `shop`, `blacksmith`, `adventure`,
`store`) are investigated first for transactions; other qualifying modules
(Tier 2) get an index on demand when modified. Neither tier waives that
selection rule. These tiers are documentation priorities, not SQL lock ranks.

Current module indices live in [`.arch/modules/`](../../.arch/modules/).

## Shared-table reverse indices

Shared-table reverse indices live in [`.arch/shared_tables/`](../../.arch/shared_tables/).

Bank savings are covered by the `characters` index and [bank design](../design/bank.md); its redundant single-row module index was removed.

These are partial caller inventories. Search the source for additional callers
before changing a shared repository or table. A write to an already locked row
is not a new lock acquisition; indices that show a whole operation trace must
distinguish ordinary reads/writes from `SELECT ... FOR UPDATE`.

## Validation and maintenance

The JSON uses repository-specific structures in
`internal/architecture/arch_test.go`. It is not a JSON Schema document and does
not depend on an external schema URL. Tests check JSON parsing, referenced Go
symbols, and selected direct/delegated transaction calls. They do not establish
SQL table existence, complete call-graph coverage, lock order across every
callback, legacy behavior, or runtime performance.

After changing a transaction, inspect its implementation and update its index
in the same PR. Run `go test ./internal/architecture`; CI runs the full suite. Independently verify table names and lock acquisitions. New
artifact types or validation rules follow the architecture issue workflow.
