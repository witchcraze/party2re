# Client & Agent API — CQRS & Server-Driven UI Architecture

This document defines the HTTP observation and command contracts, service boundaries and client recovery behavior. Current gaps, remaining command coverage and dependencies are tracked in GitHub Issues.

Current clients use the registered routes in [OpenAPI](../api/openapi.json).
`GET /api/v1/characters/{id}/context` and `POST /api/v1/characters/{id}/actions`
are registered. Existing REST routes remain unversioned. Do not remove working REST contracts
before their replacement is implemented and verified against the original Party2.

---

## 1. Core Architecture: CQRS & Action Gateway

In game domain engineering and agentic computing, gameplay interactions are fundamentally **state transition commands** rather than CRUD resource manipulations.

Instead of scattering game logic across hundreds of disconnected REST URLs, the client boundary is organized into two authoritative pillars:

```text
               +-------------------------------------------+
               | Client (Web UI / AI Agent / Line / Discord)|
               +--------------------+----------------------+
                                    |
          Query (Observe)           |         Command (Execute)
          GET /api/v1/characters/{id}/context  POST /api/v1/characters/{id}/actions
                                    |
               +--------------------v----------------------+
               |          Client / Agent Gateway           |
               |                                           |
               |  - Action Evaluator (Availability Engine) |
               |  - Action Dispatcher (Command Execution)  |
               |  - Action Catalog (Parameter Validation)  |
               +--------------------+----------------------+
                                    |
               +--------------------v----------------------+
               |       Domain Services & Persistence       |
               |  (Bank, Adventure, Shop, Home, Combat)    |
               +-------------------------------------------+
```

| Pillar | Endpoint | Responsibility | Payload |
|---|---|---|---|
| **Query (Observe)** | `GET /api/v1/characters/{id}/context` | **Observation & Next Moves** | Lightweight character snapshot, active timers, and eligible action entry candidates. Exact parameters remain service-validated. |
| **Command (Execute)** | `POST /api/v1/characters/{id}/actions` | **State Transition** | Accepts `{ action, params }`, dispatches to domain services, and returns `{ result, context }`. |

---

## 2. Query Pillar: `GET /api/v1/characters/{id}/context`

The authenticated discovery endpoint verifies character ownership using the
standard HTTP wrapper, calls the existing uncached `playercontext.Service.Query`,
and enriches its facts with profile avatar and job catalog presentation. Its
`PlayerContextResponse` DTO and reusable OpenAPI schema are also the required
context contract for the command gateway.

The [OpenAPI schema](../api/openapi.json) defines the observation and command context.

### Invariants

- **Entry eligibility**: catalog gating is action-specific. HP=0 excludes
  combat entries, but permits legacy noncombat town actions. Free prayer,
  crystal-funded sealing and coin games do not require wallet gold.
  Exact prices, amounts, alternative currencies, items and game state still
  require validation by the execution service.
- **Unfinished work**: Pending/Processing entries remain visible and block
  applicable actions after ExecuteAt. `is_ready` denotes deadline arrival,
  never successful settlement. Refresh context with bounded retry delays for
  overdue work; do not infer completed mutations from a countdown.
- **Sleep recovery**: active sleep exposes rescue; expired sleep with recovery
  pending exposes wake and rescue. The sleep observation remains until explicit
  wake recovery clears it, with `is_ready: true` and zero remaining seconds.
- **Failure boundary**: session and ownership errors return 401/403 (missing
  characters return 404). Query errors and propagated profile-service errors return 500 without partial
  context. An unconfigured query service or selected-scene adapter returns 501
  after authentication. Query rechecks the owned viewer before selection or
  facility reads; enrichment checks profile ownership again.
- **Read consistency**: authorization, query facts and profile reads are not a
  cross-store transaction. No observation/result cache is introduced; command
  execution must revalidate current state. Character facts come from the query
  snapshot, not the separate profile view's character projection.

### Public presence and message boundary

