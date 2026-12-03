# Monster Grandpa & Pet Companion Design (モンスターじいさん・ペット)

## Capacity

- **Home capacity equals the owner's box capacity.** `lib/farm.cgi:17` sets a global limit of 8, but the file-scoped `my ($my_monster, $max_monster) = &get_monster_c($id)` at `:22` shadows it. The bring-home check (`:207`), the `@モンジィ` home-limit line (`:28`) and the header (`:58`) all read the shadowing value, so the 8 never applied. Heaven Wish grants write NPC companions as home members, like monsters, but skip both the count and the duplicate-name check (`lib/god.cgi:79-117`).
- **A gift is limited by the sender's capacity.** `おくる` checks the recipient (`farm.cgi:85`) with `get_monster_c` (`lib/system.cgi:1308-1321`). That routine counts the recipient's box but derives the limit from the acting player's `job_lv`/`over_monster`. A gift can therefore exceed the recipient's own capacity. The recipient then cannot tame or deposit until the box is back under their limit.
- `get_monster_c` applies `over_monster` before clamping it to 5 (`system.cgi:1313-1314`). The God wish stops at 5 (`lib/u_god.cgi:20`), so the order has no effect.

## Box order

Legacy self gifts move the selected monster to the end of the box. `okuru` appends it to the file it is still reading and keeps the appended row when rewriting the box (`party2/lib/farm.cgi:93–115`). Box-entry order affects the farm's selection prompts and which monsters Helper Quest consumes first. [#3273](https://github.com/witchcraze/party2re/issues/3273)
