# Client & Agent API — CQRS & Server-Driven UI Architecture

This document defines the HTTP observation (`GET /api/v1/characters/{id}/context`) and command (`POST /api/v1/characters/{id}/actions`) Gateway contracts, service boundaries, and client recovery behavior. Current clients use the registered routes in [OpenAPI](../api/openapi.json); existing REST routes remain unversioned until their Gateway replacement is implemented and verified against original Party2. Current gaps and remaining coverage live in GitHub Issues.

---

## 1. Query Pillar: `GET /api/v1/characters/{id}/context`

The authenticated discovery endpoint verifies character ownership via the standard HTTP wrapper, calls the uncached `playercontext.Service.Query`, and enriches its facts with profile avatar and job catalog presentation. Its `PlayerContextResponse` DTO and reusable schema in [OpenAPI](../api/openapi.json) are also the required context contract for the command Gateway.

### Invariants

- **Entry eligibility**: catalog gating is action-specific. HP=0 excludes combat entries, but permits legacy noncombat town actions. Free prayer, crystal-funded sealing, and coin games do not require wallet gold. Exact prices, amounts, alternative currencies, items, and game state remain validated by the execution service.
- **Unfinished work**: Pending/Processing entries remain visible and block applicable actions after ExecuteAt. `is_ready` denotes deadline arrival, never successful settlement. Refresh context with bounded retry delays for overdue work; do not infer completed mutations from a countdown.
- **Sleep recovery**: active sleep exposes rescue; expired sleep with recovery pending exposes wake and rescue. The sleep observation remains until explicit wake recovery clears it, with `is_ready: true` and zero remaining seconds.
- **Failure boundary**: session and ownership errors return 401/403 (missing characters return 404). Query errors and propagated profile-service errors return 500 without partial context. An unconfigured query service or selected-scene adapter returns 501 after authentication. Query rechecks the owned viewer before selection or facility reads; enrichment checks profile ownership again.
- **Read consistency**: authorization, query facts, and profile reads are not a cross-store transaction. No observation/result cache is introduced; command execution must revalidate current state. Character facts come from the query snapshot, not the separate profile view's character projection.

### Public presence and message boundary

