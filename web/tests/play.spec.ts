import { expect, test, type Page, type Request } from "@playwright/test";
import spec from "../../docs/api/openapi.json" with { type: "json" };
import type { components } from "../src/api/schema.gen";
import { count, login, signedIn, stubApi, town, type Context, type Handlers, type Reply } from "./support";

type Action = Context["available_actions"][number];

type Declared = { "x-source"?: unknown; "x-current"?: string; items?: { properties?: Record<string, Declared> } };
type Command = { if: { properties: { action: { const: string } } }; then: { properties: { params?: { properties?: Record<string, Declared> } } } };
const declared = new Map((spec.components.schemas.CharacterActionRequest.allOf as unknown as Command[]).map((c) => [c.if.properties.action.const, c.then.properties.params?.properties ?? {}]));

/** The input with the source and current value the published schema declares for it. */
function withSource(property: object, source?: Declared): object {
  const line = (property as Declared).items?.properties;
  const items = line && { items: { ...(property as { items: object }).items, properties: Object.fromEntries(Object.entries(line).map(([name, p]) => [name, withSource(p, source?.items?.properties?.[name])])) } };
  return { ...(source?.["x-source"] !== undefined && { "x-source": source["x-source"] }), ...(source?.["x-current"] && { "x-current": source["x-current"] }), ...property, ...items };
}

function offer(action: string, label: string, properties: Record<string, unknown> = {}, required: string[] = [], template?: Record<string, unknown>): Action {
  return {
    action,
    label,
    category: "navigation",
    style: "secondary",
    required_params: required,
    params_schema: { type: "object", additionalProperties: false, properties: Object.fromEntries(Object.entries(properties).map(([name, p]) => [name, withSource(p as object, declared.get(action)?.[name])])), required },
    ...(template && { params_template: template }),
  };
}

const enter = offer("scene_enter", "施設を選ぶ", { destination: { type: "string", enum: ["bank", "home"] } }, ["destination"]);
const say = offer("place_say", "発言する", { text: { type: "string", minLength: 1 } }, ["text"]);
const back = offer("scene_back", "戻る");
const wake = offer("home_wake", "起きる");
const rescue = offer("rescue_request", "救助", { reason: { type: "string" } }, ["reason"]);
const markup = `<img src=x onerror="window.pwned=1">`;

const plaza = town({
  character: {
    action_wait_ms: 3000,
    held: {
      weapon: { instance_id: "w", definition_id: "wea-1", name: "こんぼう", custom_name: "", enhancement_level: 0, quantity: 1 },
      armor: { instance_id: "a", definition_id: "arm-1", name: "ぬののふく", custom_name: "My<b>Coat</b>", enhancement_level: 0, quantity: 1 },
      item: null,
    },
  },
  scene: {
    members: [
      { kind: "npc", name: "@ガイド", color: "#ffff00", icon_url: "", aura_effect: 0 },
      { kind: "character", name: markup, color: "red;background:url(javascript:1)", icon_url: "javascript:window.pwned=1", aura_effect: 0 },
    ],
    place_log: [
      { occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "character", name: markup, color: "red;background:url(javascript:1)", text: markup, private: false },
      { occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "character", name: "ないしょ", color: "#ff0000", text: "こんにちは", private: true },
    ],
  },
  available_actions: [enter, say],
});

const bank = town({ scene: { location_id: "bank", kind: "facility", title: "銀行", dialogue: "いらっしゃい", speaker: { name: "銀行員", icon_url: "" }, data: {} }, available_actions: [back] });

/** The quest list with nothing listed; tests override the rows they exercise. */
const questList = { stages: [], challenge_stages: [], dungeon_stages: [], match_stages: [], parties: [], runs: [], sealing_rooms: [], arenas: [], guild_battles: [] };

const actionKey = "POST /api/v1/characters/char-1/actions";
const contextKey = "GET /api/v1/characters/char-1/context";
const entered = (context: Context): Reply => ({ status: 200, json: { success: true, action: "presence_enter", result: {}, context } });
const commands = (calls: Request[]) =>
  calls
    .filter((r) => r.url().endsWith("/actions"))
    .map((r) => r.postDataJSON() as { action: string; params: unknown })
    .filter((body) => body.action !== "presence_enter");

/** Signs in and enters with the given observation; later replies follow it in order. */
async function play(page: Page, context: Context, handlers: Handlers = {}): Promise<Request[]> {
  const later = handlers[actionKey];
  const calls = await stubApi(page, { ...signedIn, ...handlers, [actionKey]: [entered(context), ...(later ? [later].flat() : [])] });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  return calls;
}

test.describe("English", () => {
  test.use({ locale: "en-US" });

  test("shows the owned header, an inert log and the offered destinations", async ({ page }) => {
    await play(page, plaza);
    await expect(page.locator("#status-list dd")).toHaveText(["Mage Lv3", "7 / 11 ", "12 / 12 ", "120G", "18", "16", "9", "こんぼう", "My<b>Coat</b>", "None"]);
    await expect(page.locator("#scene-title")).toHaveText("Plaza");
    await expect(page.locator("#members li")).toHaveText(["@ガイド", markup]);
    await expect(page.locator("#members li").first()).toHaveAttribute("style", "color: rgb(255, 255, 0);");
    await expect(page.locator("#members li").nth(1)).not.toHaveAttribute("style");
    await expect(page.locator("#members img")).toHaveCount(0);
    await expect(page.locator("#timers li").first()).toHaveText(/^Next action in [1-3]s\.$/);

    const log = page.locator("#place-log li");
    await expect(log.nth(0).locator("bdi")).toHaveText([markup, markup]);
    await expect(log.nth(0).locator("bdi").first()).not.toHaveAttribute("style");
    await expect(log.nth(1)).toHaveClass("whisper");
    await expect(page.locator("#place-log img")).toHaveCount(0);
    expect(await page.evaluate(() => (window as { pwned?: unknown }).pwned)).toBeUndefined();

    const destinations = page.getByRole("group", { name: "Go to" });
    await expect(destinations.getByRole("button")).toHaveText(["Bank", "Home"]);
  });

  test("a destination is entered by keyboard and the response's context replaces the scene", async ({ page }) => {
    const calls = await play(page, plaza, { [actionKey]: { status: 200, json: { success: true, action: "scene_enter", result: {}, context: bank } } });
    const target = page.getByRole("button", { name: "Bank" });
    for (let i = 0; i < 40 && !(await target.evaluate((el) => el === document.activeElement)); i++) await page.keyboard.press("Tab");
    await expect(target).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(page.locator("#scene-title")).toHaveText("Bank");
    await expect(page.locator("#scene-dialogue")).toHaveText("銀行員: いらっしゃい");
    await expect(page.locator("#place-log-section")).toBeHidden();
    expect(commands(calls)).toEqual([{ action: "scene_enter", params: { destination: "bank" } }]);
    expect(count(calls, contextKey)).toBe(0);
  });

  test("speech sends the typed text and keeps templates verbatim", async ({ page }) => {
    const sleep = offer("home_sleep", "休む", { target_home_id: { type: "string", const: "char-1" } }, [], { target_home_id: "char-1" });
    const calls = await play(page, town({ available_actions: [say, sleep] }), { [actionKey]: { status: 200, json: { success: true, action: "place_say", result: {}, context: town({ available_actions: [say, sleep] }) } } });
    await page.getByLabel("Text").fill(markup);
    await page.getByRole("button", { name: "Say" }).click();
    await expect(page.getByLabel("Text")).toHaveValue("");
    await page.getByRole("button", { name: "Rest" }).click();
    await expect.poll(() => commands(calls)).toEqual([
      { action: "place_say", params: { text: markup } },
      { action: "home_sleep", params: { target_home_id: "char-1" } },
    ]);
  });

  test("templated commands keep optional inputs but never ask for one only a template gives", async ({ page }) => {
    // Schema constants are sent even without a template, with an input or none.
    const join = offer("party_join", "参加", { party_id: { type: "string", const: "p1" }, password: { type: "string" } }, ["party_id"]);
    const leave = offer("party_leave", "離れる", { party_id: { type: "string", const: "p1" } }, ["party_id"]);
    const use = offer("home_item_use", "つかう", { instance_id: { type: "string" } }, ["instance_id"]);
    const page2 = offer("scene_page", "ページを選ぶ", { destination: { type: "string", const: "town" }, offset: { type: "integer", const: 20 }, limit: { type: "integer", const: 20 }, cursor: { type: "string" } }, ["destination"], { destination: "town", offset: 20, limit: 20 });
    const nowhere = offer("scene_enter", "施設を選ぶ", { destination: { type: "string", enum: [] } }, ["destination"]);
    const home = town({ scene: { location_id: "home", kind: "facility", title: "ゆうしゃの家", data: { view: { private: { items: [{ instance_id: "item-1", name: "やくそう", quantity: 3 }] } } } }, available_actions: [join, leave, use, page2, nowhere] });
    const ok = (action: string): Reply => ({ status: 200, json: { success: true, action, result: {}, context: home } });
    const calls = await play(page, home, { [actionKey]: [ok("party_join"), ok("party_join"), ok("party_leave"), ok("home_item_use"), ok("scene_page")] });

    await expect(page.locator("#scene-title")).toHaveText("ゆうしゃの家"); // a selected Home keeps its owner's title
    await expect(page.getByRole("group", { name: "Go to" })).toHaveCount(0);
    await expect(page.locator("#actions input[name=cursor]")).toHaveCount(0);
    // A click disables the controls at once; enabled again means the response rebuilt the scene.
    const submit = async (name: string) => {
      await page.getByRole("button", { name }).click();
      await expect(page.locator("#play-reload")).toBeEnabled();
    };
    await submit("Join");
    await page.locator("#actions input[name=password]").fill("secret");
    await submit("Join");
    await submit("Leave the party");
    await submit("やくそう ×3");
    await submit("Next page");
    await expect.poll(() => commands(calls)).toEqual([
      { action: "party_join", params: { party_id: "p1" } },
      { action: "party_join", params: { party_id: "p1", password: "secret" } },
      { action: "party_leave", params: { party_id: "p1" } },
      { action: "home_item_use", params: { instance_id: "item-1" } },
      { action: "scene_page", params: { destination: "town", offset: 20, limit: 20 } },
    ]);
  });

  test("a rejection shows its reason with the refreshed context", async ({ page }) => {
    const calls = await play(page, plaza, {
      [actionKey]: { status: 409, json: { success: false, error: { code: "ACTION_WAIT", message: "wait" }, context: plaza } },
    });
    await page.getByRole("button", { name: "Bank" }).click();
    await expect(page.locator("#play-status")).toHaveText("You cannot act yet.");
    expect(count(calls, contextKey)).toBe(0);
  });

  test("an untranslated rejection falls back to the server's message, and a missing context is read by GET", async ({ page }) => {
    const calls = await play(page, plaza, {
      [actionKey]: { status: 400, json: { success: false, error: { code: "BANK_CLOSED", message: "The bank is closed." }, context: null, context_error: { code: "CONTEXT_REFRESH_FAILED", message: "x" } } },
      [contextKey]: { status: 200, json: bank },
    });
    await page.getByRole("button", { name: "Bank" }).click();
    await expect(page.locator("#scene-title")).toHaveText("Bank");
    await expect(page.locator("#play-status")).toHaveText("The bank is closed.");
    expect(count(calls, contextKey)).toBe(1);
  });

  const unknown: [string, Reply][] = [
    ["server error", { status: 500, json: { success: false, error: { code: "EXECUTION_FAILED", message: "x" } } }],
    ["lost response", "abort"],
  ];
  for (const [name, reply] of unknown) {
    test(`an unknown outcome (${name}) is checked by GET and never resent`, async ({ page }) => {
      const calls = await play(page, plaza, { [actionKey]: reply, [contextKey]: [{ status: 500, json: { error: "x" } }, { status: 200, json: bank }] });
      await page.getByRole("button", { name: "Bank" }).click();
      await expect(page.locator("#play-status")).toContainText("Could not confirm the result of the command.");
      await expect(page.locator("#play-status")).toContainText("Could not load the game state.");
      await page.getByRole("button", { name: "Reload" }).click();
      await expect(page.locator("#scene-title")).toHaveText("Bank");
      expect(commands(calls)).toHaveLength(1);
      expect(count(calls, contextKey)).toBe(2);
    });
  }

  test("a success whose refresh failed is completed by GET only", async ({ page }) => {
    const calls = await play(page, plaza, {
      [actionKey]: { status: 200, json: { success: true, action: "scene_enter", result: {}, context: null, context_error: { code: "CONTEXT_REFRESH_FAILED", message: "x" } } },
      [contextKey]: { status: 200, json: bank },
    });
    await page.getByRole("button", { name: "Bank" }).click();
    await expect(page.locator("#scene-title")).toHaveText("Bank");
    await expect(page.locator("#play-status")).toBeEmpty();
    expect(commands(calls)).toHaveLength(1);
  });

  test("an unavailable selection offers only its safe choices", async ({ page }) => {
    const unavailable = town({ scene: { kind: "selection_unavailable", location_id: "shop_weapon", title: "選択した対象は利用できません", dialogue: "戻って対象を選び直してください。", data: { parent: "town" } }, available_actions: [back] });
    const calls = await play(page, unavailable, { [actionKey]: { status: 200, json: { success: true, action: "scene_back", result: {}, context: plaza } } });
    await expect(page.locator("#scene-title")).toHaveText("The selected target is not available.");
    await expect(page.locator("#actions button")).toHaveText(["Back"]);
    await page.getByRole("button", { name: "Back" }).click();
    await expect(page.locator("#scene-title")).toHaveText("Plaza");
    expect(commands(calls)).toEqual([{ action: "scene_back", params: {} }]);
  });

  test("sleep keeps its timer, reads by GET at the deadline and wakes only on request", async ({ page }) => {
    await page.clock.install();
    const timer = { id: "sleep", action_type: "home_sleep", label: "睡眠", execute_at: "2026-12-16T00:00:00Z" };
    const asleep = town({ character: { is_sleeping: true }, scene: { location_id: "sleep", kind: "activity", data: { activities: [] } }, ongoing_actions: [{ ...timer, remaining_seconds: 3, is_ready: false }], available_actions: [rescue] });
    const due = { ...asleep, ongoing_actions: [{ ...timer, remaining_seconds: 0, is_ready: true }], available_actions: [wake, rescue] };
    const calls = await play(page, asleep, {
      [contextKey]: { status: 200, json: due },
      [actionKey]: [
        { status: 200, json: { success: true, action: "rescue_request", result: {}, context: asleep } },
        { status: 200, json: { success: true, action: "home_wake", result: {}, context: plaza } },
      ],
    });
    await expect(page.locator("#timers li").nth(1)).toHaveText("睡眠: 3s left.");
    await page.getByLabel("Reason").fill("たすけて");
    await page.getByRole("button", { name: "Call for rescue" }).click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "rescue_request", params: { reason: "たすけて" } }]);

    await page.clock.fastForward(5000);
    await expect(page.getByRole("button", { name: "Wake up" })).toBeVisible(); // the deadline's GET offers Wake
    await expect(page.locator("#timers li").nth(1)).toHaveText("睡眠: time is up.");
    expect(count(calls, contextKey)).toBe(1);
    await page.clock.fastForward(120_000);
    expect(count(calls, contextKey)).toBe(1); // ready sleep waits for the player, never an automatic wake
    expect(commands(calls)).toHaveLength(1);

    await page.getByRole("button", { name: "Wake up" }).click();
    await expect(page.locator("#scene-title")).toHaveText("Plaza");
    expect(commands(calls)[1]).toEqual({ action: "home_wake", params: {} });
  });

  test("overdue work stays visible and is re-read a bounded number of times", async ({ page }) => {
    await page.clock.install();
    const overdue = town({ ongoing_actions: [{ id: "job-1", action_type: "training", label: "修行", execute_at: "2026-12-16T00:00:00Z", remaining_seconds: 0, is_ready: true }] });
    const calls = await play(page, overdue, { [contextKey]: { status: 200, json: overdue } });
    await expect(page.locator("#timers li").nth(1)).toHaveText("修行: time is up.");
    for (let i = 1; i <= 4; i++) {
      await page.clock.fastForward(60_000);
      await expect.poll(() => count(calls, contextKey)).toBe(i);
      await expect(page.locator("#play-reload")).toBeEnabled(); // the next retry is scheduled once the response is handled
    }
    await page.clock.fastForward(600_000);
    await expect(page.locator("#timers li").nth(1)).toHaveText("修行: time is up.");
    expect(count(calls, contextKey)).toBe(4);
  });

  test("the end of the action wait is read by GET and its commands appear", async ({ page }) => {
    await page.clock.install();
    const waiting = town({ character: { action_wait_ms: 4000 }, available_actions: [say] });
    const ready = { ...plaza, character: { ...plaza.character, action_wait_ms: 0 } };
    const calls = await play(page, waiting, { [contextKey]: { status: 200, json: ready } });
    await expect(page.getByRole("group", { name: "Go to" })).toHaveCount(0);
    await page.clock.fastForward(3000);
    expect(count(calls, contextKey)).toBe(0);
    await page.clock.fastForward(2000);
    await expect(page.getByRole("group", { name: "Go to" }).getByRole("button")).toHaveText(["Bank", "Home"]);
    await page.clock.fastForward(60_000);
    expect(count(calls, contextKey)).toBe(1);
    expect(commands(calls)).toHaveLength(0);
  });

  test("the chosen refresh interval reads by GET only, restarting with each context and pausing for a pending command", async ({ page }) => {
    await page.clock.install();
    const calm = town({ available_actions: [say] });
    const calls = await play(page, calm, { [contextKey]: { status: 200, json: calm }, [actionKey]: { status: 200, json: { success: true, action: "place_say", result: {}, context: calm } } });
    const refresh = page.getByLabel("Auto refresh");
    await expect(refresh.locator("option")).toHaveText(["Off", "10s", "15s", "20s", "30s", "60s", "90s"]);
    await page.clock.fastForward(120_000);
    expect(count(calls, contextKey)).toBe(0); // Off is the original's default
    await refresh.selectOption("10");
    await expect(page.locator("#timers li").last()).toHaveText("Refresh in 10s.");
    await page.clock.fastForward(11_000);
    await expect.poll(() => count(calls, contextKey)).toBe(1);
    await page.clock.fastForward(6_000);
    const speak = async () => {
      await page.getByLabel("Text").fill("やあ");
      await page.getByRole("button", { name: "Say" }).click();
    };
    await speak();
    await expect(page.locator("#play-reload")).toBeEnabled();
    await page.clock.fastForward(6_000);
    expect(count(calls, contextKey)).toBe(1); // the command's context restarted the countdown
    await page.clock.fastForward(5_000);
    await expect.poll(() => count(calls, contextKey)).toBe(2);
    await page.route("**/actions", () => {}); // a command left pending
    await speak();
    await page.clock.fastForward(30_000);
    expect(count(calls, contextKey)).toBe(2);
  });

  test("a failed refresh waits a full interval, and ending play turns refreshing off", async ({ page }) => {
    await page.clock.install();
    const calm = town();
    const calls = await play(page, calm, { [contextKey]: [{ status: 500, json: {} }, "abort", { status: 200, json: calm }] });
    await page.getByLabel("Auto refresh").selectOption("10");
    await page.clock.fastForward(11_000);
    await expect.poll(() => count(calls, contextKey)).toBe(1);
    await expect(page.locator("#play-reload")).toBeEnabled();
    await page.clock.fastForward(5_000);
    expect(count(calls, contextKey)).toBe(1); // no retry each second after a 500
    await page.clock.fastForward(6_000);
    await expect.poll(() => count(calls, contextKey)).toBe(2);
    await expect(page.locator("#play-reload")).toBeEnabled();
    await page.clock.fastForward(5_000);
    expect(count(calls, contextKey)).toBe(2); // nor after a lost response

    await page.getByRole("button", { name: "Log out" }).click();
    await expect(page.getByRole("button", { name: "@Log in" })).toBeVisible();
    await page.clock.fastForward(60_000);
    expect(count(calls, contextKey)).toBe(2);
    await login(page, "ゆうしゃ", "");
    await expect(page.getByLabel("Auto refresh")).toHaveValue("0");
    await expect(page.locator("#timers li")).toHaveCount(1); // no refresh countdown
    await page.clock.fastForward(60_000);
    expect(count(calls, contextKey)).toBe(2);
  });

  test("controls fit a narrow screen", async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await play(page, town({ ...plaza, scene: { ...plaza.scene, place_log: [{ ...plaza.scene.place_log[0]!, text: "W".repeat(300) }] } }));
    await expect(page.getByRole("button", { name: "Bank" })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });
});

