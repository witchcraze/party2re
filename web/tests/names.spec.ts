// The command names and what they open (docs/architecture/browser-client.md#commands-and-the-input-box).
import { expect, test, type Page } from "@playwright/test";
import { actionKey, back, commands, contextKey, offer, offerAll, openName, play, say, speakIn, town, type Action, type Context, type Reply } from "./support";

test.use({ locale: "en-US" });

const text = { type: "string" };
const verb = (name: string, action: Action, category = "shop"): Action => ({ ...action, verb: name, category });
const every = ["alchemy", "altar", "auction", "bank", "blackmarket", "blacksmith", "casino", "chapel", "contest", "depot", "eventplaza", "exile", "farm", "fleamarket", "gemstore", "god", "guild", "helper", "home", "home_collection", "home_profile", "job", "join_guild", "lottery", "medal", "naming_hall", "oracle", "plantation", "quest", "replay", "secretshop", "shop_accessory", "shop_armor", "shop_item", "shop_weapon", "takarakuji", "tavern", "town", "town1", "town2", "wishingwell"];
const enter = verb("いどう", offer("scene_enter", "施設を選ぶ", { destination: { ...text, enum: [...every, "somewhere_new"] } }, ["destination"]), "navigation");
const visit = verb("ほーむ", offer("scene_home", "ほーむ", { owner_name: text }, ["owner_name"]), "navigation");
const whisper = verb("ささやき", offer("place_whisper", "ささやく", { recipient_name: text, text }, ["recipient_name", "text"]), "social");
const looks = [verb("しらべる", offer("npc_inspect", "しらべる"), "npc"), verb("しらべる", offer("player_inspect", "しらべる", { target_character_name: text }), "social")];
const anywhere = [enter, visit, back, whisper, ...looks, offer("place_screenshot", "すくしょ"), offer("rescue_request", "緊急救出要請", { reason: text }, ["reason"]), say];

const products = Array.from({ length: 20 }, (_, i) => ({ id: `w${i}`, name: `ぶき${i}`, retail_price: 20 + i, power: i, weight: 1 }));
const stored = products.slice(0, 5).map(({ id, name }) => ({ id, name, quantity: 1, payout: 5 }));
const at = (location_id: string, data: unknown, own: Action[], character: Partial<Context["character"]> = {}): Context =>
  town({ character, scene: { location_id, kind: "facility", title: location_id, data }, available_actions: [...anywhere, ...own] });
const depotData = { items: stored, item_count: 5, capacity: 5, ex_depot: 0, pending_remittances: [] };
const places: Record<string, { context: Context; first: (page: Page) => ReturnType<Page["locator"]> }> = {
  shop: {
    context: at("shop_weapon", { items: products, batch_items: products }, [offerAll("scene_select", "対象を選ぶ", { target_kind: "item" }), verb("かう", offerAll("shop_purchase", "店でアイテム購入", { shop_type: "weapon" })), verb("まとめてかう", offerAll("shop_batch_purchase", "まとめてかう", { shop_type: "weapon" }))]),
    first: (page) => page.getByRole("button", { name: "ぶき0", exact: true }),
  },
  depot: { context: at("depot", depotData, ["depot_expand", "depot_sell", "depot_sell_batch", "depot_sort", "depot_send_money", "depot_withdraw"].map((id) => offerAll(id, id))), first: (page) => page.getByRole("button", { name: "ぶき0", exact: true }) },
  "room list": { context: at("quest", { stages: [{ id: "s", name: "もり" }], modes: ["normal"], challenge_stages: [], dungeon_stages: [], match_stages: [], parties: [], runs: [], sealing_rooms: [], arenas: [], guild_battles: [] }, [offerAll("adventure_start", "冒険に出る"), offerAll("party_create", "つくる")]), first: (page) => page.getByLabel("Party name") },
  home: { context: at("home", {}, [offerAll("home_sleep", "自宅で休む"), offerAll("home_letter_send", "てがみをかく")]), first: (page) => page.locator("#actions [name=recipient_name]") },
  raffle: { context: at("lottery", { tickets: 1, cost: 1, special: false, prizes: [{ rank: "1", color_name: "金", name: "くつ" }] }, [offerAll("lottery_raffle", "福引を引く")]), first: (page) => page.getByRole("button", { name: "Draw raffle" }) },
  Plaza: { context: town({ available_actions: [...anywhere, offerAll("park_divinate", "うらない")] }), first: (page) => page.getByRole("button", { name: "Weapon Shop" }) },
};