The planned anonymous `GET /api/v1/presence` returns a count and public character snapshots from one SQL observation transaction; snapshot pruning is its sole write effect. `presence_enter` and `presence_refresh` are owned commands. [Presence design](../design/player-and-character.md#212-public-presence-and-login-message) owns the public facts and recording rules, and [#1804](https://github.com/witchcraze/party2re/issues/1804) owns the remaining HTTP and save-boundary work.

`player_inspect` uses a viewer-independent read port for permitted character facts, including coarse whereabouts ([Player inspection design](../design/player-and-character.md#215-player-inspection-しらべる)).

### External share and embed boundary

The planned `GET /share/characters/{id}` and `GET /share/homes/{id}` serve anonymous, server-rendered HTML for direct sharing and blog iframes. The [external-card decision](../design/player-and-character.md#213-external-character-and-home-cards-adopted-not-implemented) defines the public facts; HTTP owns rendering, URL validation, and social preview metadata using configured absolute HTTPS URLs and an app-owned static preview image. Limit external framing to the script-free share routes, apply anonymous rate limits and `Cache-Control: no-store`, return the same anonymous 404 for missing/deleted/banned identities, and return a non-personal error page on failed required reads (social platforms can retain cached previews after removal).

### Approved navigation and progressive observation contract

Navigation derives choices from the current facility, selected subject, and actual activity; selection storage alone does not authorize REST route deletion.

- **Two client operations**: GET observes the current interaction without a view selector; POST changes location/selection or executes a feature operation using explicit IDs (`params_template` supplies previously selected constants, and a submitted value differing from the observed selection is rejected instead of redirected).
- **Read-only GET guarantee**: GET and post-command refresh share the HTTP selected-scene composer and never advance pages, navigate, renew selection, invoke NPC talk/inspect, acknowledge notices, claim deliveries, or mutate gameplay. Narrow owner-defined lifecycle effects (room expiry/index pruning, projection population, lottery current-round provisioning) must be documented and tested individually with errors propagated; they are not gameplay settlement.
- **Valkey selection storage**: `playercontext` owns ordinary facility/subject/page selection behind a small repository contract using the existing Valkey deployment ([keyspace](valkey-keyspace.md#current-key-inventory)). It stores one bounded character-scoped record with a 7-day TTL renewed only on successful navigation/selection writes (no background refresher, no SQL navigation table, history stack, or global revision). Missing/expired selection defaults to `town`; selection loss does not terminate an activity, and concurrent navigation is last-write-wins across clients of one character.
- **Activity authority**: sleep, unfinished scheduling, and Party/PvP/GvG/Casino/run-host activity remain authoritative in their owning services/stores and override ordinary selection before any facility read (via public read adapters, never historical records or direct private store reads). `scene.location_id` identifies the observed interaction, not an invented character location.
- **Activities and conflicts**: `scene.kind:activity` carries `data.activities`; `activity_conflict` retains all contradictory exclusive facts and only verified leave/recovery choices without picking an arbitrary winner. An explicitly linked live Party roster and one run-host run are one activity, with the run selecting the scene; multiple runs still conflict. An enrolled follower observes `role:member`, which never authorizes executing the controlling actor's commands.
- **Continuation eligibility**: comes from actual membership, role, and phase rather than entry gates; spectators receive leave only. `support.actions.mode` marks continuation/recovery controls with `entry_eligible:false`; only eligible controls are listed, and `connected` distinguishes implemented execution (unconnected IDs have strict schemas and return 501).
- **Unavailable selections**: a disappeared or disallowed saved selection produces `selection_unavailable` without a facility/subject read or guessed fallback, exposing only safe back/reselect choices.

Legacy `party2/party.cgi:14–30` and `lib/system.cgi:9–24,267–318,418–435` establish this interaction model. Valkey selection is deliberately ephemeral, and legacy movement/presence side effects (`system.cgi:964–985`) require their own facility reconciliation rather than coupling to selector writes.

#### Selection commands and typed discovery

Shared navigation commands (`scene_enter`, `scene_select`, `scene_page`, `scene_back`) and their schemas live in [OpenAPI](../api/openapi.json). Navigation commands have no price, fatigue, cooldown, or implicit feature mutation (aside from explicit entry delivery noted below, and clearing a recorded god visit upon leaving [God](../design/god.md#visit)).

- **Hierarchy and visibility**: `ParentOnly` destinations (`blackmarket` from `u_god`, `secretshop` from `shop_item`) are omitted from `scene_enter` schemas and entered only via `npc_inspect`'s `offered_action` ([NPC interaction](place-log.md#npc-interaction)). `InheritsSubject` scenes keep their parent's subject on entry and back without their own subject selection. Entering `home` observes the actor; `scene_select` observes a target Home while keeping the actor/viewer unchanged; owner-only Home sub-scenes require entry from one's own Home ([Home](../design/home.md#observation-visibility-and-navigation), [Shops](../design/shops.md), [Store](../design/store.md#town-scenes-and-commands)).
- **Subject and target safety**: the authenticated path character is always actor and viewer; public DTOs whitelist fields rather than serializing raw aggregates, and feature owners validate subjects via public read contracts.
- **Paging**: each pageable scene exposes one primary collection with an ID tie-breaker (Home inbox/outbox use keyset cursors; others use offsets) without promising cross-page snapshots, reserving quoted entries, repeating large inline image blobs, or loading every facility into one observation.
- **Error boundaries**: invalid selection inputs return 400; unknown targets return 404; qualification/access failures return `403 SCENE_ACCESS_DENIED` (or feature-mapped 403/404) without writing navigation; required storage/subject/enrichment failures return 500 without partial observation (never disguised as an expired/default selection); unconfigured adapters return 501.
- **Composer and templates**: offered actions copy their OpenAPI `params_schema` with selected constants and explicit `params_template` (e.g., Home controls carry `target_home_id`, never inferring owner-private fields). Without a configured navigation store, entry discovery remains usable.

#### Scoped legacy navigation reconciliation

Inspected sources: `party2/party.cgi:14–30`, `lib/system.cgi:9–24,267–318,418–435,964–985`. Facility-specific gameplay retains its owners; open navigation/render scope reconciles as follows:

| Legacy action / dispatch | Replacement or deferred owner |
| --- | --- |
| `いどう` → `idou`, `@places`, `@towns` | Gateway `scene_enter`/`scene_back` for registered destinations in [OpenAPI](../api/openapi.json) (towns `town1`..`town4`, [Store](../design/store.md#town-scenes-and-commands), [Home](../design/home.md#1-town-house-estate)). Remaining facilities belong to #948 and #950. |
| Reload dispatch: sleep before `$m{lib}`, default `park` | Town hub is that park (`交流広場`, `@町娘`). Shared GET/refresh derives activity/recovery before selection; expired sleep requires explicit Wake, and selectors never end activities. |
| `ろぐあうと` → `roguauto` (`system.cgi:944–961`) | `DELETE /sessions` supersedes the old redirect, removes the account's characters from [place member lists](place-log.md#members), and writes no navigation state. |
| `すくしょ` → `sukusho` (`system.cgi:165–196`); `br` separator | `place_screenshot` captures the observed scene; `GET /screenshots` serves the public feed; client rendering belongs to #140. Separator superseded by structured actions. |
| Movement → `leave_member`, reload/log/presence | Deliberately excluded from selector writes; place logs, action wait, and per-place members follow the [place-log contract](place-log.md). |

Home visibility, explicit Wake, and render-time notice acknowledgment departure live in [Home design](../design/home.md#observation-visibility-and-navigation).

#### Entry and continuation

Availability (`playercontext.Query`) serves both discovery and execution: a location-bound command is eligible only in the scene/selection state registering it. Selected stores admit owner commands to the owner and visitor commands to everyone else. Selection-fixed inputs are offered as schema constants and rejected with `409 ACTION_UNAVAILABLE` on mismatch. Discovery may hide an eligible command whose observed facts would cause service rejection (e.g., no next page), without granting authorization; the owning service remains authoritative.

Entry (`scene_enter`) carries a feature-owned effect only where legacy requires it: [Alchemy delivery](../design/alchemy.md#delivery-on-entry) and own [Adventure record unlocks](../design/adventure.md#records). A confined scene is entered only by its verified feature command (`run_spectate` checking permission/password without renewing room lifetime; sealing rooms stay watchable with 0 players) and left only via `scene_back` while its subject remains available.

Legacy activity-dispatch authority (`quest.cgi:189–199,1047–1075`, `vs_dungeon.cgi:33–48`, `vs_challenge.cgi:24–30`, `_casino.cgi:10–32`) reconciles as follows (making no combat, wager, or settlement formula parity claim):

| Legacy dispatch / actions | Current observation or retained execution / owner |
| --- | --- |
| `party.cgi:14–30` | Shared Query derives sleep/work/room/run facts before ordinary selection; explicit Wake/Rescue replaces GET auto-recovery. |
| `quest.cgi` room list, `つくる`, `さんか`, `けんがく` | `quest` binds `party_join`, `sealing_join` while joinable, `run_spectate` for 見学可 rooms in progress, full or sealed (full PvP/GvG waiting rooms: #3558), `pvp_*`/`gvg_*` (`gvg_create` guild-only), and solo/lobby starts (`#948`). |
| `_skill.cgi:155–164`, `vs_monster.cgi:56–58`, `_battle.cgi:1184–1222,1330–1346` | Active Party roster supplies verified membership; no readiness or disband exists; `さそう` is `party_invite` in lobby and `run_invite` at round 0 ([place log](place-log.md#writers)); the leader's `きっく` is `party_kick` in lobby and `run_operation` `kick` at round 0, whose required target replaces legacy's member list. |
| `vs_player.cgi:32–41`, `vs_guild.cgi:31–38`, `_skill.cgi:161–164` | Waiting room exposes `pvp_*`/`gvg_*` and `player_inspect`; `かいし` is `pvp_start`/`gvg_start` (leader-only at start), then `run_operation` `start` including fallen members. |
| `_casino.cgi:10–32,100–111`, `casino_*.cgi` | Room observation masks private state by role/phase; `casino_room_*` handles play/control, `place_say` writes [room log](place-log.md#casino-rooms), `casino_room_invite` writes lobby log, `place_screenshot` handles `すくしょ`. |
| `vs_dungeon.cgi:33–48`, `vs_challenge.cgi:14–46` | Enrolled runs use [run commands](#normal-run-commands-and-recovery) (`run_operation`, `run_chest`, `run_exit`); Challenge title uses enrolled stage and observed round. |
| `_skill.cgi:22–29,78–79,282–317` spectator & combat | Spectator exit is `scene_back`; comment/whisper/screenshot are `place_say`/`place_whisper`/`place_screenshot` (rendering in #140). |
| `sleep.cgi:18–42` | Sleep timers and pending recovery stay explicit; only connected Wake/Rescue recover. |

#### Route retirement and deliberate exceptions

Retain REST routes until their Gateway replacement is verified. System/bootstrap, account and character lifecycle, admin operations, player notifications, and approved anonymous projections stay outside the owned-character Gateway. The public guild list is one such projection. Guild medal displays are read through the authenticated Gateway. Feature migration Issues track remaining work, and [OpenAPI](../api/openapi.json) owns the route inventory.

---

## 2. Command Pillar: `POST /api/v1/characters/{id}/actions`

The command outcome/recovery contract was approved in [#646](https://github.com/witchcraze/party2re/issues/646) on 2026-10-04. Service adapters preserve existing game rules and persistence while HTTP owns parameter decoding and response composition.

### Input and execution boundary

- **Actor & decoding**: the authenticated path character is actor (ownership verified via `withAuthenticatedCharacter`, request context propagated to every call). Actor override fields (`character_id`, `player_id`) inside `params` are rejected (`target_*` IDs remain valid). JSON decoding uses strict RFC 7493 semantics (`encoding/json/v2`); malformed outer bodies return 400. [OpenAPI](../api/openapi.json) owns command inputs and results.
- **Validation & dispatch**: invalid params return `400 INVALID_ACTION_PARAMS`; unknown actions return `404 ACTION_NOT_FOUND`; unconnected commands or unconfigured services return `501 ACTION_NOT_IMPLEMENTED` (all omit context). Successful responses echo `action` for JSON Schema result selection ([#2838](https://github.com/witchcraze/party2re/issues/2838)).
- **Preflight & sleep**: Gateway rechecks [entry eligibility](#entry-and-continuation) (`409 ACTION_UNAVAILABLE` on mismatch/ineligibility), [action wait](place-log.md#action-wait) (`409 ACTION_WAIT` with `character.action_wait_ms`), and Sleep/CanWake (`rescue_request` bypasses ordinary entry and Sleep/CanWake gates without guaranteeing sleep removal; early Wake reaches the service for its known rejection without restoring vitality; expired sleep stays blocked until explicit Wake; awake Wake is entry-ineligible). Preflight read failures return `500 ACTION_PREFLIGHT_FAILED` without context.
- **Service boundary**: adapters call domain services directly and reuse HTTP result composition (never invoking REST handlers via internal HTTP or duplicating business rules). Services remain authoritative for prices, currencies, items, and state; callers send explicit observed IDs and targets.

### Normal-run commands and recovery

The `run_*` commands and run activities route to the owning [run host](transient-run-state.md#run-host-durable-command-boundary-1325).

- Resend the exact original input to recover an owned, committed run start, `sealing_join` or `run_*` receipt within its [retention window](transient-run-state.md#individual-settlement-and-recovery). The Gateway checks for that receipt before current-context preflight, including during an action wait or after personal exit. It returns the original result with the usual context refresh and leaves any wait intact. Lobby starts still finish the [original lobby's handoff](transient-run-state.md#authority-and-ownership). Cleanup receipts still require [pending penalty projection](transient-run-state.md#individual-settlement-and-recovery) to finish. A fresh `run_recover` request can also resume pending projection. Changed input under a committed identity returns `RUN_CONFLICT`.
- Mode-specific projections in the `run` observation are shared with enrolled room members; recipient ledgers stay actor-owned. The room log is the scene's `place_log` ([quest rooms](place-log.md#quest-rooms)). Targets identify encounter entities only, and only submittable operations become command inputs.

### Outcome responses

Context refresh is an uncached read after the mutation transaction and uses the same owned observation as GET (rechecking ownership during enrichment). Only explicitly mapped 4xx domain errors count as known rejections.

| Condition | HTTP response | Client behavior |
|---|---|---|
| Command succeeds, refresh succeeds | 200, `success: true`, `result`, `context` | Replace observed context. |
| Command succeeds, refresh fails | 200, `success: true`, original `result`, `context: null`, `context_error` | Re-fetch GET context only; do not resend the command. |
| Known domain/precondition rejection, refresh succeeds | Mapped 4xx, `success: false`, structured `error`, `context` | Show the rejection and recovery candidates. |
| Known domain/precondition rejection, refresh fails | Preserve original 4xx and `error`; `context: null`, `context_error` | Re-fetch GET context only. |
| Unexpected execution error | 500, `success: false`, `error.code: EXECUTION_FAILED`; no context | Treat the mutation outcome as unknown; do not automatically resend. |

`error` and `context_error` use `{ code, message }` (`CONTEXT_REFRESH_FAILED` with a safe public message on refresh error; omitted when refresh succeeds). Lost responses, timeouts, or 500 errors leave outcome unknown; any explicit POST retry must follow the command's receipt contract.

---

## 3. Related documents

- [OpenAPI](../api/openapi.json): registered routes and transport schemas.
- [Components](components.md#playercontext): observation/command responsibility boundaries.
- [Action preconditions](../design/action-preconditions.md): game-entry eligibility and behavioral evidence.
