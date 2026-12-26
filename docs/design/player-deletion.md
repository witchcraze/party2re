# Player and Character Deletion

## Player account deletion

[Manual deletion](../api/paths/player.json) and enabled expiry remove the login
identity and its sole character together, freeing the registration place
(`party2/delete.cgi:48–58`, `login.cgi:190–223,246`). Guild succession or dissolution
and its news share the [transaction](../architecture/cross-domain-primitives.md#lock-acquisition-and-ambient-transactions).
Other players keep their [letter copies](home.md#2-player-to-player-letters).

Deletion locks the player before shared market rows to serialize with bans.
This exception is safe only while market holders never wait on a player lock.
Sessions and the character's Valkey state are cleared after commit so rollback
preserves them. A surviving session cannot authenticate without its player.

## Inactivity retention

Legacy deletes expired users as a side effect of a login that refreshes the player
list (`party2/login.cgi:112–119,190–223`), with no administrator or ban exemption.
`config.cgi_origin:55` gives 365 days as a reference default only; the active legacy
configuration is unavailable.

The [approved policy](https://github.com/witchcraze/party2re/issues/1103) keeps
the legacy conditions with these safeguards.

- A daily run replaces the login trigger and requires [explicit opt-in and a retention period](../development/environment-variables.md#optional-variables).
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