for (const [width, height] of [[360, 800], [1280, 800]] as const) {
  for (const [name, { context, first }] of Object.entries(places)) {
    test(`the ${name}'s first command is in sight at ${width}×${height}, and so is the way on`, async ({ page }) => {
      await page.setViewportSize({ width, height });
      await play(page, context);
      await expect(first(page)).toBeInViewport({ ratio: 0.9 });
      for (const always of ["Go to", "More"]) await expect(page.locator("#names").getByRole("button", { name: always, exact: true })).toBeInViewport({ ratio: 0.9 });
    });
  }
}

test("names cut at the edge are shaded until their end, and only where there are more", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await play(page, places.depot!.context, { [contextKey]: { status: 200, json: places.raffle!.context } });
  const strip = page.locator("#names > :first-child");
  const shaded = () => strip.evaluate((node) => getComputedStyle(node, "::after").backgroundImage !== "none");
  await expect.poll(shaded).toBe(true);
  const width = await strip.evaluate((node) => node.scrollWidth);
  await strip.evaluate((node) => (node.scrollLeft = node.scrollWidth));
  await expect.poll(shaded).toBe(false);
  expect(await strip.evaluate((node) => node.scrollWidth)).toBe(width); // the shade takes no room
  await strip.evaluate((node) => (node.scrollLeft -= 4));
  await expect.poll(shaded).toBe(true);
  for (const always of ["Go to", "More"]) await expect(page.locator("#names").getByRole("button", { name: always, exact: true })).toBeInViewport({ ratio: 1 });
  await page.locator("#play-reload").click();
  await expect(page.locator("#scene-title")).toHaveText("lottery");
  await expect.poll(shaded).toBe(false);
});

for (const [width, height] of [[360, 800], [1280, 500]] as const) {
  test(`a field that takes the focus shows its name and what to correct, ${width}×${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    const calls = await play(page, places["room list"]!.context);
    await speakIn(page, "日本語");
    await openName(page, "冒険に出る");
    const form = page.locator("#actions form").first();
    const name = form.locator("[name=name]");
    const chosen = form.getByLabel("進行速度");
    await chosen.selectOption({ index: 1 });
    const kept = await chosen.inputValue();
    const inSight = async () => {
      const top = (await form.locator("label", { has: page.locator("[name=name]") }).boundingBox())!.y;
      const names = (await page.locator("#names").boundingBox())!;
      expect(top).toBeGreaterThanOrEqual(names.y + names.height - 0.5);
      await expect(name).toBeInViewport({ ratio: 1 });
    };
    const send = form.locator("[type=submit]");
    await send.scrollIntoViewIfNeeded();
    await send.click();
    await expect(name).toBeFocused();
    await inSight();
    expect(await name.evaluate((node: HTMLInputElement) => node.validationMessage)).toBe("この欄を入力してください。");
    await expect(chosen).toHaveValue(kept);
    expect(commands(calls)).toEqual([]);

    await send.focus();
    for (let i = 0; i < 20 && !(await name.evaluate((node) => node === document.activeElement)); i++) await page.keyboard.press("Shift+Tab");
    await inSight();
    await name.fill("たび");
    expect(await name.evaluate((node: HTMLInputElement) => node.checkValidity())).toBe(true); // the message does not outlive the fault
  });
}

for (const [width, height] of [[320, 568], [360, 800], [768, 500]] as const) {
  test(`going back through a table's quantities keeps each name in sight, ${width}×${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await play(page, places.shop!.context);
    await page.locator("#actions .goods input").nth(12).focus();
    for (let i = 0; i < 24; i++) {
      await page.keyboard.press("Shift+Tab");
      const [name, headings] = await page.evaluate(() => [document.activeElement!.closest("tr")!.querySelector("th")!, document.querySelector("#actions thead")!].map((node) => node.getBoundingClientRect()));
      expect(name!.top, `step ${i}`).toBeGreaterThanOrEqual(headings!.bottom - 0.5);
      await expect(page.locator(":focus")).toBeInViewport({ ratio: 1 });
    }
  });
}

test("a number out of range is refused in the page's language", async ({ page }) => {
  const calls = await play(page, at("bank", { deposit: 0, money: 0 }, [offer("bank_deposit", "預ける", { amount: { type: "integer", minimum: 1, maximum: 50 } }, ["amount"])]));
  const amount = page.locator("#actions [name=amount]");
  for (const [value, message] of [["0", "Enter 1 or more."], ["51", "Enter 50 or less."], ["1.5", "Enter a whole number."], ["", "Fill in this field."]] as const) {
    await amount.fill(value);
    await page.locator("#actions form [type=submit]").click();
    expect(await amount.evaluate((node: HTMLInputElement) => node.validationMessage)).toBe(message);
  }
  await amount.pressSequentially("1e"); // no number, though not empty
  await page.locator("#actions form [type=submit]").click();
  expect(await amount.evaluate((node: HTMLInputElement) => node.validationMessage)).toBe("Enter a whole number.");
  expect(commands(calls)).toEqual([]);
});

