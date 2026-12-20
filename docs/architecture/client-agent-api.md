# Client and agent API

## Browser contract

The browser and agents use the same Gateway. The server embeds the static TypeScript
client from [`web/`](../../web/package.json) and serves it same-origin at `/`. Its types
and HTTP bindings are generated from [OpenAPI](../api/openapi.json) at build time, never
copied. Use Japanese and English dictionaries for controls,
error codes and known IDs; the [type check](../../web/src/play.ts) requires an English label
for every command and dictionary labels for every input and word-valued choice. Start with the browser locale and allow switching.
Keep player text verbatim and fall back to source labels for untranslated content.

The [single-character design](../design/player-and-character.md#29-character-creation-and-joining-news)
keeps one login form with an optional message. One submission authenticates,
resolves the caller's character and explicitly enters play. The session token
and a newly issued personal access token stay in page memory, never in storage
or URLs: reloading signs out, and ending play drops the revealed token. Follow the
[presence policy](../design/player-and-character.md#212-public-presence-and-login-message)
for the public list, login notice and safe text and image rendering.

Owned context drives the status header, scene, log and controls. The browser
offers only the context's commands, builds their inputs from `params_schema`,
sends `params_template` unchanged and adds no availability rules of its own. Beyond the
offered commands it sends only `scene_page` offsets: the previous page's and the Replay player's.
Each submission mints its own `command_id`; the browser never resends one, so
an unknown outcome is only read by GET and a run's version check rejects a
repeat. It follows the
[outcome table](#outcome-responses), reads by GET when the action wait or
[unfinished work](#invariants) comes due or at the original's optional refresh
interval, and never wakes a character automatically.

Account controls follow the original's pages. Logout stands beside the scene's commands,
asleep (`lib/sleep.cgi`) or waiting included, and is absent in battle and Casino rooms, which
replace the basic commands for members and spectators (`set_action` in `lib/system.cgi`,
`lib/_skill.cgi` and `lib/_casino.cgi`). The browser offers no account deletion, because no
page of the original links to `delete.cgi`.

**Decision (2026-12-18, [#4030](https://github.com/witchcraze/party2re/issues/4030)):
every command input declares its source** in `x-source`, unless its schema already limits
it to fixed values: `template` (only `params_template` gives it), `player` (the player's
own words and amounts), or published lists. A list names its path in the context (`*` is
every child), the row field sent as `value` (a row without one is the value) and the
fields that name and price it. `player` beside lists makes their rows samples. The server lists only
eligible rows, so a client filters nothing. An object input has one entry per listed row, keyed by
`value` and starting from the row's `current` field; any other input starts from the value at its
`x-current` path. Three checks guarantee that every feature is
usable:

- A test over the schemas alone rejects an input without a source, an input the browser
  cannot render, and a declared list missing from a scene that offers the command. It needs
  no game state, so a command offered only under rare conditions is checked like any other.
- The browser type check requires a view, or an explicit "controls only", for every scene
  OpenAPI names.
- One browser run against a real server is to cover the wiring that mocked browser tests
  assume ([#4052](https://github.com/witchcraze/party2re/issues/4052)).

Rejected: real-server runs for every feature need fixtures for every condition and still
miss what nobody thought to open; choices resolved by the server per request need code per
command and can only be checked at run time.

---

## 1. Query Pillar: `GET /api/v1/characters/{id}/context`

The authenticated discovery endpoint verifies character ownership via the standard HTTP wrapper, calls the uncached `playercontext.Service.Query`, and enriches its facts with profile avatar, job catalog presentation and the status header. Its `PlayerContextResponse` DTO and reusable schema in [OpenAPI](../api/openapi.json) are also the required context contract for the command Gateway.

### Invariants

- **Entry eligibility**: catalog gating is action-specific. HP=0 excludes combat entries, but permits legacy noncombat town actions. Free prayer, crystal-funded sealing, and coin games do not require wallet gold. Exact prices, amounts, alternative currencies, items, and game state remain validated by the execution service.
- **Unfinished work**: Pending/Processing entries remain visible and block applicable actions after ExecuteAt. `is_ready` denotes deadline arrival, never successful settlement. Refresh context with bounded retry delays for overdue work; do not infer completed mutations from a countdown.
- **Sleep recovery**: active sleep exposes rescue; expired sleep with recovery pending exposes wake and rescue. The sleep observation remains until explicit wake recovery clears it, with `is_ready: true` and zero remaining seconds.
- **Failure boundary**: session and ownership errors return 401/403 (missing characters return 404). Query, profile and carried-hand read errors return 500 without partial context. An unconfigured query service or selected-scene adapter returns 501 after authentication. Query rechecks the owned viewer before selection or facility reads; enrichment checks profile ownership again.
- **Read consistency**: authorization, query facts and enrichment reads are not a cross-store transaction. No observation/result cache is introduced; command execution must revalidate current state. Character facts come from the query snapshot, not the separate profile view's character projection.

### Public presence and message boundary

`GET /api/v1/presence` is anonymous. Its only write discards records the observation hides permanently. `presence_enter` and `presence_refresh` are owned commands. Passive reads never renew activity.

`player_inspect` uses a viewer-independent read port for permitted character facts, including coarse whereabouts ([Player inspection design](../design/player-and-character.md#215-player-inspection-しらべる)).

### External share and embed boundary

`GET /share/characters/{id}` and `GET /share/homes/{id}` serve anonymous, server-rendered HTML for direct sharing and blog iframes ([public facts](../design/player-and-character.md#213-external-character-and-home-cards)). Only these script-free, sandboxed pages may be framed by other sites. Canonical and preview URLs come from [`PARTY2_PUBLIC_BASE_URL`](../development/environment-variables.md#optional-variables), never from the request. Missing, deleted and banned identities share one 404 page, and a failed required read returns a non-personal error page instead of a partial card. Pages are `no-store`, but social platforms cache previews, so removal does not revoke them immediately; metadata therefore excludes presence, message and time.

### Approved navigation and progressive observation contract

Navigation derives choices from the current facility, selected subject, and actual activity.

- **Two client operations**: GET observes the current interaction without a view selector; POST changes location/selection or executes a feature operation using explicit IDs (`params_template` supplies previously selected constants, and a submitted value differing from the observed selection is rejected instead of redirected).
- **Read-only GET guarantee**: GET and post-command refresh share the HTTP selected-scene composer and never advance pages, navigate, renew selection, invoke NPC talk/inspect, acknowledge notices, claim deliveries, or mutate gameplay. They never expire rooms or clean lobby indexes either; the owners' sweeps do, so a failed cleanup never affects an observation. Narrow owner-defined lifecycle effects (projection population, lottery current-round provisioning) must be documented and tested individually with errors propagated; they are not gameplay settlement.
- **Valkey selection storage**: `playercontext` owns ordinary facility/subject/page selection behind a small repository contract using the existing Valkey deployment ([keyspace](valkey-keyspace.md#current-key-inventory)). It stores one bounded character-scoped record with a 7-day TTL renewed only on successful navigation/selection writes (no background refresher, no SQL navigation table, history stack, or global revision). Missing/expired selection defaults to `town`; selection loss does not terminate an activity, and concurrent navigation is last-write-wins across clients of one character.
- **Activity authority**: sleep, unfinished scheduling, and Party/PvP/GvG/Casino/run-host activity remain authoritative in their owning services/stores and override ordinary selection before any facility read (via public read adapters, never historical records or direct private store reads). `scene.location_id` identifies the observed interaction, not an invented character location.
- **Activities and conflicts**: `scene.kind:activity` carries `data.activities`; `activity_conflict` retains contradictory exclusive facts and only verified leave/recovery choices without picking an arbitrary winner. Sleep blocks ordinary play and leave until wake. A single `idle_due` run keeps `scene.location_id: sleep`, permits `run_recover` and allows wake once sleep expires. A `recovery_pending` run conflicts with sleep and blocks wake. An explicitly linked live Party roster and one run-host run are one activity, with the run selecting the scene; multiple runs still conflict. An enrolled follower observes `role:member`, which never authorizes executing the controlling actor's commands.
- **Continuation eligibility**: comes from actual membership, role, and phase rather than entry gates. `support.actions.mode` marks continuation/recovery controls with `entry_eligible:false`; only eligible controls are listed, and `connected` distinguishes implemented execution (unconnected IDs have strict schemas and return 501).
- **Unavailable selections**: a disappeared or disallowed saved selection produces `selection_unavailable` without a facility/subject read or guessed fallback, exposing only safe back/reselect choices.

Legacy `party2/party.cgi:14–30` and `lib/system.cgi:9–24,267–318,418–435` establish this interaction model. Valkey selection is deliberately ephemeral, and legacy movement/presence side effects (`system.cgi:964–985`) require their own facility reconciliation rather than coupling to selector writes.

#### Selection commands and typed discovery

Shared navigation commands (`scene_enter`, `scene_home`, `scene_select`, `scene_page`, `scene_back`) and their schemas live in [OpenAPI](../api/openapi.json). Navigation commands have no price, fatigue, cooldown, or implicit feature mutation (aside from explicit entry delivery noted below, and clearing a recorded god visit upon leaving [God](../design/god.md#visit)).

- **Hierarchy and visibility**: `ParentOnly` destinations are omitted from `scene_enter` schemas and entered only via `npc_inspect`'s `offered_action` ([NPC interaction](place-log.md#npc-interaction)). `InheritsSubject` scenes keep their parent's subject on entry and back without their own subject selection. Entering `home` observes the actor; `scene_home` resolves an `owner_name` from any non-confined scene to visit that character's Home while keeping the actor/viewer unchanged (falling back to the actor's own Home when the name is unknown or their own); owner-only Home sub-scenes require entry from one's own Home ([Home](../design/home.md#observation-visibility-and-navigation), [Shops](../design/shops.md), [Store](../design/store.md#town-scenes-and-commands)).
- **Subject and target safety**: the authenticated path character is always actor and viewer; public DTOs whitelist fields rather than serializing raw aggregates, and feature owners validate subjects via public read contracts.
- **Paging**: each pageable scene exposes one primary collection with an ID tie-breaker without promising cross-page snapshots, reserving quoted entries, repeating large inline image blobs, or loading every facility into one observation.
- **Error boundaries**: invalid selection inputs return 400; unknown targets return 404; qualification/access failures return `403 SCENE_ACCESS_DENIED` (or feature-mapped 403/404) without writing navigation; required storage/subject/enrichment failures return 500 without partial observation (never disguised as an expired/default selection); unconfigured adapters return 501.
- **Composer and templates**: offered actions copy their OpenAPI `params_schema` with selected constants and explicit `params_template` (e.g., Home controls carry `target_home_id`, never inferring owner-private fields). Without a configured navigation store, entry discovery remains usable.

#### Entry and continuation

Availability (`playercontext.Query`) serves both discovery and execution: a location-bound command is eligible only in the scene/selection state registering it. Selected stores admit owner commands to the owner and visitor commands to everyone else. Selection-fixed inputs are offered as schema constants, and a mismatch is rejected. Discovery may hide an eligible command whose observed facts would cause service rejection (e.g., no next page), without granting authorization; the owning service remains authoritative.

Entry (`scene_enter`) carries a feature-owned effect only where legacy requires it: [Alchemy delivery](../design/alchemy.md#delivery-on-entry) and own [Adventure record unlocks](../design/adventure.md#records). A confined scene is entered only by its verified feature command (`run_spectate` checking permission/password without renewing room lifetime; sealing rooms stay watchable with 0 players) and left only via `scene_back` while its subject remains available.

Legacy dispatches by room library (`quest.cgi:189–199,1047–1075`, `vs_dungeon.cgi:33–48`, `vs_challenge.cgi:24–30`, `_casino.cgi:10–32`). The Gateway dispatches by the actor's standing in the room:

- **Waiting-lobby member**: the lobby's own commands. Legacy has no readiness check or disband (`_battle.cgi:1184–1222,1330–1346`), and only the leader starts the first round.
- **Enrolled run member**: [run commands](#normal-run-commands-and-recovery) in every mode. Any member, fallen included, may start a later PvP or GvG round (`vs_player.cgi:32–41`, `vs_guild.cgi:31–38`).
- **Spectator**: talk, screenshots and leaving only.

`きっく` requires a target, since observation already shows the member list that legacy returns without one.

#### Route retirement and deliberate exceptions

An operation stays outside the owned-character Gateway only when it must not depend on the character's scene, sleep and action wait, which the Gateway enforces: registration, login and the owned-character lookup run before a character is known; logout, account deletion (the original's separate `delete.cgi`) and [API token](interfaces.md#personal-access-tokens-and-dual-authentication) revocation end access; system and admin routes and approved anonymous projections serve no acting character. Anything else the original offers in the game is a Gateway command, even when it changes the account, such as the Naming Hall's `password_change`. Logout keeps `＠ろぐあうと`'s departure from the place's member list (`lib/system.cgi:944–946`) without its gates, because ending a session never waits for gameplay. The public guild list is one such projection. Guild medal displays are read through the authenticated Gateway. [OpenAPI](../api/openapi.json) owns the route inventory.

---

## 2. Command Pillar: `POST /api/v1/characters/{id}/actions`

Service adapters preserve existing game rules and persistence while HTTP owns parameter decoding and response composition.

### Input and execution boundary

- **Actor & decoding**: the authenticated path character is actor (ownership verified via `withAuthenticatedCharacter`, request context propagated to every call). Actor override fields (`character_id`, `player_id`) inside `params` are rejected (`target_*` IDs remain valid). JSON decoding uses strict RFC 7493 semantics (`encoding/json/v2`); malformed outer bodies return 400. [OpenAPI](../api/openapi.json) owns command inputs, results and status codes.
- **Preflight & sleep**: Gateway rechecks [action wait](place-log.md#action-wait), [entry eligibility](#entry-and-continuation) and Sleep/CanWake (`rescue_request` bypasses ordinary entry and Sleep/CanWake gates without guaranteeing sleep removal; early Wake reaches the service for its known rejection without restoring vitality; expired sleep stays blocked until explicit Wake; awake Wake is entry-ineligible).
- **Service boundary**: adapters call domain services directly and reuse HTTP result composition (never invoking REST handlers via internal HTTP or duplicating business rules). Services remain authoritative for prices, currencies, items, and state; callers send explicit observed IDs and targets.

### Normal-run commands and recovery

The `run_*` commands and run activities route to the owning [run host](transient-run-state.md#run-host-durable-command-boundary-1325).

- Resend the exact original input to recover an owned, committed run start, `sealing_join` or `run_*` receipt within its [retention window](transient-run-state.md#individual-settlement-and-recovery). The Gateway checks for that receipt before current-context preflight, including during an action wait or after personal exit. It returns the original result with the usual context refresh and leaves any wait intact. Lobby starts still finish the [original lobby's handoff](transient-run-state.md#authority-and-ownership). Cleanup receipts still require [pending penalty projection](transient-run-state.md#individual-settlement-and-recovery) to finish. A fresh `run_recover` request can also resume pending projection. Changed input under a committed identity returns `RUN_CONFLICT`.
- Mode-specific projections in the `run` observation are shared with enrolled room members; recipient ledgers stay actor-owned. The room log is the scene's `place_log` ([quest rooms](place-log.md#quest-rooms)). Targets identify encounter entities only, and only submittable operations become command inputs.

### Outcome responses

Context refresh is an uncached read after the mutation transaction and uses the same owned observation as GET (rechecking ownership during enrichment). Only explicitly mapped 4xx domain errors count as known rejections.

Every command with a known outcome, rejections included, records the actor's [gameplay save](../design/player-deletion.md#gameplay-save-clock). A save that cannot be recorded is an unexpected execution error.

| Condition | HTTP response | Client behavior |
|---|---|---|
| Command succeeds, refresh succeeds | 200, `success: true`, `result`, `context` | Replace observed context. |
| Command succeeds, refresh fails | 200, `success: true`, original `result`, `context: null`, `context_error` | Re-fetch GET context only; do not resend the command. |
| Known domain/precondition rejection, refresh succeeds | Mapped 4xx, `success: false`, structured `error`, `context` | Show the rejection and recovery candidates. |
| Known domain/precondition rejection, refresh fails | Preserve original 4xx and `error`; `context: null`, `context_error` | Re-fetch GET context only. |
| Unexpected execution error | 500, `success: false`, `error.code: EXECUTION_FAILED`; no context | Treat the mutation outcome as unknown; do not automatically resend. |

`error` and `context_error` use `{ code, message }` (`CONTEXT_REFRESH_FAILED` with a safe public message on refresh error; omitted when refresh succeeds). Lost responses, timeouts, or 500 errors leave outcome unknown; any explicit POST retry must follow the command's receipt contract.
