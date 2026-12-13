# Player and Character Deletion

Routes, authorization and responses: [OpenAPI](../api/openapi.json).

## Character deletion

Character deletion is one SQL transaction: guild departure (succession or
dissolution, including its news) and all dependent-record cleanup commit or roll
back together. Concurrent market creation and purchase participate in the
[SQL transaction contract](../architecture/cross-domain-primitives.md#43-lock-acquisition-and-ambient-transactions).

Mailbox letters are per-owner copies: deletion removes only the deleted character's
copies and leaves the counterpart's ([Home letters](home.md#2-player-to-player-letters)).

## Player account deletion

Under the [single-character design](player-and-character.md#29-character-creation-and-joining-news),
manual deletion and enabled expiry remove the login identity and free its
registration place (`party2/delete.cgi:48–58`, `login.cgi:190–223,246`).
Until [lifecycle cutover](https://github.com/witchcraze/party2re/issues/3737),
separate character deletion and the character-only expiry policy below remain in effect.

One SQL transaction first locks the player row (Rank 1, as a ban does, so the two
serialize), then deletes every owned character under the
[character boundary](#character-deletion) (one lock pass across all of them) and
finally the player row with its notifications and API tokens. The character Rank 0
rows follow the player lock; their other lockers never wait on a player row.

Interactive sessions live in Valkey, outside that transaction, and are invalidated
only after commit. If that invalidation fails, a leftover session no longer
resolves to a player, so it cannot authenticate.

## Inactivity retention

Legacy deletes expired users as a side effect of a login that refreshes the player
list (`party2/login.cgi:112–119,190–223`), with no administrator or ban exemption.
`config.cgi_origin:55` gives 365 days as a reference default only; the active legacy
configuration is unavailable.

The approved policy ([#1103](https://github.com/witchcraze/party2re/issues/1103))
keeps the legacy conditions and departs from legacy as follows:

- Expiry deletes one character through [character deletion](#character-deletion), not
  its account. The player, credentials and siblings stay even when the last character
  expires, so expiry frees no registration slot.
- A daily scheduled run replaces the login trigger.
- Deletion is off unless the operator enables it and states a
  [retention period](../development/environment-variables.md#optional-variables); 365
  is never assumed.
- While any character still has its rollout baseline, nothing is deleted until both the
  retention and the beginner period have passed since that baseline.
- A character without a valid save clock is kept and reported as an error.

A future retention change requires an explicit decision and a migration/disable plan
([policy backlog](https://github.com/witchcraze/party2re/issues/1799)).

### Gameplay save clock

The legacy clock `ltime` records game saves, not logins. `party.cgi:29` saves after
every rendered page, with or without a command, so a `$mes` rejection still saves,
while `&error` exits without saving unless its caller saved first. #1103 maps it to
individual characters:

- An owned Gateway command is the counterpart of a `party.cgi` request: it records
  one save for its actor once its outcome is known. GET observation, requests refused
  before the game rules run, unknown outcomes, account login, incoming transfers and
  background settlement record nothing.
- Administrator unstuck records nothing, although legacy `admin.cgi:121–131` saves the
  target: another person's action is not owner activity.
- A character that existed at rollout starts from a recorded baseline. The baseline
  counts for retention but is never shown as an actual save and never publishes
  [presence](player-and-character.md#212-public-presence-and-login-message).
