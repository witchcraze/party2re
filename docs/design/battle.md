# Battle System Design

## Purpose

This document records the game rules of the Battle component (`internal/core/battle`): legacy evidence, approved decisions and open gaps.

Battle is an independent, reusable domain component. It resolves combat between participants and determines outcomes without knowing why the battle was started (e.g., adventure quest, arena, dungeon, boss, or guild battle).

Domain contracts and formulas are owned by the code and tests under `internal/core/battle` and `internal/battle`; generated combat messages belong to `internal/api/http`.

Evidence paths are under `party2/lib/` at revision `ff97fc549932a146cc945d7edf71b44c868a840e` unless stated otherwise. Numeric item, gem and job references are provenance identifiers, not authorization to reuse distinctive display names.

## Batch resolver

The batch resolver (`ResolvePartyBattle`) is the automatic, agility-ordered resolver used by non-interactive combat modes. It is not the original command-by-command normal-adventure combat (`_battle.cgi`, `_skill.cgi`); see [Adventure](adventure.md#original-interaction-contract-and-reconstruction-target). Reconstruction reuses verified combat effects, but not the batch action selection, agility round order or automatic termination as the interaction rule.

Legacy rules the batch resolver preserves:

- Virulent poison (劇毒) deals 10% MaxHP (capped at 950–1049 when >999) to every other afflicted living party member on each ally action (`_battle.cgi:792–807`), then to the afflicted actor (`_battle.cgi:810`); no natural cure.
- Deadly poison (猛毒) deals the same damage to the actor at the end of its own turn (`_battle.cgi:810`); no natural cure.
- Poison (毒) deals the same damage at the end of the actor's turn and then cures at 1/5 if the actor is alive (`_battle.cgi:840`).

Known differences of the batch resolver, outside the explicit-action reconstruction:

- Revival uses `CheckRevival`'s ability-based approximation (fixed undying recovery, quarter-HP item193, trigger consumption). The explicit engine uses [the ordered revival contract](#resources-revival-and-roster-changes).
- The 100-iteration draw is a safeguard, not a legacy termination rule; an interactive encounter must not inherit it or any other fictional operation timeout.
- Cursed actors skip current/previous-job and custom skills without MP/CMP debit. Holding item249 applies the per-entry magician-name classification (`_battle.cgi:764–780,1804–1825`; `_skill.cgi:68–77,263–273`) rather than halving every magic-category skill.

Magic rules shared with the explicit engine (`_skill.cgi:8811–8823,9081–9135,9954–10144`):

- Magic attacks use direct base power without physical attack scaling and bypass defense. Item149 (×1.1 direct) skips the tension multiplier and keeps tension; item143 doubles (truncated) when power <300; a `kinju` target takes ×1.25; item144 scales area hits ×1.3 when modified power <300. Tension is consumed on the first effective hit. Successive area targets decay ×0.85 unless item144 is held with initial power ≤300.
- Magic healing applies item146 (×1.8), item256 (×1.2 plus living-ally splash capped at 30% of the primary target's MaxHP), caster `sabaku` (×0.7–0.9) and target virulent-poison truncation `int(v×0.1)` before variance and tension, then resets tension to 1 regardless of item149.
- A magic category seal cures at 25%; on failure MP is still debited and the effect aborts without consuming tension.

## Explicit-action resumption requirements

Normal Adventure needs a feature-independent explicit actor/action/target step with complete resumable effect state (#1325 decision). It does not change the batch contract for other producers. Adventure owns storage, admission, room progress, clock eligibility and reward settlement; core battle owns combat validation/effects and structured resulting facts.

| Concern | Legacy evidence and required continuation state |
| --- | --- |
| Action eligibility | `_battle.cgi:453–468,640–644,1174–1178`: per-actor previous-action time and room speed, accepted at the exact interval boundary. No all-player barrier or automatic action when due |
| Action/target validation | `_skill.cgi:set_action` (`22–79,85–283,286–309`) derives current/previous-job and custom choices from actor resources and situation; `_battle.cgi:561–575,640–675,761–789` dispatches the choice and charges resources. Skill-specific target helpers remain authoritative; the batch lowest-HP selection is not a user target |
| NPC response | `_battle.cgi:1169–1171`, `_npc_action.cgi:89–155`: inspect living enemies in persisted order, skip actors below their interval, process at most one eligible NPC and preserve resulting order/timestamps. Suppression and additional effects belong to the submitted operation, not extra whole-party rounds |

### Shared continuation rules

These rules apply to every callback family below; sections do not repeat them.

- **Whole-effect admission.** An action is available only when its whole reachable effect has an evidenced native implementation: callback-specific targets, resources, resets, death/revival, roster mutations and durable side effects. Learning, shop or synthesis availability does not certify a battle effect, and shared helper presence does not certify concrete entries. Unknown effects never become ordinary attacks; an empty custom action never spends CMP. The gate applies to player, helper and ordinary-enemy actions, including random or delegated invocation. Missing behavior remains a cutover prerequisite, never a permanent omission.
- **Preflight and execution.** Before costs, RNG or mutation, the operation checks registration for all reachable descendants and validates effects reached in the current state. Missing entries reject the enclosing choice without narrowing its draw pool. **Decision (2026-11-17, #1733)**. Later slots are validated in source order against the state left by earlier slots, since predicting those effects only moved the rejection point. A rejection restores battle state and callback context, and the consumer commits nothing. **Decision (2026-11-30, #2659)**.
- **Ordered tables.** Job tables keep every original position, including positions owned by other sections (wallet, inspection, field, book, revival, arithmetic). Registering one family never overwrites another family's binding.
- **Costs.** A supported action with no eligible target is an accepted no-effect action. The consumer charges ordinary costs after the callback, including no-effect and caster death, unless the callback reports `$mes`. Random/tool MP restoration and delegated extended debits follow [random and delegated invocation](#random-and-delegated-job-closure).
- **Persistence.** All behaviorally relevant facts survive serialize/reload: ordered participants, resources, item instances/consumption, banishment, crystal drops, temporary/extended effects, tension/hit, CMP recharge, room skill bans, per-side history and temporary/default/anti fields. Persist encounter identities and randomized outcomes already produced; retries read committed results rather than rerolling. Save the frozen input and resulting facts with the consumer's receipt, rebuild runtime ports on reload, and return the saved receipt on retry without re-executing callbacks. Neither the RNG nor deferred executable work is saved.

### Operation boundaries

Normal-action temporary expiry preserves the player mirror-sharing/item163 exceptions and consumes the original random draw even for empty temporary state. Reflection/cover redirects persist; only one-hit defense is consumed at its damage-helper point. Reset restores tension1/hit95 and clears status/effects, then reapplies current equipment separately for requester, actor and target; a cached encounter-start profile cannot replace equipment callbacks. HP/MP/CMP, consumed items, bans and history survive reset. Explicit advance performs the first living item188 holder's ally revival pass, resets members with current equipment, reapplies living holders' revival temporary effect, and clears temporary/anti fields while retaining the default.

### Normal-adventure action and target matrix

This is family-level reconciliation, not certification of every callback. The user selected preservation of original behavior in #1327 on 2026-10-12. Adventure owns [discovery and operation admission](adventure.md#normal-run-operation-discovery).

| Action/effect family | Dispatch and target/resource evidence | State/lifetime and open gate |
| --- | --- | --- |
| Normal attack | `_skill.cgi:106–113,863–884` → `kougeki` → `_damage` → `_check_enemy`. Seal 10's second invocation inherits the argument list after `kougeki` consumes the submitted target | HP, MP for relevant seals, tension/hit, death/revival/drop facts |
| Defend and tension | `_skill.cgi:115–122,942–978`: self, zero listed MP; tension blocked by binding, follows staged values and level/equipment conditions | Defend uses temporary state; tension is consumed by helpers/reset, not a permanent attack buff |
| Current/previous-job skills | `set_action:35–104,260–283` dynamically calls `skill_<job>` then its callback. SP, extended-skill/equipment, curse and MP gates; previous-job SP is independent; duplicate candidates are deduplicated | Item249 doubles listed MP for skills absent from the magician-name list and halves (truncated) for listed ones, e.g. heal30 3→6, magic20 2→1, wave25 5→2 |
| Equipment extensions, books and weapon-seal commands | `_skill.cgi:124–145,219–224`, `@extend_skill_item:321`, `@booK_skill_item:479`; equipped-item/seal predicates add callbacks to the previous-job admission loop | Callbacks can change temporary effects, resources, roster or inventory. [Equipped extension](#equipped-extension-callbacks) and [book](#book-callbacks) discovery has neither SP nor curse gates |
| Custom gem skill | `set_action:288–309`: unique custom name, at least one gem, sufficient CMP, not cursed. Missing target defaults to actor; each gem uses its own target helpers | Ordered gem effects stop after actor death; `_battle.cgi:787–789` charges CMP |
| Combat tool | `set_action:150–151` → `dougu:758–764` → `_data.cgi` item callback; usage category 1, missing target defaults to actor, callback-specific targeting | Successful callback clears the held item; an error does not consume it. Not every tool is a generic heal/buff/damage |
| Between-encounter recovery, transformation and calling | `set_action:166–217,226–258`: no enemies, job/SP/curse/equipment gates; survival recovery 10 MP, forward transformation 10 MP, reverse 0; calling takes job callbacks | HP, transformed current/previous job, helper membership and randomized stats survive requests. Generic reset does not undo transformation |
| Revival and fallen self action | See the [revival contract](#resources-revival-and-roster-changes) for the designated-helper no-effect case and the fallen-actor exception | The ordinary selection gate and intrinsic callback have separate responsibilities |
| Additional submission and random invocation | `_battle.cgi:565,574–575,780–785,1084–1088`; `_skill.cgi:_yubiwofuru:9773–9787` selects a non-extended job callback | The second action is not another player turn/NPC round. Random callback restores MP only when its effect lowered it |
| Ordinary enemies and stage bosses | `_npc_action.cgi:89–155,158–495,600–681`: full supplied payloads, ordered eligible NPC and random current/previous-job/custom choice | Adventure freezes source templates and rolls |

Player listed MP admission uses the item249 modifier; execution charges after the callback unless it reports `$mes` (`set_action:68–79,263–283`, `_battle.cgi:761–778`). Calling with item165 overrides the charged cost to zero. Callback-internal costs are separate. NPC cost handling (`_npc_action.cgi:177–224,313–322`) is its own path. A no-effect return alone is not a resource-validation failure.

Target rules are per helper, not one global living-target filter:

| Target path | Original rule and reconstruction contract |
| --- | --- |
| Ally helper `_check_party:9615–9648` | Omitted/unknown legacy name or wrong-side reference chooses a random ally; a fallen selection becomes self except for revival. Temporary effects may redirect target/value. Revival callbacks require a fallen target |
| Enemy helper `_check_enemy:9654–9715` | No enemies reports failure; omitted/unknown name or same-side reference chooses a random enemy. Outside confusion, a fallen selected target returns without effect. Temporary defense/cover/reflection and special phantom fields may redirect |
| Confusion | Helper-specific selection uses `@members`, not a living-opponents/lowest-HP filter; actor inclusion, repeated draws and fallen handling differ between helpers. Special-field variants need certification before being advertised |
| Group/self/direct callback | Group helpers iterate preserved party/enemy order; e.g. `_damages:8807–8823` reduces successive power and stops on actor death. Self actions ignore enemy selection. Direct assignments and two-target books are traced individually |
| Native ID boundary | Preserve original wrong-side fallback **within the current encounter**. Omission is an intentional input, never filled from UI navigation. A native ID outside the encounter or from an obsolete encounter is rejected before mutation as an invalid reference. A member becoming fallen uses the action's fallen-target rule, not a blanket stale-ID rejection |

### Ordinary NPC and stage boss state

**NPC order decision:** preserve the original head rotation, including skipped heads. For enemy order `[A,B,C]`, when A is not interval-ready and B acts, the result is `[B,C,A]`, not `[A,C,B]`. Only B's action timestamp changes. With no eligible living NPC, no rotation occurs. Selection is `_npc_action.cgi:90–92`; rotation is `149–153`. Persist semantic order independently of SQL lock order.

Adventure's ordinary tables retain all 315 source template sites (74 boss, 241 monster), including branch order and weighted appearances. Stage15 copies each ordered ally's jobs/current stats and maximum resources, and generates ten monster slots with jobs 0–87 and previous job 36/SP999. Preserve the complete generated summon pool as well as selected enemies. Stage25 chooses one of three three-boss rosters; stage26 uses room-marker priority spring/summer/autumn/winter, defaulting to spring. Reload never selects a branch or rolls stats again. Ordinary stage23 has the job21/SP10/MP30 boss; job406 is EX-only (`stage/15.cgi:13–66`; `25.cgi:16–204`; `26.cgi:16–28,623–1218`; `23.cgi:15–55`). The floor-12 EX tables (`@ex_bosses`, stages 22–25 and each stage26 season) use the same template conventions, boss scaling and summon pool; colliding source names share the ordinary encounter identity.

Initialization rolls each current stat as floor(base×(0.9+rand(0.3)+(party size−2)×0.1)); supplied nonzero maxima win. Hard ordinary monsters scale SP, previous SP and rewards by 1.5 before stat rolls. Custom CMP cost uses occupied slots, including duplicates, with the 1/1.1/1.2 multiplier for one/two/three slots.

Ordinary stage24 floor10 applies the special party caps (HP/MP maxima 999, base stats 255, doubled for over-level actors), then shared equipment reset; it does not install an EX default field. Adventure owns [travel and EX progression](adventure.md#combat-travel-and-encounter-replacement), including tool150's all-member reset. Curse/specter hooks require a reachable producer; numeric ordinary stages supply none, and unsupported specter payloads remain gated.

### Effect lifetime

| State / trigger | Required original behavior and evidence |
| --- | --- |
| Reset / death / advance | `reset_status:1390–1408` clears status/tmp/extended/tension/hit, recalculates stats and reapplies equipment effects. `reset_status_all:1411–1428` can revive fallen allies via item188 before reset. `vs_monster.cgi:74–76` resets and deletes temporary/anti fields on explicit advance. HP/MP, consumed items and earned assets are not restored |
| Summons, transformed jobs, ordinary boss payloads | `_add_party:9793–9828` creates ordered allies with rolled stats; `add_boss:600–633` initializes full supplied attributes and gem cost. NPC curse and specter/absorber hooks (`116–135,471–491`) change state/roster/resources |

### Dynamic effects and catalog admission

Definitions map catalog IDs to validated native payloads; learning or commerce definitions cannot create combat entries by matching kind strings. Occupied custom slots hydrate in original order, including duplicates, only when every slot passes; otherwise the whole custom choice is omitted. Discovery and submission derive from the same server-owned definitions; client-submitted payloads are never trusted.

Ordinary held tools keep the distinct tool helper category: HP and MP tools use their recovery helpers; damage tools supply fixed base power rather than adding actor attack. Omitted held-tool selectors default to self; ambient-cursor bodies use the request cursor. Temporary assignments keep each body's living guard, stat-helper return and order. Full reset reapplies equipment to every ordered member, including fallen members, before refilling maxima (`_data.cgi:623–1340,1527–1535,1641–1675,1879–1889`; `_skill.cgi:dougu:758–764`; `_battle.cgi:reset_status_all:1411–1431`).

Tool213 compares strictly against frozen persistent requester MaxHP, not the temporary actor's MaxHP.

| Dispatch | Enduring behavior / effect boundary | Evidence |
| --- | --- | --- |
| Equipped extensions | Ten entries require the designated held item: helper-stat combination, agility burst/reset, reflection sharing with party healing, interception, summoning, incense, job-dependent projectile/poison, healing with regeneration, extended combat state, and full revival with curse. Costs 30,30,12,5,30,5,2,37,10,0 MP. Admission uses the previous-job loop | `_skill.cgi:124–145,260–283,321–477` |
| Books | 27 callbacks: healing, revival, reflection, proportional defense/agility/attack buffs, cures, damage/status, copying another participant and full party healing. Selected heal/buff/damage bases get ×1.5 in the library field (not a universal book multiplier). Full single revival and full party healing seal the caster's magic outside that field | `_skill.cgi:479–736` |
| Weapon seals | Active seals 7/8/9 require previous-job SP ≥90 and 40/27/40 MP, all-enemy base damage 180 breath/160 magic/180 magic (categories, not elements). Seal 10 invokes ordinary attack twice; passive seals 11/12 follow their attack hooks | `_data.cgi:2209–2230`; `_skill.cgi:106–112,219–224,260–283` |
| Combat tools | Only usage category 1 supplies the tool command, including outside an encounter. A missing argument defaults to self; the callback interprets it as participant, job, destination or floor. Clear the held tool only when the callback returns without error; no-effect can consume it | `_skill.cgi:150–151,758–764`; `_data.cgi:619–2083` |
| Two-target book use | The same participant may be chosen twice. Death after the first callback skips the second, internal charge and return. After a normally returning second callback, charge and return even if the actor died during it. One-target use does not return the book | `_skill.cgi:6868–6897,10538–10557` |

Active weapon seals are player-only: discovery and submission require an equipped weapon, its matching seal, enemies, no curse, previous-job SP ≥90 and affordable MP; current-job SP does not substitute. All three names are absent from the item249 magician-name list, so item249 **doubles** their cost (`_battle.cgi:1804–1825`). MP is debited after the callback with the discovery cost (`_battle.cgi:761–778`). Magic absorption recovers MP at target resolution before HP damage or defeat. NPC selection appends job callbacks without the seal additions (`_npc_action.cgi:156–218`).

#### Combat books, stored tools and purchases

NPC dispatch switches the combat actor and sides while retaining the requesting player's wallet and user ID (`party.cgi:8–31`; `_npc_action.cgi:89–145`). Job78 can buy a tool for the NPC's combat hand using that wallet (`_skill.cgi:10284–10305`).

Direct NPC book withdrawal receives no selector. The depot lookup's selection message leaves the NPC's MP charge and command save in place (`_skill.cgi:6805–6815,6843–6853,10489–10535`; `_npc_action.cgi:313–318`; `_battle.cgi:1169–1178`).

`send_item` silently skips delivery if the actor-named depot file is absent, even when the caller clears the hand (`system.cgi:818–837`). Native return and exchange follow the [delivery capacity contract](depot.md#delivery-capacity-by-caller). Double use requires two scoped participant IDs in place of the source's member scan (`_skill.cgi:10538–10557`).

Intermediate wallet credits are uncapped until the final durable balance is written (`system.cgi:71`). See the [Adventure command boundary](../architecture/transient-run-state.md#one-command-one-bounded-sql-transaction).

#### Random and delegated job closure

The draw is over **job tables and ordered callback positions**, not distinct names, learned skills or native definitions. The player table ends at job87 (`_data.cgi:12–301`). Job73 supplies a generated view of another table, not an independent catalog. Commented entries at `_skill.cgi:3241,3689` are excluded.

General random invocation draws each job1..87 with equal probability, then a position in that job's table. Extended positions are redrawn within the same table; repeated names remain separate positions, so callbacks in differently sized tables have different probabilities. No concrete table or job73 proxy is empty or all-extended at this revision. The helper has an accepted empty-table no-effect branch; an all-extended table would never finish selection, so a future such table needs an explicit decision, not a retry limit or supported-only pool. Tool84 has no empty-table guard and no extended-entry exclusion (`_data.cgi:1260–1264`).

| Indirect edge | Required context, target and resource behavior | Evidence |
| --- | --- | --- |
| Job73 table proxy | Use `(AT+DF+AG)%73`, replacing zero with job8. Keep the actual actor's jobs, stats, held items and role; selecting a table does not change the actor's job | `_skill.cgi:5583–5588` |
| Job82 generated entry | Select table `(AT+DF+AG+member count)%87`, replacing 0, 73, 82 with 8; select the position by the same sum modulo that table's size. Extended entries are included. The generated callback checks its child's listed MP internally, even under random invocation, and does not subtract it | `_skill.cgi:6537–6550` |
| Recursive random | Job55/56 callbacks and a branch of calling-job80's special command reach the general random helper. Job79's NPC callback draws again if alive after the first draw. Coverage is a transitive graph, including cycles | `_skill.cgi:3860,3886,6257–6262,6381–6419` |
| Extended gem86 | Inspect only the current table's last position. A last extended entry returns handled even when SP/MP prevents execution; only unhandled falls back to the previous job. On execution subtract listed MP **after** the callback, clamped at zero. Job73 always reports handled: at MP>0 increase AT by party count when AT<999, then subtract 1 MP; MP0 blocks fallback too. No equipment gate | `_skill.cgi:10841–10877` |
| Calling gems87–92 | Prefer a calling previous job, otherwise current job, even if the preferred callback has no usable helper. Named commands choose the first matching table entry. Gem92 chooses the first ordinary entry excluding the five command names. No SP or listed-MP charge; internal gates and side effects apply | `_skill.cgi:738–753,10879–10918`; `_data.cgi:2175–2180` |
| Arithmetic and discovered-command delegation | Job72 selects a divisor-dependent effect from the discovered action map and submitted text; job31 has fixed-divisor and HP digit-reversal callbacks. See the [arithmetic contract](#arithmetic-selectors-and-digit-reversal) | `_skill.cgi:2653–2713,5450–5581` |
| Transformed tables | Copying job pairs and job82's form change affect later table construction. Temporary job300 has four ordinary entries but is outside the general-random job draw. Tool84 can select its current-job table; do not extend the general pool to 300 or infer job88 reachability from a declared routine | `_skill.cgi:2944–2964,6593–6610,7465–7532` |

Job82's table and position are correlated through the same sum. For a table of size `N` selected by residue `z` modulo 87, position `p` is reachable only when `(p-z) mod gcd(87,N) = 0`. Job8 also accepts the remapped residues 0, 73, 82. Table87 is never generated by this selector, although general random can draw it. This restriction removes no position from its original table or other paths. Capture the selected child's identity and listed MP when constructing the entry; do not redraw (`_skill.cgi:6537–6550`).

Ordinary job73 discovery adds a separate item158 command for the current or previous job73 with nonzero corresponding SP. Its listed MP is 1; when AT<999 the body adds party size without clamping to 999. This is distinct from the proxy table and from gem86's always-handled job73 branch, which has no item/SP gate (`_skill.cgi:35–56,86–104,10841–10877`).

Bare Perl callback invocation forwards the caller's remaining arguments, so random invocation does not universally discard its target: tool84/85 receive the tool argument (default self), gem83 the resolved custom target, and nested callbacks may already have consumed an argument. Gem86 and calling helpers pass an explicit target. Current/previous discovery assigns a name-keyed action map in order, where a later same-name entry overwrites the value; random positional and delegated first-match selection must not use this last-write lookup (`_skill.cgi:35–104,260–309,758–764,9773–9787,10887–10918`; `_data.cgi:1260–1264,2171,2174–2180`). Each custom slot starts with its own copy of the outer resolved target; later slots stop after actor death while accepted roster and resource changes survive.

Calling jobs are exactly 59–69, 71, 80, 87. Summon and dismiss address their named helper; attack commands temporarily change the acting participant, while many special commands use helper stats with the summoner still acting. A missing named helper can fall back to the first matching **appearance** in party order; `_search_job` excludes self and mixed forms and does not search job IDs. A present but fallen named helper does not fall back. Summon branches, merge, duplication, growth and cross-actor restoration use the [shared roster operations](#summoned-roster-and-helper-commands). Legacy appearance paths identify branch evidence only; native assets are newly authored (`_skill.cgi:4029–5447,6307–6467,6904–7038,9793–9828,9935–9942,10627–10650`).

Neither the random wrapper nor tool84 applies SP, admission or listed-MP charging to the selected callback; both restore only the invoking actor's MP decrease after a normally returning callback (`_data.cgi:1255–1267,2171`). They preserve increases, other actors' MP changes, actor death, HP, statuses, field state, ordered roster, held items, money and room transitions. Internal MP checks (job82's generated entry, job86's two-target book use) are not waived. Job callbacks keep their [requester asset context](#combat-books-stored-tools-and-purchases) and [Adventure room/order rules](adventure.md#combat-travel-and-encounter-replacement).

The ban tick sits inside the tail branch that `$npc_turn_skip`, a level-up or an empty enemy list skips (`_battle.cgi:935–938,1137–1150`). A suppressing callback's own ban survives its action, so time keeps 4 and job86.3 keeps 2 until a later eligible tail.

Selected bindings save their resolved identity with frozen command input: job82's child ID and listed MP, and variant IDs such as 77.4/79.3, survive later stat changes and reload. Admission traverses recursive random, generated, book/tool and helper edges, including cycles, and covers contexts reachable after earlier effects (copied jobs, job300). An unusable gem86 last entry and job73's MP0 case remain handled no-effect without requiring skipped callback context. Admission never samples a branch, accumulates alternative targets as simultaneous effects or substitutes a smaller random pool. Job81's song category always passes `is_bad_state`; the apparent rejection at 6525 is unreachable.

#### Arithmetic selectors and digit reversal

Evidence: `_skill.cgi:2653–2713,5450–5581`. These callbacks check the acting participant's magic seal, then write directly to the ordered member list of both sides, bypassing target redirection, immunity, damage/healing modifiers, tension, darkness recoil and damage/risk/helper counters. Member order is captured at callback entry, while HP/MP eligibility is reread after each defeat hook. Job31 digit reversal alone takes a target: a supplied participant on either side is used directly, even when fallen; only an absent one falls back to the untyped ally choice. Negative two/three-character HP strings remain unsupported.

Job72's divisor wrappers parse the second `＠×…` command from the submitted text and resolve it against the complete discovered name map, where the last matching entry wins; positional random and first-match delegation never repeat this lookup. No match is an accepted failed cast. A discovered unsupported last-match child rejects the whole selector, even when an earlier duplicate is supported. The divisor is a request global set only by a wrapper with a matched child and never reset: nested callbacks and the NPC response of the same command (`_battle.cgi:1170`) continue from it, and it is never saved. An NPC's own wrapper never matches, because the NPC turn clears the submitted text (`_npc_action.cgi:95–97`). A direct effect entry without one still checks the magic state, then fails to cast.

#### Shared modifiers and callback outcomes

Evidence: `_skill.cgi:8807–9770,9948–10194,10384–10430,10559–10624,11035–11104`; `_battle.cgi:28–142,748–1178,1390–1428,1715–1759,1855–1873`. Callback guards, coefficients and tails remain part of each entry's support boundary.

**Categories.** Callback category (physical, magic, breath, dance, song or untyped) is independent of element and of direct/normal-attack flags. Category seals check only magic/dance/physical, each with a fresh 1/4 cure attempt. Enemy-side category conversion precedes that check: item166, eligible noncustom magic-sword commands, then seal12 with its 3 MP charge. The magic-sword multiplier and replacement of trailing arguments with direct1 apply to every category on that whitelist; only its physical-to-magic conversion is category-dependent (`10171–10184`), so item166's untyped result still receives the multiplier. An elemental multiplier cannot replace these rules. Status/death gem and projectile bodies convert symbolic payloads to zero arithmetically, including seal12's 3 MP charge before later helper gates.

**Targets and temporaries.** Resolve the target before applying its temporary effect once. Cover selects the first same-side covering member, without a living filter. Defense/reduction/double can modify numeric healing or buff coefficients as well as damage; symbolic payloads bypass numeric multipliers. Matching reflection redirects to the actor (item163 doubles nonzero numeric payloads), nullification sets zero, and deflection/phantom use their own ordered draws. Magic absorption adds capped MP but does **not** cancel the incoming effect. Ordinary ally resolution redirects fallen to actor except revival; confusion has different member-selection predicates.

A resolved target means the helper returned a continuation, not that an effect applied. Ordinary fallen enemy or sealed-category rejection returns unresolved; a resolved zero payload stays zero for the consuming helper's early return, without a new minimum damage floor. Category cures and item195 activation remain observable even on later helper rejection. The two enemy-confusion replacements use the full saved member order, including fallen/self, and keep the special boss marker's continuous >1 gate.

Spell helpers keep incoming values when a temporary has no replacement. Tool HP/MP hooks instead use tuple assignment and can observe an absent payload after cover or an absent pair after an unknown temporary; disabling the hook skips it (`10559–10584`). Tools do not acquire spell category checks or fallback rules. Seal12 subtracts 3 MP with a zero floor before later helper gates; absorption adds MP to the temporary's owner (MaxMP clamp) before the incoming effect continues, even if a later phantom-field redirect changes the final target. Symbolic magic restores 30..49 MP; den reduces this to `floor(recovery * 0.025) + 1`, and an actor's Phantom skips the target temporary (`_skill.cgi:9542–9555,9695–9715`). Phantom-field identities come from the roster owner, including its matching-copy predicate and ordered candidates; display names never substitute for encounter identities.

**Healing and stats.** Stat-up uses equipment-free base stats with a 2.5× cap (self164, or self183 AG: 3×); stat-down uses current stats with the source immunities, 20% base floors and hit50. Returned cap/binding tuples are unapplied. Effect counters and activation flags belong to one submitted operation; resources, tension, temporary effects and base stats persist.

Healing order: target resolution, item146/256/148 modifiers, the special-boss marker exception, shared modifiers, rage removal, random variation, tension consumption, cap, single-only item256 splash and sanctuary overflow. A full target still consumes tension; a modifier-zero return does not. Tool healing has its own living precheck and optional untyped tuple hook, then randomness and cap; no tension/shared-modifier/overflow pipeline. A cover hook may return only a target (zero power); a hook returning no target addresses an unrepresented empty record and stays rejected. The shared nondamage modifier segment includes item186's tool heal before items144/239 and the bound/poison recovery modifiers; MP owners reuse it without HP writes.

**Damage.** Resolve targets and temporary redirects first, return on zero, count the invocation, redirect a fallen continuation to the actor, consume one-hit defense, then test physical hit/evasion. The accuracy comparison is strict (`hit < draw×100`); the hit and agility draws precede the binding/forbidden-status and weapon63 exceptions. Critical power is current AT×0.75 at the normal-attack producer, not a helper multiplier, and direct alone does not skip hit checks.

Damage modifiers follow `_skill.cgi:9948–10129`: strict magic143 and area144 thresholds, independent direct/normal predicates, and item239's second/third/fourth invocation bonuses only outside area damage. Purification resets after modifiers while preserving target status/tension. The defense term uses resolved current DF **plus separately evaluated armor DF**, then attacker 181/187 and target 162 rules. Tension precedes mitigation; item149 instead modifies base power and keeps tension. Direct bypasses mitigation except physical against item162 or baseDF>999. Random variation is applied once; only a result below 1 draws the 1-or-2 fallback. Damage activates item185/195 before defeat, then surviving physical item162 defense increase takes precedence over interception. Interception is an untyped, direct, nonlethal tool hit that consumes one-hit defense and decrements even when blocked; it neither counts another damage invocation nor inherits the physical category. Darkness records the first eligible hit before seal11's reset, which preserves target tension. Only equipped weapon/armor/accessory identities activate these modifiers, not bag contents; evaluated gear terms are not redrawn from current buffs.

The damage executor updates the operation's damage count after its target/error/zero gates (`_skill.cgi:8826–8831`), including misses; the stat helper does not count again, and later item239 zeroing and item256 splash read that count.

Unsupported contexts are rejected before costs, state or RNG, including an absent target that boss-field confusion can keep and reachable deflection into an unrepresented empty side (deflection on an unreachable participant, or after single-evaluation cover/reflection redirects, stays supported).

Distinguish helper rejection, accepted no-effect, actual application and failure. Legacy returned tuples and invocation counters do not establish success: stat-up at cap/bound target returns a tuple, failed status can return a tuple, and damage counts before one-hit defense/miss. Zero modifier returns can suppress tension use and all later damage tails. Area damage's initial modifier evaluation, roster order, actor-death break and conditional item144 decay threshold (≤300) stay distinct from independent repeated single hits.

**Status and death.** Instant death uses currentHP>999 or baseDF>999 immunity and probability≥draw; status uses NPC **MaxHP**>999 versus player **currentHP**>999, baseDF>999, and probability>draw. Den's bypass applies only to the player threshold branch. Item161 tension≥5 and weapon68+armor53 supply separate gates. Cure requires a living resolved target and matching status; deadly-poison cure also clears ordinary/virulent poison. A hook's existence does not import its map17-only producers into ordinary stages. Status probability goes through the shared nondamage segment while the symbolic effect keeps target redirection; a zero modified death probability still succeeds at draw 0. Status checks the equipment pair before the tension shield; death checks the shield before drawing. Plural loops visit every ordered enemy without area damage's actor-death break. Gem62 resolves once to read current status and again inside the cure helper.

**Reset** clears transient state, rebuilds equipped stats, **reapplies type3 accessory, weapon revision and seal effects**, then floors agility. It does not generically restore HP/MP, but an accessory can. Revival precedence, item consumption and post-reset death attacks use the same defeat/reset path; dispel need not leave empty state or unequipped stats. The source's 117 category3 identities are recognized, including empty callbacks; item110 stays rejected in living and fallen contexts. Appraisal callbacks251–255 still consume their discarded-result draw. Seal3's requester weapon coefficient and seal6's one table-load random weight are captured per request. Weapon69/70 use requester level capped 99, while 71 uses raw 50/75 thresholds and the reset target's actual item158/240–242 accessory or the **current actor's** awakening (a target's awakening was already cleared by its own reset). Accessory159 also updates the operation cursor. Job35.1 resets every ordered member, including fallen and both sides, restoring each member's saved tension.

**Defeat** composes automatic revival, the same equipment reset, the post-reset item212 tool strike and same-side item212 inheritance, then the NPC/self reward guard. Inheritance includes fallen holders: party stats cap 999, enemy stats do not. The source death-mark temporary survives final defeat. Reward callbacks are owned outside core and run only after those hooks; fortress runs after rewards using the battle-load field snapshot and current anti-field. Callback failure stops later hooks. A reachable recursive item212 closure without a finite supported continuation stays rejected, as does an item212 helper path that returns no target (its tool continuation addresses an unrepresented empty record). Item193 consumption and item260's second cursed defeat reuse automatic revival (`_battle.cgi:28–142,282–303,1390–1428,1726–1759`; `_data.cgi` category3 callbacks).

**Fields.** Named-field reads and eligible field tails have different predicates: tails check before **or** after field name, response eligibility (or PvP), no anti-field and no suppression, while helper modifiers often read the name without an anti check. Sanctuary, seal, den, phantom and fortress require certified producers as well as consumers; no ordinary-run fortress producer is certified. Snow has no evidenced shared numeric modifier. Field tails are not a global round/end-turn hook and do not change the batch engine's elemental fields.

**Recoil.** Immediate recoil and deferred darkness debit are different operations. `_risk` counts, rounds value+1, and item160 can turn it into recovery/cure/AT; `__risk` only debits a living actor nonlethally. Darkness queues the first hit's half damage capped at 500; a prior immediate recoil removes that queued entry. Gems101/102 register bare code references, but every reachable queue lookup or execution dereferences hash fields and fails, so no successful execution exists at the reference revision. Native admission rejects the entire invoking entry instead of reproducing partial CGI failure. Repairing the representation requires an explicit gameplay decision; these gems stay unavailable.

### Equipped extension callbacks

Eight bodies at `_skill.cgi:322–460`; positions 244 and 261 belong to the roster and revival owners. Listing needs enemies, the equipped item and MP (doubled by item249, since no name here is on the magician list), but no SP or uncursed actor, and these entries never join NPC or job tables (`_skill.cgi:34,124–134,260–284`).

### Book callbacks

The book table (`_skill.cgi:479–735`), except revival 173/196 and copy 211, which have their own owners. Ordinary listing uses the equipped-extension gates above: the held book, enemies and MP, but no SP or uncursed actor (`_skill.cgi:34,136–145,260–283`). Indirect invocation, including job86's double use, runs the same body without these gates or costs.

#### Callback context and failure admission

**Decision:** preserve evidenced bindings and reject broken or unrepresented contexts; no gameplay repair is approved.

Keep the requesting player's data, current effect actor, submitted target, resolved target, callback category and operation-entry field snapshot distinct. An NPC/helper can temporarily become actor without changing the requesting player. A caller's lexical variable is not inherited by a separately declared callback, and a loop-local variable does not become ambient after the loop. Native state expresses only the evidenced context; it does not emulate CGI globals.

| Gate and evidence | Preserved rule |
| --- | --- |
| Extension201, `_skill.cgi:343–358` | Damage uses the submitted target. Afterwards agility is written through the then-current package target cursor, independently of the returned damage target, followed by actor agility reset. Item159 reset can change that cursor during damage. A missing cursor addresses an empty-key record in Perl, not self. Reject any invocation whose cursor provenance/state is unrepresented, including indirect closures |
| Job78 ordering, `_skill.cgi:6145–6174` | The initializer reads the package cursor before declaring its local returned target; the submitted target is ignored. The [room/order contract](adventure.md#combat-travel-and-encounter-replacement) keeps its misfire, direct breath50 and returned-target reorder guards. An absent cursor uses ordinary fallback; unrepresented provenance rejects the whole entry |
| Calling80 distributed AT, `_skill.cgi:6436–6465` | Maximum search includes fallen and keeps the first strict maximum. The 999/1998 cap reads the package cursor's over-level flag, not the loop variable, summoner, helper or maximum holder. Raise only living nonholders below cap, then independently draw four 1/4 tails in AT/DF/AG/heal order. A missing cursor selects cap 999; an unrepresented cursor is a whole-entry gate |
| Enemy confusion, `_skill.cgi:9654–9715` | After item195 activation, category conversion, empty-enemy and category checks, draw a member unless the current target is the actor; then repeat that test against the replacement. In the special boss field only, a self target draws 0..3 and is kept when draw>1; otherwise draw another member. Both replacements use all ordered members, including fallen/self. Confusion bypasses the ordinary fallen-target rejection; later temporary/phantom resolution still runs. Both blocks and their short-circuit draw order are preserved |
| Item110 fallen reset, `_data.cgi:1366–1384`; `_battle.cgi:1390–1408` | A living target returns. For a fallen target, party is overwritten with enemy then immediately restored, so area instant death sees the original sides. Only afterwards does persistent item removal run, followed by swapping the sides. Actor and submitted target are not swapped; members are not rebuilt. Nested resets share scratch rosters and can recur before consumption. This broken callback stays wholly rejected |
| Tool damage, `_skill.cgi:10588–10624` | Item162's direct override reads package category, not the lexical category in a calling damage helper. Checked producers leave it absent or set a numeric saved AT (job77 at 5931), never physical, so physical interception does not enable this override; item162's larger defense term and baseDF>999 rule still apply. Reject unknown category provenance rather than assign physical to all tools |
| Fortress defeat, `_battle.cgi:21,28–303,1568–1610,1715–1723` | The field name is a file-lexical snapshot taken when battle code loads, before member/action processing; a new or removed field does not replace it in the same request, while anti-field is checked at the hook. Revival, NPC-actor and self-defeat returns skip it; reward-loop skips alone do not. Heal living members of the fallen participant's side with tool 20%MaxHP only if the hook is reached. Map15 producers are separate from ordinary stage support |
| Weapon revisions, `_battle.cgi:1726–1759`; `system.cgi:1705–1708` | Weapons69/70 add floor(original player level×1.5/2), original level capped at 99. Weapon71 uses that player's raw level thresholds 50/75 even when resetting an NPC/helper/other target; its item158-equivalent check uses current actor awakening or the queried target's actual 158/240/241/242. Missing required player/actor context rejects admission |
| Deferred gems, `_data.cgi:2194–2195`; `TurnEndProcessor.pm:28–47`; `_battle.cgi:1855–1873` | Registration succeeds without recoil. Darkness lookup, immediate-risk prefilter lookup or execution fails when it reaches a bare code entry; actor death does not make the dereference safe. Gems101/102 stay rejected; neither skipping nor wrapping the malformed entry is approved |

The fortress producer is a persisted default-field write in `party2/map/15/__1.cgi:28` and `_2.cgi:30`, reached through dungeon map dispatch (`lib/vs_dungeon.cgi:23–24,74–101`); a later request can load that default into the snapshot. It does not certify an ordinary numeric-stage producer. The package target cursor has setters in item150/tool dispatch and item159/reset (`_data.cgi:1619,1682`), but is not a durable participant target carried between CGI requests. Do not infer its value from a caller's local variable or serialize arbitrary global state to make these entries pass.

For valid darkness entries, the immediate recoil count is checked **before** queued execution and deletes darkness work then; queued work cannot retroactively change that prefilter. A malformed gem before a damage slot can fail in darkness lookup; after a valid darkness entry it can fail in prefilter lookup or execution. Earlier valid queued work can execute before execution reaches the malformed entry; later work cannot. These are source failures, not successful 20%MaxHP recoil or accepted no-effect. Discovery and submission reject a custom or delegated closure containing such an entry before any slot runs, even when another slot might kill the actor first.

#### Resources, revival and roster changes

HP recovery and MP recovery are separate operations. MP recovery (`_mp_h:9150–9187`) resolves a living ally and applies the shared recovery modifiers. After a nonzero result it clears rage, rounds random variation times actor tension, then adds 1. Target items189/202 exclude recovery; item198 excludes it only when the actor's MP is strictly above floor(actor MaxMP×0.5). These exclusions still consume tension. Recovery caps at MaxMP; magic in sanctuary subtracts overflow after the cap, with a floor of 1. Den applies floor(modified power×0.025)+1 after earlier zeroing.

MP reduction (`_st_down:9252–9290`): base defense above 999, item159 or curse prevents it; the floor is 20%MaxMP. The requested debit is floor(current MP×modified coefficient×actor tension). Only a debit strictly above 150×tension is replaced by floor(random[0,50)+100×tension). Return that requested debit even when the floor limits actual loss. MP absorption passes this amount into MP recovery; it never changes HP.

Resource bodies (`_data.cgi:653–658,1302–1309,2112–2115,2185–2187,2196–2197`; `_skill.cgi:3594`): tools11/12/13/101 restore base 40/100/999/50; gems24/25 restore 50/100 (25 supplies self), 27 absorbs MP, 97 reduces enemy-party MP, and job50 position5 supplies base50 magic recovery (SP110, listed MP50). Gems98/99 pass current MP×1.5/CMP×3.5 to the direct magic area helper, then set MP=0/CMP=1. Gems103/104 subtract 3/10 CMP with a floor of 0 only while actor status is nonempty; they never assign poison. Their negative CMP contributions are charged late by the enclosing custom action.

Revival requires its own callback predicate. Tool6 restores full MaxHP; book173 succeeds at 1/2 with floor(MaxHP×0.5); book196 restores full MaxHP and, outside `library`, seals its caster after success. Gems63/64 restore half/full MaxHP, gem65 draws independently for each fallen ally, and gem66 restores every other ally before invoking the actor's defeat handling and setting actor MP to zero. Extension item261 revives fallen, not-yet-cursed allies to full HP and adds curse. These are not ordinary healing. The helper-dependent fallen-self action keeps the rules in the action matrix (`_skill.cgi:4910–4930`). Death-triggered revival and reset/reward ordering are part of `_battle.cgi:defeat:28–142`, not a blanket post-battle “keep 1 HP” correction. Non-job evidence: `_data.cgi:628–639,2151–2154`; `_skill.cgi:461–475,522–535,687–698`.

The dispatcher permits a fallen actor to submit 66.6. A missing or fallen designated helper returns normally without revival or a ban (`_battle.cgi:654`, `_skill.cgi:4910–4930`). Indirect callbacks keep the source's absence of ordinary action guards. Direct revival preserves recipient status, temporary effects and tension except for the callback's explicit writes; it has no healing modifiers, counters or universal minimum-1HP/MaxHP clamp. Party loops and sacrifices have no caster seal/living checks; single magic callbacks use the symbolic revival target helper, including confusion, reflection and cover.

Automatic revival can prevent rewards even when recovery rounds to 0 HP. Sacrifices invoke defeat with the actor's current HP and overwrite MP after it returns. The area-death sacrifice invokes defeat again even if the area operation already defeated the actor.

##### Summoned roster and helper commands

Member order is preserved. Each summoned incarnation gets a run-local ID, separate from the named helper or enemy name-family identity. Saving removes dead NPCs/helpers, keeps fallen real players, then rebuilds side arrays in member order, keeping the operation actor's team even when that actor is a dead NPC being removed. A recalled helper receives a new incarnation ID. Dismissal first sets HP0 and NPC color; the current request's arrays keep their order until the save boundary, so a same-request revival can keep that participant on the NPC side after reload. No roster operation submits an additional NPC turn or finishes an action tail (`_battle.cgi:453–493,518–529`).

`_add_party` (calling, tools, field recreation and job407's roster transform) rolls fresh stats from only the nine fields it is passed. Even during an NPC response, its item165 bonus and defeat rewards read the requester (`%m`), not the acting NPC. Helpers use generic native identities and newly authored placeholder art (`_skill.cgi:9793–9829`; `_npc_action.cgi:91–98`).

**Decision (#1916, 2026-11-23).** When `_add_party` reuses a name that a member still holds (an acting statue copy's letter, or successors past Z, which get no letter), that member is overwritten in place and keeps its single slot. The source also lists the name a second time, so later area hits strike it twice; that duplicate listing is not reproduced.

#### Temporary transformation and job memory

Evidence: `_skill.cgi:173–217,700–724,2944–2964,6240–6292,6593–6610,7465–7532`; `_data.cgi:1716–1748,1888–1912,2188–2193`; `_battle.cgi:1184–1218,1390–1428`.

Transformation separates run job identity, participant copying, previous-job memory and cosmetic appearance. Current/previous job/SP pairs are kept independently of original character jobs and the actor's recorded job history. Copying does not inherit the target's identity, team, equipment, abilities, CMP, hit, tension, status, history or original jobs.

Tool168 reads the actor's own frozen job history, restoring only previous job/SP for a recorded job different from both active jobs. Only jobs backed by departure/mastery evidence or an explicit persisted job record count; SP preserved by migration alone never creates history, even after copying away from the original current job. Recorded 0 SP stays eligible; missing/unknown/current choices are accepted no-effect. A recorded job whose historical SP is unknown is unsupported before any draw or mutation rather than guessed at zero. Gem100 changes only appearance, sampling 108 positions uniformly; a missing native appearance uses the monster placeholder. The selected reference is stored once, without rerolling. Native form and fallback images are [temporary, replaceable development artwork](../assets/required-images.md#img-005-battle--temporary-transformation-appearances). Saved icon references keep identity independently of rendering URLs; an asset resolver or art replacement must preserve these keys (including gender/form fragments) or supply aliases, and display URLs are never written back over them.

Reset/advance keeps copied maxima/base stats, jobs, icon, history and original identity. Exit writes only eligible current HP/MP clamped to the permanent maxima, not temporary jobs/maxima/stats/icon or training.

#### Ordinary NPC and stage-boss state

Ordinary bosses keep current/previous job and independent SP, equipment, HP/MP/CMP and supplied maxima, hit/tension, temporary/extended state, abilities, custom skill and ordered gem slots. Preserve multiple bosses and branch-selected rosters, not just the last monster in a stage catalog. `add_boss:600–633` rolls HP/MP/attack/defense/agility/CMP as described in the [action matrix](#normal-adventure-action-and-target-matrix). Freeze roster selection and rolls once.

The ordinary stage sources are `stage/0.cgi` through `stage/27.cgi` (stage15: `stage/15.cgi:10–61`; stage26: `26.cgi:16–28,623–1205`). Stage26's season selection does not read the calendar. Read the ordinary `@bosses` branch separately from `@ex_bosses`/`@exx_bosses` and `king*.cgi`. Stage23's ordinary boss uses job21/SP10/MP30 (`stage/23.cgi:15–31`); job406 and the declared snow default belong to its EX branch. Stage24's **ordinary floor 10** invokes `createExBossField` despite its name (`vs_monster.cgi:143–151`); the default named field in `add_ex_boss:722` belongs to the later EX branch, so it is not applied merely because `stage/24.cgi` declares `$ex_field`.

NPC action selection starts with the mode's SP0/MP0 normal attack (`vs_monster.cgi:11–14`), independently of job0's five SP-gated positions. Current and previous jobs have independent gates, followed by the eligible custom action. Selection draws uniformly over the resulting slots. Duplicate names keep their slots, and each uses the last eligible binding for that name. The selected cost is charged once after the callback, including an accepted no-effect summon (`_npc_action.cgi:158–322`). Paralysis and sleep cures skip action on that operation. The special boss-field and named-field extra cure draws are separate branches. NPC poison, regeneration and rage run inside the normal-action block (`324–361`). Item, field and ability tails outside that block (`364–495`) can still run after incapacitation.

The NPC curse hook releases its stored count of 400-base all-enemy attacks **before** action selection, clears the payload and rebuilds living opponents (`116–135`); damage can reduce that count (`_skill.cgi:8896–8902`). Specter absorption is a distinct tail (`471–491`). Neither hook is reachable from ordinary stages: numeric stage files do not initialize these payloads, and the producer `skill_505` is outside the ordinary player-job draw. Raid producers are out of scope; a future catalog entry reaching a shared hook must certify producer and consumer together.

## Source pitfalls

Per-entry formulas for jobs, gems, tools, books and summons are owned by `internal/core/battle` and `internal/core/skill`; their legacy bodies can be found by routine (`skill_<job>`, the `_data.cgi` tables). This list keeps only behavior that neither a direct reading of that code nor of the legacy routine makes obvious. Paths are under `party2/lib/`.

**Decision (2026-11-07, #1371):** a stored-tool child that reaches job50 again (tool84's current-job table, directly or through job82) hangs in source on the nested depot lock. Natively, the inner call sees the history written before the child, does not match and raises the selection error, so the outer depot row is retained (`_skill.cgi:3612–3626,10433–10487`).

Unrepresented source states. These entries are rejected in the affected context rather than repaired:

- Job16's extension, gems41/42/45 and some helper paths write an empty-key record after a failed magic-seal check or an absent returned target; that record addresses no participant (`_skill.cgi:1813–1868`; `_data.cgi:2129–2133`).
- Item212's tool continuation with no returned target, and a recursive item212 closure without a finite continuation.

Values that are not what they look like:

- Job83's ordinary attack: the hit-cap variable is misplaced, so actor accuracy is not capped at 99 (`_skill.cgi:6620–6667`).
- Enhanced held-tool use (job78) has a table of 22 IDs, not 23; there, item84 is MP theft, not ordinary item84's random job call. Its dispatch passes only the numeric item ID, so the first `shift` reads the ID instead of the target; item84 then falls back to helper selection (`_skill.cgi:5988–6013,10196–10282`).
- Job78 scavenging excludes helper-quest items by substring regex after the draw (a match becomes item0 with no redraw); purchase removes exact IDs before the draw (`_skill.cgi:6176–6196,10284–10305`).
- Library field duration is 11–16 operations; an earlier reconciliation's 7 is wrong (`_skill.cgi:6820–6827`).
- `_check_enemy`'s phantom pass-through text is unreachable: the enclosing condition already excludes an actor in 朧幻, so quest-room narration has no such fact (`_skill.cgi:9694–9698`).
- The equipped and tool projectile share source ID 248 with different formulas (level×(2+rand0.5)/AG×.75/50% versus level×(4+rand2)/AG×1.5/70%). Both read the requesting player's level even for an NPC actor, and the poison tail uses the first enemy check's target, not the damage target (`_skill.cgi:322–460,10186–10191`; `_data.cgi:2013`).
- Coin uses current HP and **base** DF; roulette uses current HP and current DF. Both dice bodies draw three dice but use the first die for hundreds and units (`_skill.cgi:3317–3413`).
- Job22's recoil base switches to current caster HP unless post-hit caster HP>999 (`_skill.cgi:2074–2187`).
- Job38's HP drain heals by the captured request, not returned damage; job18's extension sums returned (capped/overflow) healing, not actual HP gain (`_skill.cgi:1873–1986,3018–3069`).
- Arrows and mana dances recover the returned MP debit, which can exceed the actual clamped loss (`_skill.cgi:3572–3686,3815–3934`).
- Job47's wound strike can produce zero or negative power when HP exceeds MaxHP (`_skill.cgi:3418–3568`).
- Job408's aura can leave current HP above the reduced maximum. The single-target form reduces the opposing recipient returned by damage, including a cover recipient. The multi-target form reduces each originally listed opponent's maximum even when that opponent blocks or redirects the hit (`_skill.cgi:8324–8339`).
- Job405's normal and wounded holy hit 4 and 5 times, not five and six. Its field step ticks a temporary field once when the 6–13 draw equals the remaining turns instead of clearing it, and a smaller draw never reaches expiry (`_skill.cgi:7903–7905,7968–7983`).
- Job402's final CMP reduction skips the final floor clamp; its charge writes go to the first returned recipient even after redirection (`_skill.cgi:7802–7886`).
- Job75.5 revival gives the target's pre-debit MP as HP without a MaxHP clamp; job66.6 can halve the helper's HP to 0 without defeat (`_skill.cgi:4911–4931,5791–5797`).
- Copying (job36, book211) floors copied MP at 50 even above MaxMP (`_skill.cgi:2944–2964`; `_data.cgi:1716–1748`).
- `@exx_bosses` lists rewards, item246, crystals and MaxMP for the goddess, but job407 summons her through `_add_party`, so none of them apply. Its index variable is undeclared, so the summon always takes the first entry (`stage/25.cgi:263–283`; `_skill.cgi:10657–10666`).

Order and lifetime traps:

- Values captured when the job table is built, not at execution: job84's strike multiplier (appearance, requester gender, burn field), job77's final-callback variant (temporary present or not), group dance's MP cost (12×party size) and job405's wounded variant (HP ≤ 50% before NPC start-of-action cures and poison). Save them with the frozen input (`_skill.cgi:5730–5917,5929–5983,6672–6709,7893`; `_npc_action.cgi:159`).
- Job405's wounded chain carries each hit's tension-scaled power (×0.8), so tension held before the action scales every later hit (`_skill.cgi:8049,8067`).
- Job405's renewal heals opponents by swapping the side arrays: each heal draws a random opponent and a fallen draw heals the caster (`_skill.cgi:7955–7963`).
- Job86's book power reads the **current** held-book class at execution (`_skill.cgi:6859–6866`).
- Item92's name matches job86's book pattern without a book-table row, so double use falls back to table position0 (`_data.cgi:1293`; `_skill.cgi:6876–6882`).
- Effects that still apply on accepted no-effect or after caster death: job3/25 vulnerability, job4's flame tails, job52's area-200 vulnerability, job98's vulnerability on every original enemy (including dead, redirected or blocked), job7.8's second defeat call, and sacrifice72's defeat call.
- Deadly poison written directly to the **first** resolved target even when the HP reduction redirects or does nothing: job42 collapse, job93, job97 (`_skill.cgi:3132–3179,7043–7307`).
- Temporarily changed values are restored even after defeat/reset: job77/82/83 AT/AG/hit, job9's drain hit/DF, job206 tension. The exception is job403's three-hit callback: death before the third hit leaves tension unrestored (`_skill.cgi:8077–8121`).
- Possession and group dance swap the effect actor and must restore it even when a descendant fails; job74's duel also swaps side arrays and indexes its fallback by enemy count even when the enemy array is empty. Its HP restoration does not undo defeat, rewards or queued effects (`_skill.cgi:3943–4024,5594–5720,5730–5917`).
- Job48's extension resets members through equipment before reviving them, so accessory callbacks can restore statuses first; job403 resets each enemy before reading its HP (`_skill.cgi:3418–3568,8077–8121`).
- Duplication63 heals using the number of helpers present **before** creation. A present but fallen named helper blocks the appearance substitute. Special87 checks growth even if its damage killed the summoner (`_skill.cgi:4029–5447`).
- Form switching registers the reverse entry last, so it wins name-keyed discovery when both forms exist. Job79's forward form compares against the requesting player's original icon, also for NPC actors (`_skill.cgi:173–217,6240–6292`).
- NPC job95's summon has no enemy-count guard (gem82 has one); job99's escape and job405's renewal (every ally except the caster) write HP0 only, with no defeat, reward or roster removal. Job407's roster transform removes members from the side, its caster included, without defeat or reward (`_skill.cgi:7183–7189,7409–7412,7985–7987,10656–10690`).
- The operation's enemy array is built once at load from living opponents and keeps enemies defeated during the operation, so defeating the last enemy still reaches the player tail and NPC response, and job407's roster transform still consumes or summons from members felled earlier in the request; front/back rebuilds it with fallen opponents included (`_battle.cgi:486–493,927`; `_skill.cgi:893–899`).
- Stage27 starts job88 at SP20, so only its first two positions are initially eligible (`stage/27.cgi:76–89`).

## Other combat rules

- **Agility exceed check (`_is_exceed_ag`).** Standard: 1/3 (`rand(3)==0`) and rand(actor AG) ≥ rand(target AG×3). Item147: 1/2 and rand(actor AG) ≥ rand(target AG). It is used for both the critical roll (actor vs target) and the evasion roll (target vs actor).
- **Cursed actors** cannot choose or execute custom or current/previous-job skills (`_skill.cgi:35–36,84–85,293`).
- **Weapon71** base attack is int(mat×(0.75+rand0.5)), or int(mat×(1.5+rand0.5)) with item158 or awakening gems 240–242 in the accessory slot; level factor 0.5 below 50, 0.7 below 75, otherwise 1.0 (`_battle.cgi:1736–1744`). Weapons69/70 add int(min(level,99)×1.5) / ×2.0 (`_battle.cgi:1728–1734`).
- **Awakening gem accessories** (`_data.cgi:1997–1999`): item240 +30 AT/−20 DF/−20 AG; item241 −20 AT/+30 DF/−20 AG; item242 −20 AT/−20 DF/+30 AG.
- **Damage floor scope.** The physical base formula has a 1-or-2 fallback. Misses, evasion, immunity and later modifiers can yield zero; it is not a minimum for every attack or skill.
- **Context isolation.** The battle engine never queries persistence or mutates character state; feature modules persist results through `internal/battle`.