The planned anonymous `GET /api/v1/presence` returns the count and the
[whitelisted public character snapshots](https://github.com/witchcraze/party2re/issues/1804)
from one SQL observation/cleanup transaction. Expired and duplicate snapshot
pruning is its sole write effect. The [presence design](../design/player-and-character.md#212-public-presence-and-login-message)
owns recording clocks and text safety. The public response excludes account
identifiers, credentials, network data, precise activity times and private
character state. It uses a dedicated public projection, with empty strings for
absent guild or icon data and zero for an absent aura. Required read or unsafe
stored-data failures fail the whole response.

The authenticated `player_inspect` command exposes another character's coarse
whereabouts through a viewer-independent read port, separate from owned context.
Online activity takes precedence over saved scene selection and reveals only
`quest`; otherwise inspection reveals the registered scene or Home owner.
Offline targets have no location. This read never admits, renews or recovers an
activity, and never exposes activity IDs, phases, members or selected products.

`presence_refresh` currently refreshes the [place member list](place-log.md#members).
[Presence delivery](https://github.com/witchcraze/party2re/issues/1804) adds the
due sample and `presence_enter` using the same recorder as gameplay saves.
Both session and PAT calls require ownership. The commands remain available
during sleep, death and unfinished work, without performing recovery or settlement.
Context reads never record activity. Public clients use escaped text bindings
and safe image URLs.

### External share and embed boundary

The [external-card decision](../design/player-and-character.md#213-external-character-and-home-cards-adopted-not-implemented)
adopts anonymous, server-rendered `GET /share/characters/{id}` and
`GET /share/homes/{id}` as future presentation routes. They return HTML cards
without requiring JavaScript, sessions or PATs; the same URLs support standalone
sharing and blog iframes. They do not expose owned context, accept a viewer to
enrich the response, or alter existing public profile GET. Browser gameplay UI
remains #140; these small public pages do not depend on that client. No public
JSON clone, widget SDK, `document.write` or oEmbed service is required.

Each page supplies escaped title/description, canonical URL and Open Graph
`og:title`, `og:type=website`, `og:url`, `og:description`, `og:image`/image alt text,
plus `twitter:card=summary` and matching title/description/image metadata.
Use absolute HTTPS URLs based on trusted deployment configuration, not arbitrary
Host/query input. A safe, app-owned static raster thumbnail is sufficient;
reuse it across cards, with no screenshot renderer or remote image fetching.
Metadata contains a name and short stable card description, not online state,
message, last-update time or visitor identities. The clicked page shows the full
card. Social platforms control preview layout, caching and refresh: metadata is
not a live card or an immediate revocation guarantee. See the [OGP specification](https://ogp.me/)
and [Mastodon's preview contract](https://docs.joinmastodon.org/entities/PreviewCard/).

Feature services supply only the [card whitelist](../design/player-and-character.md#213-external-character-and-home-cards-adopted-not-implemented).
Character owns message/sample-clock and active-identity checks; Home owns ordered
local members and phrase selection; HTTP owns templates, metadata and safe links.
Retention supplies the successful-gameplay-save clock. Share existing service
ports and text/URL validation; do not return raw profile/context or use pet-only
Home facts as visitor coverage. Missing, deleted or banned target identities
return the same anonymous 404 without personal metadata; deleted/banned visitors
must not survive in the projected roster. Other required-read/unsafe-data errors
fail with a non-personal error page, never a partial card or fabricated offline
success. Optional absent images use an original safe placeholder, and no phrase
is a valid absence. GET may select a random phrase but never joins a Home,
renews presence/retention/selection, prunes local membership or mutates gameplay.

Use automatic contextual HTML escaping, validated image/link URLs and hex colors;
never interpolate stored markup, user CSS or executable avatar content. The
script-free, read-only share routes alone permit external framing; narrowly
scope their CSP/sandbox and frame-header exception without weakening the API,
owned pages or error handling. Parent iframe examples need a title, constrained
sandbox and safe outbound links. Follow [iframe sandbox semantics](https://developer.mozilla.org/en-US/docs/Web/HTML/Reference/Elements/iframe#sandbox)
and [CSP frame-ancestors](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Content-Security-Policy/frame-ancestors).
Apply anonymous rate limiting, `Cache-Control: no-store` and no automatic polling;
do not expand API CORS origins for iframe navigation. No auth-dependent rendering,
tracking cookies or private URL parameters. Source pages stop serving removed
identities; copies already cached by social platforms cannot be recalled.

### Approved navigation and progressive observation contract

The direction approved in [#1047](https://github.com/witchcraze/party2re/issues/1047)
on 2026-10-06 replaces the initial globally broad town menu with choices derived
from the current facility, previously selected subject and actual activity.
This section specifies the replacement.
Selection storage does not authorize route deletion.

Clients retain two operations. GET observes the current interaction without a
view selector. POST changes location/selection or executes a feature operation.
For example, enter the weapon shop, select a product, then enter only quantity
on the purchase form. The server supplies the selected product ID in a command
template; the submitted mutation still explicitly identifies that product, and
a value other than the observed selection is rejected instead of redirected.

Ordinary facility and subject selection belongs to `playercontext`, behind a
small repository contract, using the existing Valkey deployment. Store one
bounded character-scoped record with registered scene/subject identifiers and
the selected collection page. Use a seven-day TTL renewed on successful
navigation/selection writes, without a background refresher. GET does not renew
or create this record. Missing/expired selection defaults to the town hub;
selection loss does not terminate an activity. No new SQL navigation table,
general form storage, navigation history stack or global game-state revision
is required. Concurrent navigation uses the last successful write; clients of
one character share its selection. See the [storage boundary](valkey-keyspace.md#approved-navigation-storage-boundary).

Sleep, room participation and active runs remain authoritative in their existing
feature services/stores. Their facts determine active scenes and permitted
continuations; selection alone cannot join, spectate, leave, escape, recover
vitality or settle rewards. Composition supplies public feature read adapters; the
navigation owner never reads another feature's private persistence directly.
`scene.location_id` identifies the observed interaction, not an invented Core
Character location or a location inferred from catalog categories.

The legacy persisted facility dispatch and home target are evidence for this
interaction model (`party2/party.cgi:14–30`, `lib/system.cgi:9–24,267–318,418–435`).
Valkey selection is deliberately ephemeral: the original persisted location
does not establish a promise that lost navigation must be restored. Legacy
presence/log updates on movement (`system.cgi:964–985`) need their own facility
reconciliation; merely changing the saved selector does not implement them.

#### Selection commands and typed discovery

The shared navigation commands are `scene_enter`, `scene_select`, `scene_page`
and `scene_back`. Destinations, subject kinds and paging inputs are closed,
typed contracts registered by the relevant adapter. Back means the registered
parent scene, not browser history. A facility/subject change clears subordinate
selection and paging. Navigation commands have no price, fatigue, scheduled
cooldown or implicit feature mutation. The one exception is a recorded god visit:
it decides the observed scene, and leaving that scene clears it ([God](../design/god.md#visit)).
Recovery and active-session restrictions still apply: browsing cannot bypass sleep or abandon a run.

The offered `scene_enter` schema narrows the [OpenAPI](../api/openapi.json)
destinations to those the actor may enter from the observed scene. Execution
rechecks the same rule. Legacy `＠いどう` is a base action of every place
(`lib/system.cgi:9–24`), so every scene outside an activity offers
`scene_enter`. Facility destinations have `town` as parent
unless registered otherwise. A `ParentOnly` destination is entered only from its
parent: the [Black Market](../design/black-market.md#access) from the Oracle shop
and the [secret shop](../design/shops.md#7-secret-shop) from the item shop.
The feature owner validates selected subjects against its public read contract.
Entering `home` observes the actor. Selecting someone else's Home changes the
target while preserving the actor and viewer. Owner-only Home sub-scenes require
entry from one's own Home. A destination that inherits its parent's subject keeps
it on entry and back and offers no subject selection.
[Home](../design/home.md#observation-visibility-and-navigation) and
[Shops](../design/shops.md#10-shop-scenes-and-commands) own feature-specific visibility.
Town and the `scene_enter` input schema omit destinations the character cannot
enter without reading their catalogs.
Enter rechecks qualification against the owned query snapshot and returns
`403 SCENE_ACCESS_DENIED` before a navigation
write. A saved disallowed selection becomes `selection_unavailable` without a
facility/subject read; only back and entry to another permitted destination
remain eligible. Feature execution still rechecks qualification independently.
`scene_back` clears a selected subject to its facility list (an inherited subject
returns to the parent instead); otherwise it selects the registered parent. Enter/select reset subject/page descendants.

Paging applies to a pageable list without a selected subject and must match the
saved destination. Home inbox/outbox use the owning service's keyset cursors.
Other lists use offsets. Cursor pages expose the service's next token without
inventing totals or a cross-page snapshot.

GET and command refresh share the HTTP selected-scene composer, which produces `town`, `facility`, `subject` or `selection_unavailable` variants. Each facility scene projects only its owner's facts, with field shapes in OpenAPI and rules in the facility's design document ([Home](../design/home.md#observation-visibility-and-navigation), [Shops](../design/shops.md#10-shop-scenes-and-commands), [Bank](../design/bank.md#observation-and-retained-routes), [Chapel](../design/chapel.md), [Depot](../design/depot.md#gateway-observation-and-retained-operations), [SecretShop](../design/shops.md#7-secret-shop), [Store](../design/store.md#town-scenes-and-commands)). Facility rules shared by every scene, stated once here:

- Required reads fail the whole observation; missing configuration returns 501. A missing optional store yields an empty in-memory view that GET never persists.
- GET and refresh never invoke NPC talk/inspect, purchases, deliveries, collection writes, scheduling or other mutations, and never renew selection.
- Actual activity overrides ordinary selection before any facility read.
- Known command and navigation outcomes survive a failed refresh and recover through GET only, without another selection write.
- Offset pages keep the order each feature defines (its design document owns the order and tie-breaker) and promise no cross-page snapshot. A displayed quote or catalog entry is not a reservation or an affordability guarantee.

The composer uses registered facility command IDs, subjects and parents rather
than catalog categories. Offered actions copy their embedded OpenAPI command
schema, with selected constants and explicit templates. Home controls template
the observed home's `target_home_id`, while the authenticated actor remains the
sleeping character. Owner-private fields are never inferred from a target ID. Without a configured navigation store,
connected entry discovery remains usable. Dispatcher entry evaluation is
separate: a full explicit command never binds its target to the displayed scene.
Actual sleep, unfinished scheduling, Party/PvP/GvG/Casino membership,
Dungeon buffers and run-host runs override ordinary selection. Activity observations
contain only kind, ID, owned role, phase, round/floor, an optional expected revision,
an existing optional party
relation and eligible continuation IDs. Room secrets, cards, provisional rewards
and private member data are excluded. These observations use production
public-service readers; historical records alone never determine activity.

`scene.kind:activity` carries `data.activities`; `activity_conflict` retains all
contradictory exclusive facts and only verified leave/recovery candidates.
An explicitly linked live Party roster and one Dungeon or run-host run are one
activity, with the run selecting the scene. Multiple runs still conflict; no
missing relationship is inferred. Terminal run buffers remain observable until
their feature owner removes them; observing them never replays settlement.
Dungeon discovery uses the consented
[run-member references](transient-run-state.md#candidate-d-in-progress-run-buffers).
An enrolled follower observes `role:member`;
membership never authorizes executing the controlling actor's commands.

Dungeon expedition details come from one owned snapshot per observation; an absent or changed run/revision between the activity and detail reads fails the observation rather than mixing facts. Private event, reward and member data stay private, and followers never receive leader controls. Projections and continuation rules are owned by the [Dungeon design](../design/dungeon.md#native-map-contract) and the run-state architecture. GET never advances, escapes, settles or publishes a run.

Continuation eligibility comes from actual membership, role and phase, instead
of entry's town/cooldown/HP/fatigue/currency gates. Exact team setup,
prices and parameters remain service checks. Spectators receive leave only. `support.actions.mode` marks
continuation/recovery controls with `entry_eligible:false`; only eligible controls
are listed, and `connected` still distinguishes implemented execution.
Unconnected continuation IDs have strict Gateway schemas and remain 501 until
their owning mutation migrations connect them. No REST route is retired here.

A disappeared subject stays explicit in `selection_unavailable`, with safe
back/reselect choices and no saved fallback. Required storage, subject-read and
adapter enrichment errors fail the whole observation. Navigation remains
blocked during any actual activity, pending recovery and unfinished work, and
writes no feature state.

#### Scoped legacy navigation reconciliation

The inspected sources are `party2/party.cgi:14–30` and
`lib/system.cgi:9–24,267–318,418–435,964–985` (paths relative to the original
Party2 distribution). The full shared `set_action` list and scoped call paths
reconcile as follows; facility-specific gameplay/actions retain their owners.

| Legacy action / dispatch | Replacement or deferred owner |
| --- | --- |
| `いどう` → `idou`, registered `@places` → saved `$m{lib}` | Gateway `scene_enter` → `playercontext.Service.Enter`. [OpenAPI](../api/openapi.json) lists registered destinations. Remaining facilities belong to #948 and #950. |
| `まち` → `machi`, registered `@towns` → saved `$m{lib}` | The hub plus the four town scenes `town1`..`town4` through `scene_enter` / `scene_back`; town stores follow [Store](../design/store.md#town-scenes-and-commands) and town houses [Home](../design/home.md#1-town-house-estate). |
| `ほーむ` → `homu`, `$m{home}` target/fallback | `scene_enter` opens the actor's Home and `scene_select` opens a target Home. A disappeared target stays selected and is reported as unavailable. |
| Reload dispatch: sleep before `$m{lib}`, default `park` | The town hub is that park: `交流広場` with `@町娘`, the same place and log as `＠いどう>交流広場`. Shared GET/refresh derives owned activity/recovery before ordinary selection. Expired sleep requires explicit Wake; conflicting activities remain explicit. The selector never ends an activity. |
| `ぎるど` → `girudo` | `scene_enter` to the own `guild` room, offered only to members ([Guild](../design/guild.md)); no membership change through navigation. |
| `ささやき` → `sasayaki`, `はなす` → `hanasu`, `しらべる` → `shiraberu` | Shared `npc_talk`/`npc_inspect` in facility scenes ([place log](place-log.md#npc-interaction)); plain speech and `ささやき` are `place_say`/`place_whisper` in places with a log ([speech and whisper](place-log.md#writers)). `しらべる` on a player is the scene-independent `player_inspect` ([player inspection](../design/player-and-character.md#215-player-inspection-しらべる)). Facilities outside Economy keep their REST dialogue until migrated. |
| `ろぐあうと` → `roguauto` (`system.cgi:944–961`) | Existing `DELETE /sessions` → Player.Logout supersedes the old index redirect; no navigation side effect. It removes the account's characters from the [place member lists](place-log.md#members). |
| `すくしょ` → `sukusho` (`system.cgi:165–196`); `br` separator | `place_screenshot` captures place title, ordered members and up to three non-whisper log rows in scenes with a place log, and anonymous `GET /screenshots` serves the public feed (`screen_shot.cgi`); client rendering belongs to #140, and combat/casino-room variants remain with #948 / #3239. Separator superseded by structured actions. |
| Movement → `leave_member`, reload/log/presence | Deliberately excluded from selector writes. Place logs, the action wait and per-place members follow the [place-log contract](place-log.md). No room join/leave, recovery or settlement is introduced here. |

Home visibility, the explicit Wake decision and the render-time notice
acknowledgment departure are in [Home design](../design/home.md#observation-visibility-and-navigation);
it is not a formula parity claim.
The [Shop reconciliation](../design/shops.md#scoped-legacy-actioncall-path-reconciliation)
maps every registered Shop action to its Gateway command or navigation and lists
the deferred differences.

Subject selection and paging are the approved typed Gateway controls, not claims of new gameplay or formula parity. A selected ID (for example a catalog product) is an identifier, not an inventory instance or authorization; a disappeared subject is explicit and does not rewrite selection.

`available_actions` narrows to applicable facility operations, selection controls,
continuations and recovery choices. Static catalog membership alone does not
advertise execution support. Disclose adapter support separately from entry
eligibility, and do not offer an unconnected command as executable. Each offered
action supplies its strict `params_schema` and, where useful, `params_template`;
`required_params` still lists the complete command's required fields. Previously
selected values appear as constants/templates, so a client asks only for remaining
inputs without guessing IDs or parameter types.

The mutation sends the full typed params. Never fill an omitted mutation target
from mutable navigation, substitute a newer selection, or treat a template as
authorization. The service rechecks price, funds, inventory, membership and state.
Concurrent navigation cannot redirect a submitted operation to a different
target. Observation/preflight and execution remain separate reads/transactions;
no new cross-store atomicity or command replay guarantee is introduced.

#### Actor, target, paging and read failures

The owned path character is always the actor and viewer. Other home/store/room/
guild/listing IDs are targets. A selected public home never supplies the actor
for sleep or grants its private letters, notices, inventories or controls.
Viewer/visitor IDs come from authentication, not caller-supplied identity fields.
Public DTOs whitelist fields instead of serializing raw Character/HomeView/room
state. Casino lobby, room masking and admission rules are owned by the
[Casino design](../design/casino.md#observation-and-visibility); selecting a room never admits.

Select one primary pageable collection per scene. Expose the mode and
next-page inputs. Reject malformed, mixed or cross-scene/target/filter paging
and include an ID tie-breaker in ordering.
No cross-page snapshot consistency is promised. Lists/details use bounded typed
fields and existing media bounds; never repeat large inline image blobs per row,
silently truncate records, or load every facility into one observation. Per-variant field/payload bounds are part of
the implementation's schema and acceptance tests, not an excuse to remove data.

A disappeared/expired saved subject produces a typed `selection_unavailable`
scene with safe back/reselect choices, without stale private data or persisting
a guessed fallback. Invalid selection inputs return 400; unknown targets return
404; access failures use the feature's mapped 403/404 without secrets. Storage/
required enrichment errors return 500 without partial observation; unconfigured
adapters return 501. Do not disguise failed reads as an expired subject/default.

GET and post-command refresh use the same selection and feature-read composition.
Known command success/rejection survives any failed refresh under section 3;
recover with GET only. Navigation itself follows the same outcome contract.
After join/start/leave/escape, actual feature state determines the active scene;
a later selector-write failure cannot erase a confirmed game operation. A GET
does not advance pages, navigate, join/spectate/leave, Wake, acknowledge notices,
harvest/claim, advance combat or draw/settle a game. Narrow existing owner-defined
lifecycle effects (room expiry/index pruning, projection population, lottery
current-round provisioning) must be documented and tested individually, with
errors propagated; they are not gameplay settlement.

#### Entry and continuation

Entry is evaluated against the observed scene and actual activity. One
availability result (`playercontext` Query) serves discovery and execution: a
location-bound command is eligible only in a scene whose facility registers it,
for the selection state it registers. The town hub admits only its own commands.
A selected store admits owner commands to its owner and visitor commands to
everyone else, because owner commands act on the actor's own store.
Inputs the selection fixes (shop type, selected product or room, visited home,
town district) are offered as schema constants, and a submitted value that
differs is rejected with `409 ACTION_UNAVAILABLE` before execution. Discovery may
additionally hide an eligible command that observed facts show its service would
reject (no delivery to cancel, no next page); that hiding grants nothing, and the owning service remains the authority
for those facts. Navigation requires no active work. Active-session commands use the owning membership/role/run
and turn state; a generic unfinished-work or town-entry gate must not block
legal continuation, escape/leave or recovery. Pending/Processing scheduled work
remains visible after its deadline. Sleep and pending Wake retain their explicit
Wake/Rescue rules. Contradictory exclusive activity facts produce an authorized
recovery/conflict scene, suppress new entries and expose verified recovery/leave
choices; do not select an arbitrary winner or discard unfinished sessions.
Entry itself is a command and may carry a feature-owned effect only where legacy
requires it: [Alchemy delivery](../design/alchemy.md#4-delivery-on-entry-scene_enter-with-destinationalchemy)
is the current case. GET never performs it.

A confined scene is entered only by its verified feature command and left only by
`scene_back` while its subject stands; it offers no other navigation. Spectating
(`run_spectate`, legacy `＠けんがく`) is the case. Legacy changes only the
spectator's own location and never lists it in the room (`quest.cgi:1109–1156`,
`_battle.cgi:455–495`), so the command checks the room's visitor flag and password,
then writes only the actor's selection. Members see no spectator, nothing renews or
changes the room, and a dissolved room frees navigation. The spectate scene shows
what every member sees: the started run, otherwise its waiting lobby.

Legacy dispatch evidence is `quest.cgi:189–199,1047–1075`,
`vs_dungeon.cgi:33–48`, `vs_challenge.cgi:24–30`, and `_casino.cgi:10–32`.
These anchors establish distinct entry/continuation menus, not complete combat
formula parity. Each facility migration must reconcile its full actions/call
paths and existing Go gaps before retirement.

The inspected activity-dispatch actions reconcile as follows (paths relative
to the original `party2` distribution). This maps observation/continuation
authority; it makes no combat, wager or settlement formula parity claim.

| Legacy dispatch / actions | Current observation or retained execution / owner |
| --- | --- |
| `party.cgi:14–30`: sleep → saved module → park, then member read/action dispatch | Shared owned Query derives sleep/work/room/run facts before ordinary selection. Explicit Wake/Rescue is the approved transport/recovery contract; GET never performs legacy automatic recovery. |
| `config.cgi` `@places` `冒険に出る` → `lib/quest.cgi:80–199,474–622,897–1080`: room list, `つくる` (`パーティー`, `とうぎじょう`, `ギルドバトル`, `ダンジョン`, `チャレンジ` forms), `さんか`, `けんがく` | The `quest` scene lists the actor's Adventure and job-level-filtered Challenge stage choices, recruiting Party lobbies, in-progress normal runs, live sealing rooms and recruiting PvP/GvG rooms. In-progress rows come from the run host's live runs, so other modes join that listing once they run there. A selected Party lobby offers `party_join`, bound to it and hidden when full; `run_spectate` takes a row's room ID ([confined spectating](#entry-and-continuation)). A sealing room row offers `sealing_join` while open and `run_spectate` once full or sealed (`quest.cgi:149–153`); the joiner then plays with the [run commands](#normal-run-commands-and-recovery). The `パーティー` form maps to `party_create`, and to `adventure_start` for one member: Go enrolls a solo quest directly in its floor-0 run rather than through a one-member lobby. The `チャレンジ` form maps to `challenge_create`, a Party lobby of the Challenge kind whose stage fixes its cap and join condition and whose leader starts it with `challenge_party_start`; `challenge_start` enrolls one member directly. In-progress Dungeon/Challenge/PvP/GvG rooms (#2859), their visitor flags (#3211) and the PvP/GvG/Dungeon creation forms (their cutover issues) are not yet in the scene; PvP/GvG/Dungeon entry stays behind their REST routes. Selection alone grants no admission. |
| `lib/_skill.cgi:155–164`, `lib/vs_monster.cgi:56–58`, `lib/_battle.cgi:1184–1222,1330–1346`: round-0 `にげる`, leader `きっく`, leader's first `すすむ` | Public Party.GetActiveParty supplies verified membership. Gateway `party_start` enrolls the roster in a [normal run](#normal-run-commands-and-recovery); `party_leave`/`party_kick` call LeaveParty/KickMember. The legacy room has no readiness or disband, so neither exists. Invitation `さそう` is #3021. |
| `lib/vs_player.cgi:32–41`, `vs_guild.cgi:31–38`, `lib/_skill.cgi:161–164`: `かいし`, pre-round `しらべる`/`きっく`/`さそう`, PvP `ぱーてぃー` | GetCharacterRoom verifies actor membership; Gateway `pvp_leave`/`gvg_leave`, `pvp_kick` and pre-round `player_inspect` cover PvP/GvG exit, PvP pre-start kick and player inspection, and `pvp_invite` is PvP `さそう` ([lobby invitation](place-log.md#writers)); GvG `さそう` is #3021. PvP `かいし` is offered to every lobby member: `pvp_start` hands the lobby to a [run](#normal-run-commands-and-recovery) only for the leader, and later `かいし` is `run_operation` `start`, also for a fallen member (`_battle.cgi:654–662`). GvG start/advance and `pvp_team` correspond to retained character room routes; detail/party inspection and remaining mutation migration belong to #948. |
| `lib/_casino.cgi:10–32,100–111`: `にげる`, `すくしょ`, `かいし`, `さそう`, leader `きっく`; delegated game actions | Room observation admits only verified members and spectators and masks private game state by role and phase. Gateway `casino_room_leave`/`casino_room_start`/`casino_room_kick` handle exit, start and kick; speech is `place_say` into the [room log](place-log.md#casino-rooms) and `casino_room_invite` is the [lobby invitation](place-log.md#writers). In-room `すくしょ` belongs to [#3239](https://github.com/witchcraze/party2re/issues/3239). |
| `lib/casino_indian.cgi:10–16`: `つづける`, `しょうぶ`, `おりる`; `casino_highlow.cgi:10–27`: `つづける`, `ハイ`, conditional `ロウ`, `おりる`; `casino_doppel.cgi:10–15`: generated marks | Gateway `casino_room_action` accepts one of the role/phase choices offered in the observed room controls. |
| `lib/vs_dungeon.cgi:33–48`: leader initial `すすむ`, `にし`, `きた`, `みなみ`, `ひがし`, `ちず`, treasure `しらべる` | Owned ObserveExpedition supplies actor-visible map, floor/revision/turn facts and verified direction/Fight/Escape candidates. Standalone map GET is replaced by context; map listing and Move/Fight/Escape REST remain. Current StartPartyExpedition/Move bundle initialization/tile resolution; the run-host room library's `すすむ`, chest `しらべる`, explicit combat and personal exit reach clients with the cutover ([#2890](https://github.com/witchcraze/party2re/issues/2890)). |
| `lib/vs_challenge.cgi:14–46`: title, treasure `しらべる`, `すすむ`; `lib/_battle.cgi:1184–1222`: participant `にげる` | The Challenge activity title uses the enrolled stage and observed round. Participants advance, inspect treasure and leave through [run commands](#normal-run-commands-and-recovery). |
| Inherited `lib/_skill.cgi:22–29,78–79,282–317`: spectator `ささやき`/`にげる`/`すくしょ`, generated job/custom skills and `すとっく`, then `add_battle_action` | The owned run observation supplies participant choices for [run commands](#normal-run-commands-and-recovery). A spectator's `にげる` is `scene_back`; whisper/comment and screenshot stay listed in legacy (#948) and unconnected; rendering belongs to #140. |
| `lib/sleep.cgi:18–42`: empty action menu, elapsed automatic vitality recovery | Existing timer facts preserve sleep and elapsed recovery pending; only explicit connected Wake/Rescue commands can recover. GET changes no vitality, timer or feature record. |

GvG advance clients must adopt the
[expected-round retry contract](transient-run-state.md#gvg-round-retry-identity-target).
Retain the observed round before an intentional advance and supply it as
`expected_round` (integer 1–10). Resend that same number after an unknown outcome;
409 requires observation and a separate intentional advance, and 404 ends recovery.
The unconnected `gvg_advance` continuation also requires `room_id` and
`expected_round`; this schema does not connect a Gateway command.

#### Route retirement and deliberate exceptions

Gameplay operations migrate through commands; required references migrate through
the observation/selection contract. Each removed route needs its tested
replacement, exact input/output/visibility reconciliation, independent command
schema validation and removal of obsolete discovery links. Resolving #1047 alone
does not satisfy these implementation gates. Retain unmatched/shared operations
until their own bounded migration is complete.

System/bootstrap, account/session/API-token and character lifecycle, admin
maintenance/batch operations, and player-scoped notifications remain outside the
owned-character gameplay Gateway. Admin-only news publication, contest settlement
and ranking refresh remain admin operations even where their existing paths lack
an `/admin` prefix. Public news, rankings/legends, the public contest pages of legacy
`contest.cgi` (current, previous round and hall of fame), the public screenshot feed (`screen_shot.cgi`), explicitly public replays under
the [replay ownership contract](../design/replay.md#original-content-and-access-boundary), and approved
sanitized public home/store/guild and presence projections may retain anonymous
routes; normal interactive clients still obtain gameplay information through context. Other
public facility GETs are migration candidates, not automatic permanent exceptions.
The route matrix in [#1047](https://github.com/witchcraze/party2re/issues/1047)
is historical investigation evidence. Current registrations and payloads come
from [handler.go](../../internal/api/http/handler.go) and the modular
[OpenAPI sources](../api/paths/). Command execution support comes from the
HTTP `action_*.go` registrations; catalog entries, resolver URLs and strict
candidate schemas alone do not establish a connected command.
Selected observations come from the
[scene composer](../../internal/api/http/scene_composer.go) and its feature
adapters; activity observations use the owning services. Compare all of these
before choosing a replacement or deleting a route, rather than maintaining
current route counts or a second live inventory in prose.

#### Migration ownership and verification

The migration issues own remaining work and its bounded implementation units;
native GitHub relations own prerequisite and parent/child state. A closed
specification or shared foundation is a contract to adopt, not proof that every
facility operation has a replacement.

| Migration owner | Responsibility and contract sources |
| --- | --- |
| Economy | No Economy REST route remains ([#947](https://github.com/witchcraze/party2re/issues/947)). Feature-owned mappings: [Shops](../design/shops.md#scoped-legacy-actioncall-path-reconciliation), [Bank](../design/bank.md#observation-and-retained-routes), [Depot](../design/depot.md#gateway-observation-and-retained-operations), [Auction](../design/depot.md#5-mailing-items-and-money-おくる), [Black Market](../design/black-market.md#gateway-and-observation), [Blacksmith](../design/blacksmith.md#4-gateway-commands), [Alchemy](../design/alchemy.md#gateway-and-observation), [Flea Market](../design/fleamarket.md#1-legacy-actions-reconciliation-table), [Gem Store](../design/gemstore.md#gatewayと参照), [Player Store](../design/store.md#town-scenes-and-commands). |
| [Combat/Adventure #948](https://github.com/witchcraze/party2re/issues/948) | Run/room/Party commands, owned observations and Replay. Adopt [run authority and recovery](transient-run-state.md), [Adventure](../design/adventure.md) and [Replay visibility](../design/replay.md); generic activity facts do not replace maps, explicit battle choices or receipt reads. |
| [Town/Faith/Social #949](https://github.com/witchcraze/party2re/issues/949) | Home, Casino, faith and social facilities. [Home](../design/home.md#scoped-legacy-action-reconciliation) and [Casino](../design/casino.md#scoped-legacy-dispatch-reconciliation) own their visibility/action mappings; observation does not connect mutations. |
| [Final cleanup #950](https://github.com/witchcraze/party2re/issues/950) | Final router/OpenAPI cleanup, deliberate exceptions and otherwise unassigned core profile/inventory/equipment, Event Plaza, ranking/news/notification surfaces. Assign remaining gameplay replacements to bounded children before deleting them. |

Each implementation unit identifies the exact retained operation, direct public
service, explicit inputs/results, actor versus target visibility, legacy action
disposition and any unresolved prerequisite. Commands with approved contracts
can proceed independently of other facility readers. Retire a mutation only
after verified Gateway coverage, and a read only after verified observation
coverage or an approved public/system exception. Preserve shared handlers,
result formatters and wiring still serving retained operations.

Verification covers required-read failure without partial/private data, bounded
paging, entry versus continuation/recovery, known-outcome GET-only refresh
recovery and unknown-outcome non-replay. Adopt feature-owned receipt/revision
contracts where present; a fresh context alone is not proof that an unknown
command committed. Move applicable real-service, rollback and concurrent asset
coverage to the replacement; also verify retired paths cannot read or mutate.
Remove obsolete resolver/catalog references, update modular OpenAPI sources and
regenerate/check coverage. Final router cleanup still requires every retained
operation's verified disposition; specification consolidation satisfies none
of those runtime deletion gates.

---

## 3. Command Pillar: `POST /api/v1/characters/{id}/actions`

The command outcome/recovery contract was approved in [#646](https://github.com/witchcraze/party2re/issues/646) on 2026-10-04. Service adapters preserve existing game rules and persistence while the HTTP boundary owns parameter decoding and response composition. Current coverage and route retirement are tracked separately from this contract.

### Input and execution boundary

The authenticated path character is the actor. Reject actor identity fields such
as `character_id` or `player_id` inside `params`; operation-specific target IDs
such as `target_home_id` remain valid. Use the standard ownership wrapper and
propagate the request context to every service/read call.

[OpenAPI](../api/openapi.json) owns command inputs and results. Invalid action
parameters return `400 INVALID_ACTION_PARAMS` before dispatch. Unknown actions
return `404 ACTION_NOT_FOUND`. Unconnected commands or unconfigured services
return `501 ACTION_NOT_IMPLEMENTED`. These failures omit context.
Successful responses echo `action` so JSON Schema tooling can select the result
schema, as approved in [#2838](https://github.com/witchcraze/party2re/issues/2838).

The Gateway rechecks current [entry eligibility](#entry-and-continuation) for
fresh commands. Ineligible entries and mismatched selection inputs return
`409 ACTION_UNAVAILABLE`. The legacy [action wait](place-log.md#action-wait)
rejects gated commands with `409 ACTION_WAIT`; `character.action_wait_ms` reports
the remaining time. Preflight read errors stop execution with
`500 ACTION_PREFLIGHT_FAILED` and omit context. An earlier `available_actions`
list is never execution authorization.
Preserve the shared Sleep/CanWake guard for ordinary commands and explicit
Wake/Rescue exceptions. During an active sleep duration, an explicit Wake request
reaches the service and returns its recognized early-wake rejection without
restoring vitality. GET still offers Wake only when recovery is ready; an awake
character's Wake request remains entry-ineligible. Duration expiry alone leaves
ordinary commands blocked until explicit Wake clears pending recovery.
Domain services still validate exact amounts, currencies,
items and state. Adapters call services directly and reuse HTTP result composition;
they do not invoke REST handlers through internal HTTP requests or copy game rules.

Feature commands send explicit targets: instance IDs from the observation, recipients and quantities are chosen by the caller, and observation never selects or executes them. Feature-specific inputs, results and known rejection codes are owned by OpenAPI and the feature design ([Depot](../design/depot.md#gateway-observation-and-retained-operations)).

### Command outcome and context refresh

`result` preserves the existing operation's structured result and transport-owned
presentation. A non-null `context` uses exactly the shared `PlayerContextResponse`
defined in section 2. Refresh is an uncached
read after execution, not part of the mutation transaction. Recheck ownership
before returning context; failed reads, enrichment or ownership checks never
return partial observations.

Only explicitly mapped 4xx errors are known rejections; every other execution error is `EXECUTION_FAILED`. Both GET and command refresh reject ownership changes observed during enrichment.

### Feature command contracts

Bank, Shop, SecretShop, stage adventure, rescue and Home sleep/wake commands keep their feature owners' rules ([Bank](../design/bank.md), [Shop](../design/shops.md#10-shop-scenes-and-commands), [SecretShop](../design/shops.md#7-secret-shop), [Adventure](../design/adventure.md), [Rescue](../design/rescue-and-helper.md#emergency-rescue), [Home recovery](../design/home.md#5-resting--sleeping-sleepcgi-homecgi)). Cross-cutting points:

- `rescue_request` bypasses ordinary entry and Sleep/CanWake gates and does not guarantee that sleep is removed.
- An early Wake reaches the service and returns its known rejection; an awake character has no eligible Wake.

### Normal-run commands and recovery

The `run_*` commands and `adventure` activity route to the owning [run host](transient-run-state.md#run-host-durable-command-boundary-1325). The [OpenAPI schema](../api/openapi.json) owns their inputs and results.

- Resend the exact original input to recover an owned, committed run start,
  `sealing_join` or `run_*` receipt. The Gateway checks for that receipt before current-context
  preflight, including during an action wait or after personal exit. It returns
  the original result with the usual context refresh and leaves any wait intact.
  Lobby starts still finish the [original lobby's handoff](transient-run-state.md#authority-and-ownership).
  Cleanup receipts still require [pending penalty projection](transient-run-state.md#individual-settlement-and-recovery)
  to finish. A fresh `run_recover` request can also resume pending projection.
  Changed input under a committed identity returns `RUN_CONFLICT`.
- Mode-specific projections in the `run` observation are shared with enrolled room members; recipient ledgers stay actor-owned. Targets identify encounter entities only, and only submittable operations become command inputs.

### Outcome responses

| Condition | HTTP response | Client behavior |
|---|---|---|
| Command succeeds, refresh succeeds | 200, `success: true`, `result`, `context` | Replace observed context. |
| Command succeeds, refresh fails | 200, `success: true`, original `result`, `context: null`, `context_error` | Re-fetch GET context only; do not resend the command. |
| Known domain/precondition rejection, refresh succeeds | Mapped 4xx, `success: false`, structured `error`, `context` | Show the rejection and recovery candidates. |
| Known domain/precondition rejection, refresh fails | Preserve original 4xx and `error`; `context: null`, `context_error` | Re-fetch GET context only. |
| Unexpected execution error | 500, `success: false`, `error.code: EXECUTION_FAILED`; no context | Treat the mutation outcome as unknown; do not automatically resend. |

`error` and `context_error` use the existing `{ code, message }` error detail
shape. Refresh errors use `CONTEXT_REFRESH_FAILED` with a safe public message;
internal storage details are not exposed. Successful refresh omits
`context_error`.

A lost response, timeout or unexpected execution error can leave the command
outcome unknown. GET context reports current state only. Any POST retry must be
explicit and follow the command's receipt contract, as in
[normal-run commands and recovery](#normal-run-commands-and-recovery).

---

## 4. Architectural constraints

1. **Authentication & Ownership**:
   All gateway calls verify character ownership (`char.PlayerID == player.ID`) using `withAuthenticatedCharacter`.
2. **Domain Service Decoupling**:
   Transport handlers and the Action Dispatcher contain no business rules; they decode parameters, invoke application services, and format responses.

---

## 5. Related documents

- [OpenAPI](../api/openapi.json): registered routes and transport schemas.
- [Components](components.md#playercontext): observation/command responsibility boundaries.
- [Action preconditions](../design/action-preconditions.md): game-entry eligibility and behavioral evidence.