test("every destination is listed once by kind, two presses away, with the present one marked", async ({ page }) => {
  // The Plaza's own pages turn a list this one already holds whole.
  const next = offer("scene_page", "ページを選ぶ", { destination: { ...text, const: "bank" } }, ["destination"], { destination: "bank", offset: 20, limit: 20 });
  const bank = at("bank", { deposit: 0, money: 0 }, []);
  const calls = await play(page, { ...bank, available_actions: [...bank.available_actions, next] }, { [actionKey]: { status: 200, json: { success: true, action: "scene_enter", result: {}, context: bank } } });
  await openName(page, "Go to");
  const list = page.getByRole("group", { name: "Go to" });
  await expect(list.getByRole("button")).toHaveCount(every.length + 1);
  await expect(page.getByRole("group", { name: "Shopping" }).getByRole("button").first()).toHaveText("Weapon Shop");
  await expect(page.getByRole("group", { name: "Other" }).getByRole("button")).toHaveText(["somewhere_new"]); // published later than this client
  await expect(list.locator("[aria-current=location]")).toHaveText(["Bank"]);
  await list.getByRole("button", { name: "Depot" }).click();
  await expect.poll(() => commands(calls)).toEqual([{ action: "scene_enter", params: { destination: "depot" } }]);
  await expect(page.locator("#say-text")).toHaveValue("");
});

test("a command of an unknown kind is the place's own and can be used", async ({ page }) => {
  const juggle = { ...offer("juggle", "おてだま", { ball: { ...text, enum: ["red"] } }, ["ball"]), category: "circus" };
  const bow = { ...offer("bow", "おじぎ"), category: "circus" };
  const there = at("eventplaza", { goods: [] }, [juggle, bow]);
  const calls = await play(page, there, { [actionKey]: { status: 200, json: { success: true, action: "juggle", result: {}, context: there } } });
  await expect(page.locator("#names button")).toHaveText(["おてだま", "おじぎ", "Go to", "More"]);
  await page.getByRole("button", { name: "red" }).click();
  await page.locator("#say [type=submit]").click();
  await expect.poll(() => commands(calls)).toEqual([{ action: "juggle", params: { ball: "red" } }]);
});

test("a pressed name opens its list and is written for the choice to follow, but never over words", async ({ page }) => {
  const calls = await play(page, places.shop!.context, { [actionKey]: { status: 200, json: { success: true, action: "shop_purchase", result: {}, context: places.shop!.context } } });
  const box = page.locator("#say-text");
  await openName(page, "Buy");
  await expect(box).toHaveValue("＠かう>");
  await expect(page.getByRole("table", { name: "Buy" })).toBeVisible(); // the whole list, to compare
  await box.press("End");
  await box.pressSequentially("き1");
  await expect(page.locator("#candidates button")).toHaveCount(11); // which typing narrows
  await openName(page, "Go to");
  await expect(box).toHaveValue("＠いどう>");
  await openName(page, "Buy");
  await page.getByRole("button", { name: "ぶき3", exact: true }).click();
  await expect(box).toHaveValue("＠かう>ぶき3");
  expect(commands(calls)).toEqual([]);
  await page.locator("#say [type=submit]").click();
  await expect.poll(() => commands(calls)).toEqual([{ action: "shop_purchase", params: { shop_type: "weapon", item_definition_id: "w3" } }]);
  await expect(box).toHaveValue("");
  await box.fill("こんにちは");
  await openName(page, "Go to");
  await expect(box).toHaveValue("こんにちは");
  await expect(page.getByRole("group", { name: "Go to" })).toBeVisible();
});

test("a recalled command gives way to the name pressed, and one typed by hand stays", async ({ page }) => {
  await play(page, places.shop!.context, { [actionKey]: { status: 200, json: { success: true, action: "shop_purchase", result: {}, context: places.Plaza!.context } } });
  const box = page.locator("#say-text");
  await page.getByRole("button", { name: "ぶき0", exact: true }).click();
  await page.locator("#say [type=submit]").click();
  await expect(box).toHaveValue("");
  await page.locator("#say-again").click();
  await expect(box).toHaveValue("＠かう>ぶき0"); // which the Plaza does not know
  await openName(page, "Go to");
  await expect(box).toHaveValue("＠いどう>");
  await expect(page.getByRole("group", { name: "Go to" })).toBeVisible();
  await box.fill("＠かう>ぶき1");
  await openName(page, "Go to");
  await expect(box).toHaveValue("＠かう>ぶき1");
});

