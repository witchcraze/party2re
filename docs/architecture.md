# Architecture

This page keeps the reasons behind the structure. [AGENTS.md](../AGENTS.md) has the rules to follow, [OpenAPI](api/openapi.json) the API, and code and tests everything else.

## Shape

- **One Go process with MariaDB and Valkey.** The process also serves the browser client. Several features rely on there being one process, such as the published rankings held in memory and the room locks. Whether to support more is open in [#1574](https://github.com/witchcraze/party2re/issues/1574).
- **The game grows by features.** `internal/core` holds what all share, each feature owns its rules, state and settlement, and `cmd/party2` connects them. Shared packages that features may import are listed in the [boundary check](../internal/architecture/package_boundary_lint_test.go).
- **One run host for every kind of quest.** Adventure, dungeon, challenge, sealing battles, PvP and GvG are room libraries on `internal/runhost`, which owns joining, commands, receipts, leaving and idle cleanup. The original shared one battle engine in the same way. A second store for dungeons was rejected: its earnings would have needed their own publication and recovery.
- **`internal/playercontext` owns the map of scenes.** If each feature registered its own, a path between two facilities would be spread over both.
- **`internal/battle` builds every fighter**, so that equipment and passives are never forgotten.

## Where state lives

MariaDB is the authority for everything that must last. Valkey writes its file once a second, so a crash can lose the last moment; what it holds is chosen so that this is acceptable.

| State | Store | If it is lost |
| --- | --- | --- |
| Accounts, assets, progress, runs, receipts, owed sleep | MariaDB | Never accepted |
| Waiting lobbies | Valkey | Players open a new one. A PvP stake stays forfeited, as when a player leaves |
| Casino tables | Valkey | The game in progress ends. A wager is not replayed or refunded automatically |
| Sessions, chosen place, action wait | Valkey | Sign in again, start in town, act at once |
| Sleep timer | Valkey | Waking is still owed: MariaDB has it |
| Scheduled work | Valkey | Reserved again from MariaDB |
| Place logs, member lists, plaza crowd | Valkey | Display only |

One gap is accepted: a party lobby is published inside its SQL transaction, so a rollback after that leaves the published roster. It cannot charge twice or lock a player out, and compensating could bring a dead lobby back.

## Commands and recovery

- **A run's command is one SQL transaction** under the run's lock: run state, assets, earnings, log and a private receipt. Sending the same command again returns the receipt; another input under the same ID is refused. Receipts stay 24 hours, so that a lost answer can be asked for the next day.
- **Money and penalties go to MariaDB, and rooms are then published to Valkey.** A pending row stays until the publication succeeds, and any later command finishes it. For a timed-out member of a party or GvG lobby the order is reversed: the sleep lock comes first, so that nobody wakes early.
- **Nested transactions join the outer one.** There is no hook after its commit, so what must hold is written inside, and undoing something outside SQL uses `economy.OnRollback`. After a failed root commit nothing is undone, because the outcome is unknown.
- **Row locks:** sort all rows of a table that the operation may lock, not each part. Item queries force the `character_id` index, because MariaDB may otherwise scan and lock other characters' rows. Set `LockInventory` at the start when a callback may grant an item.
- **A quest holds its name by existing.** Creation looks in the waiting lobbies and then in MariaDB. A start commits the run before it deletes the lobby, so this order never misses it. A stored claim would have to be released on every way out.
- **A reservation only says when to look.** The feature decides from MariaDB whether the work is still due, so a lost, late or repeated run does no harm.
- **A failure is logged once**, by the HTTP layer with its route, and never with credentials, path values or bodies.

## API

- **Browser and agents use the same two calls**: read the context, send a command. The context lists what can be done, with every choice, so a client never needs to know the rules.
- **Reading changes nothing in the game** and never repairs or removes anything. A failed read is an error, never an empty answer.
- **A command's answer carries the new context.** If only that refresh failed, read again and do not send the command again. After a `500` or a lost answer the outcome is unknown: read first.
- **Outside the command call stay only** what comes before a character is known, what ends access, administration, and public pages. Everything else the original offers in the game is a command, even a password change.
- **A player has at most one token for an agent.** It is issued only in the player's own home. Only a login session can revoke it, because an agent could keep the character asleep or away from home, and revoking must end all of its access.
- **When a store is down**, health, the API document and the client's files are still served, so that the client can say what happened.

## Logs of a place

- **Facilities, homes, lobbies and casino rooms keep their log in Valkey.** A failed entry does not undo the command it reports. Speech is different: the entry is its only effect, so its failure is reported.
- **Rooms on the run host keep theirs in the run**, because entries added after the commit could arrive out of order and a replay would need two stores. They hold facts, and HTTP words them. Talk does not change the run's version, so it never spoils a command someone is preparing.
- Keeping place logs in MariaDB was rejected: every command would add and delete a row for display only.

## Content

- **What can change without new code is JSON**, checked when the server starts. Rules, formulas and small closed sets are Go.
- **An image is named by its asset ID**, such as `chr_012`, in code, catalogs and saved data, never by a path or an address. Only the [image pack](assets/packs.md) turns it into a file. A monster or job is identified by its own ID, not by its picture.
- **A name is defined once, beside what it names.** Logs save names as shown. Code compares IDs, never displayed names.

### Languages

Planned, not built ([#4990](https://github.com/witchcraze/party2re/issues/4990)): names and prose follow the reader's language, and a new language costs one more file. Until then both are Japanese.

- `Accept-Language` chooses the language; the answer has the same shape and one language.
- Records keep IDs and values, and HTTP words them when read, so a corrected name also changes old rows. A phrase whose meaning or values change gets a new ID.
- Japanese stays beside each definition; other languages list names by ID in their own file. What a person wrote is shown as written, and what has no translation in Japanese.
- Rejected: storing every language, which leaves old records without a new one; using Japanese text as the key, which breaks when a letter is corrected; one language per server; and translating in the browser, which leaves agents without.
