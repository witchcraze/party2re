// Lists and records on every width (docs/architecture/browser-client.md#lists-and-records).
import { expect, test, type Page } from "@playwright/test";
import { actionKey, back, commands, offerAll, play, say, town, type Action, type Context } from "./support";

test.use({ locale: "en-US", timezoneId: "UTC" });

const at = "2026-12-16T12:00:00Z";
const here = (location_id: string, data: unknown, ...actions: Action[]): Context => town({ scene: { location_id, kind: "facility", title: location_id, data }, available_actions: [...actions, back, say] });
const page_ = { mode: "offset", offset: 0, limit: 20, next: null };
const home = { parent: "home", owner_name: "ゆうしゃ", owner_id: "char-1" };
const progress = { discovered_count: 1, total_catalog_count: 3, completion_percentage: 40, is_completed: false };
const many = <T>(count: number, row: (n: number) => T): T[] => Array.from({ length: count }, (_, n) => row(n + 1));
const gear = { entries: many(40, (n) => ({ item_id: `w${n}`, item_name: `はがねの大きなつるぎ${n}`, power: 100 + n, weight: n, price: 480000 })), progress };
const collection = here("home_collection", { ...home, weapons: gear, armors: gear, items: gear });
const monsters = many(40, (n) => ({ monster_id: `monster-${n}`, monster_name: `スライムナイト${n}`, habitat: "プニプニ平原", strong: 900, hp: 10, mp: 20, attack: 30, defense: 40, agility: 50, exp_reward: 60, gold_reward: 70, first_defeated_at: at }));
const book = here("home_monster_book", { ...home, entries: monsters, progress });
const guilds = here("join_guild", { parent: "town", selected: null, affiliation: null, page: page_, guilds: many(12, (n) => ({ id: `g${n}`, name: "あかつきの騎士団", points: 123456, notice: "今夜九時に集合してください。遅れる人は連絡を。", color: "" })) });
const sale = { slot_number: 12, item_name: "はがねの大きなつるぎ", price: 12000000, created_at: at };
const details = { store: { expires_at: at }, owner_name: "しょうにん", max_sales: 20, gold_sales: [sale], barter_sales: [{ ...sale, wish_item_name: "しあわせのくつ" }] };
const store = here("town1", { parent: "town", is_owner: false, details });
Object.assign(store.scene, { kind: "subject", subject: { target_kind: "store", target_id: "s1" } });
const terms = { price: 5000, cycle_days: 30, house_styles: [] };
const district = here("town1", {
  parent: "town", town: { id: "town1", name: "メケメケ村", max_houses: 10, ...terms }, store_terms: { max_stores: 5, ...terms },
  houses: [{ owner_name: "WWWWWWWW", expires_at: at }], stores: [{ store_name: "よろずや まほうの店", owner_name: "WWWWWWWW", expires_at: at }],
});
const vote = (voter_name: string, approve: boolean) => ({ voter_id: voter_name, voter_name, approve, voted_at: at });
const exile = here("exile", { parent: "town", board: { eligible: true, petitions: [{ id: "p1", applicant_name: "WWWWWWWW", target_name: "WWWWWWWW", reason: "何度も迷惑な発言をくり返したため", votes: [vote("まほうつかい", true), vote("そうりょ", false)] }] } });

// The weapon shop's own table, with both columns that only gear has.
const goods = many(20, (n) => ({ id: `w${n}`, name: "いばらのむち", retail_price: 36000, power: 100 + n, weight: 10 }));
const selling = (type: string) => here(`shop_${type}`, { items: goods, batch_items: goods }, offerAll("shop_purchase", "かう", { shop_type: type }), offerAll("shop_batch_purchase", "まとめてかう", { shop_type: type }));
const shop = selling("weapon");
const stored = many(20, (n) => ({ id: `i${n}`, name: "いばらのむち", quantity: 2, payout: 18000 }));
const depot = here("depot", { items: stored, item_count: 20, capacity: 50, ex_depot: 0, pending_remittances: [] }, offerAll("depot_sell", "うる"), offerAll("depot_sell_batch", "まとめてうる"));

const panel = (page: Page) => page.locator("#commands");
const spill = (page: Page) => panel(page).evaluate((node) => [node.scrollWidth - node.clientWidth, document.documentElement.scrollWidth - innerWidth, document.documentElement.scrollHeight - innerHeight]);