test("names tell every command apart, in Japanese by the ＠ names where they can", async ({ page }) => {
  const depot = at("depot", depotData, [verb("おくる", offerAll("depot_send_money", "相手へゴールドを送る")), verb("おくる", offerAll("depot_send_item", "相手の預かり所へアイテムを送る")), verb("ひきだす", offerAll("depot_withdraw", "引き出す"))], { held: { weapon: null, armor: null, item: { instance_id: "i", definition_id: "item-1", name: "やくそう", custom_name: "", enhancement_level: 0, quantity: 1 } } });
  await play(page, depot, { [contextKey]: { status: 200, json: depot } });
  await speakIn(page, "日本語");
  // As in the original, the two that share a name are one name; each tells below what it is for.
  await expect(page.locator("#names button")).toHaveText(["ひきだす", "おくる", "いどう", "そのほか"]);
  await openName(page, "おくる");
  const [gold, item] = [page.locator("#actions details").first(), page.locator("#actions details").last()];
  await expect(page.locator("#actions summary")).toHaveText(["相手へゴールドを送る", "相手の預かり所へアイテムを送る"]); // the opened one last, so that both are in sight
  await expect(item.locator("form")).toBeVisible();
  await expect(gold.locator("form")).toBeHidden();
  await gold.locator("summary").click();
  await gold.locator("[name=amount]").fill("70");
  await page.locator("#play-reload").click();
  await expect(page.locator("#play-reload")).toBeEnabled();
  await expect(gold.locator("[name=amount]")).toHaveValue("70"); // still open, with what it holds
  await openName(page, "そのほか");
  await expect(page.locator("#actions button", { hasText: "しらべる" })).toHaveText(["この場の主をしらべる", "プレイヤーをしらべる"]);
});

test("a command named in the box opens its own form among those that share its name", async ({ page }) => {
  const quest = places["room list"]!.context.scene.data as Record<string, unknown>;
  await play(page, at("quest", quest, [verb("パーティー", offerAll("adventure_start", "冒険に出る")), verb("パーティー", offerAll("party_create", "パーティーをつくる"))]));
  await speakIn(page, "日本語");
  const [create, start] = [page.locator("#actions details").first(), page.locator("#actions details").last()];
  await expect(page.locator("#actions summary")).toHaveText(["パーティーをつくる", "冒険に出る"]);
  await expect(create.locator("form")).toBeHidden();
  await page.locator("#say-text").fill("＠パーティーをつくる");
  await expect(create.locator("form")).toBeVisible();
  await create.locator("summary").click(); // which stays closed again while the text is the same
  await expect(create.locator("form")).toBeHidden();
  await expect(start.locator("form")).toBeVisible();
});

test("an opened form and what it holds outlive refreshes and the action wait", async ({ page }) => {
  const send = offerAll("depot_send_money", "送る");
  const depot = (gold: number, items = stored) => at("depot", { ...depotData, items }, [send, offerAll("depot_withdraw", "引き出す"), offerAll("depot_sell_batch", "まとめて")], { gold });
  const waiting = { ...depot(3), character: { ...depot(3).character, action_wait_ms: 60_000 }, available_actions: [say] };
  const read = (context: Context): Reply => ({ status: 200, json: context });
  await play(page, depot(1), { [contextKey]: [read(depot(2, stored.slice(1))), read(waiting), read(depot(4))] });
  await openName(page, "Send gold");
  const form = page.locator("#actions form");
  await form.getByLabel("To").fill("まほこ");
  await form.locator("[name=amount]").fill("70");
  for (const [names, gold] of [[5, 2], [1, 3], [5, 4]] as const) {
    await page.locator("#play-reload").dispatchEvent("click"); // as an automatic refresh, without moving the focus
    await expect(page.locator("#status-list dd").nth(3)).toHaveText(`${gold}G`);
    await expect(page.locator("#names button")).toHaveCount(names);
    if (gold === 2) await expect(form.locator("[name=amount]")).toBeFocused(); // although the stored items changed
  }
  await expect(form.getByLabel("To")).toHaveValue("まほこ");
  await expect(form.locator("[name=amount]")).toHaveValue("70");
});

