# Town Black Market, Rare Point Barter & NPC @闇商人 Design

The Black Market (`party2/lib/black_market.cgi`) catalog, eligibility, and transport shapes live in `internal/blackmarket` and [OpenAPI](../api/openapi.json).

## Access

Legacy `闇市場` is reachable only through the Oracle's hidden `＠やみいちば` action, which only the Oracle's `しらべる` reply hints at and which returns without moving the character below `job_lv` 15 (`lib/goods.cgi:51–56`). Its scene parent is therefore `oracle`, not the town list, and `oracle_blackmarket` (offered only via the Oracle's `npc_inspect`) is the only entry path.

## Departures from Legacy

- `blackmarket_trade` and `blackmarket_sacrifice` take explicit prize and item-instance IDs instead of legacy's name matching (Depot-first for sacrifice).
- A U-Rare trade when U-Rare points are zero rejects instead of redisplaying the prize list; neither moves assets. Prizes deliver past Depot capacity ([delivery capacity](depot.md#delivery-capacity-by-caller)).
- `sacrifice_candidates` lists only eligible instances (equipped inventory first, then rest of inventory and Depot), so legacy's `…ダメだな…` place-log row for offering a common item (`lib/black_market.cgi:194–243`) has no counterpart.
