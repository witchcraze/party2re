import { expect, test, type Page } from "@playwright/test";
import { actionKey, back, commands, contextKey, count, offer, play, town, type Action, type Context, type Reply, openName } from "./support";

test.describe("Shops and Depot", () => {
  test.use({ locale: "en-US" });

  type Schemas = import("../src/api/schema.gen").components["schemas"];
  const shopType = { shop_type: { type: "string", const: "weapon" } };
  const purchase = offer("shop_purchase", "店でアイテム購入", { ...shopType, item_definition_id: { type: "string" } }, ["shop_type", "item_definition_id"], { shop_type: "weapon" });
  const sell = offer("shop_sell", "店にアイテム売却", { ...shopType, item_instance_id: { type: "string" } }, ["shop_type", "item_instance_id"], { shop_type: "weapon" });
  const deposit = offer("depot_deposit", "預かり所にアイテムを預ける", { item_id: { type: "string" } }, ["item_id"]);
  const withdraw = offer("depot_withdraw", "預かり所からアイテムを引き出す", { item_id: { type: "string" } });
  const sellStored = offer("depot_sell", "預かり所のアイテムを売る", { item_id: { type: "string" } }, ["item_id"]);
  const sellBatch = offer("depot_sell_batch", "預かり所のアイテムをまとめて売る", { item_ids: { type: "array", items: { type: "string" } } }, ["item_ids"]);
  const send = offer("depot_send_item", "相手の預かり所へアイテムを送る", { item_id: { type: "string" }, recipient_name: { type: "string" } }, ["item_id", "recipient_name"]);
  const lines = { type: "array", minItems: 1, items: { type: "object", properties: { item_definition_id: { type: "string" }, quantity: { type: "integer" } } } };
  const buyBatch = offer("shop_batch_purchase", "まとめてかう", { ...shopType, items: lines }, ["shop_type", "items"], { shop_type: "weapon" });
  const club = { instance_id: "w-1", definition_id: "weapon-02", name: "こんぼう", custom_name: "", enhancement_level: 0, quantity: 1 };
  const herb = { instance_id: "i-1", definition_id: "item-001", name: "やくそう", custom_name: "", enhancement_level: 0, quantity: 3 };

  function product(id: string, name: string, price: number, power?: number, weight?: number): Schemas["ShopProduct"] {
    const params = { item_definition_id: id };
    return { id, name, base_price: price, retail_price: price, select_params: { target_kind: "item", target_id: id }, purchase_params: params, power, weight };
  }

  function shop(items: Schemas["ShopProduct"][], held: Partial<Context["character"]["held"]> = {}, gold = 120, more: Action[] = [], batch_items = items): Context {
    const data: Schemas["ShopCatalogSceneData"] = {
      parent: "town",
      title: "武器屋",
      shop_type: "weapon",
      quantity: { minimum: 1, maximum: 49 },
      items,
      batch_items,
      page: { mode: "offset", offset: 0, limit: 20, next: null },
      sale_offer: held.weapon ? { item_instance_id: held.weapon.instance_id, item_definition_id: held.weapon.definition_id, name: held.weapon.name, payout: 25 } : null,
    };
    return town({
      character: { gold, held: { weapon: null, armor: null, item: null, ...held } },
      scene: { location_id: "shop_weapon", kind: "facility", title: "武器屋", data },
      available_actions: [purchase, sell, ...more, back],
    });
  }

  test("only a priced product shows its strength and weight", async ({ page }) => {
    const choose = offer("scene_select", "対象を選ぶ", { target_kind: { type: "string" }, target_id: { type: "string" } }, ["target_kind", "target_id"], { target_kind: "item" });
    await play(page, shop([product("weapon-02", "こんぼう", 50, 8, 6)], {}, 120, [choose]));
    await expect(goods(page).getByRole("row")).toHaveText([/^Item\s*Price\s*Strength\s*Weight$/, /^こんぼう\s*50G\s*8\s*6$/]);
    // Choosing a product alone shows nothing more, so it waits among the rest, folded.
    await openName(page, "More");
    await expect(page.getByRole("group", { name: "Choose" })).toBeHidden();
    await page.locator("summary", { hasText: "Choose" }).click();
    await expect(page.getByRole("group", { name: "Choose" }).getByRole("button")).toHaveText(["こんぼう"]);
  });

  test("a Depot that cannot grow names no price", async ({ page }) => {
    await play(page, depot([], {}, [], { ex_depot: 5, cost: null }));
    await expect(page.locator("#actions p")).toHaveText("Stored: 0 / 5 / Expanded 5 times");
  });

  function depot(items: Schemas["DepotSceneItem"][], held: Partial<Context["character"]["held"]> = {}, pending: Schemas["DepotRemittance"][] = [], more: { ex_depot?: number; cost?: number | null; actions?: Action[]; offset?: number } = {}): Context {
    const data: Schemas["DepotSceneData"] = {
      parent: "town",
      character_id: "char-1",
      capacity: 5,
      ex_depot: more.ex_depot ?? 0,
      item_count: items.length,
      items,
      page: { mode: "offset", offset: more.offset ?? 0, limit: 20, next: null },
      next_expansion_cost: more.cost === undefined ? 200000 : more.cost,
      pending_remittances: pending,
    };
    return town({
      character: { held: { weapon: null, armor: null, item: null, ...held } },
      scene: { location_id: "depot", kind: "facility", title: "預かり所", data },
      available_actions: [deposit, withdraw, ...(more.actions ?? []), back],
    });
  }

  const reply = (action: string, context: Context | null, status = 200, code?: string): Reply => ({
    status,
    json: code
      ? { success: false, error: { code, message: "x" }, context, ...(context ? {} : { context_error: { code: "CONTEXT_REFRESH_FAILED", message: "x" } }) }
      : { success: true, action, result: {}, context, ...(context ? {} : { context_error: { code: "CONTEXT_REFRESH_FAILED", message: "x" } }) },
  });
  /** The one list of a shop's goods, or of what can be sold. */
  const goods = (page: Page) => page.getByRole("table");
  const settled = (page: Page) => expect(page.locator("#play-reload")).toBeEnabled();

  test("a later Depot page leads back to the rows before it, even once its last item is withdrawn", async ({ page }) => {
    const item = { id: "w-1", name: "こんぼう" } as Schemas["DepotSceneItem"];
    const actions = [offer("scene_enter", "施設を選ぶ", { destination: { type: "string", enum: ["bank"] } }, ["destination"])];
    const emptied = depot([], { weapon: club }, [], { offset: 40, actions });
    // The withdrawal starts the action wait, which refuses every navigation command.
    const waiting = { ...emptied, character: { ...emptied.character, action_wait_ms: 2000 }, available_actions: [] };
    const calls = await play(page, depot([item], {}, [], { offset: 40, actions }), {
      [actionKey]: [reply("depot_withdraw", waiting), reply("scene_page", depot([item], {}, [], { offset: 20, actions })), reply("scene_page", depot([item], {}, [], { actions }))],
      [contextKey]: { status: 200, json: emptied },
    });
    const previous = page.getByRole("button", { name: "Previous page" });
    await expect(previous).toBeVisible();
    await page.getByRole("button", { name: "こんぼう" }).click();
    await settled(page);
    await expect(previous).toHaveCount(0);
    await previous.click(); // offered again by the read at the wait's end
    await settled(page);
    await previous.click();
    await expect(page.getByRole("button", { name: "こんぼう" })).toBeVisible();
    await expect(previous).toHaveCount(0); // the first page
    expect(commands(calls).slice(1)).toEqual([20, 0].map((offset) => ({ action: "scene_page", params: { destination: "depot", offset, limit: 20 } })));
  });

  test("a listed product is bought into the empty hand and the shop then offers to buy it back", async ({ page }) => {
    const before = shop([product("weapon-02", "こんぼう", 50, 8, 6)]);
    const after = shop([product("weapon-02", "こんぼう", 50)], { weapon: club }, 70);
    const calls = await play(page, before, { [actionKey]: [reply("shop_purchase", after), reply("shop_sell", before)] });
    await expect(page.locator("#scene-title")).toHaveText("Weapon Shop");
    await expect(goods(page).getByRole("row").nth(1)).toHaveText(/^こんぼう\s*50G\s*8\s*6$/);
    await expect(page.getByRole("group", { name: "Sell" })).toHaveCount(0); // nothing in the shop's hand
    await expect(page.locator("#actions input")).toHaveCount(0);

    await page.getByRole("button", { name: "こんぼう" }).click();
    await expect(page.locator("#status-list dd").nth(3)).toHaveText("70G");
    await expect(page.locator("#status-list dd").nth(7)).toHaveText("こんぼう");
    await openName(page, "Sell");
    await page.getByRole("group", { name: "Sell" }).getByRole("button", { name: "こんぼう 25G" }).click();
    await expect(page.locator("#status-list dd").nth(7)).toHaveText("None");
    expect(commands(calls)).toEqual([
      { action: "shop_purchase", params: { item_definition_id: "weapon-02", shop_type: "weapon" } },
      { action: "shop_sell", params: { item_instance_id: "w-1", shop_type: "weapon" } },
    ]);
  });

  test("a stale offer or missing gold keeps the rejection and charges once", async ({ page }) => {
    const stale = shop([product("weapon-02", "こんぼう", 50)]);
    const restocked = shop([product("weapon-04", "てつのやり", 80)]);
    const calls = await play(page, stale, {
      [actionKey]: [reply("shop_purchase", restocked, 404, "SHOP_ITEM_NOT_FOUND"), reply("shop_purchase", null, 400, "SHOP_INSUFFICIENT_FUNDS")],
      [contextKey]: [{ status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } }],
    });
    await page.getByRole("button", { name: "こんぼう" }).click();
    await expect(page.locator("#play-status")).toHaveText("That item is not sold here.");
    await expect(goods(page).getByRole("row").nth(1)).toHaveText(/^てつのやり\s*80G\s*0\s*0$/); // an omitted value is 0
    // A rejection whose refresh failed is read by GET; the failed read keeps the rejection and the last scene.
    await page.getByRole("button", { name: "てつのやり" }).click();
    await expect(page.locator("#play-status")).toContainText("You do not have enough gold.");
    await expect(page.locator("#play-status")).toContainText("Could not load the game state.");
    await expect(page.getByRole("button", { name: "てつのやり" })).toBeEnabled();
    expect(commands(calls)).toHaveLength(2);
    expect(count(calls, contextKey)).toBe(1);
  });

  test("a carried item is stored and retrieved by its ID", async ({ page }) => {
    const stored = { id: "w-1", definition_id: "weapon-02", name: "こんぼう", quantity: 1, enhancement_level: 0, payout: 25 };
    const calls = await play(page, depot([], { weapon: club, item: herb }), {
      [actionKey]: [reply("depot_deposit", depot([stored], { item: herb })), reply("depot_withdraw", depot([], { weapon: club, item: herb }))],
    });
    await expect(page.locator("#actions p")).toHaveText("Stored: 0 / 5 / Expanding costs 200000G");
    await expect(page.getByRole("group", { name: "Deposit" }).getByRole("button")).toHaveText(["こんぼう", "やくそう ×3"]);
    await expect(page.getByRole("group", { name: "Withdraw" })).toHaveCount(0); // nothing stored
    await expect(page.locator("#actions input")).toHaveCount(0);

    await page.getByRole("group", { name: "Deposit" }).getByRole("button", { name: "こんぼう" }).click();
    await expect(page.locator("#actions p")).toHaveText("Stored: 1 / 5 / Expanding costs 200000G");
    await expect(page.locator("#status-list dd").nth(7)).toHaveText("None");
    await openName(page, "Withdraw");
    await page.getByRole("group", { name: "Withdraw" }).getByRole("button", { name: "こんぼう" }).click();
    await expect(page.locator("#status-list dd").nth(7)).toHaveText("こんぼう");
    expect(commands(calls)).toEqual([
      { action: "depot_deposit", params: { item_id: "w-1" } },
      { action: "depot_withdraw", params: { item_id: "w-1" } },
    ]);
  });

  test("a full Depot keeps the rejection, and held gold is collected without an item", async ({ page }) => {
    const full = depot([1, 2, 3, 4, 5].map((n) => ({ id: `s-${n}`, definition_id: "item-001", name: "やくそう", quantity: 1, enhancement_level: 0, payout: 4 })), { weapon: club }, [{ amount: 300, source: "depot_transfer", sender_name: "Ann" }]);
    const calls = await play(page, full, { [actionKey]: [reply("depot_deposit", full, 400, "DEPOT_FULL"), reply("depot_withdraw", full)] });
    await openName(page, "Deposit");
    await page.getByRole("group", { name: "Deposit" }).getByRole("button", { name: "こんぼう" }).click();
    await expect(page.locator("#play-status")).toHaveText("The Depot is full.");
    await settled(page);
    await openName(page, "Withdraw");
    await page.getByRole("button", { name: "Collect held gold" }).click();
    await expect(page.locator("#play-status")).toBeEmpty();
    expect(commands(calls)).toEqual([
      { action: "depot_deposit", params: { item_id: "w-1" } },
      { action: "depot_withdraw", params: {} },
    ]);
  });

  test("stored rows are sold one at a time or together, with their payouts", async ({ page }) => {
    const rows = [
      { id: "s-1", definition_id: "weapon-02", name: "こんぼう", quantity: 1, enhancement_level: 0, payout: 25 },
      { id: "s-2", definition_id: "item-001", name: "やくそう", quantity: 3, enhancement_level: 0, payout: 12 },
      { id: "s-3", definition_id: "lost", name: "lost", quantity: 1, enhancement_level: 0, payout: null },
    ];
    const actions = [sellStored, sellBatch];
    const after = depot([rows[2]!], {}, [], { actions });
    const calls = await play(page, depot(rows, {}, [], { actions }), { [actionKey]: [reply("depot_sell", depot(rows.slice(1), {}, [], { actions })), reply("depot_sell_batch", after)] });
    await openName(page, "Sell");
    await expect(goods(page).getByRole("row")).toHaveText([/^Item\s*Price\s*Several$/, /^こんぼう\s*25G$/, /^やくそう ×3\s*12G$/, /^lost$/]); // a row without a value is listed by name alone
    await goods(page).getByRole("button", { name: "こんぼう" }).click();
    await expect(page.locator("#actions p")).toHaveText("Stored: 2 / 5 / Expanding costs 200000G");

    const batch = goods(page);
    await expect(batch.getByRole("checkbox")).toHaveCount(2);
    await page.getByRole("button", { name: "Sell several" }).click(); // nothing checked sends nothing
    await batch.getByLabel("やくそう ×3 12G").check();
    await batch.getByLabel("lost").check();
    await page.getByRole("button", { name: "Sell several" }).click();
    await expect(page.locator("#actions p")).toHaveText("Stored: 1 / 5 / Expanding costs 200000G");
    expect(commands(calls)).toEqual([
      { action: "depot_sell", params: { item_id: "s-1" } },
      { action: "depot_sell_batch", params: { item_ids: ["s-2", "s-3"] } },
    ]);
  });

  test("an empty Depot lists nothing to sell and a rejected batch is not resent", async ({ page }) => {
    const actions = [sellStored, sellBatch];
    const row = { id: "s-1", definition_id: "weapon-02", name: "こんぼう", quantity: 1, enhancement_level: 0, payout: 25 };
    const calls = await play(page, depot([row], {}, [], { actions }), {
      [actionKey]: [reply("depot_sell_batch", null, 404, "DEPOT_ITEM_NOT_FOUND")],
      [contextKey]: [{ status: 200, json: depot([], {}, [], { actions }) }],
    });
    await openName(page, "Sell");
    await goods(page).getByLabel("こんぼう 25G").check();
    await page.getByRole("button", { name: "Sell several" }).click();
    await expect(page.locator("#actions p")).toHaveText("Stored: 0 / 5 / Expanding costs 200000G");
    await expect(page.locator("#play-status")).not.toBeEmpty();
    await expect(goods(page)).toHaveCount(0);
    expect(commands(calls)).toHaveLength(1);
    expect(count(calls, contextKey)).toBe(1);
  });

  test("a carried item is sent to a typed recipient, and the header counts expansions", async ({ page }) => {
    const before = depot([], { weapon: club, item: herb }, [], { ex_depot: 2, actions: [send] });
    const calls = await play(page, before, { [actionKey]: [reply("depot_send_item", depot([], { item: herb }, [], { actions: [send] }))] });
    await expect(page.locator("#actions p")).toHaveText("Stored: 0 / 5 / Expanded 2 times / Expanding costs 200000G");
    const form = page.locator("form.action", { has: page.getByRole("button", { name: "Send" }) });
    await openName(page, "Send");
    await expect(form.getByLabel("Item").locator("option")).toHaveText(["こんぼう", "やくそう ×3"]);
    await form.getByLabel("Item").selectOption({ label: "やくそう ×3" });
    await form.getByLabel("To").fill("なかま");
    await form.getByRole("button", { name: "Send" }).click();
    await expect(page.locator("#actions p")).toHaveText("Stored: 0 / 5 / Expanding costs 200000G"); // no expansion, no count
    await expect(form.getByLabel("Item").locator("option")).toHaveText(["やくそう ×3"]);
    expect(commands(calls)).toEqual([{ action: "depot_send_item", params: { item_id: "i-1", recipient_name: "なかま" } }]);
  });

  test("with empty hands there is nothing to send", async ({ page }) => {
    await play(page, depot([], {}, [], { actions: [send] }));
    await expect(page.getByRole("button", { name: "Send" })).toHaveCount(0);
    await expect(page.locator("#actions input")).toHaveCount(0);
  });

  test("batch-listed products are bought together, each in its own quantity", async ({ page }) => {
    const catalog = [product("weapon-02", "こんぼう", 50), product("weapon-03", "どうのつるぎ", 100), product("weapon-04", "てつのやり", 80)];
    const calls = await play(page, shop(catalog, {}, 500, [buyBatch], catalog.slice(0, 2)), { [actionKey]: [reply("shop_batch_purchase", shop(catalog, {}, 300, [buyBatch], catalog.slice(0, 2)))] });
    await expect(goods(page).getByRole("button")).toHaveText(["こんぼう", "どうのつるぎ", "てつのやり"]);
    await expect(goods(page).getByRole("spinbutton")).toHaveCount(2); // a product the batch listing filters out is only bought alone
    await page.getByRole("button", { name: "Buy several" }).click(); // no quantity sends nothing
    await goods(page).getByLabel("Quantity of こんぼう").fill("2");
    await goods(page).getByLabel("Quantity of どうのつるぎ").fill("1");
    await page.getByRole("button", { name: "Buy several" }).click();
    await expect(page.locator("#status-list dd").nth(3)).toHaveText("300G");
    expect(commands(calls)).toEqual([
      {
        action: "shop_batch_purchase",
        params: {
          items: [
            { item_definition_id: "weapon-02", quantity: 2 },
            { item_definition_id: "weapon-03", quantity: 1 },
          ],
          shop_type: "weapon",
        },
      },
    ]);
  });
});
