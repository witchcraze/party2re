# Monster Grandpa & Pet Companion Design (モンスターじいさん・ペット)

## Capacity

- **Home and box limits match.** The owner's box limit shadows the unused home limit of 8 (`lib/farm.cgi:17,22,28,58,207`). Both tips use that limit because the fixed 30 at `:29` understates even the initial capacity. Heaven Wish adds home companions without checking capacity or duplicate names (`lib/god.cgi:79-117`).
- **A gift is limited by the sender's capacity.** `おくる` checks the recipient (`farm.cgi:85`) with `get_monster_c` (`lib/system.cgi:1308-1321`). That routine counts the recipient's box but derives the limit from the acting player's `job_lv`/`over_monster`. A gift can therefore exceed the recipient's own capacity. The recipient then cannot tame or deposit until the box is back under their limit.
- `get_monster_c` applies `over_monster` before clamping it to 5 (`system.cgi:1313-1314`). The God wish stops at 5 (`lib/u_god.cgi:20`), so the order has no effect.
