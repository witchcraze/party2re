# Battle System Design

This document records approved decisions, open gaps, and non-obvious legacy pitfalls for combat (`internal/core/battle`, `internal/battle`); combat narration lives in `internal/api/http`. Evidence paths are under `party2/lib/` at revision `ff97fc549932a146cc945d7edf71b44c868a840e` unless stated otherwise, and numeric IDs are provenance identifiers rather than authorization to reuse distinctive display names.

## Explicit-action resumption requirements

The [run host](../architecture/transient-run-state.md#run-host-durable-command-boundary-1325) owns storage, clock eligibility, commits and receipt retries. Core battle runs the shared step for combat and room actions, while [Adventure operation discovery](adventure.md#normal-run-operation-discovery) and [Adventure combat travel](adventure.md#combat-travel-and-encounter-replacement) own normal-run discovery and travel room rules.

- **Admission decision (#4484, 2026-12-23):** Discovery and submission check only facts settled before the action: its cost, bans, input and targets, and the rules of its room and mode. Like the original's command list, they never predict a draw, hit or defeat. A reached effect that cannot run restores battle state and callback context, and the command commits nothing.
  - **Registration:** Whether every reachable entry exists is a property of the catalog, not of a command.
  - **Consequence:** Draws come from a live source and are not replayed, so a rejection after a draw lets the player repeat the command without waiting. A production path that can reach one is therefore a defect that needs a defined result, not an accepted outcome.
  - **Transition:** Validators that still simulate later effects are being removed under #4497. Add no new ones.
- **Native ID boundary (intentional API contract):** Preserve original wrong-side fallback within the current encounter; omission is intentional (never filled from UI navigation). A native ID outside the current encounter or from an obsolete encounter is rejected before mutation as an invalid reference; a member becoming fallen uses the action's fallen-target rule, not blanket stale-ID rejection. Two-target book use takes two scoped participant IDs in place of scanning `@members` (`_skill.cgi:10538–10557`).
- **NPC order decision:** Preserve the original head rotation, including skipped heads. For enemy order `[A,B,C]`, when A is not interval-ready and B acts, the result is `[B,C,A]`, not `[A,C,B]` (`_npc_action.cgi:90–92,149–153`). Persist semantic order independently of SQL lock order.
- **Roster collision decision (#1916, 2026-11-23):** When `_add_party` reuses a name that a member still holds, overwrite that member in place and keep its single slot rather than duplicating the entry in `@members`/`@partys` (`_skill.cgi:9827–9828`).
- **Nested stored-tool decision (#1371, 2026-11-07):** A stored-tool child reaching job50 again hangs in source on the nested depot lock. Natively, the inner call sees the history written before the child, raises the selection error, and retains the outer depot row (`_skill.cgi:3612–3626,10433–10487`).
- **External owner contracts:** Depot delivery capacity follows [delivery capacity](depot.md#delivery-capacity-by-caller); durable wallet clamping follows the [command boundary](../architecture/transient-run-state.md#one-command-one-bounded-sql-transaction); combat job recall uses frozen [job history](jobs-and-skills.md); temporary appearance references follow the [battle artwork contract](../assets/required-images.md#img-005-battle--temporary-transformation-appearances).

## Callback context and failure admission

**Decision:** preserve evidenced bindings and reject broken or unrepresented contexts until each has a traced result (#4500; gems 101/102 are separate).

Keep the requesting player's data, current effect actor, submitted target, resolved target, callback category and operation-entry field snapshot distinct. Do not infer arbitrary global state to make broken source entries pass: the only two verified package-cursor (`$y`) setters are item150 and item159 (`_data.cgi:1619,1682`), which are not durable participant targets carried between CGI requests.

| Gate and evidence | Preserved rule |
| --- | --- |
| Extension201, `_skill.cgi:349–353` | Post-damage agility writes through package `$y` (`item159` reset can change `$y` during damage); a missing cursor writes an empty-key record rather than self. Reject any invocation whose cursor provenance/state is unrepresented |
| Job78 ordering, `_skill.cgi:6154` | `my ($y) = &_damage($y, ...)` reads package `$y` before declaring lexical `$y`, ignoring the submitted target. Reject unrepresented cursor provenance |
| Calling80 distributed AT, `_skill.cgi:6442–6452` | The `over_lv` cap check reads package `$y`, not the prior loop variable, summoner, helper or maximum holder. Reject an unrepresented cursor |
| Tool damage, `_skill.cgi:10607,5931` | Item162's direct override reads package `$z`, not the caller's lexical category; checked setters leave it absent or numeric AT (job77:5931). Reject unknown category provenance |
| Tool HP/MP untyped hook, `_skill.cgi:10562,10580` | A cover hook returning only a target or a registered temporary whose untyped hook returns an empty pair yields an unrepresented empty record; stay rejected |
| Boss confusion & empty deflection, `_skill.cgi:9678–9680,9528–9537` | Special boss-field confusion (`rand(3) > 1` continuous draw) can retain an absent target, and reachable deflection into an empty side addresses an unrepresented record; stay rejected |
| Job31 negative HP reversal, `_skill.cgi:2696–2708` | Negative two/three-character HP strings remain unsupported and rejected |
| Job16 ext & gems41/42/45, `_skill.cgi:1857–1865`; `_data.cgi:2129,2130,2133` | Write an empty-key record after a failed magic-seal check or absent returned target; stay rejected in the affected context |
| Item212 empty/recursive closure, `_battle.cgi:102–112` | An empty-target tool continuation or a recursive item212 closure without a finite continuation stays rejected |
| Weapon revisions 69/70/71, `_battle.cgi:1728–1759`; `system.cgi:1705–1708` | Read requester `$m{lv}` (capped 99 for 69/70; raw 50/75 thresholds for 71) and current actor `$ms{$m}{ex_tmp}` awakening (since target awakening was already cleared) even when resetting another participant; missing player/actor context rejects |
| Deferred gems 101/102, `_data.cgi:2194–2195`; `TurnEndProcessor.pm:28–47`; `_battle.cgi:1855–1873` | Registration pushes a bare `CODE` ref that crashes every queue lookup and execution (`$process->{tag}` / `$proces->{action}`); actor death does not make the dereference safe. Whole invoking closures stay rejected; repairing the representation requires an explicit gameplay decision |

### Fallen bracelet: preserve the battle effect, not a corrupted party

A living wearer is unaffected. At a fallen wearer's reset the bracelet strikes the **current actor's opponents**, not the wearer's opponents: when a player kills an NPC wearer the other enemies are at risk; when an NPC kills a party wearer the other players are at risk. The original restores the first temporary side assignment *before* casting. Each target takes the ordinary untyped instant-death check with base chance 60. It skips already fallen targets, so the original wearer does not recurse on itself; another wearer can fall and trigger a nested cast. A separate later reset of the same fallen battle row can trigger again, including an advance with no targets (`_data.cgi:1371–1391`, `_skill.cgi:9193–9240`, `vs_monster.cgi:57–89`).

The original clears the character's saved item, not the battle row. An NPC has no character item to lose. During an NPC response the original requester can even overwrite their own item removal with stale character data at request end (`system.cgi:861–884`, `party.cgi:11–29`). Natively a real character loses the actual held bracelet once; the battle accessory remains until the hand is replaced. An empty side means no victim, not a failed advance.

**Intentional difference:** the original swaps the sides *after* the spell and leaves them reversed for the request. The NPC restore/rotation can then take players as enemies, and the battle writer consumes those arrays (`_npc_action.cgi:90–113,140–152`, `_battle.cgi:518–553`). Do not carry that inversion into subsequent targeting, rewards or persisted membership. A cast never duplicates or removes a participant as a side effect of assigning a roster.

## Source pitfalls

Paths are under `party2/lib/` unless prefixed `party2/`. This list keeps only behavior that neither reading `internal/core/battle`, `internal/core/skill`, `internal/battle`, `internal/runhost` nor directly reading the legacy routine makes obvious.

### Shared helpers, dispatch and admission

- **Empty temporary expiry draw (`_battle.cgi:748–755`, `_npc_action.cgi:315`):** Normal-action temporary expiry still consumes `rand(3) < 1` even when temporary state is empty.
- **Agility exceed check (`_skill.cgi:843–858`):** `_is_exceed_ag` reads item147 from the effect actor `$m` even when the defender rolls evasion (`&_is_exceed_ag($y, $m)`), and zero agility still draws `rand(1)`.
- **Unreachable phantom narration (`_skill.cgi:9694–9698`):** `_check_enemy`'s phantom pass-through narration sits inside an enclosing `$ms{$m}{tmp} ne '朧幻'` check and is unreachable.
- **Seal 10 second attack (`_skill.cgi:106–113,863–866`):** The first `kougeki` shifts the submitted target out of `@_`, so seal 10's second invocation receives no target and falls back to random enemy selection.
- **Active weapon seals 7/8/9 (`_skill.cgi:219–224,260–283`, `_battle.cgi:1804–1822`):** Discovered in the previous-job loop (requiring `old_sp >= 90`; current SP does not substitute), and absent from `_is_magician_skill` so item249 doubles their MP cost even for magic-category seals 8/9.
- **Magic-sword conversion (`_skill.cgi:10171–10184`):** The `×1.2` multiplier and `direct = 1` override sit outside the physical-category guard, so item166's untyped conversion still receives them.
- **Seal3 and seal6 table-load capture (`_data.cgi:2213,2216`):** Seal3 captures the requester's weapon at table load; seal6 draws `int(rand(50) * -1)` (`-49..0`) once per table load despite text saying `-50〜0`.
- **Item167 EXP compounding (`_battle.cgi:90,1793–1802`, `vs_player.cgi:171–174`):** Item167 mutates the fallen row's `get_exp` in place before credit guards, so repeat defeats in multi-round arena compound the bonus.
- **Zero-HP automatic revival (`_battle.cgi:34–37`):** Automatic revival prevents defeat rewards even when recovery rounds to 0 HP.
- **Job table boundaries & dead branches (`_data.cgi:300`, `_skill.cgi:3241,3689,6525,6538–6542,7041,7465`):** Commented entries at `3241,3689` are excluded; `skill_88` (`7041`) and `skill_300` (`7465`) sit outside `@jobs` (`1..87`), so general random excludes them; job82 correlates table and position through the same residue (`(p-z) mod gcd(87,N) = 0`) and never generates table87; job81's `next if &is_bad_state('歌')` at `6525` is unreachable.
- **Job72 divisor global (`_skill.cgi:5459–5485`, `_battle.cgi:1170`, `_npc_action.cgi:97`):** `$_mp_num` is an unreset request global shared with nested callbacks and the same command's NPC response; an NPC's own wrapper never matches because `$com` is cleared.
- **Ban tick tail skip (`_battle.cgi:935–938,1137–1150`):** The ban tick sits inside the tail branch skipped by `$npc_turn_skip`, level-up, or an empty enemy list.

### Requester, assets, roster and encounters

- **Requester `%m` retained during `npc_turn` (`party.cgi:8–31`, `_npc_action.cgi:89–145`):** NPC dispatch switches `$m` without replacing `%m`, so NPC job78 purchases use the requester's wallet (`_skill.cgi:10284–10305`), `_add_party` uses requester level and item165 (`_skill.cgi:9808–9819`), job79's forward form checks requester `$m{icon}` (`_skill.cgi:6278–6292`), and ID-248 projectiles read requester `$m{lv}` (`_skill.cgi:414–434`, `_data.cgi:2013`).
- **Direct NPC book withdrawal (`_skill.cgi:6805–6815,6843–6853,10489–10535`, `_npc_action.cgi:313–318`, `_battle.cgi:1169–1178`):** Receives no selector, so the depot lookup sets `$mes` while leaving the NPC's MP charge and command save in place.
- **`send_item` & wallet cap timing (`system.cgi:71,818–837`):** `send_item` silently skips delivery if the actor-named depot file is missing even when the caller cleared the hand; intermediate wallet credits remain uncapped until `write_user` clamps the final durable balance.
- **Two-target book asymmetry (`_skill.cgi:6887–6897`):** Actor death after the first target skips the second callback, internal charge and book return; actor death during a normally returning second callback still charges and returns the book.
- **Tool213 persistent MaxHP (`_data.cgi:1879–1884`):** Compares strictly against frozen persistent requester `$m{mhp}`, not the temporary actor's MaxHP.
- **Dismissal save boundary (`_battle.cgi:486–493,518–529`):** Dismissal sets HP0 and NPC color while keeping request arrays until save, so a same-request revival can keep that participant on the NPC side after reload.
- **Request-lifetime `@enemys` (`_battle.cgi:486–493,935–938`, `_skill.cgi:894–900`):** `@enemys` keeps foes defeated during the request (so the last defeat can reach the late tail and job407 can use earlier-felled foes), and `mae`/front-back rebuilds include fallen opponents.
- **Supplied NPC maxima & conditional stages (`_npc_action.cgi:611–613`, `party2/stage/26.cgi:16–28`, `vs_monster.cgi:141,151`):** Supplied NPC maxima survive initial stat rolls (current HP can start below MaxHP); stage26 checks room-marker files in spring→summer→autumn→winter order regardless of calendar date; despite its name, `createExBossField` also runs on ordinary stage24 floor 10.
- **Duplicate NPC skill names (`_npc_action.cgi:182–224,313–322`):** Duplicate names retain their draw weight in `@npc_actions` while sharing the last eligible binding in `%npc_actions`.

### Entry-specific values, order and lifetime traps

- **Job83 hit cap (`_skill.cgi:6620–6630`):** Misplaced variable (`$ms{$hit}` instead of `$hit`) leaves actor accuracy uncapped at 99.
- **Job78 enhanced tool (`_skill.cgi:5988–6013,10196–10282`):** Table has 22 IDs where item84 is MP theft; dispatch leaves the numeric ID in `@_`, so the callee's `shift` reads it instead of the submitted target (item84 falls back to helper selection).
- **Job78 scavenging vs purchase (`_skill.cgi:6176–6196,10284–10305`):** Scavenging excludes helper-quest IDs by post-draw substring regex (becoming item0 without redraw); purchase excludes exact IDs before the draw.
- **ID-248 projectile (`_skill.cgi:414–434`, `_data.cgi:2013`):** Equipped extension and held tool share source ID 248 with distinct formulas, and the extension's poison tail targets the pre-damage `$y` rather than the damage-returned target.
- **Gems 103/104 (`_data.cgi:2196–2197`):** Despite poison-themed names/messages, they only subtract CMP when actor status is nonempty and never assign poison.
- **Coin, roulette & dice (`_skill.cgi:3317–3413`):** Coin uses current HP and base DF (`mdf`), roulette uses current HP and current DF; both dice skills draw three dice but use the first die for both hundreds and units.
- **Job22 recoil (`_skill.cgi:2149–2156,2180–2187`):** Recoil switches to post-hit caster HP unless post-hit caster HP > 999.
- **Job38 drain & job18 extension (`_skill.cgi:1970–1986,3058–3068`):** Job38 heals by pre-hit requested damage (not actual damage); job18 sums returned (capped/overflow) healing rather than actual HP gain.
- **Job47 wound strike (`_skill.cgi:3440–3448`):** Can produce zero (no-op) or negative power (hitting `_damage`'s 1-or-2 fallback) when HP exceeds MaxHP.
- **Job408 aura (`_skill.cgi:8324–8339`):** Can leave HP above the reduced MaxHP; single-target reduces the damage-returned recipient (including cover), whereas multi-target reduces every originally listed opponent even if blocked or redirected.
- **Job405 hits & field (`_skill.cgi:7903–7905,7968–7983`):** Normal and wounded holy hit 4 and 5 times; the field step ticks once when the 6–13 draw equals remaining turns instead of clearing, and smaller draws never expire.
- **Job402 CMP & charges (`_skill.cgi:7866–7884,9286–9287`):** `_st_down` skips the final floor clamp for `c_mp`; charge writes go to the first returned recipient even after redirection.
- **Job75.5 & job66.6 revival (`_battle.cgi:654`, `_skill.cgi:4911–4931,5791–5797`):** Job75.5 sets HP to pre-debit MP without a MaxHP clamp; job66.6 is allowed for a fallen actor (returning without revival or ban if the helper is missing/fallen) and can halve the helper's HP to 0 without defeat.
- **Copying MP floor (`_skill.cgi:700–725,2944–2964`):** Job36 and book211 floor copied MP at 50 even above MaxMP.
- **`@exx_bosses` & job407 (`party2/stage/25.cgi:263–283`, `_skill.cgi:10657–10666`):** `@exx_bosses` lists rewards, item246, crystals and MaxMP ignored by `_add_party`, and undeclared `$index` always picks entry 0.
- **Table-build captures (`_skill.cgi:5873–5875,5923–5983,6672–6709,7893`, `_npc_action.cgi:159`):** Job84's strike multiplier, job77's final-callback variant, group dance's MP cost (`12×party`), and job405's wounded variant (HP ≤ 50% before NPC start-of-action cures and poison) are captured at table construction, not execution.
- **Job405 wounded chain & renewal (`_skill.cgi:7955–7963,8049,8067`):** Wounded chain carries tension-scaled power (`×0.8`) across hits; renewal swaps side arrays so each random draw targets an opponent and a fallen draw heals the caster.
- **Item92 book fallback (`_data.cgi:1293`, `_skill.cgi:6872–6882`):** Item92 matches the book pattern without a book-table row, so double use falls back to table position 0.
- **Job98 vulnerability (`_skill.cgi:7386–7393`):** Applies vulnerability to every originally listed enemy, even if dead, redirected or blocked.
- **Deadly poison bypass (`_skill.cgi:3154–3166,7145–7157,7285–7296`):** Job42 collapse, job93 and job97 write deadly poison directly to the first resolved `$y` even when `_st_down` redirects or does nothing.
- **Post-defeat/reset stat restoration (`_battle.cgi:916–922`, `_skill.cgi:8090–8103`):** Job77/82/83 AT/AG/hit, job9 hit/DF and item206 tension restore even after defeat/reset; job403's three-hit callback leaves tension unrestored on death before hit 3.
- **Actor swap & job74 duel (`_skill.cgi:3745–3754,5609–5675,5873–5918`):** Possession and group dance swap the actor and must restore it even on failure; job74 swaps side arrays and indexes `@members` by `rand(@enemys)` even when `@enemys` is empty, and its HP restoration does not undo defeat, rewards or queued effects.
- **Reset-before-revive / HP-read (`_skill.cgi:3522–3535,8106–8118`):** Job48's extension resets members before reviving them (accessory callbacks run while fallen); job403 resets each enemy before reading its HP.
- **Calling & duplication quirks (`_skill.cgi:4542–4585,7000–7037,9935–9942`):** Duplication63 heals by pre-creation helper count; a present fallen named helper blocks `_search_job` appearance substitution; special87 checks growth even if its damage killed the summoner.
- **Form-switch registration (`_skill.cgi:173–217`):** Registers the reverse entry last, so it wins name-keyed discovery when both forms exist.
- **Direct HP0 / roster removal without defeat (`_skill.cgi:7184–7189,7410–7412,7984–7989,10656–10690`):** NPC job95 summon has no enemy-count guard; job99 escape and job405 renewal write HP=0 without defeat, reward or roster removal; job407 removes side members including caster without defeat or reward.
