# Lottery Design

Prize tables, draw probabilities, prices, schedules and transport for Takarakuji (`party2/lib/takarakuzi.cgi`) are owned by code and [OpenAPI](../api/openapi.json); prize delivery capacity is owned by [Depot delivery capacity](depot.md#delivery-capacity-by-caller).

## Prize lineup and winner selection

**Approved decision ([#1249](https://github.com/witchcraze/party2re/issues/1249), 2026-10-18):** retain the current Go selection across all candidate slots and all remaining participant slots (`internal/lottery/takarakuji.go`, `internal/lottery/takarakuji_draw.go`). This intentionally departs from the legacy execution behavior. Duplicate prize entries retain their weights; unique items are **not** equally likely. The rationale is to keep every participant slot and every listed prize reachable, without changing the current Go draw behavior. Restoring the legacy exclusions was considered and rejected.

- **Candidate selection:** Legacy `party2/lib/takarakuzi.cgi:23-53,297-299,308-310` defines 5/9/9 candidate rows with one-based labels, draws `rand($#list)` (indices `0..3` or `0..7`), and indexes by the selected row's one-based label, making index 0 (`item-129`, `item-168`, `item-126`) unreachable. `RollNewRoundPrizes` selects across all candidate slots while preserving duplicate-slot weights.
- **Winner selection:** Legacy `party2/lib/takarakuzi.cgi:214-245` draws `rand($#players)` (`0..N-2`), leaving the final slot (`N-1`) unreachable. When 20 tickets sell, the 20th purchaser cannot win; when fewer sell, the excluded slot is the last appended dummy. `DrawTakarakuji` draws without replacement across all remaining participant slots.
