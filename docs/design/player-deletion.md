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

One SQL transaction first locks the player row (Rank 1, as a ban does, so the two
serialize), then deletes every owned character under the
[character boundary](#character-deletion) (one lock pass across all of them) and
finally the player row with its notifications and API tokens. The character Rank 0
rows follow the player lock; their other lockers never wait on a player row.

Interactive sessions live in Valkey, outside that transaction, and are invalidated
only after commit. If that invalidation fails, a leftover session no longer
resolves to a player, so it cannot authenticate.

## Inactivity retention

Automatic deletion is not implemented ([#1798](https://github.com/witchcraze/party2re/issues/1798));
only the save clock it depends on is.

### Legacy evidence

`party2/login.cgi:112–119,190–223` checks expired users during a login-triggered
player-list refresh (at least one day since the list file changed). A user is
deleted when either strict condition holds, with no administrator or ban exemption:

- `now > last_save + auto_delete_day * 86400`;
- `job_lv <= 0 && lv <= 2 && now > last_save + 7 * 86400`.

`config.cgi_origin:55` gives **365 days as a reference default only**; the active
legacy configuration is unavailable.

`last_save` is `ltime`, which every `write_user` sets (`lib/system.cgi:45`). It is a
game save clock, not a login clock: `party.cgi:29` saves after every rendered page,
with or without a command. A `$mes` rejection therefore still saves, while `&error`
exits without saving unless its caller saved first.

### Gameplay save clock

The decision in [#1103](https://github.com/witchcraze/party2re/issues/1103) maps
the legacy clock to individual characters:

- An owned Gateway command is the counterpart of a `party.cgi` request: it records
  one save for its actor once its outcome is known. GET observation, requests refused
  before the game rules run, unknown outcomes, account login, incoming transfers and
  background settlement record nothing.
- Administrator unstuck records nothing, although legacy `admin.cgi:121–131` saves the
  target: another person's action is not owner activity.
- A character that existed at rollout starts from a recorded baseline. The baseline
  counts for retention but is never shown as an actual save and never publishes
  [presence](player-and-character.md#212-public-presence-and-login-message).

### Adopted expiry policy

- Delete only the expired character and its owned resources through
  [character deletion](#character-deletion). Preserve its Player, credentials and
  sibling characters, including when the last character expires. Registration
  capacity remains account based; character expiry does not free an account slot.
- The beginner predicate is `Character.JobLevel <= 0 && Character.Level <= 2`;
  `JobLevel` counts completed job changes, not the current job's skill level.
  The general and beginner predicates are ORed, so a general period shorter than
  seven days can expire a beginner earlier. Ban/unban does not reset activity.
- `PARTY2_INACTIVITY_DELETE_ENABLED` defaults to `false`. Enabling requires an
  explicitly supplied positive integer `PARTY2_INACTIVITY_RETENTION_DAYS`; missing,
  malformed, nonpositive or duration-overflowing values reject enabled configuration.
  Do not silently substitute 365 or interpret zero as immediate deletion. Beginner
  expiry remains seven days.
- Compare UTC instants at persisted precision using elapsed periods of `86400`
  seconds per day. Exactly at either deadline, preserve the character.
- Run once daily at `00:00 Asia/Tokyo` through the existing scheduler, independently
  of login. This is an approved adaptation of the legacy login-triggered scan.
  Disabled mode neither schedules nor executes destructive work, including
  previously queued actions. Retries re-evaluate current eligibility.
- Keep deletion disabled until both grace periods have elapsed since the rollout
  baseline, and until game entry (`login.cgi:108`) has its owned command
  ([#1804](https://github.com/witchcraze/party2re/issues/1804)): until then a visit
  without any command records no save. Missing or invalid activity evidence preserves the character and reports
  an operational error.
- Recheck activity and beginner status in the deletion transaction, coordinated with
  gameplay saves. Shared run evidence needed by surviving participants must remain
  intact.

A future retention change requires an explicit decision and a migration/disable plan
([policy backlog](https://github.com/witchcraze/party2re/issues/1799)).