test.describe("Japanese", () => {
  test.use({ locale: "ja-JP" });

  test("controls, destinations and timers are in Japanese", async ({ page }) => {
    await stubApi(page, { ...signedIn, [actionKey]: entered(plaza) });
    await page.goto("/");
    const form = page.locator("#login-form");
    await form.getByLabel("プレイヤー").fill("ゆうしゃ");
    await form.getByLabel("パスワード").fill("correct horse battery");
    await page.getByRole("button", { name: "＠ログイン" }).click();
    await expect(page.locator("#scene-title")).toHaveText("交流広場");
    await expect(page.getByRole("group", { name: "施設を選ぶ" }).getByRole("button")).toHaveText(["銀行", "自宅"]);
    await expect(page.locator("#status-list dt").first()).toHaveText("職業");
    await expect(page.locator("#timers li").first()).toHaveText(/^次の行動まで [1-3] 秒$/);
  });
});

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
      npc: { shop_type: "weapon", npc_name: "@武器屋" },
      quantity: { minimum: 1, maximum: 9999 },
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
    await expect(page.getByRole("group", { name: "Buy" }).getByRole("button")).toHaveText(["こんぼう 50G Strength 8 Weight 6"]);
    await expect(page.getByRole("group", { name: "Choose" }).getByRole("button")).toHaveText(["こんぼう"]);
  });

  function depot(items: Schemas["DepotSceneItem"][], held: Partial<Context["character"]["held"]> = {}, pending: Schemas["DepotRemittance"][] = [], more: { ex_depot?: number; actions?: Action[] } = {}): Context {
    const data: Schemas["DepotSceneData"] = {
      parent: "town",
      character_id: "char-1",
      capacity: 5,
      ex_depot: more.ex_depot ?? 0,
      item_count: items.length,
      items,
      page: { mode: "offset", offset: 0, limit: 20, next: null },
      next_expansion_cost: 200000,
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
  const settled = (page: Page) => expect(page.locator("#play-reload")).toBeEnabled();

  test("a listed product is bought into the empty hand and the shop then offers to buy it back", async ({ page }) => {
    const before = shop([product("weapon-02", "こんぼう", 50, 8, 6)]);
    const after = shop([product("weapon-02", "こんぼう", 50)], { weapon: club }, 70);
    const calls = await play(page, before, { [actionKey]: [reply("shop_purchase", after), reply("shop_sell", before)] });
    await expect(page.locator("#scene-title")).toHaveText("Weapon Shop");
    await expect(page.getByRole("group", { name: "Buy" }).getByRole("button")).toHaveText(["こんぼう 50G Strength 8 Weight 6"]);
    await expect(page.getByRole("group", { name: "Sell" })).toHaveCount(0); // nothing in the shop's hand
    await expect(page.locator("#actions input")).toHaveCount(0);

    await page.getByRole("button", { name: "こんぼう 50G" }).click();
    await expect(page.locator("#status-list dd").nth(3)).toHaveText("70G");
    await expect(page.locator("#status-list dd").nth(7)).toHaveText("こんぼう");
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
      [contextKey]: [{ status: 500, json: { error: "x" } }],
    });
    await page.getByRole("button", { name: "こんぼう 50G" }).click();
    await expect(page.locator("#play-status")).toHaveText("That item is not sold here.");
    await expect(page.getByRole("group", { name: "Buy" }).getByRole("button")).toHaveText(["てつのやり 80G Strength 0 Weight 0"]); // an omitted value is 0
    // A rejection whose refresh failed is read by GET; the failed read keeps the rejection and the last scene.
    await page.getByRole("button", { name: "てつのやり 80G" }).click();
    await expect(page.locator("#play-status")).toContainText("You do not have enough gold.");
    await expect(page.locator("#play-status")).toContainText("Could not load the game state.");
    await expect(page.getByRole("button", { name: "てつのやり 80G" })).toBeEnabled();
    expect(commands(calls)).toHaveLength(2);
    expect(count(calls, contextKey)).toBe(1);
  });

  test("a carried item is stored and retrieved by its ID", async ({ page }) => {
    const stored = { id: "w-1", definition_id: "weapon-02", name: "こんぼう", quantity: 1, enhancement_level: 0, payout: 25 };
    const calls = await play(page, depot([], { weapon: club, item: herb }), {
      [actionKey]: [reply("depot_deposit", depot([stored], { item: herb })), reply("depot_withdraw", depot([], { weapon: club, item: herb }))],
    });
    await expect(page.locator("#actions p")).toHaveText("Stored: 0 / 5");
    await expect(page.getByRole("group", { name: "Deposit" }).getByRole("button")).toHaveText(["こんぼう", "やくそう ×3"]);
    await expect(page.getByRole("group", { name: "Withdraw" })).toHaveCount(0); // nothing stored
    await expect(page.locator("#actions input")).toHaveCount(0);

    await page.getByRole("group", { name: "Deposit" }).getByRole("button", { name: "こんぼう" }).click();
    await expect(page.locator("#actions p")).toHaveText("Stored: 1 / 5");
    await expect(page.locator("#status-list dd").nth(7)).toHaveText("None");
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
    await page.getByRole("group", { name: "Deposit" }).getByRole("button", { name: "こんぼう" }).click();
    await expect(page.locator("#play-status")).toHaveText("The Depot is full.");
    await settled(page);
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
    const one = page.getByRole("group", { name: "Sell", exact: true });
    await expect(one.getByRole("button")).toHaveText(["こんぼう 25G", "やくそう ×3 12G", "lost"]); // a row without a value is listed by name alone
    await one.getByRole("button", { name: "こんぼう 25G" }).click();
    await expect(page.locator("#actions p")).toHaveText("Stored: 2 / 5");

    const batch = page.getByRole("group", { name: "Sell several" });
    await expect(batch.getByRole("checkbox")).toHaveCount(2);
    await page.getByRole("button", { name: "Sell several" }).click(); // nothing checked sends nothing
    await batch.getByLabel("やくそう ×3 12G").check();
    await batch.getByLabel("lost").check();
    await page.getByRole("button", { name: "Sell several" }).click();
    await expect(page.locator("#actions p")).toHaveText("Stored: 1 / 5");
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
    await page.getByRole("group", { name: "Sell several" }).getByLabel("こんぼう 25G").check();
    await page.getByRole("button", { name: "Sell several" }).click();
    await expect(page.locator("#actions p")).toHaveText("Stored: 0 / 5");
    await expect(page.locator("#play-status")).not.toBeEmpty();
    await expect(page.getByRole("group", { name: "Sell", exact: true })).toHaveCount(0);
    await expect(page.getByRole("group", { name: "Sell several" })).toHaveCount(0);
    expect(commands(calls)).toHaveLength(1);
    expect(count(calls, contextKey)).toBe(1);
  });

  test("a carried item is sent to a typed recipient, and the header counts expansions", async ({ page }) => {
    const before = depot([], { weapon: club, item: herb }, [], { ex_depot: 2, actions: [send] });
    const calls = await play(page, before, { [actionKey]: [reply("depot_send_item", depot([], { item: herb }, [], { actions: [send] }))] });
    await expect(page.locator("#actions p")).toHaveText("Stored: 0 / 5 / Expanded 2 times");
    const form = page.locator("form.action", { has: page.getByRole("button", { name: "Send" }) });
    await expect(form.getByLabel("Item").locator("option")).toHaveText(["こんぼう", "やくそう ×3"]);
    await form.getByLabel("Item").selectOption({ label: "やくそう ×3" });
    await form.getByLabel("To").fill("なかま");
    await form.getByRole("button", { name: "Send" }).click();
    await expect(page.locator("#actions p")).toHaveText("Stored: 0 / 5"); // no expansion, no count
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
    const batch = page.getByRole("group", { name: "Buy several" });
    await expect(batch.getByRole("checkbox")).toHaveCount(2); // a product the batch listing filters out is not offered
    await expect(batch.getByLabel("Quantity of こんぼう 50G")).toBeDisabled();
    await batch.getByRole("checkbox", { name: "こんぼう 50G" }).check();
    await batch.getByLabel("Quantity of こんぼう 50G").fill("2");
    await batch.getByRole("checkbox", { name: "どうのつるぎ 100G" }).check();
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

test.describe("Adventure", () => {
  test.use({ locale: "en-US" });
  type Schemas = import("../src/api/schema.gen").components["schemas"];

  const identity = { type: "string", minLength: 1, maxLength: 128 };
  const start = offer(
    "adventure_start",
    "冒険に出る",
    { allow_spectators: { type: "boolean", default: true }, command_id: identity, name: { type: "string" }, password: { type: "string" }, speed: { type: "integer", enum: [3, 18, 25] }, stage_id: { type: "string" } },
    ["name", "stage_id", "speed", "command_id"],
  );
  const stages = [
    { id: "stage-00", name: "はじまりの森" },
    { id: "stage-01", name: "ゆうれいの城" },
  ];
  const quest = (list = stages) =>
    town({
      scene: { location_id: "quest", kind: "facility", title: "冒険中のパーティー", data: { ...questList, stages: list, challenge_stages: [{ id: "c-1", name: "試練" }] } },
      available_actions: [start, back],
    });

  const hero = { id: "char-1", name: "ゆうしゃ", team_id: "", hp: 11, max_hp: 11, hp_percent: 100, npc: false, enemy: false, leader: true };
  const slime = { id: "m-1", name: "@スライム", team_id: "", hp_percent: 40, npc: true, enemy: true, leader: false };
  const chest = { id: "box-1", name: "@普通の宝箱A", defeated: true };

  /** A solo run at a version; operations and boxes decide which run commands are offered. */
  function run(version: number, operations: [string, string][], boxes: Schemas["RunBoxView"][] = [], actors: Schemas["RunActorView"][] = [hero]): Context {
    const pinned = { run_id: { type: "string", const: "run-1" }, version: { type: "integer", const: version } };
    const template = { run_id: "run-1", version };
    const ids = operations.map(([id]) => id);
    const targets = [...actors.map((a) => a.id), ...boxes.filter((b) => !b.item_name).map((b) => b.id)];
    const choice = (enumerated: string[]) => ({ type: "string", enum: enumerated });
    const actions = [
      offer(
        "run_operation",
        "行動する",
        { ...pinned, command_id: identity, operation: choice(ids), second_operation: choice(ids), follow_up_operation: choice(ids), target_id: choice(targets), second_target_id: choice(targets), follow_up_target_id: choice(targets), input: { type: "string" } },
        ["run_id", "version", "command_id", "operation"],
        template,
      ),
      ...(boxes.some((b) => !b.item_name) ? [offer("run_chest", "宝箱をしらべる", { ...pinned, command_id: identity, box_id: choice(boxes.filter((b) => !b.item_name).map((b) => b.id)) }, ["run_id", "version", "command_id", "box_id"], template)] : []),
      offer("run_exit", "にげる", { ...pinned, command_id: identity }, ["run_id", "version", "command_id"], template),
    ];
    const data: Schemas["ActivitySceneData"] = {
      activities: [{ kind: "adventure", id: "run-1", role: "actor", phase: "active", round: 1, revision: version, actions: actions.map((a) => a.action) }],
      run: {
        run_id: "run-1",
        version,
        round: 1,
        speed: 3,
        leader_id: "char-1",
        actors,
        boxes,
        operations: operations.map(([operation, name]) => ({ operation, name, kind: "battle", mp_cost: 0, submittable: true })),
        recipient: { pending: { experience: 0, gold: 0, crystals: 0 }, conditional: { experience: 0, gold: 0, crystals: 0 }, applied: { experience: 0, gold: 0, crystals: 0 }, inspected: 0 },
        self_vitality: { hp: 4, max_hp: 11, mp: 9, max_mp: 12 },
        ready_at: "2026-12-16T00:00:00Z",
        idle_at: "2026-12-16T00:10:00Z",
        server_time: "2026-12-16T00:00:00Z",
      },
    };
    return town({
      scene: { location_id: "adventure", kind: "activity", title: "はじまりの森 1階", data, place_log: [{ occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "npc", name: "", color: "", text: "ゆうしゃは はじまりの森 の奥へと進みました…", private: false }] },
      available_actions: actions,
    });
  }

  const receipt = (version: number, extra: Partial<Schemas["RunReceipt"]> = {}): Schemas["RunReceipt"] => ({
    command_id: "echo",
    run_id: "run-1",
    round: 1,
    version,
    disposition: "",
    monster_tames: null,
    recipient: { pending: { experience: 0, gold: 0, crystals: 0 }, conditional: { experience: 0, gold: 0, crystals: 0 }, applied: { experience: 0, gold: 0, crystals: 0 }, inspected: 0 },
    ...extra,
  });
  const ok = (action: string, result: unknown, context: Context): Reply => ({ status: 200, json: { success: true, action, result, context } });
  const ids = (calls: Request[]) => commands(calls).map((c) => (c.params as { command_id?: string }).command_id);
  const settled = (page: Page) => expect(page.locator("#play-reload")).toBeEnabled();

  test("つくる offers only the listed stages and starts a solo run with a minted identity", async ({ page }) => {
    const floor0 = run(0, [["advance", "すすむ"]]);
    const calls = await play(page, quest(), { [actionKey]: ok("adventure_start", receipt(0, { round: 0 }), floor0) });
    await expect(page.getByLabel("Destination").locator("option")).toHaveText(["はじまりの森", "ゆうれいの城"]);
    await expect(page.getByLabel("Pace").locator("option")).toHaveText(["Brisk", "Relaxed", "Leisurely"]);
    await expect(page.getByLabel("Allow spectators")).toBeChecked();
    await expect(page.locator("#actions [name=command_id]")).toHaveCount(0);

    await page.getByLabel("Party name").fill("たんけん");
    await page.getByLabel("Destination").selectOption({ label: "ゆうれいの城" });
    await page.getByLabel("Pace").selectOption({ label: "Relaxed" });
    await page.getByRole("button", { name: "Set out" }).click();

    await expect(page.locator("#scene-title")).toHaveText("はじまりの森 1階");
    await expect(page.locator("#members li")).toHaveText(["ゆうしゃ HP 11/11"]);
    await expect(page.locator("#foes")).toBeHidden();
    await expect(page.locator("#actions select[name=operation]").locator("option")).toHaveText(["すすむ"]);
    await expect(page.locator("#place-log li")).toContainText(["奥へと進みました"]);
    const [body] = commands(calls);
    expect(body).toEqual({ action: "adventure_start", params: { name: "たんけん", stage_id: "stage-01", speed: 18, allow_spectators: true, command_id: expect.stringMatching(/^[0-9a-f]{32}$/) } });
  });

  test("without a creatable stage つくる is not offered", async ({ page }) => {
    await play(page, quest([]));
    await expect(page.getByRole("button", { name: "Back" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Set out" })).toHaveCount(0);
  });

  test("a resumed run is fought, its chest opened and left, each with its own receipt", async ({ page }) => {
    const fight = run(3, [["attack", "こうげき"], ["advance", "すすむ"]], [], [hero, slime]);
    (fight.scene.data as Schemas["ActivitySceneData"]).run!.ready_at = "2026-12-16T00:00:03Z"; // the run's own pacing
    const looted = run(4, [["advance", "すすむ"]], [chest]);
    const opened = run(5, [["advance", "すすむ"]], [{ ...chest, item_name: "やくそう", opened_by: "ゆうしゃ" }]);
    const box = { id: "box-1", name: "@普通の宝箱A", item_name: "やくそう", delivered_to: "inventory" as const };
    const exit = receipt(6, { disposition: "exit", replay: "saved", recipient: { ...receipt(6).recipient, applied: { experience: 25, gold: 21, crystals: 0 } } });
    // Entering play reads the run, as after a reload and a new login.
    const calls = await play(page, fight, {
      [actionKey]: [ok("run_operation", receipt(4), looted), ok("run_chest", receipt(5, { box }), opened), ok("run_exit", exit, quest())],
    });
    await expect(page.locator("#foes li")).toHaveText(["@スライム HP ???/???"]);
    // The header follows the run's vitality, not the character's pre-run 7/11 HP and 12 MP.
    await expect(page.locator("#status-list dd").nth(1)).toHaveText("4 / 11 ");
    await expect(page.locator("#status-list dd").nth(2)).toHaveText("9 / 12 ");
    await expect(page.locator("#timers li").first()).toHaveText(/^Next action in [1-3]s\.$/);
    await expect(page.locator("#foes")).toHaveAttribute("aria-label", "Foes");
    await expect(page.locator("#actions select[name=target_id]").locator("option")).toHaveText(["", "ゆうしゃ", "@スライム"]);

    await page.locator("#actions select[name=operation]").selectOption({ label: "こうげき" });
    await page.locator("#actions select[name=target_id]").selectOption({ label: "@スライム" });
    await page.getByRole("button", { name: "Act" }).click();
    await expect(page.locator("#foes li")).toHaveText(["@普通の宝箱A"]);
    await expect(page.locator("#play-result li")).toHaveCount(0);

    await page.getByRole("group", { name: "Search a chest" }).getByRole("button", { name: "@普通の宝箱A" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["@普通の宝箱A: obtained やくそう."]);
    await expect(page.locator("#foes li")).toHaveText(["@普通の宝箱A: やくそう"]);

    await page.getByRole("button", { name: "Flee" }).click();
    await expect(page.locator("#scene-title")).toHaveText("Adventuring Parties");
    await expect(page.locator("#play-result li")).toHaveText(["You fled from the battle.", "Total experience: 25  Total gold: 21G  Total crystals: 0", "The Replay was saved."]);
    await expect(page.locator("#foes")).toBeHidden();
    await expect(page.locator("#status-list dd").nth(1)).toHaveText("7 / 11 "); // back to the character's own HP

    const pinned = { run_id: "run-1", command_id: expect.any(String) };
    expect(commands(calls)).toEqual([
      { action: "run_operation", params: { ...pinned, version: 3, operation: "attack", target_id: "m-1" } },
      { action: "run_chest", params: { ...pinned, version: 4, box_id: "box-1" } },
      { action: "run_exit", params: { ...pinned, version: 5 } },
    ]);
    expect(new Set(ids(calls)).size).toBe(3);
  });

  test("the status that blocked an action is named in the chosen language", async ({ page }) => {
    const advance: [string, string][] = [["advance", "すすむ"]];
    await play(page, run(3, advance), {
      [actionKey]: [ok("run_operation", receipt(4, { blocked_by_status: "paralyze" }), run(4, advance)), ok("run_operation", receipt(5, { blocked_by_status: "petrify" }), run(5, advance))],
    });
    await page.getByRole("button", { name: "Act" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["Could not act because of paralysis."]);
    await page.getByRole("button", { name: "日本語" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["麻痺のため行動できなかった"]);
    await page.getByRole("button", { name: "行動する" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["petrifyのため行動できなかった"]); // an unlisted status keeps its id
  });

  test("a stale version is refreshed and an unknown outcome is read without resending", async ({ page }) => {
    const advance: [string, string][] = [["advance", "すすむ"]];
    const calls = await play(page, run(3, advance), {
      [actionKey]: [
        { status: 409, json: { success: false, error: { code: "RUN_CONFLICT", message: "x" }, context: run(4, advance) } },
        { status: 500, json: { success: false, error: { code: "EXECUTION_FAILED", message: "x" } } },
        ok("run_operation", receipt(6), run(6, advance)),
      ],
      [contextKey]: { status: 200, json: run(5, advance) },
    });
    const send = async () => {
      await page.getByRole("button", { name: "Act" }).click();
      await settled(page);
    };
    await send();
    await expect(page.locator("#play-status")).toHaveText("The room has changed. Check the latest state and try again.");
    await send();
    await expect(page.locator("#play-status")).toContainText("Could not confirm the result of the command.");
    expect(count(calls, contextKey)).toBe(1);
    await send();
    await expect(page.locator("#play-status")).toBeEmpty();
    // Each submission carries the version it observed and its own identity; nothing was resent.
    expect(commands(calls).map((c) => (c.params as { version: number }).version)).toEqual([3, 4, 5]);
    expect(new Set(ids(calls)).size).toBe(3);
  });
});

test.describe("Party", () => {
  test.use({ locale: "en-US" });
  type Schemas = import("../src/api/schema.gen").components["schemas"];

  const leader = { id: "char-1", name: "ゆうしゃ", team_id: "allies", hp: 7, max_hp: 11, hp_percent: 63, npc: false, enemy: false, leader: true };
  const ally = { id: "char-2", name: "なかま", team_id: "allies", hp: 9, max_hp: 9, hp_percent: 100, npc: false, enemy: false, leader: false };
  const pinned = { party_id: { type: "string", const: "party-1" } };
  const template = { party_id: "party-1" };
  const create = offer(
    "party_create",
    "パーティーを作る",
    {
      allow_spectators: { type: "boolean", default: true },
      max_members: { type: "integer", minimum: 1, maximum: 4, default: 4 },
      name: { type: "string" },
      need_join: { type: "string", enum: ["joblv_3_u", "hp_100_o"] },
      password: { type: "string" },
      speed: { type: "integer", enum: [3, 18, 25] },
      stage_id: { type: "string" },
    },
    ["name", "stage_id", "speed", "max_members"],
  );
  const select = offer("scene_select", "選ぶ", { target_kind: { type: "string", enum: ["party"] }, target_id: { type: "string" } }, ["target_kind", "target_id"]);
  const join = offer("party_join", "参加する", { ...pinned, password: { type: "string" } }, ["party_id"], template);
  const start = offer("party_start", "冒険を始める", pinned, ["party_id"], template);
  const leave = offer("party_leave", "パーティーを離れる", pinned, ["party_id"], template);
  const invite = offer("party_invite", "冒険者をさそう", { ...pinned, recipient_name: { type: "string" }, text: { type: "string" } }, ["party_id"], template);
  const kick = offer("party_kick", "パーティーのメンバーを外す", { ...pinned, target_character_id: { type: "string" } }, ["party_id", "target_character_id"], template);
  const act = offer("run_operation", "行動する", { run_id: { type: "string", const: "run-1" }, version: { type: "integer", const: 0 }, command_id: { type: "string" }, operation: { type: "string", enum: ["advance"] } }, ["run_id", "version", "command_id", "operation"], { run_id: "run-1", version: 0 });

  const row = {
    id: "party-1", name: "たんけん", stage_id: "stage-00", stage_name: "はじまりの森", speed: 3, status: "recruiting", max_members: 4, current_members: 1, need_join: "joblv_3_u",
    has_password: false, allow_spectators: true, leader_character_id: "char-1", leader_name: "ゆうしゃ", member_names: ["ゆうしゃ"], created_at: "2026-12-16T00:00:00Z",
    select_params: { target_kind: "party", target_id: "party-1" },
  };
  const as = (me: { id: string; name: string }) => ({ id: me.id, name: me.name });
  const quest = (me = leader, parties: unknown[] = []) =>
    town({
      character: as(me),
      scene: { location_id: "quest", kind: "facility", title: "冒険中のパーティー", data: { ...questList, stages: [{ id: "stage-00", name: "はじまりの森" }, { id: "stage-01", name: "ゆうれいの城" }], parties } },
      available_actions: [create, select, back],
    });
  const selected = town({ character: as(ally), scene: { location_id: "quest", kind: "subject", title: "たんけん", data: { party: row, join_params: template } }, available_actions: [join, back] });
  /** The waiting lobby as the viewer sees it: only the leader is offered start and きっく. */
  const lobby = (me: typeof leader, actors: (typeof leader)[]) => {
    const actions = me.leader ? [leave, invite, start, kick] : [leave, invite];
    const data: Schemas["ActivitySceneData"] = {
      activities: [{ kind: "party", id: "party-1", role: me.leader ? "leader" : "member", phase: "recruiting", round: 0, actions: actions.map((a) => a.action) }],
      party: { room_name: "たんけん", actors, kick_targets: actors.filter((a) => a.id !== me.id).map((a) => ({ character_id: a.id, name: a.name })) },
    };
    return town({ character: as(me), scene: { location_id: "party", kind: "activity", title: "たんけん", data }, available_actions: actions });
  };
  const run = (me: typeof leader): Context => {
    const data: Schemas["ActivitySceneData"] = {
      activities: [{ kind: "adventure", id: "run-1", role: me.leader ? "actor" : "member", phase: "active", round: 1, revision: 0, actions: ["run_operation"] }],
      run: {
        run_id: "run-1", version: 0, round: 1, speed: 3, leader_id: "char-1", actors: [leader, ally], boxes: [],
        operations: [{ operation: "advance", name: "すすむ", kind: "battle", mp_cost: 0, submittable: true }],
        recipient: { pending: { experience: 0, gold: 0, crystals: 0 }, conditional: { experience: 0, gold: 0, crystals: 0 }, applied: { experience: 0, gold: 0, crystals: 0 }, inspected: 0 },
        ready_at: "2026-12-16T00:00:00Z", idle_at: "2026-12-16T00:10:00Z", server_time: "2026-12-16T00:00:00Z",
      },
    };
    return town({ character: as(me), scene: { location_id: "adventure", kind: "activity", title: "はじまりの森 1階", data }, available_actions: [act] });
  };
  const ok = (action: string, result: unknown, context: Context): Reply => ({ status: 200, json: { success: true, action, result, context } });
  const rejected = (code: string, context: Context): Reply => ({ status: 422, json: { success: false, error: { code, message: "x" }, context } });

  /** Signs in as the given character with its own stubs, as a second browser would. */
  async function enter(page: Page, me: typeof leader, context: Context, actions: Reply[], gets: Reply[] = [{ status: 200, json: context }]): Promise<Request[]> {
    const path = `/api/v1/characters/${me.id}`;
    const calls = await stubApi(page, {
      ...signedIn,
      "GET /players/me/character": { status: 200, json: { ...hero, ...as(me) } },
      [`POST ${path}/actions`]: [entered(context), ...actions],
      [`GET ${path}/context`]: gets,
    });
    await page.goto("/");
    await login(page, me.name, "");
    await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
    return calls;
  }
  const hero = { id: "", player_id: "player-1", name: "", job_id: "job-06", gender: "f", level: 1, experience: 0, money: 0, sp: 0, stats: { hp: 11, max_hp: 11, mp: 12, max_mp: 12, attack: 13, defense: 14, agility: 15 } };

  test("two players form, join and start one Adventure, each acting only as themselves", async ({ browser }) => {
    const pageOf = async () => (await browser.newContext({ locale: "en-US" })).newPage();
    const [first, second] = [await pageOf(), await pageOf()];
    const leaderCalls = await enter(first, leader, quest(), [ok("party_create", {}, lobby(leader, [leader])), ok("party_start", {}, run(leader))], [{ status: 200, json: lobby(leader, [leader, ally]) }]);
    await expect(first.getByLabel("Destination").locator("option")).toHaveText(["はじまりの森", "ゆうれいの城"]);
    await expect(first.getByLabel("Members")).toHaveValue("4"); // the original preselects the most members
    await expect(first.getByLabel("Join condition").locator("option")).toHaveText(["", "Beginners", "HP 100 or more"]);
    await first.getByLabel("Party name").fill("たんけん");
    await first.getByLabel("Pace").selectOption({ label: "Brisk" });
    await first.getByRole("button", { name: "Form a party" }).click();
    await expect(first.locator("#scene-title")).toHaveText("たんけん");
    await expect(first.locator("#members li")).toHaveText(["ゆうしゃ HP 7/11"]);
    await expect(first.getByRole("group", { name: "Remove a member" })).toHaveCount(0); // nobody else to remove

    const memberCalls = await enter(second, ally, quest(ally, [row]), [ok("scene_select", {}, selected), ok("party_join", {}, lobby(ally, [leader, ally]))], [{ status: 200, json: run(ally) }]);
    await second.getByRole("group", { name: "Choose" }).getByRole("button", { name: "たんけん はじまりの森 [1/4] Beginners ゆうしゃ" }).click();
    await second.getByRole("button", { name: "Join" }).click();
    await expect(second.locator("#members li")).toHaveText(["ゆうしゃ HP 7/11", "なかま HP 9/9"]);
    await expect(second.getByRole("button", { name: "Start the adventure" })).toHaveCount(0);
    await expect(second.getByRole("group", { name: "Remove a member" })).toHaveCount(0);

    // The leader sees the new member by GET, may remove only them, and starts.
    await first.locator("#play-reload").click();
    await expect(first.getByRole("group", { name: "Remove a member" }).getByRole("button")).toHaveText(["なかま"]);
    await first.getByRole("button", { name: "Start the adventure" }).click();
    await expect(first.locator("#scene-title")).toHaveText("はじまりの森 1階");

    // The member's waiting view moves into the same run by GET only.
    await second.locator("#play-reload").click();
    await expect(second.locator("#scene-title")).toHaveText("はじまりの森 1階");
    await expect(second.locator("#members li")).toHaveText(["ゆうしゃ HP 7/11", "なかま HP 9/9"]);
    await second.getByRole("group", { name: "Act" }).getByRole("button", { name: "すすむ" }).click();
    await expect(second.locator("#play-reload")).toBeEnabled();

    expect(commands(leaderCalls)).toEqual([
      { action: "party_create", params: { name: "たんけん", stage_id: "stage-00", speed: 3, max_members: 4, allow_spectators: true } },
      { action: "party_start", params: template },
    ]);
    expect(commands(memberCalls).map((c) => c.action)).toEqual(["scene_select", "party_join", "run_operation"]);
    expect(commands(memberCalls)[0]!.params).toEqual(row.select_params);
    // Every command the member sends acts as the member.
    expect(memberCalls.filter((r) => r.url().endsWith("/actions")).every((r) => new URL(r.url()).pathname === "/api/v1/characters/char-2/actions")).toBe(true);
  });

  test("a stale lobby keeps the rejection with the refreshed room, and invitations list their candidates", async ({ page }) => {
    const candidates = { message: "誰をさそいますか？", candidates: [{ kind: "character", name: "たびびと", color: "#fff", icon_url: "", aura_effect: 0 }] };
    await enter(page, leader, lobby(leader, [leader, ally]), [ok("party_invite", candidates, lobby(leader, [leader, ally])), rejected("PARTY_NOT_MEMBER", lobby(leader, [leader]))]);
    await page.getByRole("button", { name: "Invite" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["誰をさそいますか？", "たびびと"]);
    await expect(page.locator("#play-result li bdi")).toHaveText(["たびびと"]); // a player name stays isolated
    await page.getByRole("group", { name: "Remove a member" }).getByRole("button", { name: "なかま" }).click();
    await expect(page.locator("#play-status")).not.toBeEmpty();
    await expect(page.locator("#members li")).toHaveText(["ゆうしゃ HP 7/11"]);
  });

  test("a lost start response is read by GET and never resent", async ({ page }) => {
    const calls = await enter(page, leader, lobby(leader, [leader, ally]), ["abort"], [{ status: 200, json: run(leader) }]);
    await page.getByRole("button", { name: "Start the adventure" }).click();
    await expect(page.locator("#scene-title")).toHaveText("はじまりの森 1階");
    await expect(page.locator("#play-status")).toContainText("Could not confirm the result of the command.");
    expect(commands(calls).map((c) => c.action)).toEqual(["party_start"]);
    expect(count(calls, "GET /api/v1/characters/char-1/context")).toBe(1);
  });
});

test.describe("Rooms", () => {
  test.use({ locale: "en-US" });
  type Schemas = import("../src/api/schema.gen").components["schemas"];

  const room = { type: "string" };
  const challenge = offer("challenge_create", "チャレンジをつくる", { name: { type: "string" }, stage_id: { type: "string" }, speed: { type: "integer", enum: [3, 18, 25] } }, ["name", "stage_id", "speed"]);
  const dungeon = offer("dungeon_create", "ダンジョンをつくる", { name: { type: "string" }, stage_id: { type: "string" }, speed: { type: "integer", enum: [3, 18, 25] }, max_members: { type: "integer", default: 4 } }, ["name", "stage_id", "speed", "max_members"]);
  const arena = offer(
    "pvp_create",
    "闘技場をつくる",
    { name: { type: "string" }, bet: { type: "integer", minimum: 10, default: 10 }, stage: { type: "integer", minimum: 0, maximum: 27, default: 0 }, max_members: { type: "integer", minimum: 2, maximum: 8, default: 8 }, target_wins: { type: "integer", minimum: 1, maximum: 3, default: 1 } },
    ["name", "bet"],
  );
  const pvpJoin = offer("pvp_join", "闘技場にさんかする", { room_id: room, password: { type: "string" } }, ["room_id"]);
  const gvgJoin = offer("gvg_join", "ギルド戦にさんかする", { room_id: room, password: { type: "string" } }, ["room_id"]);
  const spectate = offer("run_spectate", "けんがく", { room_id: room, password: { type: "string" } }, ["room_id"]);
  const sealing = offer("sealing_join", "封印戦にさんかする", { run_id: room, command_id: { type: "string", minLength: 1 } }, ["run_id", "command_id"]);
  const select = offer("scene_select", "選ぶ", { target_kind: { type: "string", enum: ["party"] }, target_id: room }, ["target_kind", "target_id"]);
  const quest = (data: Partial<Schemas["QuestSceneData"]>, actions: Action[] = [select, pvpJoin, gvgJoin, spectate, sealing, back]) =>
    town({ scene: { location_id: "quest", kind: "facility", title: "冒険中のパーティー", data: { ...questList, ...data } }, available_actions: actions });
  const ok = (action: string, context: Context): Reply => ({ status: 200, json: { success: true, action, result: {}, context } });

  const matchRow = { leader_character_id: "c-9", leader_name: "あるじ", speed: 3, stage: 0, prize_pool: 0, target_wins: 1, status: "recruiting", round: 0, created_at: "2026-12-16T00:00:00Z", has_password: false, allow_spectators: true };
  const openArena = { ...matchRow, id: "pvp-1", name: "あそび", bet: 100, current_members: 1, max_members: 2, member_names: ["あるじ"], has_password: true };
  const fullArena = { ...matchRow, id: "pvp-2", name: "まんいん", bet: 50, current_members: 2, max_members: 2, member_names: ["あるじ", "きゃく"] };
  const guildBattle = { ...matchRow, id: "gvg-1", name: "せんそう", current_members: 1, max_members: 4, member_names: ["あるじ"] };
  const runRow = { round: 2, speed: 3, leader_name: "あるじ", max_members: 4, has_password: false, allow_spectators: true };
  const watchable = { ...runRow, kind: "challenge" as const, room_id: "lobby-9", name: "しれん", stage_id: "0", stage_name: "最弱逆襲", member_names: ["あるじ", "なかま"] };
  const closed = { ...watchable, room_id: "lobby-8", name: "ひみつ", allow_spectators: false };
  const seal = { ...runRow, room_id: "seal-1", name: "封印の間", stage_id: "s-1", leader_name: "@魔王", member_names: [], join_params: { run_id: "seal-1" } };
  const fullParty = {
    id: "party-7", name: "ふかく", stage_id: "d-2", stage_name: "地下迷宮", speed: 3, status: "recruiting", max_members: 2, current_members: 2, kind: "dungeon" as const,
    has_password: true, allow_spectators: true, leader_character_id: "c-9", leader_name: "あるじ", member_names: ["あるじ", "なかま"], created_at: "2026-12-16T00:00:00Z", select_params: { target_kind: "party", target_id: "party-7" },
  };
  const openParty = { ...fullParty, id: "party-6", name: "あき", current_members: 1, member_names: ["あるじ"], has_password: false, select_params: { target_kind: "party", target_id: "party-6" } };
  const privateParty = { ...fullParty, id: "party-5", name: "うちわ", has_password: false, allow_spectators: false, select_params: { target_kind: "party", target_id: "party-5" } };
  const rooms = quest({ parties: [openParty, fullParty, privateParty], arenas: [openArena, fullArena], guild_battles: [guildBattle], runs: [watchable, closed], sealing_rooms: [seal] });

  test("a name input is labelled by its form, generically outside the quest and guild forms", async ({ page }) => {
    const named = (action: string) => offer(action, action, { name: { type: "string" } }, ["name"]);
    await play(page, quest({}, [named("guild_create"), named("casino_room_create"), named("name_change")]));
    const form = (name: string) => page.locator("form", { has: page.getByRole("button", { name }) });
    await expect(form("guild_create").locator("label")).toHaveText("Guild name");
    await expect(form("casino_room_create").locator("label")).toHaveText("Room name");
    await expect(form("name_change").locator("label")).toHaveText("Name");
  });

  test("each creation form selects from its own listed stages under the original's field names and defaults", async ({ page }) => {
    const list = quest({ stages: [{ id: "0", name: "はじまりの森" }], challenge_stages: [{ id: "0", name: "最弱逆襲" }, { id: "1", name: "怒羊牧場" }], dungeon_stages: [{ id: "0", name: "地下迷宮" }], match_stages: [{ stage: 0, name: "草原" }, { stage: 3, name: "火山" }] }, [challenge, dungeon, arena]);
    const calls = await play(page, list, { [actionKey]: ok("pvp_create", list) });
    const form = (name: string) => page.locator("form", { has: page.getByRole("button", { name }) });
    await expect(form("Open a challenge").locator("select[name=stage_id] option")).toHaveText(["最弱逆襲", "怒羊牧場"]);
    await expect(form("Open a dungeon party").locator("select[name=stage_id] option")).toHaveText(["地下迷宮"]);
    await expect(form("Open an arena").locator("select[name=stage] option")).toHaveText(["草原", "火山"]); // the original's select has no blank
    await expect(page.locator("#actions input[name=stage_id], #actions input[name=stage]")).toHaveCount(0);

    await expect(form("Open a challenge").getByLabel("Challenge name")).toBeVisible();
    await expect(form("Open a dungeon party").getByLabel("Party name")).toBeVisible();
    await expect(form("Open a dungeon party").getByLabel("Members")).toHaveValue("4");
    await expect(form("Open an arena").getByLabel("Bet")).toHaveValue("10");
    await expect(form("Open an arena").getByLabel("Members")).toHaveValue("8");
    await expect(form("Open an arena").getByLabel("Wins needed")).toHaveValue("1");

    await form("Open an arena").getByLabel("Arena name").fill("とうぎ");
    await form("Open an arena").locator("select[name=stage]").selectOption({ label: "火山" });
    await page.getByRole("button", { name: "Open an arena" }).click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "pvp_create", params: { name: "とうぎ", stage: 3, bet: 10, max_members: 8, target_wins: 1 } }]);
  });

  test("listed rooms are joined or watched by their rows, a locked room with its password", async ({ page }) => {
    const calls = await play(page, rooms, { [actionKey]: [ok("pvp_join", rooms), ok("gvg_join", rooms), ok("run_spectate", rooms), ok("sealing_join", rooms)] });
    await expect(page.locator("#actions [name=room_id], #actions [name=run_id]")).toHaveCount(0);
    const group = (name: string) => page.getByRole("group", { name });
    await expect(group("Join an arena").getByRole("button")).toHaveText(["あそび Bet 100G [1/2] あるじ"]);
    await expect(group("Join a guild battle").getByRole("button")).toHaveText(["せんそう [1/4] あるじ"]);
    await expect(group("Join a sealing battle").getByRole("button")).toHaveText(["封印の間 [0/4]"]);
    // A full room allowing visitors and a started run are watched; a run closed to visitors is only listed, as 見学×.
    await expect(group("Watch").getByRole("button")).toHaveText(["ふかく 地下迷宮 [2/2] あるじ / なかま", "まんいん Bet 50G [2/2] あるじ / きゃく", "しれん 最弱逆襲 [2/4] あるじ / なかま"]);
    // A full lobby is never chosen for ＠さんか: it is watched or, closed to visitors, only listed.
    await expect(group("Choose").getByRole("button")).toHaveText(["あき 地下迷宮 [1/2] あるじ"]);
    await expect(page.locator("#actions li")).toHaveText(["うちわ 地下迷宮 [2/2] あるじ / なかま (no visitors)", "ひみつ 最弱逆襲 [2/4] あるじ / なかま (no visitors)"]);

    const settle = () => expect(page.locator("#play-reload")).toBeEnabled();
    await group("Join an arena").getByLabel("Password for あそび").fill("secret");
    await group("Join an arena").getByRole("button").click();
    await settle();
    await group("Join a guild battle").getByRole("button").click();
    await settle();
    await group("Watch").getByRole("button", { name: /しれん/ }).click();
    await settle();
    await group("Watch").getByLabel("Password for ふかく").fill("door");
    await group("Watch").getByRole("button", { name: /ふかく/ }).click();
    await settle();
    await group("Join a sealing battle").getByRole("button").click();
    await settle();
    expect(commands(calls)).toEqual([
      { action: "pvp_join", params: { room_id: "pvp-1", password: "secret" } },
      { action: "gvg_join", params: { room_id: "gvg-1" } },
      { action: "run_spectate", params: { room_id: "lobby-9" } },
      { action: "run_spectate", params: { room_id: "party-7", password: "door" } },
      { action: "sealing_join", params: { run_id: "seal-1", command_id: expect.stringMatching(/^[0-9a-f]{32}$/) } },
    ]);
  });

  test("a stale row keeps the rejection with the refreshed list", async ({ page }) => {
    const gone = quest({ runs: [closed] });
    const calls = await play(page, rooms, { [actionKey]: { status: 422, json: { success: false, error: { code: "SPECTATE_NOT_ALLOWED", message: "x" }, context: gone } } });
    await page.getByRole("group", { name: "Watch" }).getByRole("button", { name: /しれん/ }).click();
    await expect(page.locator("#play-status")).not.toBeEmpty();
    await expect(page.getByRole("group", { name: "Watch" })).toHaveCount(0);
    expect(commands(calls)).toEqual([{ action: "run_spectate", params: { room_id: "lobby-9" } }]);
  });

  for (const kind of ["pvp", "gvg"] as const) {
    test(`a ${kind} waiting room shows its roster and removes only another member`, async ({ page }) => {
      const leader = { id: "char-1", name: "ゆうしゃ", team_id: "red", hp: 7, max_hp: 11, hp_percent: 63, npc: false, enemy: false, leader: true };
      const guest = { ...leader, id: "char-2", name: "なかま", hp: 9, max_hp: 9, leader: false };
      const kick = offer(`${kind}_kick`, "部屋のメンバーを外す", { room_id: { type: "string", const: "room-1" }, target_character_id: room }, ["room_id", "target_character_id"], { room_id: "room-1" });
      const data: Schemas["ActivitySceneData"] = {
        activities: [{ kind, id: "room-1", role: "leader", phase: "recruiting", round: 0, actions: [kick.action] }],
        [kind]: { room_name: "あそび", target_wins: 1, actors: [leader, guest], kick_targets: [{ character_id: guest.id, name: guest.name }] },
      };
      const lobby = town({ scene: { location_id: kind, kind: "activity", title: "あそび", data }, available_actions: [kick] });
      const calls = await play(page, lobby, { [actionKey]: ok(kick.action, lobby) });
      await expect(page.locator("#members li")).toHaveText(["ゆうしゃ HP 7/11", "なかま HP 9/9"]);
      await page.getByRole("group", { name: "Remove a member" }).getByRole("button", { name: "なかま" }).click();
      await expect.poll(() => commands(calls)).toEqual([{ action: kick.action, params: { room_id: "room-1", target_character_id: "char-2" } }]);
    });
  }
});

test.describe("Town district", () => {
  test.use({ locale: "en-US" });

  test("＠たてる and ＠みせ choose a listed house style and keep the templated town", async ({ page }) => {
    const style = { house_style: { type: "string" }, town_id: { type: "string" } };
    const build = offer("house_build", "たてる", style, ["house_style", "town_id"], { town_id: "town1" });
    const store = offer("store_build", "みせ", style, ["house_style", "town_id"], { town_id: "town1" });
    const terms = { price: 500, cycle_days: 5 };
    const district = town({
      scene: {
        location_id: "town1",
        kind: "facility",
        title: "メケメケ村",
        data: { parent: "town", houses: [], stores: [], town: { id: "town1", name: "メケメケ村", max_houses: 10, house_styles: ["001", "002"], ...terms }, store_terms: { max_stores: 5, house_styles: ["003"], ...terms } },
      },
      available_actions: [build, store],
    });
    const calls = await play(page, district, { [actionKey]: { status: 200, json: { success: true, action: "house_build", result: {}, context: district } } });
    await expect(page.locator("#actions input")).toHaveCount(0);
    await expect(page.getByRole("group", { name: "たてる" }).getByRole("button")).toHaveText(["001", "002"]);
    await expect(page.getByRole("group", { name: "みせ" }).getByRole("button")).toHaveText(["003"]);
    await page.getByRole("group", { name: "たてる" }).getByRole("button", { name: "002" }).click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "house_build", params: { house_style: "002", town_id: "town1" } }]);
  });
});

test.describe("Listed choices", () => {
  test.use({ locale: "en-US" });

  const text = { type: "string" };
  const at = (location_id: string, data: unknown, ...actions: Action[]) => town({ scene: { location_id, kind: "facility", title: location_id, data }, available_actions: actions });
  const ok = (context: Context): Reply => ({ status: 200, json: { success: true, action: "", result: {}, context } });

  test("one input takes the rows of several lists, and integer values keep their type", async ({ page }) => {
    const trade = offer("blackmarket_trade", "こうかん", { prize_id: text }, ["prize_id"]);
    const seal = offer("blacksmith_seal", "きざむ", { seal_id: { type: "integer" } }, ["seal_id"]);
    const market = at("blackmarket", { prizes: [{ id: "p-1", name: "ふくびき券", cost: 5 }], u_prizes: [{ id: "u-1", name: markup, cost: 9 }], available_seals: [{ id: 7, name: "会心", crystal_cost: 30 }] }, trade, seal);
    const calls = await play(page, market, { [actionKey]: ok(market) });
    await expect(page.getByRole("group", { name: "こうかん" }).getByRole("button")).toHaveText(["ふくびき券 5 pt", `${markup} 9 pt`]);
    await page.getByRole("button", { name: markup }).click();
    await expect(page.locator("#play-reload")).toBeEnabled();
    await page.getByRole("button", { name: "会心 30 crystals" }).click();
    await expect.poll(() => commands(calls)).toEqual([
      { action: "blackmarket_trade", params: { prize_id: "u-1" } },
      { action: "blacksmith_seal", params: { seal_id: 7 } },
    ]);
  });

  test("a batch of listed values is checked and sent together", async ({ page }) => {
    const acknowledge = offer("home_notice_ack", "確認する", { notice_ids: { type: "array", items: text } }, ["notice_ids"]);
    const notices = at("home_notices", { notices: [{ id: "n-1", message: "はじめ" }, { id: "n-2", message: "つぎ" }, { id: "n-3", message: "おわり" }] }, acknowledge);
    const calls = await play(page, notices, { [actionKey]: ok(notices) });
    await page.getByLabel("はじめ").check();
    await page.getByLabel("おわり").check();
    await page.locator("#actions form button").click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "home_notice_ack", params: { notice_ids: ["n-1", "n-3"] } }]);
  });

  test("each gem slot takes one of the listed gems, and an unset slot is omitted", async ({ page }) => {
    const set = offer("custom_skill_set", "カスタムスキル", { name: text, comment: text, gem1: text, gem2: text, gem3: text }, ["name"]);
    const gems = [{ definition_id: "gem_atk_1", name: "攻撃の宝珠Ⅰ", quantity: 2, slot_cost: 1, mp_cost: 4 }];
    const skill = at("home_custom_skill", { custom_skill: null, gems }, set);
    const calls = await play(page, skill, { [actionKey]: ok(skill) });
    await page.locator("#actions input[name=name]").fill("ひっさつ");
    for (const slot of ["Gem 1", "Gem 2"]) await page.getByLabel(slot).selectOption({ label: "攻撃の宝珠Ⅰ ×2" });
    await page.locator("#actions form button").click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "custom_skill_set", params: { name: "ひっさつ", gem1: "gem_atk_1", gem2: "gem_atk_1" } }]);
  });

  const rejected = (code: string, context: Context): Reply => ({ status: 400, json: { success: false, error: { code, message: code }, context } });

  test("the custom skill form starts from the set skill, and a gem slot can be emptied", async ({ page }) => {
    const set = offer("custom_skill_set", "カスタムスキル", { name: text, comment: text, gem1: text, gem2: text, gem3: text }, ["name"]);
    const gems = [{ definition_id: "gem_atk_1", name: "攻撃の宝珠Ⅰ", quantity: 1, slot_cost: 1, mp_cost: 4 }, { definition_id: "gem_atk_2", name: "攻撃の宝珠Ⅱ", quantity: 1, slot_cost: 1, mp_cost: 10 }];
    const custom_skill = { character_id: "char-1", name: "ひっさつ", comment: markup, cmp: 14, gems: ["gem_atk_2", "", "gem_atk_1"], updated_at: "2026-12-16T00:00:00Z" };
    const skill = at("home_custom_skill", { custom_skill, gems }, set);
    const calls = await play(page, skill, { [actionKey]: [rejected("CUSTOM_SKILL_INVALID_NAME", skill), ok(skill), ok(skill)] });
    const name = page.getByLabel("Skill name");
    const submit = page.locator("#actions form button");
    const settled = () => expect(page.locator("#play-reload")).toBeEnabled();
    await expect(name).toHaveValue("ひっさつ");
    await expect(page.getByLabel("Line spoken when used")).toHaveValue(markup);
    await expect(page.getByLabel("Gem 2").locator("option")).toHaveText(["None", "攻撃の宝珠Ⅰ", "攻撃の宝珠Ⅱ"]);

    await name.fill("こうげき");
    await submit.click();
    await expect(page.locator("#play-status")).toHaveText("CUSTOM_SKILL_INVALID_NAME");
    await expect(name).toHaveValue("こうげき"); // a rejection keeps what was typed
    await name.fill("おうぎ");
    await submit.click();
    await settled();
    await expect(name).toHaveValue("ひっさつ"); // an accepted command starts over from the observed skill
    await page.getByLabel("Gem 1").selectOption({ label: "None" });
    await submit.click();
    await settled();
    const kept = { comment: markup, gem3: "gem_atk_1" };
    expect(commands(calls).map((c) => c.params)).toEqual([
      { name: "こうげき", gem1: "gem_atk_2", ...kept },
      { name: "おうぎ", gem1: "gem_atk_2", ...kept },
      { name: "ひっさつ", ...kept },
    ]);
  });

  test("a custom skill without owned gems is set by its texts alone", async ({ page }) => {
    const set = offer("custom_skill_set", "カスタムスキル", { name: text, comment: text, gem1: text, gem2: text, gem3: text }, ["name"]);
    const calls = await play(page, at("home_custom_skill", { custom_skill: null, gems: [] }, set), { [actionKey]: ok(bank) });
    await expect(page.locator("#actions select")).toHaveCount(0);
    await page.getByLabel("Skill name").fill("ひっさつ");
    await page.locator("#actions form button").click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "custom_skill_set", params: { name: "ひっさつ" } }]);
  });

  test("the profile form edits the listed fields from their values", async ({ page }) => {
    const update = offer("home_profile_update", "ぷろふぃーるを変更する", { bio_data: { type: "object", additionalProperties: text } }, ["bio_data"]);
    const fields = [{ key: "hobby", label: "趣味", value: markup }, { key: "site", label: "オススメサイト", value: "https://example.com" }, { key: "boast", label: "自慢", value: "" }, { key: "later", label: "あたらしい項目", value: "" }];
    const profile = at("home_profile", { parent: "home", owner_id: "char-1", fields }, update);
    const calls = await play(page, profile, { [actionKey]: [rejected("PROFILE_FIELD_INVALID", profile), ok(profile)], [contextKey]: { status: 200, json: profile } });
    const form = page.getByRole("group", { name: "Profile" });
    await expect(form.locator("label span")).toHaveText(["Hobbies", "Recommended site", "Proud of", "あたらしい項目"]);
    await expect(form.getByLabel("Hobbies")).toHaveValue(markup);

    await form.getByLabel("Recommended site").fill("");
    await form.getByLabel("Proud of").fill("a;b");
    await page.locator("#actions form button").click();
    await expect(page.locator("#play-status")).toHaveText("PROFILE_FIELD_INVALID");
    await page.locator("#play-reload").click();
    await expect(page.locator("#play-status")).toBeEmpty();
    await expect(form.getByLabel("Proud of")).toHaveValue("a;b"); // neither a rejection nor a refresh loses the edit
    await form.getByLabel("Proud of").fill("早起き");
    await page.locator("#actions form button").click();
    await expect.poll(() => commands(calls).map((c) => c.params)).toEqual([{ bio_data: { hobby: markup, boast: "a;b" } }, { bio_data: { hobby: markup, boast: "早起き" } }]);
  });

  test("the image form starts from the set effect and avatar", async ({ page }) => {
    const update = offer("home_image_update", "イメージを変更する", { aura_effect: { type: "integer" }, avatar_id: text }, ["aura_effect"]);
    const image = at("home_image", { parent: "home", aura_effect: 4, avatar_id: "Ab3de", avatar_unlocked: true, effects: [{ id: 0, name: "なし" }, { id: 1, name: "炎" }, { id: 4, name: "青い炎" }] }, update);
    const calls = await play(page, image, { [actionKey]: ok(image) });
    await page.getByLabel("Aura").selectOption({ label: "炎" });
    await page.locator("#actions form button").click();
    await expect(page.locator("#play-reload")).toBeEnabled();
    await page.getByLabel("Icon").fill("");
    await page.locator("#actions form button").click();
    await expect.poll(() => commands(calls).map((c) => c.params)).toEqual([{ aura_effect: 1, avatar_id: "Ab3de" }, { aura_effect: 4 }]);
  });

  test("a stored item is listed for a typed price", async ({ page }) => {
    const list = offer("fleamarket_list", "しゅっぴん", { item_id: text, price: { type: "integer" } }, ["item_id", "price"]);
    const market = at("fleamarket", { depot_items: [{ id: "i-1", name: "やくそう", quantity: 3, payout: 5 }, { id: "i-2", name: "こんぼう", quantity: 1, payout: 25 }] }, list);
    const calls = await play(page, market, { [actionKey]: ok(market) });
    await expect(page.locator("#actions option")).toHaveText(["やくそう ×3", "こんぼう"]);
    await page.getByLabel("Item").selectOption({ label: "こんぼう" });
    await page.locator("#actions input[name=price]").fill("300");
    await page.locator("#actions form button").click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "fleamarket_list", params: { item_id: "i-2", price: 300 } }]);
  });

  test("an empty list hides a command that needs it and drops an optional input", async ({ page }) => {
    const sow = offer("plantation_sow", "まく", { seed_id: text }, ["seed_id"]);
    const complete = offer("helper_complete", "わたす", { quest_id: text });
    const calls = await play(page, at("plantation", { seeds: [], quests: [] }, sow, complete, back), { [actionKey]: ok(bank) });
    await expect(page.locator("#actions select, #actions input")).toHaveCount(0);
    await expect(page.locator("#actions button")).toHaveCount(2); // no sowing
    await page.locator("#actions button").first().click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "helper_complete", params: {} }]);
  });

  test("a narrowed list keeps the rows the server accepts, labelled by its scene", async ({ page }) => {
    const kick = offer("casino_room_action", "行動", { room_id: { type: "string", const: "r-1" }, action: text }, ["room_id", "action"], { room_id: "r-1" });
    const bet = offer("casino_slot", "スロット", { bet: { type: "integer", enum: [1, 10] } }, ["bet"]);
    await play(page, at("casino", { casino: { controls: { actions: ["call", "fold"] } }, menu: { slot_bet_rates: [1, 10, 100] } }, kick, bet));
    await expect(page.locator("#actions button")).toHaveText(["Continue", "Fold", "1", "10"]);
  });

  test("a row without a name shows its value beside the price", async ({ page }) => {
    const paper = offer("guild_wallpaper", "かべがみ", { wallpaper: text }, ["wallpaper"]);
    await play(page, at("guild", { wallpapers: [{ wallpaper: "farm", price: 5000 }] }, paper));
    await expect(page.locator("#actions button")).toHaveText(["farm 5000G"]);
  });

  test("an operation's text is typed, with the jobs to recall as samples", async ({ page }) => {
    const act = offer("run_operation", "行動する", { operation: { type: "string", enum: ["ＭＰ５"] }, input: text }, ["operation"]);
    const run = (recall_jobs?: unknown[]) => at("adventure", { run: { operations: [{ operation: "ＭＰ５", name: "ＭＰ５", recall_jobs }] } }, act);
    const calls = await play(page, run(), { [actionKey]: ok(run([{ job_id: "job-06", name: "魔法使い" }])) });
    const field = page.locator("#actions input[name=input]");
    await field.fill("＠×フレア");
    await field.press("Enter");
    await expect(page.locator("#actions datalist option")).toHaveAttribute("value", "job-06");
    expect(commands(calls)).toEqual([{ action: "run_operation", params: { operation: "ＭＰ５", input: "＠×フレア" } }]);
  });

  test("a colour is typed or taken from the samples, and passwords are masked", async ({ page }) => {
    const color = offer("home_color", "カラー", { color: text }, ["color"]);
    const password = { type: "string", format: "password" };
    const change = offer("password_change", "パスワード変更", { current_password: password, new_password: password }, ["current_password", "new_password"]);
    const home = at("home", { color_samples: [{ color: "#FF3333", name: "赤" }] }, color, change);
    const calls = await play(page, home, { [actionKey]: ok(home) });
    await expect(page.locator("#actions input[type=password]")).toHaveCount(2);
    const field = page.locator("#actions input[name=color]");
    await expect(page.locator(`datalist#${await field.getAttribute("list")} option`)).toHaveAttribute("value", "#FF3333");
    await field.fill("#123456");
    await field.press("Enter");
    await expect.poll(() => commands(calls)).toEqual([{ action: "home_color", params: { color: "#123456" } }]);
    await expect(page.locator("#play-reload")).toBeEnabled();
    await page.locator("#actions input[type=password]").first().fill("typed but never sent");
    await page.getByRole("button", { name: "Log out" }).click();
    await expect(page.getByRole("button", { name: "@Log in" })).toBeVisible();
    await expect(page.locator("#actions input")).toHaveCount(0);
  });
});

