# Character Item Depot & Storage Design

## Overview

The Depot (預かり所) stores item instances outside the inventory (`depot.cgi`, `system.cgi:get_depot_c`). Withdrawal swaps with the legacy hand fields. Gold sent to a character is [held](#6-held-gold) until collected here. Shapes, prices and transport are owned by code and [OpenAPI](../api/openapi.json).

## Capacity Formula

Capacity grows with job level, paid expansions and god limit breaks (`system.cgi:1267–1291`). Capacity is computed from current values, not a value stored at character creation.

### Delivery Capacity by Caller

Capacity limits what a player may deposit or another player may send. It does
not limit what an NPC delivers. Legacy `system.cgi:818–837` (`send_item`) and
`1463–1480` (`send_gem`) append to the recipient's file without counting it. Only
callers that call `get_depot_c`, read a stored `is_full` flag or call
`get_you_gem_box_c` (`1482–1493`) beforehand ever reject. In Go, "full" means the
slot count at that moment is at or above the calculated capacity (`Depot.IsFull`).
The legacy `is_full` flag can be out of date; Go does not copy that.
Decided in [#1139](https://github.com/witchcraze/party2re/issues/1139)
on 2026-11-08 under the project owner's standing direction to reproduce what
original players experienced. Apart from the current-count and stack notes here,
no caller below departs from legacy behavior.

| Caller | Legacy check | Rule |
|---|---|---|
| Purchases from weapon, armor, item, accessory and secret shops, including batch buying and quantity > 1 (`weapon.cgi:65,148`, `armor.cgi:62`, `item.cgi:84,171`, `accessory.cgi:119`, `secret.cgi:55`) | none | Deliver |
| Accessory synthesis product (`accessory.cgi:200`) | none | Deliver after the materials are consumed |
| Black Market prizes (`black_market.cgi:118,137`), medal (`medal.cgi:80`), casino (`casino.cgi:609–623`, one row per unit) and [contest](photo-contest.md#prizes) (`contest.cgi:203–219`) prizes | none | Deliver |
| Flea Market purchase and cancel (`free.cgi:161–171,257–271`); Player Store purchase, barter (both sides) and withdrawal (`store.cgi:386–394,468–476,544–555`) | none | Deliver |
| Costume goods (`goods.cgi:72`), altar wish (`reborn.cgi:104`), god wishes (`god.cgi:102–103`), event bazaar (`event.cgi:94`), helper quest reward (`helper.cgi:115`), raffle and lottery (`lot.cgi:134`, `takarakuzi.cgi:237`) | none | Hand when the existing path fills an empty hand, otherwise Deliver |
| Alchemy completion (`alchemy.cgi:183–201`) and Plantation harvest (`plantation.cgi:197–204,249–262`) | none | Deliver |
| Combat book return (`_skill.cgi:6829–6840,6868–6899`) | none | Deliver |
| Combat book exchange (`_skill.cgi:10489–10536`) | none | Swap the requested row in place (`InsertDelivery`); an empty hand removes the row. No slot is added. |
| Gem appraisal and synthesis (`gem_store.cgi:309,374`) | none | Deliver to the Gem Box |
| Treasure inspection (`_npc_action.cgi:6–84`) | own `is_full` | A tool found with an empty tool hand goes to the hand. Otherwise, a full Depot forfeits the item (`DeliveredToLost`), even when a matching stack exists; a Depot with space receives it. |
| Auction (`auction.cgi:57–60`) and Depot (`depot.cgi:349–353`) send of gold or an item | recipient `is_full` | Reject before any change when the recipient is full, even when a matching stack exists; otherwise Deliver |
| Gem send (`gem_store.cgi:231–235`) | recipient count vs **sender** maximum | Reject when the recipient's gem count is at or above the gem capacity for the **sender's** job level; otherwise append |
| Gem purchase (`gem_store.cgi:143`) and Depot deposit (`depot.cgi:172`) | own capacity | Keep the existing rejection |

**Deliver** (`Depot.Deliver`, `GemBox.Deliver`, `PolicyDeliverOverCapacity`)
merges an eligible stack. Otherwise it appends a slot, even when that pushes the
Depot past capacity. Quantity stacks and the inventory/equipment split remain
modern representations. Delivery never raises `Capacity`, so later deposits stay
blocked until the slot count drops below it. The gem-send limit keeps the
sender-based quirk because players lived with it. A box can therefore exceed its
own capacity, and a low-level sender can be rejected by a box that still has room.

Each delivery commits atomically with what was paid for it: currency, points,
materials, listing state, plot or synthesis state. A storage failure rolls all of
it back. Because capacity never rejects, there is no partial delivery. Plantation
draws once and clears the plot, so a retry cannot reroll the harvest.

Callers that pin a different representation keep their own owner:
[registration referral](player-and-character.md#210-registration-referral-delivery)
and the
[Home bag/treasure/key contract](home.md#legacy-dispatch-and-consumption-contract)
append separate instances without stacking (`AppendDelivery`).

## Operations & Invariants

### 1. Item Deposit & Withdrawal
- **Deposit** (`depot.cgi:167–207`) rejects at capacity.
- **Withdraw (`hikidasu`, `depot.cgi:208–288`)**: swaps one unit of the selected depot row into the matching [legacy hand field](items-and-equipment.md#legacy-hand-fields).
  - Unresolvable definitions or multiple held occupants in the same field fail without guessing.
  - Legacy rewrites one row in place and never checks capacity, so the swap is never rejected for a full depot; when a stack split adds the returned row, the slot count may exceed capacity by one.
  - Held gold is collected before any item ([§6](#6-held-gold)). Legacy selects rows by name; Go selects an explicit instance ID.
- **Equipment & customization**: withdrawing, depositing or sending a weapon clears weapon name and seal, and armor clears armor name (`depot.cgi:167–207,208–288,334–405`, `party.cgi:22–29`, `system.cgi:80–87`). Held-item swaps leave customization unchanged; stored Depot instances preserve enhancement but do not store customization.

### 2. Depot Expansion (`かくちょう`)

`depot.cgi:23–46,521–542` quotes the current tier before an explicit purchase. A displayed quote is not a reservation: the command charges the tier current at execution, atomically with incrementing the count.

### 3. Depot Item Sales (`うる` / `まとめてうる`)

Legacy `depot.cgi:105–164,420–519` sells individual stored rows; the reconstruction sells whole selected instances, including every unit of a stack, ignoring enhancement. Prices and batch validation are owned by code.

### 4. Depot Sorting (`せいとん`)
- Legacy `depot.cgi:313–332` sorts stored rows by kind then numeric item number. `azukeru` (`167–207`) stores weapons as kind 1, armor as kind 2 and every entry of the item catalog as kind 3, so shields and accessories sort with consumables by catalog number, not with armor.
- Legacy rows always carry a kind and number, so a definition missing from the catalog or lacking a canonical legacy identity has no legacy behavior. By approved decision (#1288) the sort then fails without changing the depot; no classification is guessed.

### 5. Mailing Items and Money (`おくる`)

Sending gold or an item rejects a full recipient Depot before any change, even when a matching stack exists ([delivery capacity](#delivery-capacity-by-caller)). Legacy `okuru` (`depot.cgi:17–21,371–405`) has configurable forbidden-item lists, all empty in the reference checkout; Go has no such configuration. Sent gold leaves the sender's wallet and is [held](#6-held-gold) for the recipient. Auction `okuru` (`auction.cgi`) is the same routine with the same empty lists and differs only in prompt text, so the `auction` scene offers the same `depot_send_item` and `depot_send_money` commands.

### 6. Held Gold

Legacy `send_money` (`system.cgi:842–855`) queues gold for the recipient, and `hikidasu` collects the whole queue before any item. `_get_money` (`depot.cgi:290–307`) empties the queue after adding every entry, and `write_user` then clamps the wallet at 999,999 (`system.cgi:71`), so gold over the cap is lost.

Approved departure (#1109): collection takes entries oldest first only up to the wallet cap and keeps the remainder held. When nothing fits, the withdrawal proceeds as an item withdrawal, so a full wallet never blocks items. Entries store the sender name and source instead of a rendered message.

## Gateway Observation and Retained Operations

Depot is a pageable town destination observed through character context (`depot.cgi:49–99`; `system.cgi:1267–1288`); a stack occupies one slot regardless of quantity. Command inputs and results are owned by [OpenAPI](../api/openapi.json).

Each success logs its legacy `＠verb>target` row and keeper reply. Prompts, `$mes` refusals and a withdrawal that collects held gold log nothing (`depot.cgi:211–215`).