test("the one 更新 also counts as being here where the server takes it", async ({ page }) => {
  const there = at("bank", { deposit: 0, money: 0 }, [offer("presence_refresh", "更新"), offer("presence_enter", "ログイン")]);
  const calls = await play(page, there, { [actionKey]: { status: 200, json: { success: true, action: "presence_refresh", result: {}, context: there } } });
  await openName(page, "More");
  await expect(page.getByRole("button", { name: "Refresh" })).toHaveCount(1);
  await expect(page.locator("#commands").getByRole("button", { name: /Log in|Refresh|Reload/ })).toHaveCount(0);
  await page.getByRole("button", { name: "Refresh" }).click();
  await expect.poll(() => commands(calls)).toEqual([{ action: "presence_refresh", params: {} }]);
});

test("opening the rest writes nothing, whichever command stands first in it", async ({ page }) => {
  const rescue = offer("rescue_request", "緊急救出要請", { reason: text }, ["reason"]);
  const asleep = town({ character: { is_sleeping: true }, scene: { location_id: "sleep", kind: "activity", title: "休息中", data: { activities: [] } }, available_actions: [rescue] });
  const waiting = { ...at("bank", { deposit: 0, money: 0 }, [], { action_wait_ms: 60_000 }), available_actions: [rescue, say] };
  const gone = town({ scene: { location_id: "shop_weapon", kind: "selection_unavailable", title: "", data: { parent: "town" } }, available_actions: [back, looks[1]!, say] });
  await play(page, asleep, { [contextKey]: [waiting, gone].map((json) => ({ status: 200, json })) });
  for (const [title, label] of [["Sleeping", "Reason"], ["bank", "Reason"], ["The selected target is not available.", "Player"]] as const) {
    if (title !== "Sleeping") await page.locator("#play-reload").click();
    await expect(page.locator("#scene-title")).toHaveText(title);
    await openName(page, "More");
    await expect(page.locator("#actions").getByLabel(label)).toBeVisible();
    await expect(page.locator("#say-text")).toHaveValue("");
    await expect(page.locator("#say-text")).not.toBeFocused();
  }
});

test("a destination keeps the focus while the place around it is refreshed", async ({ page }) => {
  const bank = (deposit: number) => at("bank", { deposit, money: 0 }, []);
  await play(page, bank(1), { [contextKey]: { status: 200, json: bank(2) } });
  await openName(page, "Go to");
  const depot = page.getByRole("group", { name: "Go to" }).getByRole("button", { name: "Depot" });
  await depot.focus();
  const read = page.waitForResponse((r) => r.url().endsWith("/context"));
  await page.locator("#play-reload").dispatchEvent("click"); // as an automatic refresh, without moving the focus
  await read;
  await expect(page.locator("#play-reload")).toBeEnabled();
  await expect(depot).toBeFocused();
});

test("switching tabs over speech or moving places does not hide later typed candidates", async ({ page }) => {
  const armorShop = at("shop_armor", { items: products.slice(0, 3), batch_items: products.slice(0, 3) }, [verb("かう", offerAll("shop_purchase", "店でアイテム購入", { shop_type: "armor" }))]);
  await play(page, places.shop!.context, { [contextKey]: { status: 200, json: armorShop } });
  const box = page.locator("#say-text");

  // Pressing Buy suppresses duplicate candidates while Buy's list is open.
  await openName(page, "Buy");
  await expect(box).toHaveValue("＠かう>");
  await expect(page.locator("#candidates button")).toHaveCount(0);

  // Typing speech makes the box non-replaceable, then switching to Go to clears the old opening scope.
  await box.fill("こんにちは");
  await openName(page, "Go to");
  await expect(box).toHaveValue("こんにちは");
  await expect(page.getByRole("group", { name: "Go to" })).toBeVisible();

  // Manually typing the previous tab's prefix now shows its candidates.
  await box.fill("＠かう>");
  await expect(page.locator("#candidates button")).toHaveCount(products.length);

  // Clearing the box while staying on the same tab also clears the tab-opened prefix.
  await openName(page, "Buy");
  await expect(page.locator("#candidates button")).toHaveCount(0);
  await page.locator("#say-again").click();
  await expect(box).toHaveValue("");
  await box.fill("＠かう>");
  await expect(page.locator("#candidates button")).toHaveCount(products.length);

  // Moving to another place also clears the tab-opened prefix.
  await openName(page, "Buy");
  await expect(page.locator("#candidates button")).toHaveCount(0);
  await page.locator("#play-reload").click();
  await expect(page.locator("#scene-title")).toHaveText("shop_armor");
  await expect(box).toHaveValue("＠かう>");
  await expect(page.locator("#candidates button")).toHaveCount(3);
});