test.describe("Home records", () => {
  type Schemas = components["schemas"];
  const visited = { target_kind: "home", target_id: "char-2" };
  const record = (location_id: string, data: unknown, subject?: typeof visited) =>
    town({ scene: { location_id, kind: subject ? "subject" : "facility", subject, title: location_id, data } as never, available_actions: [back] });
  const progress = (completion_percentage: number) => ({ discovered_count: 1, total_catalog_count: 3, completion_percentage, is_completed: false });
  const item = (item_name: string, stats: object = {}) => ({ character_id: "char-2", item_id: item_name, item_name, category: "weapon", discovered_at: "2026-12-16T12:00:00Z", ...stats });
  const monster = (icon: string, monster_name: string) => ({
    character_id: "char-2", monster_id: icon, monster_name, habitat: "封印戦", defeated_count: 4, first_defeated_at: "2026-12-16T12:00:00Z", last_defeated_at: "2026-12-18T12:00:00Z",
    icon, strong: 900, hp: 10, mp: 20, attack: 30, defense: 40, agility: 50, exp_reward: 60, gold_reward: 70,
  });
  const home = { parent: "home", owner_name: markup, owner_id: "char-2" } as const;
  const profile: Schemas["HomeProfileSceneData"] = { ...home, fields: [{ key: "hobby", label: "趣味", value: markup }, { key: "age", label: "年齢", value: "" }, { key: "later", label: "あたらしい項目", value: "x" }] };
  const collection: Schemas["HomeCollectionSceneData"] = {
    ...home,
    weapons: { entries: [item("こんぼう", { power: 4, weight: 2, price: 30 }), item("むかしの剣")], progress: progress(66.67) },
    armors: { entries: [], progress: progress(0) },
    items: { entries: [item("やくそう", { price: 8 })], progress: progress(33.3) },
  };
  const book: Schemas["HomeMonsterBookSceneData"] = { ...home, entries: [monster("mon/110.gif", "あと"), monster("mon/007.gif", "さき")], progress: progress(1.11) };
  const job = (job_id: string, job_name: string, status: "unlearned" | "learning" | "mastered", current_sp: number) => ({ job_id, job_name, status, current_sp, master_sp: 100 });
  const jobs: Schemas["HomeJobMasterSceneData"] = {
    parent: "home",
    owner_name: markup,
    mastery: { character_id: "char-2", mastery_percentage: 17, mastered_count: 1, learning_count: 1, unlearned_count: 1, all_jobs_mastered: false, jobs: [job("job-01", "戦士", "mastered", 120), job("job-06", "魔法使い", "learning", 30), job("job-99", "あたらしい職", "unlearned", 0)] },
  };
  const clears: Schemas["HomeAdventureRecordSceneData"] = { ...home, stages: [{ stage_id: "stage-01", stage_name: "平原", clear_count: 3 }, { stage_id: "stage-26", stage_name: "四季のダンジョン", season: "spring", seasonal_sub_id: 1, clear_count: 2 }], total_clears: 5 };

  const rows = (page: Page, nth = 0) => page.locator("#scene-details table").nth(nth).locator("tr").evaluateAll((lines) => lines.map((line) => [...line.children].map((cell) => cell.textContent)));
  const inert = async (page: Page) => {
    await expect(page.locator("#scene-details img")).toHaveCount(0);
    expect(await page.evaluate(() => (window as { pwned?: unknown }).pwned)).toBeUndefined();
  };

  test.use({ locale: "en-US", timezoneId: "UTC" });

  test.describe("English", () => {
    for (const [place, subject] of [["own", undefined], ["visited", visited]] as const) {
      test(`a profile in the ${place} home shows its written lines as text`, async ({ page }) => {
        await play(page, record("home_profile", profile, subject));
        await expect(page.locator("#scene-details h4")).toHaveText(`${markup}'s Profile`);
        await expect(page.locator("#scene-details dt")).toHaveText(["Hobbies", "あたらしい項目"]);
        await expect(page.locator("#scene-details dd")).toHaveText([markup, "x"]);
        await inert(page);
      });
    }

    test("an item collection lists what each kind shows, unknown catalog facts left blank", async ({ page }) => {
      await play(page, record("home_collection", collection, visited));
      await expect(page.locator("#scene-details h4")).toHaveText(`${markup}'s Item Collection`);
      await expect(page.locator("#scene-details caption")).toHaveText(["Weapons (66% complete)", "Armor (0% complete)", "Items (33% complete)"]);
      expect(await rows(page)).toEqual([["Name", "Strength", "Weight", "Price"], ["こんぼう", "4", "2", "30G"], ["むかしの剣", "", "", ""]]);
      expect(await rows(page, 1)).toEqual([["Name", "Strength", "Weight", "Price"], ["Nothing recorded yet."]]);
      expect(await rows(page, 2)).toEqual([["Name", "Price"], ["やくそう", "8G"]]);
      await inert(page);
    });

    test("a monster book is listed by number", async ({ page }) => {
      await play(page, record("home_monster_book", book, visited));
      await expect(page.locator("#scene-details caption")).toHaveText("(1% complete)");
      expect(await rows(page)).toEqual([
        ["No.", "Name", "Habitat", "Strength", "HP", "MP", "Attack", "Defense", "Agility", "EXP", "Gold", "Registered"],
        ["7", "さき", "封印戦", "900", "10", "20", "30", "40", "50", "60", "70", "12/16/2026"],
        ["110", "あと", "封印戦", "900", "10", "20", "30", "40", "50", "60", "70", "12/16/2026"],
      ]);
    });

    test("a job master record shows the SP of mastered jobs only", async ({ page }) => {
      await play(page, record("home_job_master", jobs, visited));
      await expect(page.locator("#scene-details caption")).toHaveText("Mastery (17%)");
      expect(await rows(page)).toEqual([["Job", "Status"], ["Warrior", "★SP120"], ["Mage", "Learning"], ["あたらしい職", "Not learned"]]);
      await inert(page);
    });

    test("an adventure record names seasons and totals the clears", async ({ page }) => {
      await play(page, record("home_adventure_record", clears, visited));
      expect(await rows(page)).toEqual([["Destination", "Clears"], ["平原", "3"], ["四季のダンジョン Spring", "2"], ["Total", "5"]]);
    });

    test("leaving a record clears it", async ({ page }) => {
      await play(page, record("home_profile", profile), { [actionKey]: { status: 200, json: { success: true, action: "scene_back", result: {}, context: plaza } } });
      await page.getByRole("button", { name: "Back" }).click();
      await expect(page.locator("#scene-details")).toBeEmpty();
    });
  });

  test.describe("Japanese", () => {
    const playInJapanese = async (page: Page, context: Context, handlers?: Handlers) => {
      await play(page, context, handlers);
      await page.getByRole("button", { name: "日本語" }).click();
    };

    test("an empty record says so", async ({ page }) => {
      const none = { entries: [], progress: progress(0) };
      const empty: [string, unknown, number][] = [
        ["home_profile", { ...profile, fields: [{ key: "age", label: "年齢", value: "" }] }, 1],
        ["home_collection", { ...home, weapons: none, armors: none, items: none }, 3],
        ["home_monster_book", { ...book, entries: [] }, 1],
        ["home_job_master", { ...jobs, mastery: { ...jobs.mastery, jobs: [] } }, 1],
        ["home_adventure_record", { ...clears, stages: [], total_clears: 0 }, 1],
      ];
      const [first, ...later] = empty.map(([place, data]) => record(place, data));
      await playInJapanese(page, first!, { [contextKey]: later.map((json) => ({ status: 200, json })) });
      for (const [i, [, , sections]] of empty.entries()) {
        if (i > 0) await page.locator("#play-reload").click();
        await expect(page.locator("#scene-details h4")).toHaveText(markup + ["のプロフィール", "のアイテム図鑑", "のモンスターブック", "のジョブマスター", "の冒険の記録"][i]);
        await expect(page.getByText("記録はまだありません。")).toHaveCount(sections);
      }
    });

    test("a season and a status use the original's words", async ({ page }) => {
      await playInJapanese(page, record("home_adventure_record", clears), { [contextKey]: { status: 200, json: record("home_job_master", jobs) } });
      expect(await rows(page)).toEqual([["冒険場所", "クリア回数"], ["平原", "3 回"], ["四季のダンジョン 春", "2 回"], ["合計", "5 回"]]);
      await page.locator("#play-reload").click();
      await expect(page.locator("#scene-details caption")).toHaveText("ジョブマスター率《17％》");
      expect(await rows(page)).toEqual([["職業", "状態"], ["戦士", "★SP120"], ["魔法使い", "修得中"], ["あたらしい職", "未修得"]]);
    });

    // The original's marks stay in the Japanese view.
    test("a speaker and a room row keep the original's marks", async ({ page }) => {
      const room = { run_id: "r", room_id: "r", name: "せんそう", need_join: "", member_names: ["あるじ"], current_members: 1, max_members: 4, has_password: false, allow_spectators: true, id: "g1" };
      const join = offer("gvg_join", "ギルド戦", { room_id: { type: "string" } }, ["room_id"]);
      await playInJapanese(page, town({ scene: { location_id: "quest", kind: "facility", title: "q", dialogue: "ようこそ", speaker: { name: "店員", icon_url: "" }, data: { ...questList, guild_battles: [room] } }, available_actions: [join] }));
      await expect(page.locator("#scene-dialogue")).toHaveText("店員：ようこそ");
      await expect(page.getByRole("button", { name: "せんそう 【1/4】 あるじ" })).toBeVisible();
    });
  });
});

