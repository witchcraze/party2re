// Where to go: the usual places at one press, every other one behind its kind. One stray visit replaces none of them, as every button after it would move.
import { expect, test, type Page } from "@playwright/test";
import { actionKey, back, commands, contextKey, offer, openName, play, type Context, type Reply, speakIn, town, waiting } from "./support";

test.use({ locale: "en-US" });

const text = { type: "string" };
const always = ["alchemy", "altar", "auction", "bank", "blacksmith", "casino", "chapel", "contest", "depot", "eventplaza", "exile", "farm", "fleamarket", "gemstore", "helper", "home", "home_adventure_record", "home_collection", "home_job_master", "home_monster_book", "home_profile", "job", "join_guild", "lottery", "medal", "naming_hall", "oracle", "plantation", "quest", "replay", "shop_accessory", "shop_armor", "shop_item", "shop_weapon", "takarakuji", "tavern", "town", "town1", "town2", "town3", "town4", "wishingwell"];
const visit = { ...offer("scene_home", "ほーむ", { owner_name: text }, ["owner_name"]), verb: "ほーむ" };
const at = (location_id: string, more: string[] = [], without: string[] = []): Context => town({
  scene: { location_id, kind: location_id === "town" ? "town" : "facility", title: location_id, data: {} },
  available_actions: [{ ...offer("scene_enter", "施設を選ぶ", { destination: { ...text, enum: [...always, ...more].filter((id) => !without.includes(id)) } }, ["destination"]), verb: "いどう" }, visit, ...(location_id === "town" ? [] : [back])],
});
const entered = (...contexts: Context[]): Reply[] => contexts.map((context) => ({ status: 200, json: { success: true, action: "scene_enter", result: {}, context } }));

const first = ["Weapon Shop", "Armor Shop", "Item Shop", "Depot", "Adventuring Parties", "Home"];
const shown = (page: Page) => page.locator(".places:visible button");
const open = (page: Page, kind: string) => page.locator(".kinds").getByRole("button", { name: kind, exact: true }).click();
const move = async (page: Page, kind: string, place: string) => {
  await open(page, kind);
  await shown(page).getByText(place, { exact: true }).click();
  await expect(page.locator("#play-reload")).toBeEnabled();
};

test("every destination stands once under its kind, and the present one is marked", async ({ page }) => {
  // The Plaza's own pages turn a list this one already holds whole.
  const next = offer("scene_page", "ページを選ぶ", { destination: { ...text, const: "bank" } }, ["destination"], { destination: "bank", offset: 20, limit: 20 });
  const bank = at("bank", ["somewhere_new"]);
  const calls = await play(page, { ...bank, available_actions: [...bank.available_actions, next] }, { [actionKey]: entered(bank) });
  await openName(page, "Go to");
  const kinds = await page.locator(".kinds button").allTextContents();
  expect(kinds).toEqual(["Frequent", "Shopping", "Money, items", "Adventure", "Training", "Games", "Towns, guilds", "Homes, records", "Other"]);
  const all: string[] = [];
  for (const kind of kinds.slice(1)) {
    await open(page, kind);
    await expect(page.getByRole("group", { name: kind })).toBeVisible();
    all.push(...(await shown(page).allTextContents()).filter((name) => name !== "Visit home"));
    if (kind === "Money, items") await expect(page.locator(".places:visible [aria-current=location]")).toHaveText(["Bank"]);
    if (kind === "Homes, records") await expect(page.locator(".places:visible [name=owner_name]")).toBeVisible(); // someone else's home
    if (kind === "Other") await expect(shown(page)).toHaveText(["somewhere_new"]); // published later than this client
  }
  expect(all).toHaveLength(always.length + 1);
  expect(new Set(all).size).toBe(always.length + 1);
  await move(page, "Money, items", "Auction Hall");
  expect(commands(calls)).toEqual([{ action: "scene_enter", params: { destination: "auction" } }]);
  await expect(page.locator("#say-text")).toHaveValue("");
});

test("a place visited twice becomes a usual one, a single visit replaces none, and the order stays", async ({ page }) => {
  const plaza = at("town");
  await play(page, plaza, { [actionKey]: entered(...Array<Context>(5).fill(plaza)) });
  await expect(shown(page)).toHaveText(first);
  await move(page, "Games", "Casino");
  await expect(shown(page)).toHaveText(first); // and the list is back at the usual places
  await move(page, "Money, items", "Bank");
  await move(page, "Money, items", "Bank");
  // In the order of the kinds, not of the visits; the place given up is the one that longest went without a visit.
  const now = ["Armor Shop", "Item Shop", "Bank", "Depot", "Adventuring Parties", "Home"];
  await expect(shown(page)).toHaveText(now);

  // The browser remembers it for the next time.
  expect(await page.evaluate(() => localStorage.getItem("party2.places"))).toBe(JSON.stringify(["casino", "bank", "bank"]));
});

test("typed moves count too, and habits give way after thirty moves", async ({ page }) => {
  await page.addInitScript(() => localStorage.getItem("party2.places") ?? localStorage.setItem("party2.places", JSON.stringify([...Array(3).fill("casino"), ...Array(27).fill("quest")])));
  const plaza = at("town");
  await play(page, plaza, { [actionKey]: entered(...Array<Context>(3).fill(plaza)) });
  await expect(shown(page).getByText("Casino")).toHaveCount(1);
  for (let i = 0; i < 2; i++) {
    await page.locator("#say-text").fill("＠ほーむ");
    await page.locator("#say [type=submit]").click();
    await expect(page.locator("#say-text")).toHaveValue("");
  }
  await expect(shown(page)).toHaveText(first);
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem("party2.places")!).length)).toBe(30);
});

