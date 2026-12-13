# Player and Character Specification

## 1. Domain Overview

A Player is the account (authentication, sessions); a Character is the in-game persona. Every Character belongs to exactly one Player for its whole life, and only the owning Player's session may read or mutate it. Player, character and API shapes are owned by the code, migrations and [OpenAPI](../api/openapi.json).

## 2. Invariants and Rules

### 2.5 Fatigue

Fatigue has no bounds, as in legacy additions (`lib/_battle.cgi:1211–1213`, `lib/quest.cgi:1073`, `lib/_casino.cgi:217`, `lib/vs_king.cgi:88`) and subtraction (`lib/god.cgi:57`): it can exceed 100%, and a refresh wish can push it below 0%, buffering later fatigue.

### 2.6 Ban and Registration Boundary

Account BAN does not prevent a different account from registering at the same IP. [Optional IP registration denial](admin.md#33-optional-ip-registration-denial-planned), including independent release and explicit BAN-time selection, is adopted but deferred; `last_ip` alone is not a registration prohibition.

### 2.7 Request Throttling and Reload Sleep Penalty Reconciliation (Approved Departure)

**Decision (#1106):** legacy reload strikes (`lib/system.cgi:148–156`), which put the character to sleep for 1 hour to 7 days at the next login (`login.cgi:37–104`), are superseded by HTTP rate limiting (429 with retry headers) and administrative soft bans. Request frequency belongs to the transport layer and never mutates character timers: game sleep is reserved for home sleep and rescue penalties, and a multi-hour gameplay lock on parallel SPA or agent requests would be a severe false positive. Limiter infrastructure failures never impose gameplay sleep either.

### 2.8 Registration Population Limit & Capacity Reconciliation (#1105)

Registration reserves a place atomically. Bans and [account deletion](player-deletion.md#player-account-deletion) free it
([#1105](https://github.com/witchcraze/party2re/issues/1105)). The limit applies
only at registration, independently of online presence.

### 2.9 Character Creation and Joining News

One registration creates the account and its only character under the same
name (`new_entry.cgi:130–131,155–206`). The first save, depot, birth memory,
[joining news](notifications.md#character-joining-news) and referral commit together.
Development databases require an explicit rebuild from empty. Existing accounts
are not migrated.

Registration accepts Japanese and symbols in passwords, with a minimum of 15
Unicode code points and a bcrypt limit of 72 UTF-8 bytes. The eight-character
name limit prevents reuse of the login name as the password.

Legacy moves the directory on rename (`lib/name_change.cgi:120–141`).
[Login-name synchronization](https://github.com/witchcraze/party2re/issues/3736) remains open.

### 2.10 Registration Referral Delivery

Registration rewards the referrer once (`new_entry.cgi:33–39,66–70,214–217`).
Delivery can exceed [Depot capacity](depot.md#capacity-formula)
(`lib/system.cgi:818–835`).

### 2.11 Character Name Uniqueness

Registration and Naming Hall use exact names after legacy input filtering and
NFC normalization. As with the legacy directory (`new_entry.cgi:130–131`),
`Hero`, `hero` and `Héro` are distinct.

### 2.12 Public Presence and Login Message

The decision in [#1104](https://github.com/witchcraze/party2re/issues/1104)
preserves **sampled presence**, independently of account authentication and the
[continuous retention clock](player-deletion.md#inactivity-retention).
Presence and its message belong to a Character, identified by stable character
ID. Multiple sessions and tokens count once. Presence measures recent recorded
activity, independently of a live connection or a claim that the character can currently act.

**Login form.** At or above the [server-published threshold](https://github.com/witchcraze/party2re/issues/3732)
the browser replaces the form with a restriction notice (`index.cgi:30–44`,
reference default 999 in `config.cgi_origin:49`). This is independent of
registration capacity. As in `login.cgi`, authentication has no online-count gate.

**Legacy evidence.** `login.cgi:20,25–30,106–109,126–138` validates a 60-character
message, saves it on the character and prepends a public snapshot on game entry.
`lib/system.cgi:29–46` appends another snapshot only when strictly more than
`login_time * 60` seconds have passed since the previous sampled save; intervening
saves refresh `ltime`, not this sampling clock. `get_login_member` (`1387–1417`)
discards expired records and later duplicates, rewriting the log with only the
first remaining record per name. `index.cgi:17–25` displays that list and count.
The adopted window is **900 seconds**, using `config.cgi_origin:51–52`'s 15-minute
reference default; the active legacy configuration remains unavailable.

**Recording.** Every [gameplay save](player-deletion.md#gameplay-save-clock) advances
the sampled clock as legacy does: equality does not refresh it. Game entry is such a save
(`login.cgi` calls `write_user` first), so it samples when the clock is due; its separate
entry snapshot never resets a running clock. Session and PAT play are the same. Decisions:

- One entry and one sample per character replace the append-only log; a valid entry is
  preferred, matching legacy prepend versus append order. As in legacy, a list read
  discards a newer sample hidden by a valid entry for good, while the sampled clock
  stays, so the character can drop off the list until its next sample is due.
- Logout or token expiry does not remove a snapshot, and sleeping or dead characters
  stay eligible. Banned accounts leave at once; unban alone records no activity. A
  rollout baseline is not activity.
- [Home Sleep](home.md#5-resting--sleeping-sleepcgi-homecgi) consumes this count.

**Message and safety.** The explicitly approved departure in #1104 permits spaces and
the punctuation legacy forbids and keeps safe combining marks, so the message is stored
verbatim; unsafe input (line breaks, controls, invisible formatting, bidi overrides,
excessive combining marks) is rejected rather than stripped. Besides entry, Home item 058
sets the message without publishing a snapshot
([Home dispatch](home.md#legacy-dispatch-and-consumption-contract)).

Stored public text and image URLs are rechecked on output, and malformed data fails the
whole observation instead of leaking partial content; only an avatar outside the
[profile avatar contract](#216-profile-avatar--image-departures) is published as an empty
icon instead. HTML, script, attribute and URL contexts each need their own encoder in the
client: one universal escaping function is not a security boundary.

**Persistence.** The sampled clock lives with the save clock (`character_activity`), which
also owns the snapshots. The save runs last in a command's transaction, after locks that
rank later than `characters`, so nothing it writes may lock or reference that row.

---

### 2.13 External Character and Home Cards

Public share pages replace legacy `document.write` snippets ([#1108](https://github.com/witchcraze/party2re/issues/1108)):
the character card is served, and the Home card is [#1820](https://github.com/witchcraze/party2re/issues/1820).
The [delivery contract](../architecture/client-agent-api.md#external-share-and-embed-boundary) owns transport.

Both cards show the current saved login message (empty uses the game title), an online
indicator and, when offline, the last [gameplay save](player-deletion.md#gameplay-save-clock),
or "unknown" when none is recorded; account login and profile edits are not substitutes.
Online is `now < sampled_save_at + 900s`, unlike the inclusive §2.12 list, and ignores list
snapshots and pruning. Wallet gold, experience and Home visitors are intentionally public;
Player IDs, usernames, network data, credentials, biography, letters, inventory, bank
balance and timers are not.

The Home card adds owner ID/name, safe background and the first **at most three local
members** in roster order, residents and visiting characters alike, with display name,
validated color and safe icon. Visitors come from the Home place's
[member list](../architecture/place-log.md#members), never from card requests.
`my2.cgi:27–51` picks one taught phrase uniformly, independently of a speaker or of any
member remaining, so `TalkToCompanion`'s gates do not apply. With no taught phrase, omit it.

### 2.14 Trajectory (軌跡)

Legacy `player.cgi` publicly shows a character's milestone log (`write_memory`) and four completion rates. `GET /characters/{id}/trajectory` serves both without a session.

- **Decision:** an entry stores a kind, the legacy line as plain text without HTML, and the character's name, guild, colour, level, job, gender and SP at write time. Clients style an entry by its kind.
- **Decision:** an entry is written in the transaction of the action it records, so a failed write fails the action. Legacy file writes had no such tie.
- **Decision:** entries older than the newest 999 (`$max_log`) are kept but not shown.
- **Decision:** unlike `GET /characters/{id}/profile`, the trajectory exposes past level, job and gender, as legacy does.
- **Pitfall:** legacy captures the entry's header where `write_memory` is called, not after the action completes. A job change or mastery therefore shows the departing job and its level, and leaving or disbanding a guild still shows the guild. Recall and manual restoration instead capture the resulting job and SP (`job_change.cgi:422–431,503–512,535–543`).
- **Pitfall:** guild renaming (`＠かいめい`) and its entry are commented out of the dispatch table (`join_guild.cgi:55,63`), so no rename entry exists.

### 2.15 Player Inspection (しらべる)

`しらべる` on a player is the common `system.cgi` `shiraberu`, available in every place, and is the scene-independent `player_inspect` command. An omitted or nonexistent target shows the actor's own status (`system.cgi:385`); the actor's self-only facts (money, coins, medals, next-level experience) are already in its context.

- **Finding:** legacy never shows another player's money, so the "落札金" that the Auction venue words say can be checked cannot be.
- **Decision:** legacy prints armor only `if $p{wea}` (`system.cgi:373,402`), a copy of the weapon condition; armor is shown whenever equipped.

### 2.16 Profile, Avatar & Image Departures

- **Avatar URL (`lib/custom_image.cgi:65–70`):** Empty or `https://i.imgur.com/<5–10 ASCII alphanumerics>.gif`; other external services are deferred to [#1923](https://github.com/witchcraze/party2re/issues/1923). Known gap: the God new-world wish still writes `chr/052.gif` here although legacy changes `$m{icon}`, not `$m{avatar}` ([#1924](https://github.com/witchcraze/party2re/issues/1924)).
- **Aura Effect (`lib/custom_image.cgi:71`):** Approved departure — Go validates `0`–`8`, whereas legacy stores the submitted `effect1` value unchecked.
- **Pre-unlock avatar retention (`lib/custom_image.cgi:54,68–70`):** Approved departure — before the avatar unlock, own-Home `いめーじ` keeps an already-stored avatar instead of overwriting `$m{avatar}` with empty.
- **Public bio entries (`lib/profile.cgi:58–78`):** Non-obvious finding — editable `job` and `sex` profile entries are player-written text, not the character's actual job or gender.