for (const [name, context] of Object.entries({ shop, depot, collection, book, guilds, store, district, exile })) {
  for (const width of [320, 360, 768, 1280]) {
    test(`${name} is read without moving it sideways, ${width} wide`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      await play(page, context);
      await expect(page.locator("#commands table").first()).toBeVisible();
      expect(await spill(page)).toEqual([0, 0, 0]);
      // A device may have a much wider font than the one here.
      await page.evaluate(() => (document.body.style.fontFamily = '"DejaVu Sans", Verdana'));
      expect(await spill(page)).toEqual([0, 0, 0]);
      // A number, a price or a date is never broken over two lines.
      const broken = await page.locator("#commands .number").evaluateAll((cells) => cells.filter((cell) => {
        const range = document.createRange();
        range.selectNodeContents(cell);
        return new Set([...range.getClientRects()].filter((r) => r.width).map((r) => Math.round(r.top))).size > 1;
      }).length);
      expect(broken).toBe(0);
    });
  }
}

test("a row shown as a block still says which heading each value has", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 800 });
  await play(page, store);
  const sales = page.getByRole("table", { name: "For sale" });
  await expect(sales.getByRole("columnheader")).toHaveText(["No.", "Item", "Price", "Listed"]);
  await expect(sales.getByRole("cell")).toHaveText(["12", "はがねの大きなつるぎ", "12000000G", "12/16/2026"]);
  const labels = () => sales.getByRole("cell").evaluateAll((cells) => cells.map((cell) => getComputedStyle(cell, "::before").content));
  expect((await labels()).map((label) => label.split('"')[1]!.trim())).toEqual(["No.", "Item", "Price", "Listed"]);
  await page.setViewportSize({ width: 1280, height: 800 });
  expect(new Set(await labels())).toEqual(new Set(["none"])); // the heading row says it
});

test("a thing for sale keeps its name on one line on the narrowest phone", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 800 });
  await play(page, shop);
  const row = page.getByRole("row", { name: "いばらのむち" }).first();
  expect((await row.getByRole("rowheader").boundingBox())!.height).toBeLessThan(60);
  await expect(row.getByRole("cell")).toHaveText(["36000G", "101", "10", ""]);
  const x = async (part: "columnheader" | "cell", nth: number) => {
    const { x, width } = (await (part === "cell" ? row : page).getByRole(part).nth(nth).boundingBox())!;
    return Math.round(x + width);
  };
  for (const nth of [0, 1, 2]) expect(await x("cell", nth)).toBe(await x("columnheader", nth + 1)); // the first heads the names
});

for (const [name, context, values] of [["weapon shop", shop, 4], ["item shop", selling("item"), 2], ["depot", depot, 2]] as const) {
  test(`the values of the ${name} share the whole width on the narrowest phone`, async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 800 });
    await play(page, context);
    const row = page.locator("#commands .goods tbody tr").first();
    await expect(row.getByRole("cell")).toHaveCount(values);
    const whole = (await row.boundingBox())!;
    const last = (await row.getByRole("cell").last().boundingBox())!;
    expect(Math.abs(last.x + last.width - whole.x - whole.width)).toBeLessThan(2);
    expect(Math.abs(last.width - whole.width / values)).toBeLessThan(2);
  });
}

test("a heading stands over its numbers though the first row has none", async ({ page }) => {
  const unpriced = { entries: [{ ...gear.entries[0], price: undefined }, ...gear.entries.slice(1)], progress };
  await play(page, here("home_collection", { ...home, weapons: unpriced, armors: gear, items: gear }));
  await expect(page.getByRole("columnheader", { name: "Price" }).first()).toHaveCSS("text-align", "end");
});

for (const width of [360, 1280]) {
  test(`the command names, the headings and the box stay beside a long list, ${width} wide`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    await play(page, collection);
    await panel(page).evaluate((node) => (node.scrollTop = 600));
    const names = (await page.locator("#names").boundingBox())!;
    const head = (await page.locator("#scene-details thead").first().locator("th").first().boundingBox())!;
    expect(Math.abs(names.y - (await panel(page).boundingBox())!.y)).toBeLessThan(2);
    expect(Math.abs(head.y - (names.y + names.height))).toBeLessThan(2);
    await expect(page.locator("#say-text")).toBeInViewport({ ratio: 1 });
  });
}

