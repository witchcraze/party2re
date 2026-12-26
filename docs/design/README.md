# Domain Design Specifications & SSOT Index

This directory serves as the **Single Source of Truth (SSOT)** for enduring game and domain rules in Party2 reconstruction (`party2re`), per [`.agents/rules/02-documentation-sync.md`](../../.agents/rules/02-documentation-sync.md).

Game behavior's authority is the original Party2 Perl CGI reference codebase (`party2/`). These documents keep the decisions, open gaps, not-yet-implemented rules and non-obvious legacy findings defined by [rule 02's design document content criteria](../../.agents/rules/02-documentation-sync.md#2-documentation-role-and-timing); implemented formulas and parameters live in code and tests. A Go test or merged issue does not establish legacy parity.

---

## Domain Architecture Map

```mermaid
graph TD
    subgraph Core ["Core Domain"]
        PAC["Player & Character"]
        PROG["Progression & Stats"]
        JOB["Jobs & Skills"]
        ITEM["Items & Equipment"]
        BAT["Battle Engine"]
    end

    subgraph Combat ["Combat & Exploration"]
        ADV["Adventure (10-Floor Crawl)"]
        DUN["Dungeon (Grid Maps)"]
        CHAL["Challenge (Survival)"]
        BOSS["Boss (Sealing Demon)"]
        PVP["PvP Colosseum"]
        GVG["GvG Guild Arena"]
        PTY["Party System"]
    end

    subgraph Economy ["Commerce & Economy"]
        DEP["Depot (Storage Hub)"]
        SHOP["Shops (NPC Standard & Secret)"]
        STR["Store (Player Boutiques)"]
        FLEA["Flea Market (P2P Stalls)"]
        AUC["Auction House"]
        BANK["Bank"]
        BLK["Black Market"]
        GEM["Gem Store"]
    end

    subgraph Life ["Life, Crafting & Entertainment"]
        HOME["Home, Resting & Mailbox"]
        TAV["Tavern & Delivery"]
        ALCH["Alchemy"]
        SMTH["Blacksmith"]
        FARM["Monster Ranch"]
        PLANT["Plantation"]
        CAS["Casino"]
        LOT["Lottery & Raffle"]
        GUILD["Guild System"]
    end

    Core --> Combat
    Core --> Economy
    Economy --> Life
```

---

## Canonical Design Document Sitemap

- [Japanese game prose](japanese-game-prose.md) — World tone, NPC voices, narration and notices.

### Client boundary and scheduling
- [`action-preconditions.md`](action-preconditions.md) — Gate decisions and legacy HP, sleep and action-wait findings.
- [Scheduling](../architecture/valkey-keyspace.md#scheduled-work-lifecycle) — unfinished work and terminal recovery.
- [`admin.md`](admin.md) — Account bans and planned IP registration denial.

### 1. Account, Identity & Character Foundation
- [`player-and-character.md`](player-and-character.md) — Fatigue, registration, character names, public presence and cards, trajectory, player inspection, profile images and passwords.
- [PAT authentication](../architecture/interfaces.md#personal-access-tokens-and-dual-authentication) — token lifecycle and dual authentication.
- [`player-deletion.md`](player-deletion.md) — Account deletion, asset cleanup, and maintenance lifecycle.
- [`notifications.md`](notifications.md) — Global news (`news.cgi`): line ownership, retention and write-failure rule, shared with letters that report an action.

### 2. Character Progression, Jobs & Skills
- [`progression.md`](progression.md) — Level-up orb scope, Job-49 growth-bound pitfall, delayed OverLevel cap behavior, and rebirth elimination.
- [`jobs-and-skills.md`](jobs-and-skills.md) — Migrated job history, unrecorded SP, and stable job ID decisions.
- [`items-and-equipment.md`](items-and-equipment.md) — Quest-entry item exceptions, hand-field mapping, and non-legacy equipment metadata.
- [`god.md`](god.md) — Heaven and Underworld wish decisions and legacy pitfalls.

### 3. Combat, Adventure & Dungeon Exploration
- [`battle.md`](battle.md) — Explicit-action combat contracts, callback admission, NPC order, and legacy pitfalls.
- [`adventure.md`](adventure.md) — Operation-driven normal runs, stage admission, treasure rooms, EX continuation and adventure records.
- [`dungeon.md`](dungeon.md) — Dungeon start admission, blocking chests, native map contract, treasure and defeat findings, and map13/map16 decisions.
- [`challenge.md`](challenge.md) — Treasure, the stage record as legacy `$win`, and individual exit.
- [`boss.md`](boss.md) — King sealing battles, eligibility, Dejon banishment, and victory celebration crowds.
- [`pvp.md`](pvp.md) — Colosseum real-time Bet & Split arena, team colors, and multi-round combat resolution.
- [`gvg.md`](gvg.md) — Guild vs Guild live matches, GP prize pools, target wins, and championship medals.
- [`replay.md`](replay.md) — Adventure scene capture, personal archive copies and who may read them.

### 4. Commerce, Storage & Economy
- [`depot.md`](depot.md) — Central storage hub, tiered expansion, direct item delivery, dual-source consumption, and player `おくる` (also offered at the Auction venue).
- [`shops.md`](shops.md) — Helper quest exclusion pitfalls, batch repetition, synthesis probability equivalence, and Secret Shop rules.
- [`store.md`](store.md) — Player boutique real-estate, decoration options, lease cycle, and depot barter/gold sales.
- [`fleamarket.md`](fleamarket.md) — Player-to-player free market stalls, server-wide listing ceiling, and direct depot transfer.
- [`bank.md`](bank.md) — Gold savings deposits, withdrawals, and wallet clamp behavior.
- [`black-market.md`](black-market.md) — Oracle-only Black Market access and legacy departures.
- [`gemstore.md`](gemstore.md) — Sender-based gem box limit, sales-tier oddity and gems left out of the catalog.
- [`medal.md`](medal.md) — Medal castle: Small Medal exchange and clean-room names.

### 5. Living, Towns & Crafting
- [`home.md`](home.md) — Private town estate construction, companion phrase training, player mailbox, and free sleep recovery (`sleep.cgi`).
- [`tavern.md`](tavern.md) — Adventurer's Tavern clean-room naming.
- [`alchemy.md`](alchemy.md) — Voluntary `home_sleep` completion timing, entry delivery, `comp_alc` award decision, and recipe-book odds pitfall.
- [`blacksmith.md`](blacksmith.md) — Seal replacement findings, `#2060` naming decision, and dedicated storage cleanup rules.
- [`monster.md`](monster.md) — Monster Grandpa ranch capacity: Home limit equal to the box, gifts limited by the sender's capacity.
- [`chapel.md`](chapel.md) — Acting-player blessing scope and sleep-anchored daily prayer reset rules.
- [`altar-of-rebirth.md`](altar-of-rebirth.md) — Orb offering source, phoenix awakening and otherworld travel item wishes.

### 6. Social, Community & Gambling
- [`guild.md`](guild.md) — Guild founding, dynamic GP, custom roles, hex colors, broadcast callouts, and inactivity auto-disbandment.
- [`exile.md`](exile.md) — Player-run exile petitions, eligibility, and vote verdicts, reproduced with the original's quirks.
- [`eventplaza.md`](eventplaza.md) — How the plaza count attracts the traveling merchant, and the crowd after a king sealing.
- [`casino.md`](casino.md) — Idle-room sleep and the Doppel win counter.
- [`lottery.md`](lottery.md) — Takarakuji prize-lineup and winner-selection departures from legacy.
- [`photo-contest.md`](photo-contest.md) — contest lifecycle rationale, prize decisions, and screenshot findings.
- [`collection.md`](collection.md) — Illustrated monster encyclopedia and item discovery compendium with auto-record.
- [`ranking.md`](ranking.md) — Competitive leaderboards, hall-of-fame categories, and Valkey snapshot caching.
- [`rescue-and-helper.md`](rescue-and-helper.md) — Emergency unstuck rescue with cooldown penalty, and helper quest board.
