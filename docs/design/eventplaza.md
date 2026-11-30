# Event Plaza Design

## Overview

The Event Plaza (`internal/eventplaza`, legacy `lib/event.cgi`) is the town plaza with its traveling merchant and the crowd added after a king sealing. Presence uses the ordinary 5-minute window (`party2/config.cgi_origin:81–82`). Catalog, prices and transport are owned by code and [OpenAPI](../api/openapi.json).

## Merchant

- The catalog depends on 10/20/30 plaza members. A higher tier **replaces** the lower catalog (`@sales` is reassigned), and items cost three times their base price (`$ites[$i][2] *= 3`).
- **Request ordering**: `party.cgi:17–29` loads `lib/event.cgi` before `read_member`. `lib/event.cgi:14–56` counts the raw stored rows, including expired or duplicate rows not yet cleaned, selects the catalog and appends the merchant's own row when present. `read_member` (`lib/system.cgi:475–533`) then cleans up and refreshes the requesting visitor before any action runs. Each request therefore selects the tier from a count that excludes its own refresh. Every plaza request records the visit, including a `かう` rejected for missing gold. Cleanup and the merchant row can change the next request's tier. These effects must not be silently replaced by a cleaned-count rule. In REST, the authenticated presence and purchase requests each perform this visit; GET observations carry no visitor, so they only select and clean up ([#2714](https://github.com/witchcraze/party2re/issues/2714)).
- Items requested by ongoing helper quests (`get_helper_item(3)`) are not listed or sold.
- Each `かう` sells exactly one item. It goes to the hand when the tool hand is empty, otherwise to the Depot, past capacity if needed (`event.cgi:94`; [delivery capacity](depot.md#delivery-capacity-by-caller)). Inventory delivery registers the item collection (`event.cgi:100–101`); Depot delivery does not.

## 3. Victory Celebrations: Legacy Contract and Implementation Gaps

#### Legacy evidence

- **Trigger**: `lib/vs_king.cgi:45–74` calls `_win_vs_king.cgi` after successful `ふういん`, alongside the victory news. The crowd is a sealing side effect, not a separately claimable reward.
- **Generation**: `lib/_win_vs_king.cgi:5–11,17–54,56–71` appends 2–5 regular guests and 1–2 props per victory, each count drawn independently, so the 3–7 total is not uniform. Regular guests draw from 65 candidate slots (`@c_randoms`) with 64 identities: 0-based slots 60 and 64 share the name `ジェイ`. Props draw from 32 slots (`@c_fixeds`) with 31 identities: slots 20 and 24 share `クマチャン`. Boss tier does not affect the counts. Successive victories append to existing records.
- **Time marker**: Each added row independently receives a future timestamp `victory_time + 3600 + U{0..3599}` seconds. The initial two-hour setting is decremented before use; it does not give every guest a two-hour lifetime.
- **Actual retention**: `config.cgi_origin:81–82` and `lib/system.cgi:475–530` apply the ordinary 300-second presence window to those future timestamps. A row remains at `now == marker + 300` and is removed when `now > marker + 300`, on the next cleanup. Thus the nominal future marker lies in `[1h, 2h)`, while the cleanup boundary lies in `[65min, 125min)`. Same-name rows are reduced to the first retained row during this cleanup, so generated rows are not guaranteed distinct displayed attendees.
- **No toast or separate banquet lifetime**: The only event-specific registered action is `かう` (`lib/event.cgi:76–115`). There is no toast, toast Gold, independent 24-hour banquet record, or separate 24-hour display/claim window in this path.

#### Adopted rule and rationale

Decision: [#1248](https://github.com/witchcraze/party2re/issues/1248). The maintainer explicitly directed: 「できるだけ原典の仕様に合わせる方向でお願いします」. Adopt the observed legacy behavior above, including its retention grace, duplicate handling, candidate slot weights, and merchant-selection order. Generic identities (`Celebration guest %02d` and `Celebration decoration %02d`) replace legacy proper names and image assets without adding new catalogs, configuration, or bootstrap infrastructure. No small-server 10/20/30-person boost, strict one-hour expiry, or other gameplay departure is approved by this decision.

The celebration is represented by the remaining plaza crowd. There is no independent banquet display period to keep at 24 hours or reset to a fixed two hours. Remove the separate banquet listing, toast action and its Gold reward entirely; keeping a zero-Gold toast would still retain an action absent from the original. Preserve the sealing announcement and the crowd hook. Historical `celebration_banquets` and `banquet_toasts` records and previously awarded toast gold are preserved untouched; nothing reads, lists or claims them at runtime.