test("the widest table keeps its headings and names in sight while it moves", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await play(page, book);
  const frame = page.locator("#scene-details .wide");
  await expect.poll(() => frame.locator("thead tr").evaluate((node) => getComputedStyle(node, "::after").backgroundImage)).toContain("gradient"); // the mark that there is more
  await frame.evaluate((node) => {
    node.scrollIntoView();
    node.scrollLeft = 300;
    node.scrollTop = 400;
  });
  const box = (await frame.boundingBox())!;
  const name = (await frame.getByRole("cell", { name: "スライムナイト20" }).boundingBox())!;
  const head = (await frame.getByRole("columnheader", { name: "Name" }).boundingBox())!;
  expect(Math.abs(name.x - box.x)).toBeLessThan(2);
  expect(Math.abs(head.x - box.x)).toBeLessThan(2);
  expect(Math.abs(head.y - box.y)).toBeLessThan(2);
  expect(box.y + box.height).toBeLessThanOrEqual((await panel(page).boundingBox())!.y + (await panel(page).boundingBox())!.height + 1);
});

test("an open keyboard leaves room to scroll the whole panel", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 420 });
  await play(page, collection);
  await panel(page).evaluate((node) => (node.scrollTop = 200));
  await expect(page.locator("#names")).not.toBeInViewport();
});

const letter = (id: string, more: object = {}) => ({ id, sender_character_id: "a", sender_name: "まほうつかい", recipient_character_id: "b", recipient_name: "ゆうしゃ", content: "ありがとう", color: "", is_read: false, is_deleted_by_recipient: false, is_deleted_by_sender: false, created_at: at, ...more });
const published = (action: string, verb: string): Action => ({ ...offerAll(action, action), verb, category: "social" });

test("a box lists its letters by whom they are from or to, and takes one", async ({ page }) => {
  const letters = [letter("l1"), letter("l2", { is_read: true, content: "またね" })];
  const actions = [published("home_letter_read", "てがみをよむ"), published("home_letter_delete", "")];
  const inbox = here("home_inbox", { parent: "home", letters, total: 23, page: page_ }, ...actions);
  const outbox = here("home_outbox", { parent: "home", letters, page: page_ }, actions[1]!);
  const calls = await play(page, inbox, { [actionKey]: { status: 200, json: { success: true, action: "home_letter_read", result: { letter_id: "l1" }, context: outbox } } });
  await expect(page.locator("#actions p")).toHaveText("Letters: 23");
  const rows = page.locator("#actions fieldset button");
  await expect(rows).toHaveText(["まほうつかい: ありがとう 12/16, 12:00 PM Unread", "まほうつかい: またね 12/16, 12:00 PM"]);
  await rows.first().click();
  await expect(rows).toHaveText(["ゆうしゃ: ありがとう 12/16, 12:00 PM", "ゆうしゃ: またね 12/16, 12:00 PM"]);
  expect(commands(calls)).toEqual([{ action: "home_letter_read", params: { letter_id: "l1" } }]);
});

test("every empty list says so in the same words", async ({ page }) => {
  const none = { entries: [], progress };
  const empties: [string, unknown, number][] = [
    ["home_inbox", { parent: "home", letters: [], total: 0, page: page_ }, 1],
    ["home_outbox", { parent: "home", letters: [], page: page_ }, 1],
    ["home_notices", { parent: "home", notices: [], page: page_ }, 1],
    ["fleamarket", { parent: "town", listings: [], listing_count: 0, owned_listings: [], depot_items: [], page: page_ }, 1],
    ["helper", { parent: "town", quests: [] }, 1],
    ["join_guild", { parent: "town", guilds: [], selected: null, affiliation: null, page: page_ }, 1],
    ["exile", { parent: "town", board: { eligible: true, petitions: [] } }, 1],
    ["home_collection", { ...home, weapons: none, armors: none, items: none }, 3],
  ];
  for (const [location, data, count] of empties) {
    await play(page, here(location, data));
    await expect(page.locator("#commands").getByText("None yet.", { exact: true }), location).toHaveCount(count);
  }
});
