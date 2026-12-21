# Character Item Depot & Storage Design

## Overview

The Depot (預かり所) stores item instances outside the inventory (`depot.cgi`, `system.cgi:get_depot_c`). Withdrawal swaps with the legacy hand fields. Gold sent to a character is [held](#6-held-gold) until collected here. Shapes, prices and transport are owned by code and [OpenAPI](../api/openapi.json).

## Capacity Formula

Capacity grows with job level, paid expansions and god limit breaks (`system.cgi:1267–1291`). Capacity is computed from current values, not a value stored at character creation.

### Delivery Capacity by Caller

Legacy delivery appends without a capacity check (`system.cgi:818–837,1463–1480`). Only the caller can refuse. The saved `is_full` flag can be stale (`system.cgi:1267–1291`), so the [capacity decision](https://github.com/witchcraze/party2re/issues/1139) uses current slot counts. Delivery can exceed the limit without raising it.

- **Deposit** checks space only for a new slot. Unlike the unconditional full check in `depot.cgi:172–175`, a matching stack can grow even at capacity ([stacking decision](https://github.com/witchcraze/party2re/issues/452)).
- **Treasure** goes straight to an empty tool hand when possible. Otherwise a full Depot loses the find even with a matching stack (`_npc_action.cgi:66–79`).
- **Separate instances** from [registration referrals](player-and-character.md#210-registration-referral-delivery) and [Home bags, treasures and keys](home.md#legacy-dispatch-and-consumption-contract) never merge. A book exchange replaces the selected row in place or removes it if the hand was empty (`_skill.cgi:10489–10536`).
- See [Gem Box exceptions](gemstore.md#旧仕様との差分と注意点) for the sender-based limit (`system.cgi:1482–1493`).

Depot records held gold or items and any Home notices in the same transaction as the payment or reward. Plantation draws once and clears the plot, so a retry cannot reroll the harvest.

## Operations & Invariants

### 1. Item Deposit & Withdrawal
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
