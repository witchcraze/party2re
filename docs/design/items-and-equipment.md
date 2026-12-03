# Items and Equipment Design

## Usage Location Categories

Category `4` at Home follows the [Home consumption contract](home.md#legacy-dispatch-and-consumption-contract). At quest entry, `item-113` and `item-114` add +100 battle MaxHP and MaxMP respectively, capped at 999 (`party2/lib/quest.cgi:1188–1189`, `party2/lib/_data.cgi:1408–1429`).

**Decision (#2369, 2026-11-22).** `item-259` (`異封の鍵`) is a no-op at quest entry. The legacy quest-entry caller expects a `%p` hash, but the Home-oriented callback returns a scalar or nothing, wiping `%p` and causing room deletion (`quest.cgi:1188`, `_data.cgi:2024–2068`, `_battle.cgi:478`). Home uses category `4` to defer Depot writes (`home.cgi:329–372`).

## Equipment System

- **Non-legacy metadata:** `ItemInstance` enhancement metadata (`+0` to `+10` in Go) does not establish a legacy gold/material enhancement mechanic; authentic weapon seals belong to [Blacksmith](blacksmith.md).
- **Single accessory slot:** Go exposes one accessory slot category (`SlotAccessory`); do not invent a second accessory slot.

### Legacy hand fields

The weapon (`$m{wea}`), armor (`$m{arm}`) and tool (`$m{ite}`) hands each hold at most one unit. Shields, accessories and consumables share the tool hand even though their equipment slots differ.

**Decision (#2558, 2026-11-23) — tool hand identity:** inventory ownership alone identifies the held tool, including gear with an equipment slot. If older data contains multiple tool rows or a stack, actions that require a known hand reject the ambiguous state.

A treasure claim changes the inventory and combat hand in one transaction. An extra opening spends the one held Treasure Pocket (item-215, decision #1899). A tool delivered directly to the hand takes effect in combat immediately. [Depot delivery rules](depot.md#delivery-capacity-by-caller) govern the remaining rewards.
