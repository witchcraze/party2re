# Cross-Domain Application Runtime Primitives

## TransactionRunner

Feature services own prices and other game rules. They pass nonnegative costs
and grants to the [transaction runner](../../internal/economy/runner.go), which
applies them to one character's wallet, medals, and inventory under lock. An
exact balance covers a cost. Errors from the callback or required writes abort
the operation.

## Transaction scopes

| Scope | Boundary and responsibilities |
|---|---|
| One character's wallet, medals, or inventory | `TransactionRunner` owns the transaction boundary |
| Multiple characters, shared rows, or other aggregates such as depot and gem box | The feature coordinates locks and writes through an injected `TransactionProvider` |

### 4.3 Lock acquisition and ambient transactions

Repositories obtain the executor from the context. `database.RunInTx` reuses
an ambient transaction; nested calls are not independent commits or savepoints.
External compensations register on the transaction context via
[`economy.OnRollback`](../../internal/economy/runner.go) within a
[`WithRollbackScope`](../../internal/economy/runner.go): succeeding nested
scopes promote their hooks to the enclosing scope so pre-commit failures and
pre-commit context cancellations run compensations in LIFO order while the root
SQL transaction still holds its row locks, before SQL rollback releases them.
Root commit errors propagate without compensation because the outcome may be
indeterminate and the locks may already be released. The default
`READ COMMITTED` isolation avoids secondary-index range gap locks and stale
snapshots under MariaDB InnoDB. The [lock hierarchy](../../.agents/rules/05-database-and-caching.md#1-transactions-and-locking)
applies to acquisition. Writes can reuse locks already held.

If character deletion's shared market rows change before seller locking,
[`database.RunInTx`](../../internal/database/tx.go) can restart the root
callback. Deletion callbacks therefore keep their effects inside the SQL
transaction so a retry can replay them safely.

Same-table multi-row acquisition uses [`economy.LockInOrder`](../../internal/economy/locking.go);
callers retain transaction ownership and domain-specific missing-row decisions.
Sort the full set of same-table rows the operation can lock. Separately sorted
subsets can still acquire locks out of order. A bulk write using a secondary
index can also acquire locks in a different order from an ID-based lock pass.

Locking item reads and deletes force the `character_id` secondary index on
`inventory_items`, `depot_items`, and `gem_box_items`. On sparse tables, InnoDB
can otherwise choose a primary-index scan and lock another character's rows
even at `READ COMMITTED`.

Set `LockInventory` up front if a callback can grant an item after acquiring a
later-rank lock. Lazy acquisition through `AddGrant` would invert lock order.

## Domain events and commit limitations

`SubscribeSync` handlers execute in the supplied transaction context; the
runner propagates their errors. `SubscribeAsync` handlers run in goroutines
without durable delivery or retry guarantees. Their errors are currently
discarded by the dispatcher, so they must not carry indispensable settlement.

For a top-level transaction, the runner calls `PublishAsync` after its
transaction function succeeds. **An ambient outer transaction is a known
limitation**: success of the inner `RunInTx` means callback completion, not outer
commit. The current runner has no outer-commit hook, so documentation must not
promise post-commit delivery in that case. See [the audit](../migration/documentation-audit.md).
The dispatcher itself cannot detect a SQL commit or provide an atomic outbox.

Auxiliary progression hooks and informational news may be best-effort when
their owning service explicitly accepts missing records during failures. Their
failure cannot turn an already applied action into a retryable failure.
Required rewards and milestones still need durable persistence.
