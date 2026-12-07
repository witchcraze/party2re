# Alchemy Design

Alchemy (`lib/alchemy.cgi`) synthesizes items overnight; recipes, ingredients and transport are owned by code and [OpenAPI](../api/openapi.json).

- **Completion timing:** a synthesis completes only through sleeping at home (`lib/home.cgi:191`); elapsed time alone never completes it. **Difference:** legacy sets the flag when the character goes to bed; Go sets it at Wake, because a sleeping character cannot reach the facility.
- **Decision:** `comp_alc`, its hall-of-fame induction and completion news are awarded once, on the first `alchemy_recipes` (legacy `れしぴ`) view after every recipe is crafted, not when the last one is delivered.

## Delivery on Entry

Entering the facility (`scene_enter` to `alchemy`) delivers a completed synthesis to the Depot (`lib/alchemy.cgi:17,183–202`) past capacity ([delivery capacity](depot.md#delivery-capacity-by-caller)); there is no claim action.

## Recipe compendium

**Decision:** the compendium publishes only learned combinations (legacy `＠れしぴ`/`＠れんきん` and `home.cgi` recipe books); totals still count the whole catalog. Until a recipe has been crafted once its product stays unknown, so its name, result item and quantity are omitted rather than replaced with placeholder text.

Recipe books (`home.cgi:524–554`) choose in two stages: first a base item uniformly among bases that still have an unlearned recipe, then one of that base's unlearned recipes. **Pitfall:** each base therefore has equal odds regardless of how many combinations it has (`怒りのタトゥー` has no recipe as a base, so it never participates), and an exhausted book is still consumed.

## Gateway and Observation

Known differences from `lib/alchemy.cgi`:

- Automatic `finish` on load (17, 183–202) runs at `scene_enter`; GET never claims, so a saved selection delivers on the next entry.
- `れんきん` (99–144) takes an explicit `recipe_id` instead of base and material names.
- Entry delivery logs `finish`'s fixed `＠れんきんでかんせいしたものをうけとる` row and reply without starting a wait, because that line is no registered action (17, 185; `party.cgi:20–25`).
- Unlearned-recipe attempts log bare `＠れんきん` rather than typed names so they do not disclose combinations; `れしぴ` sets `$mes`, so it never logs even when it awards `comp_alc`.
