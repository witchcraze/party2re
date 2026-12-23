# Lottery Design

[Depot](depot.md#delivery-capacity-by-caller) owns prize delivery capacity.

## Prize lineup and winner selection

**Approved decision ([#1249](https://github.com/witchcraze/party2re/issues/1249), 2026-10-18):** every candidate prize and every participant slot can be drawn, an intentional departure from legacy. Duplicate candidate rows keep their weight, so unique items are **not** equally likely. Restoring the legacy exclusions was considered and rejected.

The legacy exclusions come from two index defects in `party2/lib/takarakuzi.cgi`:

- **Candidates (`23-53,297-299,307-309`):** `rand($#list)` never draws the last row, and the drawn row's one-based label is then used as a zero-based index, so the first prize of each list (`item-129`, `item-168`, `item-126`) is unreachable.
- **Winners (`214-245`):** `rand($#players)` never draws the last slot. When 20 tickets sell, the 20th purchaser cannot win; when fewer sell, the excluded slot is the last appended dummy.