test("a usual place that cannot be entered now leaves its room to the next one", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("party2.places", JSON.stringify(["guild", "guild", "guild", "farm"])));
  await play(page, at("town", [], ["shop_item"]));
  await expect(shown(page)).toHaveText(["Weapon Shop", "Armor Shop", "Depot", "Adventuring Parties", "Old Monster Keeper", "Home"]);
});

test("a place newer than this client stands last among the usual ones, as its kind does", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("party2.places", JSON.stringify(["somewhere_new", "somewhere_new", "somewhere_new"])));
  await play(page, at("town", ["somewhere_new"]));
  await expect(shown(page)).toHaveText([...first.slice(1), "somewhere_new"]);
});

test("looking through the rooms of a home makes no habit forgotten", async ({ page }) => {
  const home = at("home", ["home_inbox"]);
  await play(page, home, { [actionKey]: entered(home, home) });
  await openName(page, "Go to");
  await move(page, "Frequent", "Inbox");
  await openName(page, "Go to");
  await move(page, "Frequent", "Depot");
  expect(await page.evaluate(() => localStorage.getItem("party2.places"))).toBe(JSON.stringify(["depot"]));
});

for (const broken of ["refuses", "holds something else"]) {
  test(`the first places serve while the storage ${broken}`, async ({ page }) => {
    await page.addInitScript((refuses) => {
      localStorage.setItem("party2.places", '{"a":1}');
      if (!refuses) return;
      for (const method of ["getItem", "setItem"] as const) {
        const real = Storage.prototype[method] as (...given: string[]) => string | null;
        Storage.prototype[method] = function (this: Storage, ...given: string[]) {
          if (given[0] === "party2.places") throw new Error("blocked");
          return real.apply(this, given);
        } as never;
      }
    }, broken === "refuses");
    const plaza = at("town");
    const calls = await play(page, plaza, { [actionKey]: entered(plaza) });
    await expect(shown(page)).toHaveText(first);
    await move(page, "Frequent", "Depot");
    await expect(shown(page)).toHaveText(first);
    expect(commands(calls)).toEqual([{ action: "scene_enter", params: { destination: "depot" } }]);
  });
}

test("the way back and what is reached only from here follow the usual places", async ({ page }) => {
  const rooms = ["home_inbox", "home_outbox", "home_notices", "home_custom_skill"];
  await play(page, at("home", rooms), { [contextKey]: [{ status: 200, json: at("shop_item", ["secretshop"]) }, { status: 200, json: at("oracle", ["blackmarket"]) }] });
  await openName(page, "Go to");
  await expect(shown(page)).toHaveText([...first, "Back", "Inbox", "Outbox", "Notices", "Custom Skills"]);
  for (const place of ["Secret Shop", "Black Market"]) {
    await page.locator("#play-reload").click();
    await expect(page.locator("#play-reload")).toBeEnabled();
    await openName(page, "Go to");
    await expect(shown(page)).toHaveText([...first, "Back", place]);
  }
});

test("an opened kind stays over a refresh and can be changed during a wait", async ({ page }) => {
  const plaza = at("town");
  await play(page, waiting(plaza), { [contextKey]: [{ status: 200, json: waiting(plaza) }, { status: 200, json: waiting(at("town", ["god"])) }] });
  await open(page, "Training");
  await expect(shown(page).first()).toBeDisabled(); // a move waits
  const places = await shown(page).count();
  for (const more of [0, 1]) {
    await page.locator("#play-reload").click();
    await expect(page.locator("#play-reload")).toBeEnabled();
    await expect(page.locator(".kinds [aria-pressed=true]")).toHaveText("Training");
    await expect(shown(page)).toHaveCount(places + more);
  }
});

test("typing after ＠いどう still looks through every place", async ({ page }) => {
  await play(page, at("bank"));
  await speakIn(page, "日本語");
  const box = page.locator("#say-text");
  await openName(page, "いどう");
  await expect(box).toHaveValue("＠いどう>");
  await expect(page.locator("#say-hint")).toContainText(String(always.length));
  await box.fill("＠いどう>町");
  await expect(page.locator("#candidates button")).toHaveText(["キノコ町", "スライム町"]);
});

for (const [width, height] of [[360, 640], [360, 800], [1280, 800]] as const) {
  test(`the usual places are in sight at once, and so is what a kind opens, ${width}×${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await play(page, at("shop_item"));
    await speakIn(page, "日本語");
    await openName(page, "いどう");
    await expect(shown(page)).toHaveCount(7);
    for (const place of await shown(page).all()) await expect(place).toBeInViewport({ ratio: 1 });
    if (height === 800) for (const kind of await page.locator(".kinds button").all()) await expect(kind).toBeInViewport({ ratio: 0.95 });
    // The place one is in takes no more room than elsewhere, so nothing beside it moves.
    const marked = (await shown(page).getByText("道具屋").boundingBox())!.width;
    expect(marked).toBeCloseTo((await shown(page).getByText("武器屋").boundingBox())!.width, 0);

    await page.locator("#commands").evaluate((panel) => (panel.scrollTop = panel.scrollHeight));
    await open(page, "家と記録");
    await expect(shown(page).first()).toBeInViewport({ ratio: 1 });
    await expect(shown(page).first()).toHaveText("自宅");
  });
}
