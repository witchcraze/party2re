# Lottery Design

Prize tables, prices, schedules and transport for Raffle (`party2/lib/lot.cgi`) and Takarakuji (`party2/lib/takarakuzi.cgi`) are owned by code and [OpenAPI](../api/openapi.json); prize delivery capacity is owned by [Depot delivery capacity](depot.md#delivery-capacity-by-caller).

- **Collection gap ([#3110](https://github.com/witchcraze/party2re/issues/3110)):** `DrawTakarakuji` still calls `RecordItemDiscovered` by legacy hand kind on Depot delivery, whereas `party2/lib/takarakuzi.cgi:237` only calls `send_item` without `add_collection`.

## Prize lineup and winner selection

**Approved decision ([#1249](https://github.com/witchcraze/party2re/issues/1249), 2026-10-18):** retain the current Go selection across all candidate slots and all remaining participant slots (`internal/lottery/takarakuji.go`). This intentionally departs from the legacy execution behavior. Duplicate prize entries retain their weights; unique items are **not** equally likely. The rationale is to keep every participant slot and every listed prize reachable, without changing the current Go draw behavior. Restoring the legacy exclusions was considered and rejected.

- **Candidate selection:** Legacy `party2/lib/takarakuzi.cgi:23-53,297-299,308-310` defines 5/9/9 candidate rows with one-based labels, draws `rand($#list)` (indices `0..3` or `0..7`), and indexes by the selected row's one-based label, making index 0 (`item-129`, `item-168`, `item-126`) unreachable (`0` vs `1/4` or `1/8` per remaining row). Go selects uniformly across all candidate slots (`1/5` or `1/9` per slot, preserving duplicate-slot weights).
- **Winner selection:** Legacy `party2/lib/takarakuzi.cgi:214-245` draws `rand($#players)` (`0..N-2`), leaving the final slot (`N-1`) unreachable (`0` vs `M/19` for `M` total draws in `4..7`). When 20 tickets sell, the 20th purchaser cannot win; when fewer sell, the excluded slot is the last appended dummy. Go draws uniformly without replacement across all 20 slots (`M/20`, with rank probabilities `1/20`, `amount2/20`, `amount3/20`).
