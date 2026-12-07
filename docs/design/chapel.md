# Chapel, Prayers & Blessings Design (礼拝堂・祈り)

The Chapel (`party2/lib/chapel.cgi`, `internal/chapel`) provides five free prayers; blessing definitions, dialogue, observation and `chapel_pray` transport/results are owned by `internal/chapel` and [OpenAPI](../api/openapi.json).

- **Legacy dispatch reconciliation (`party2/lib/chapel.cgi:48–77`):** the no-target `いのる` option menu maps to the Chapel scene observation, and `いのる` with a choice maps to `chapel_pray`.
- **Acting-player scope:** `GOLD`/`EXP` (`party2/lib/_battle.cgi:186–193,208–215`) evaluate per monster defeat on the acting player's `$m{wish}` and distribute the boosted reward to all living party members; `DROP` (`party2/lib/_npc_action.cgi:501,729`) evaluates on the acting player at chest generation in `add_treasure`/`add_ex_treasure` (not `add_fixed_treasure` `:555–598`) and does not duplicate claimed drops during post-battle settlement.
- **Sleep-anchored lifecycle and Wake departure:** the active blessing (`$m{wish}`) is separate from the daily prayer record (`wish.cgi`). Legacy clears blessings only in `party2/lib/home.cgi:194,573–586` (`chapel_clean` on sleep start, with no midnight wipe, retaining a same-day prayer record until a later calendar day's sleep); Party2re intentionally performs this clear during explicit `Wake` ([Home](home.md#5-resting--sleeping-sleepcgi-homecgi)).
