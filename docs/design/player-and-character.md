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

**Decision (#1105):** the limit applies to Player accounts at registration only; character creation neither consumes nor checks it. `PARTY2_MAX_PLAYERS` defaults to the legacy 999, and 0 or negative disables the limit. Only non-banned accounts count, so, unlike legacy exile, whose decrement is commented out (`lib/exile.cgi:177`), banned accounts free their slot; account deletion frees it too. At the limit, registration is rejected with the legacy message, atomically under concurrent registrations.

### 2.9 Character Creation and Joining News

**Adopted target ([#3734](https://github.com/witchcraze/party2re/issues/3734)).**
One registration creates one playable character with the login name. Legacy
creates the named directory (`new_entry.cgi:130–131,155–206`), loads it on login
(`login.cgi:36`, `lib/system.cgi:132–146`) and moves it on rename
(`lib/name_change.cgi:120–141`). A successful rename therefore changes the next
login name, while internal IDs remain stable. Include the account, birth memory,
[joining news](notifications.md#character-joining-news) and referral in one commit.

Go still allows [separate creation](https://github.com/witchcraze/party2re/issues/3735)
and [independent names](https://github.com/witchcraze/party2re/issues/3736).
At cutover existing development databases require an explicit rebuild from
empty. Never choose a sibling, merge credentials or reset data automatically.
See [deletion and expiry](player-deletion.md#player-account-deletion).

### 2.10 Registration Referral Delivery

Registration rewards the referrer once (`new_entry.cgi:33–39,66–70,214–217`).
Until the cutover, [#1102](https://github.com/witchcraze/party2re/issues/1102)
applies per character, including same-account referrals. Delivery remains
unconditional even at [Depot capacity](depot.md#capacity-formula)
(`lib/system.cgi:818–835`).

### 2.11 Character Name Uniqueness

Creation and Naming Hall rename contend for one exact stored name, as legacy's
registration directory derives from the exact name bytes
(`new_entry.cgi:130–131`): `Hero`, `hero` and `Héro` are distinct. NFC
normalization of new input is the reconstruction's addition; names stored before
it are kept as they are.

### 2.12 Public Presence and Login Message

The decision in [#1104](https://github.com/witchcraze/party2re/issues/1104)
preserves **sampled presence**, independently of account authentication and the
[continuous retention clock](player-deletion.md#inactivity-retention).
Presence and its message belong to a Character, identified by stable character
ID. Multiple sessions/PATs for one character count once; different characters of
one Player count separately. This is recent recorded game activity, not a live
connection or a claim that the character can currently act.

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
the sampled clock as legacy does: equality does not refresh it, and game entry publishes
its own snapshot without resetting it. Session and PAT play are the same. Decisions:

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

### 2.13 External Character and Home Cards (Adopted, Not Implemented)

The decision in [#1108](https://github.com/witchcraze/party2re/issues/1108)
retains both external cards, including wallet/experience, last game update and
Home visitors. Public share pages with social-preview metadata replace legacy
`document.write`; the same cards remain embeddable in blogs through iframes.
The [delivery contract](../architecture/client-agent-api.md#external-share-and-embed-boundary)
owns transport and rendering. Existing public profile GET behavior is unchanged.

| Card | Public facts |
| --- | --- |
| Character | Character ID/name, gender, level, job ID/name, safe icon, equipped weapon/armor/carried item catalog names, base attack/defense/agility, SP, maximum HP/MP, experience and wallet gold. Equipment bonuses are not added to the base stats. |
| Home | Owner ID/name, safe background, and the first **at most three local members** in the Home roster's order: resident NPCs/pets and visiting characters, with display name, validated color and safe icon. This is not the pet-only list or the global online list. |
| Both | Current saved login message (empty uses the game title), online indicator, and last successful game-save date/time when offline. No profile comment substitution. |

Legacy `my.cgi:14–65` and `my2.cgi:14–61` dispatch directly to `run`, with no
action table; `player.cgi:41–50` supplies both snippets and a referral link.
`my.cgi:28–51` reads raw character stats, separately from equipment names.
`my2.cgi:27–51` chooses one taught phrase uniformly, independently of a speaker
or whether any member remains, and reads the first three stored local members
without renewing/pruning their presence. With no taught phrase, omit the phrase;
do not fabricate a greeting or require a pet. Visitors come from the Home place's
[member list](../architecture/place-log.md#members), never from card requests; the
pet-only adapter is insufficient. Existing `TalkToCompanion` has different speaker/pet gates.

Cards deliberately retain a different online test from the §2.12 list:
`now < sampled_save_at + 900s`; equality is offline, and a forced entry snapshot
alone does not extend this clock. Read the clock even if list pruning removed
its snapshot; no sample means offline. Message and card facts are current saved
values, not the chosen list snapshot. Offline last-update presentation uses the
successful gameplay-save clock (legacy `ldate`, `system.cgi:29–46`), not account
login, profile edits or the sampled clock. Do not disclose any other activity
timestamps or invent historical dates during rollout; show an unavailable date
when no actual save is known. The 900-second reference window is shared with §2.12; account/session validity is never an online signal.

Character and Home delivery remain separate work in [#1819](https://github.com/witchcraze/party2re/issues/1819)
and [#1820](https://github.com/witchcraze/party2re/issues/1820).

These are intentionally public gameplay facts, including visitors and wallet
gold, not permission to serialize Character/Profile/Home aggregates. Exclude
Player IDs/usernames, IP/host, tokens, credentials, private biography, letters,
notices, inventory contents, bank balances and timers. Apply §2.12's shared text
and image-output safety without changing existing message input policy.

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