test.describe("Town facilities", () => {
  type Schemas = components["schemas"];
  const id = { type: "string" };
  const at = "2026-12-16T12:00:00Z";
  const town_ = { parent: "town" } as const;
  const page = { mode: "offset", offset: 0, limit: 20, next: null } as const;
  const facility = (location_id: string, data: unknown, ...available_actions: Action[]) => town({ scene: { location_id, kind: "facility", title: location_id, data }, available_actions });
  const stored = { sp: 7, attack: 11, defense: 12, agility: 13 };

  const bankData: Schemas["BankSceneData"] = { ...town_, character_id: "char-1", money: 120, deposit: 5000, max_deposit: 99999999999999, npc_name: "@銀行員" };
  const claw: Schemas["BlacksmithSeal"] = { id: 1, name: "爪", crystal_cost: 50, attack_bonus: 10, weight_bonus: 0, description: "攻撃力+10" };
  const smith: Schemas["BlacksmithSceneData"] = {
    ...town_, crystal: 90, weapon: { item_definition_id: "wea-1", name: "こんぼう", custom_name: "" }, weapon_seal_id: 1, armor: null, seals: [claw], available_seals: [claw], storage_capacity: 3,
    deposits: [{ character_id: "char-1", created_at: at, custom_name: "", id: "d1", item_definition_id: "wea-2", name: "どうのつるぎ", seal_id: 0, slot: 1 }],
  };
  const altarData: Schemas["AltarSceneData"] = { ...town_, character_id: "char-1", orbs: "sr", orb_count: 2, has_all_orbs: false, ramia_awakened: false, ramia_present: false, available_items: [] };
  const well: Schemas["WishingWellSceneData"] = { ...town_, ...stored, job_memory_active: false, over_level: false, can_exchange: true };
  const gods: Schemas["GodSceneData"] = { ...town_, realm: "heaven", wishes: [{ id: "w1", name: "強くなりたい", description: "全ステータス＋40", realm: "heaven", available: true }] };
  const raffle: Schemas["LotterySceneData"] = { ...town_, tickets: 8, special: false, cost: 3, prizes: [{ rank: "特賞", color: "#FFCC33", color_name: "金", name: "しあわせのくつ" }] };
  const draw: Schemas["TakarakujiSceneData"] = {
    ...town_, draw_date: at, draw_date_label: "2026/12/20", is_sold_out: false, max_tickets: 20, remaining_tickets: 12, sold_count: 8, round_id: 1, ticket_price: 30000, purchased: false,
    prizes: [{ rank: 1, item_id: "item-129", item_name: "ほうせき", winners_count: 3 }],
  };
  const food = (id: string, name: string, order_name: string): Schemas["TavernMenuItem"] => ({ id, name, order_name, category: "Food", description: "", hp_heal: 1, mp_heal: 0, price: 20, tickets: 1 });
  const bar: Schemas["TavernSceneData"] = {
    ...town_, menu: [food("f1", "パフェ", "パフェ"), food("f2", "フルコース", "おにぎり")], is_full: true,
    delivery: { character_id: "char-1", created_at: at, item_id: "f1", item_name: "パフェ", hp_heal: 1, mp_heal: 0, price: 20, tickets: 1 },
  };
  const garden: Schemas["PlantationSceneData"] = {
    ...town_, status: "growing", plot: null, fertilizers: [{ id: "b", name: "骨粉", price: 200, prob_bonus: 1, wither_rate: 1, yield_bonus: 1, is_item: false }],
    seeds: [{ id: "s", name: "赤の種", price: 50, high_base: 1, high_rand: 1, high_rate: 1, low_base: 1, low_rand: 1 }],
  };
  const pet: Schemas["MonsterMonsterInstance"] = { id: "m1", character_id: "char-1", custom_name: "ぷるん", monster_id: "mon-1", location: "box", created_at: at, updated_at: at };
  const ranch: Schemas["FarmSceneData"] = { ...town_, box_count: 1, box_capacity: 30, home_count: 0, home_capacity: 30, box_monsters: [pet], home_monsters: [] };
  const oracle: Schemas["OracleSceneData"] = {
    ...town_, character_id: "char-1", active_costume: null, available_costumes: [{ item_no: 44, name: "うさみみ", price: 900, icon: "", category: "costume" }], available_wallpapers: [{ name: "森", price: 300 }],
  };
  const medals: Schemas["MedalSceneData"] = { ...town_, small_medals: 4, rewards: [{ cost: 3, item_id: "arm-32", item_name: "みかわしのふく" }] };
  const quests: Schemas["HelperSceneData"] = {
    ...town_, quests: [{ id: "q1", title: "たすけて", kind: 3, target_id: "item-1", target_name: "やくそう", required_count: 3, reward_item_id: "item-128", reward_name: "まほうのいと", is_guild: true, is_rare: false, created_at: at, expires_at: "2026-12-20T09:05:00Z" }],
  };
  const ballot = (voter_name: string, approve: boolean) => ({ voter_id: voter_name, voter_name, approve, voted_at: at });
  const trial: Schemas["ExileSceneData"] = {
    ...town_, board: { eligible: true, petitions: [{ id: "p1", applicant_id: "a", applicant_name: "きし", target_id: "b", target_name: "あらし", reason: markup, created_at: at, votes: [ballot("は", true), ballot("ひ", true), ballot("ふ", false)] }] },
  };
  const recipe = (recipe_id: string, result_item_name?: string): Schemas["AlchemyCompendiumEntry"] => ({ recipe_id, ingredients: [], ingredient_names: ["やくそう", "せいすい"], is_learned: true, is_crafted: Boolean(result_item_name), ...(result_item_name && { result_item_name }) });
  const lab: Schemas["AlchemySceneData"] = {
    ...town_, page, status: { character_id: "char-1", comp_alc: false, recipe_id: "r1", state: "ongoing", total_crafts: 1 },
    compendium: { comp_alc: false, completion_percentage: 12, crafted_count: 1, learned_count: 2, total_recipes: 114, entries: [recipe("r1", "エリクサー"), recipe("r2")] },
  };
  const rare = (id: string, name: string, is_u_rare: boolean) => ({ id, name, is_u_rare, cost: 5, description: "", item_definition_id: id });
  const dark: Schemas["BlackMarketSceneData"] = {
    parent: "oracle", page, character_id: "char-1", location_name: "", npc_name: "", rare_points: 9, u_rare_points: 2, prizes: [rare("r", "つるぎ", false)], u_prizes: [rare("u", "たて", true)], candidate_count: 1,
    sacrifice_candidates: [{ item_instance_id: "i1", item_definition_id: "x", item_name: "ゆびわ", source: "depot", quantity: 1, rare_points: 1, u_rare_points: 0, equipped: false }],
  };
  const secret: Schemas["SecretShopCatalogSceneData"] = {
    parent: "shop_item", title: "", npc_name: "", is_eligible: true, page,
    items: [{ id: "s1", item_definition_id: "item-10", name: "ひつじのけ", price: 70, category: "", description: "", select_params: { target_kind: "item", target_id: "s1" }, purchase_params: { item_id: "s1" } }],
  };
  const listing: Schemas["FleaMarketListing"] = { id: "l1", number: 3, created_at: at, item_category: "item", item_id: "item-1", item_name: "やくそう", price: 15, seller_character_id: "c", seller_name: "しょうにん", status: "active", enhancement_level: 0 };
  const flea: Schemas["FleaMarketSceneData"] = { ...town_, page, listings: [listing], listing_count: 1, owned_listings: [], depot_items: [] };
  const gems: Schemas["GemStoreSceneData"] = {
    ...town_, gem_box: { capacity: 10, items: [{ id: "g1", definition_id: "gem-1", name: "ルビー", payout: 40 }] }, depot_items: [], catalog: [{ id: "gem-2", name: "サファイア", price: 80, description: "", mp_cost: 0, slot_cost: 1 }],
    recipes: [{ id: "k1", result_id: "gem-3", result_name: "オパール", material_1: "gem-1", material_1_name: "ルビー", material_2: "item-1", material_2_name: "やくそう" }],
  };
  const merchant: Schemas["EventPlazaSceneData"] = { ...town_, merchant_tier: 1, goods: [{ item_id: "item-72", name: "ちず", price: 60 }] };
  const prayers: Schemas["ChapelSceneData"] = { ...town_, blessing: { active_blessing: "GOLD", character_id: "char-1", prayed_at: at, updated_at: at }, available_blessings: [{ number: 1, type: "GOLD", name: "お金がほしい", description: "" }] };
  const temple: Schemas["JobTempleSceneData"] = {
    ...town_, ...stored, previous_job: { job_id: "job-01", name: "戦士", sp: 3 }, jobs: [{ job_id: "job-05", name: "僧侶" }], recall_jobs: [],
    future_memories: [{ id: "fm1", job_name: "僧侶", old_job_name: "戦士", level: 40, max_hp: 300, max_mp: 200, attack: 31, defense: 32, agility: 33 }],
  };

  test.use({ locale: "en-US", timezoneId: "UTC" });

  const pick = (action: string, input: string, type = id) => offer(action, action, { [input]: type }, [input]);
  const integer = { type: "integer" };
  type Shown = { facts?: string; buttons?: string[]; tables?: string[][] };
  const places: [string, Context, Shown][] = [
    ["bank", facility("bank", bankData, pick("bank_withdraw", "amount", integer)), { facts: "Savings: 5000G", buttons: ["5000G", "1000G", "bank_withdraw"] }],
    ["empty bank account", facility("bank", { ...bankData, deposit: 0 }, pick("bank_withdraw", "amount", integer)), { facts: "Savings: 0G", buttons: ["bank_withdraw"] }],
    ["blacksmith", facility("blacksmith", smith, pick("blacksmith_seal", "seal_id", integer), pick("blacksmith_withdraw", "slot", integer)), { facts: "90 crystals / Seal: 爪", buttons: ["爪 50 crystals 攻撃力+10", "どうのつるぎ"] }],
    ["altar", facility("altar", altarData), { facts: "Orbs: Silver Red" }],
    ["wishing well", facility("wishingwell", well), { facts: "SP 7 / Attack 11 Defense 12 Agility 13 (without gear)" }],
    ["god", facility("god", gods, pick("god_wish", "wish_id")), { buttons: ["強くなりたい (全ステータス＋40)"] }],
    ["other god", facility("u_god", { ...gods, realm: "underworld" }, pick("god_wish", "wish_id")), { buttons: ["強くなりたい (全ステータス＋40)"] }],
    ["lottery", facility("lottery", raffle), { facts: "Raffle tickets: 8 (3 per draw)", tables: [["Rank", "Ball", "Prize"], ["特賞", "金", "しあわせのくつ"]] }],
    ["takarakuji", facility("takarakuji", draw), { facts: "Price: 30000G", tables: [["Rank", "Prize", "Winners"], ["1", "ほうせき", "3"]] }],
    ["tavern", facility("tavern", bar, pick("tavern_order", "item_id"), pick("tavern_delivery_reserve", "item_id")), { facts: "You are full / Delivery: パフェ", buttons: ["パフェ 20G", "おにぎり 20G", "パフェ 20G", "フルコース 20G"] }],
    ["plantation", facility("plantation", garden, pick("plantation_sow", "seed_id"), pick("plantation_fertilize", "fertilizer_id")), { facts: "Growing", buttons: ["赤の種 50G", "骨粉 200G"] }],
    ["farm", facility("farm", ranch, pick("farm_release", "instance_id")), { facts: "Monsters: 1/30", buttons: ["ぷるん"] }],
    ["oracle", facility("oracle", oracle, pick("oracle_buy", "item_no", integer), pick("oracle_wallpaper", "wallpaper")), { buttons: ["うさみみ 900G", "森 300G"] }],
    ["medal castle", facility("medal", medals, pick("medal_claim", "item_id")), { facts: "4 medals", buttons: ["みかわしのふく 3 medals"] }],
    ["help quests", facility("helper", quests, pick("helper_complete", "quest_id")), { buttons: ["たすけて [Guild only] [やくそう ×3] ★まほうのいと until 12/20, 09:05 AM"] }],
    ["exile board", facility("exile", trial, pick("exile_approve", "target_name")), { buttons: [`あらし ${markup}`], tables: [["Filed by", "Accused", "Reason", "For", "Against"], ["きし", "あらし", markup, "2 は ひ", "1 ふ"]] }],
    ["closed exile board", facility("exile", { ...trial, board: { eligible: false, petitions: [] } }), {}],
    ["alchemy", facility("alchemy", lab, pick("alchemy_synthesize", "recipe_id")), { facts: "(12% complete) / Synthesis in progress", buttons: ["やくそう せいすい = エリクサー", "やくそう せいすい = ???"] }],
    ["black market", facility("blackmarket", dark, pick("blackmarket_trade", "prize_id"), pick("blackmarket_sacrifice", "item_instance_id")), { facts: "Rare points: 9 / Hidden rare points: 2", buttons: ["つるぎ 5 pt", "たて 5 pt (hidden rare points)", "ゆびわ"] }],
    ["secret shop", facility("secretshop", secret, pick("secretshop_purchase", "item_id")), { buttons: ["ひつじのけ 70G"] }],
    ["flea market", facility("fleamarket", flea, pick("fleamarket_purchase", "listing_id")), { buttons: ["やくそう 15G No.3 しょうにん 12/16/2026"] }],
    ["gem store", facility("gemstore", gems, pick("gemstore_buy", "gem_id"), pick("gemstore_sell", "item_id"), pick("gemstore_synthesize", "recipe_id")), { facts: "Gem box: 1/10", buttons: ["サファイア 80G", "ルビー 40G", "オパール = ルビー × やくそう"] }],
    ["event plaza", facility("eventplaza", merchant, pick("eventplaza_buy", "item_id")), { buttons: ["ちず 60G"] }],
    ["chapel", facility("chapel", prayers, pick("chapel_pray", "blessing")), { facts: "Prayer: お金がほしい", buttons: ["お金がほしい"] }],
    ["job temple", facility("job", temple, pick("job_change", "job_id"), pick("job_future_recall", "memory_id")), { facts: "SP 7 / Warrior SP 3 / Attack 11 Defense 12 Agility 13 (without gear)", buttons: ["僧侶", "僧侶 戦士 Lv40 HP 300 MP 200 Attack 31 Defense 32 Agility 33"] }],
  ];
  for (const [name, context, { facts, buttons = [], tables = [] }] of places) {
    test(`${name} shows what the original lists before the choice`, async ({ page }) => {
      await play(page, context);
      await expect(page.locator("#actions p")).toHaveText(facts === undefined ? [] : [facts]);
      await expect(page.locator("#actions button")).toHaveText(buttons);
      expect(await page.locator("#scene-details tr").evaluateAll((lines) => lines.map((line) => [...line.children].map((cell) => cell.textContent)))).toEqual(tables);
      await expect(page.locator("#scene-details img, #actions img")).toHaveCount(0);
    });
  }

  test("a listed amount moves that much gold", async ({ page }) => {
    const there = facility("bank", bankData, pick("bank_deposit", "amount", integer));
    const calls = await play(page, there, { [actionKey]: { status: 200, json: { success: true, action: "bank_deposit", result: {}, context: there } } });
    await page.getByRole("button", { name: "120G" }).click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "bank_deposit", params: { amount: 120 } }]);
  });

  test("nothing is stated for facts the character does not have", async ({ page }) => {
    const empty = [
      facility("tavern", { ...bar, is_full: false, delivery: null }),
      facility("chapel", { ...prayers, blessing: { ...prayers.blessing, active_blessing: "NONE" } }),
      facility("job", { ...temple, previous_job: undefined }),
      facility("altar", { ...altarData, orbs: "" }),
      facility("blackmarket", { ...dark, u_rare_points: 0 }),
      facility("blacksmith", { ...smith, weapon: null, weapon_seal_id: 0 }),
    ];
    const shown = [[], [], ["SP 7 / Attack 11 Defense 12 Agility 13 (without gear)"], ["Orbs: None"], ["Rare points: 9"], ["90 crystals"]];
    await play(page, empty[0]!, { [contextKey]: empty.slice(1).map((json) => ({ status: 200, json })) });
    for (const [i, facts] of shown.entries()) {
      if (i > 0) await page.locator("#play-reload").click();
      await expect(page.locator("#actions p")).toHaveText(facts);
    }
  });

  test("the prize list names the raffle it belongs to", async ({ page }) => {
    await play(page, facility("lottery", raffle), { [contextKey]: { status: 200, json: facility("lottery", { ...raffle, special: true, cost: 300 }) } });
    await expect(page.locator("#scene-details caption")).toHaveText("Raffle prizes");
    await page.locator("#play-reload").click();
    await expect(page.locator("#scene-details caption")).toHaveText("Special raffle prizes");
  });

  test("the Japanese view keeps the original's marks", async ({ page }) => {
    const there = [facility("helper", quests, pick("helper_complete", "quest_id")), facility("takarakuji", draw)];
    await play(page, there[0]!, { [contextKey]: { status: 200, json: there[1] } });
    await page.getByRole("button", { name: "日本語" }).click();
    await expect(page.locator("#actions button")).toHaveText(["たすけて ［ギルド専用］ 【やくそう ×3】 ★まほうのいと 〆12/20 09:05まで"]);
    await page.locator("#play-reload").click();
    await expect(page.locator("#scene-details caption")).toHaveText("2026/12/20に賞品を送ります");
    await expect(page.locator("#scene-details td")).toHaveText(["1等", "ほうせき", "3人"]);
  });
});
