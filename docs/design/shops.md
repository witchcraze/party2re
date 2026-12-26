# Standard Shops Design

## Purpose

This document records legacy findings and decisions for the town shops (weapon, armor, item and accessory) and the secret shop. Catalog tiers, prices, synthesis recipes, dialogue and transport are owned by code and [OpenAPI](../api/openapi.json).

## Helper quest exclusion

Items requested by helper quests are not sold (`get_helper_item`, filtered by legacy item kind and number). In every shop, including the secret shop, a helper read failure aborts the listing or purchase before any change. **Pitfall (reproduced):** armor batch purchase passes the weapon kind (`armor.cgi:119`) while single armor purchase passes the armor kind (`armor.cgi:52`). A requested armor can still be bought in a batch, and armor-NN leaves the batch listing while weapon-NN is requested. Catalog products therefore report single and batch listing membership separately.

## Batch purchase and accessory synthesis

- **Batch purchase (`まとめてかう`):** legacy splits typed names on `<>` and buys each one (`weapon.cgi:116`, `armor.cgi:115`, `item.cgi:137`), so a repeated name buys another unit; a `shop_batch_purchase` line's quantity stands for that repetition and always delivers past Depot capacity ([delivery capacity](depot.md#delivery-capacity-by-caller)). One batch is capped at 49 units in total: legacy limits the escaped comment to 500 characters (`system.cgi:708-725`, `$max_comment`), fitting at most 49 shortest-named items (`<>` counts as 8 characters), and a fixed unit cap keeps that scale without making quantity-form limits depend on item name length.
- **Accessory synthesis (`ごうせい`, `accessory.cgi:100–101,172–292`):** legacy fails when continuous `rand(100) > rate` (`accessory.cgi:184`), while Go succeeds when `random.Intn(100) < rate`; for integer rates both give the displayed percentage. Missing materials are a logged reply that changes nothing (`accessory.cgi:204–206`).
- `get_depot` is an uncalled utility, not an omitted action.

## Secret shop

The item shop's `＠ひみつのみせ` (`item.cgi:45–67`) is registered in `%actions` but not `@actions`: only the keeper's `しらべる` reply hints at it, and below job level 7 it returns without a message. Go likewise offers `shop_secretshop` only through the keeper's `npc_inspect` ([NPC interaction](../architecture/place-log.md#npc-interaction)), and the secret shop is entered only from the item shop. Stored uncompleted helper requests exclude their targets, also after expiry, until no other uncompleted request needs them ([Helper lifecycle](rescue-and-helper.md#lifecycle-and-expiration)). Inventory delivery registers the item collection (`secret.cgi:61–62`); Depot delivery does not. Puff-puff (`ぱふぱふ`, `secretshop_puffpuff`) has no effect beyond its dialogue; like legacy `pafupafu` (`$to_name = $m`), its actor and NPC rows are private to the actor ([NPC interaction](../architecture/place-log.md#npc-interaction)).
