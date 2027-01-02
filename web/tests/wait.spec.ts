// While the character waits, a place shows what can be done there next, and buttons become usable by themselves (docs/style.md).
import { expect, test, type Page } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { actionKey, back, commands, contextKey, count, enter, moves, offer, openName, play, say, town, waiting, type Context } from "./support";

type Schemas = components["schemas"];

test.use({ locale: "en-US" });

const product = { type: "string", "x-source": [{ list: "/scene/data/products", value: "item_definition_id", label: ["name"], price: { field: "retail_price", unit: "gold" } }] };
const shop: Context = town({
  scene: { location_id: "shop_weapon", kind: "facility", title: "武器屋", data: { products: [{ item_definition_id: "w1", name: "ヒノキの棒", retail_price: 20, power: 2, weight: 1 }] } as never },
  available_actions: [{ ...offer("shop_purchase", "かう", { shop_type: { type: "string", const: "weapon" }, item_definition_id: product }, ["shop_type", "item_definition_id"]), verb: "かう", category: "shop" }, enter, say],
});
const observed = (context: Context) => ({ status: 200, json: context });
const box = (page: Page) => page.locator("#say-text");
const run = (page: Page) => page.locator("#say [type=submit]");
const boxes = (page: Page) => page.locator("#commands button").evaluateAll((all) => all.filter((node) => node.checkVisibility()).map((node) => { const { x, y, width, height } = node.getBoundingClientRect(); return [node.textContent, x, y, width, height]; }));

test("a place just entered shows its commands at once, and nothing moves when they can be pressed", async ({ page }) => {
  await page.clock.install();
  const calls = await play(page, waiting(shop, 20_000), { [contextKey]: observed(shop) });
  await expect(page.locator("#names button")).toHaveText(["Buy", "Go to", "More"]);
  await expect(page.getByRole("button", { name: "ヒノキの棒" })).toBeEnabled();
  await openName(page, "Go to");
  const bank = page.getByRole("button", { name: "Bank" });
  await expect(bank).toBeDisabled(); // a press would send it at once
  const before = await boxes(page);
  await page.clock.runFor(10_000);
  await expect(bank).toBeDisabled();
  await page.clock.runFor(11_000);
  await expect(bank).toBeEnabled();
  expect(await boxes(page)).toEqual(before);
  expect(commands(calls)).toEqual([]);
});

test("a command is prepared during the wait, and sent only when the player sends it afterwards", async ({ page }) => {
  await page.clock.install();
  const calls = await play(page, waiting(shop, 20_000), { [contextKey]: observed(shop), [actionKey]: { status: 200, json: { success: true, action: "shop_purchase", result: {}, context: shop } } });
  await page.clock.runFor(5000);
  await page.getByRole("button", { name: "ヒノキの棒" }).click();
  await expect(box(page)).toHaveValue("＠かう>ヒノキの棒");
  await expect(run(page)).toHaveAttribute("aria-disabled", "true");
  await expect(page.locator("#say-hint")).toHaveText("Commands can be sent again after the wait.");
  const waited = await run(page).evaluate((node) => parseFloat(node.style.getPropertyValue("--waited")));
  expect(waited).toBeLessThanOrEqual(-5); // the button starts as full as the wait is over
  expect(waited).toBeGreaterThan(-15);
  await box(page).press("Enter");
  await run(page).click({ force: true });
  await page.clock.runFor(16_000);
  await expect(run(page)).toHaveAttribute("aria-disabled", "false");
  await expect(box(page)).toHaveValue("＠かう>ヒノキの棒");
  expect(commands(calls)).toEqual([]); // neither refused nor sent by itself
  await box(page).press("Enter");
  await expect(box(page)).toHaveValue("");
  expect(commands(calls)).toEqual([{ action: "shop_purchase", params: { shop_type: "weapon", item_definition_id: "w1" } }]);
});

test("speech and the refresh wait for nothing", async ({ page }) => {
  const calls = await play(page, waiting(shop), { [contextKey]: observed(waiting(shop)), [actionKey]: { status: 200, json: { success: true, action: "place_say", result: {}, context: waiting(shop) } } });
  await box(page).fill("まってるよ");
  await expect(run(page)).toHaveAttribute("aria-disabled", "false");
  await box(page).press("Enter");
  await expect(box(page)).toHaveValue("");
  await expect(page.locator("#play-reload")).toBeEnabled();
  expect(commands(calls).map((c) => c.action)).toEqual(["place_say"]);
});

test("the whole form of a command waits with it, and keeps what was filled in", async ({ page }) => {
  await page.clock.install();
  const send = offer("depot_send_money", "送る", { recipient_name: { type: "string" }, amount: { type: "integer", minimum: 1 } }, ["recipient_name", "amount"]);
  const bank = town({ scene: { location_id: "bank", kind: "facility", title: "銀行", data: {} }, available_actions: [send, back, say] });
  const calls = await play(page, waiting(bank, 20_000), { [contextKey]: observed(bank) });
  const form = page.locator("#actions form");
  await form.locator("[name=amount]").fill("70");
  await form.locator("[name=amount]").press("Enter");
  await expect(form.locator("[type=submit]")).toBeDisabled();
  await page.clock.runFor(21_000);
  await expect(form.locator("[type=submit]")).toBeEnabled();
  await expect(form.locator("[name=amount]")).toHaveValue("70");
  await expect(form.locator("[name=amount]")).toBeFocused();
  expect(commands(calls)).toEqual([]);
});

/** A battle whose next action comes after so many seconds. */
const battle = (seconds: number): Context => {
  const none = { experience: 0, gold: 0, crystals: 0 };
  const at = (after: number) => new Date(Date.UTC(2026, 11, 16, 0, 0, after)).toISOString();
  const actor = (id: string, enemy: boolean) => ({ id, name: id, icon: "", icon_url: "", team_id: "", hp: 9, max_hp: 10, hp_percent: 90, npc: enemy, enemy, leader: !enemy });
  const act = offer("run_operation", "行動する", { run_id: { type: "string", const: "run-1" }, operation: { type: "string", enum: ["attack"] }, target_id: { type: "string", enum: ["foe"] } }, ["run_id", "operation"], { run_id: "run-1" });
  const data: Schemas["ActivitySceneData"] = {
    activities: [{ kind: "adventure", id: "run-1", role: "actor", phase: "active", round: 1, revision: 0, actions: [] }],
    run: { run_id: "run-1", version: 1, round: 1, speed: 3, leader_id: "char-1", actors: [actor("char-1", false), actor("foe", true)], boxes: [], operations: [{ operation: "attack", name: "こうげき", kind: "battle", mp_cost: 0, submittable: true }], ready_at: at(seconds), idle_at: at(600), server_time: at(0), recipient: { pending: none, conditional: none, applied: none, inspected: 0 } },
  };
  return town({ scene: { location_id: "adventure", kind: "activity", title: "たたかい", data }, available_actions: [{ ...moves(act), ...(seconds > 0 && { waits: true }) }, say] });
};

test("a battle's pace holds its commands in the same way, and its end is drawn without a read", async ({ page }) => {
  await page.clock.install();
  const calls = await play(page, battle(20));
  await page.locator("#foes .who").click();
  await expect(box(page)).toHaveValue("＠こうげき>foe");
  await expect(run(page)).toHaveAttribute("aria-disabled", "true");
  await page.clock.runFor(10_000);
  await expect(run(page)).toHaveAttribute("aria-disabled", "true");
  await page.clock.runFor(11_000);
  await expect(run(page)).toHaveAttribute("aria-disabled", "false");
  expect(count(calls, contextKey)).toBe(0);
});

/** How full the button looks. */
const filled = (page: Page) => run(page).evaluate((node) => {
  return new DOMMatrix(getComputedStyle(node, "::before").transform).a;
});

test("the button stays full from the end of the wait until it can be pressed", async ({ page }) => {
  await play(page, battle(60));
  await page.locator("#foes .who").click();
  await expect(run(page)).toHaveClass(/filling/);
  await run(page).evaluate((node) => node.getAnimations({ subtree: true }).forEach((animation) => (animation as CSSAnimation).animationName === "fill" && animation.finish()));
  expect(await filled(page)).toBe(1);
});

test("an Enter that comes too early is not kept for later, even while the screen is read again", async ({ page }) => {
  let go = (): void => {};
  const held = new Promise<void>((resolve) => (go = resolve));
  const calls = await play(page, waiting(shop), { [contextKey]: observed(shop) });
  await page.route("**/context", async (route) => (await held, route.fallback()));
  await page.getByRole("button", { name: "ヒノキの棒" }).click();
  await page.locator("#play-reload").click();
  await expect(page.locator("#play-reload")).toBeDisabled();
  await box(page).press("Enter");
  await run(page).click({ force: true });
  go();
  await expect(run(page)).toHaveAttribute("aria-disabled", "false");
  await expect(box(page)).toHaveValue("＠かう>ヒノキの棒");
  await expect(page.locator("#play-reload")).toBeEnabled();
  expect(commands(calls)).toEqual([]);
});

test("a wait that grows meanwhile is filled anew", async ({ page }) => {
  await play(page, waiting(shop, 20_000), { [contextKey]: observed(waiting(shop, 600_000)) });
  await page.getByRole("button", { name: "ヒノキの棒" }).click();
  await run(page).evaluate((node) => node.getAnimations({ subtree: true }).forEach((animation) => (animation.currentTime = 10_000)));
  expect(await filled(page)).toBeGreaterThan(0.4);
  await page.locator("#play-reload").click();
  await expect(page.locator("#play-reload")).toBeEnabled();
  await expect(run(page)).toHaveAttribute("aria-disabled", "true");
  expect(await filled(page)).toBeLessThan(0.1);
});

test("who asks for less motion sees the button change once, without filling", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await play(page, battle(60));
  await page.locator("#foes .who").click();
  await expect(run(page)).toHaveAttribute("aria-disabled", "true");
  expect(await run(page).evaluate((node) => { const { animationName, transform } = getComputedStyle(node, "::before"); return [animationName, transform]; })).toEqual(["none", "matrix(0, 0, 0, 1, 0, 0)"]);
});

// A server can be set to ask for no wait, so nothing but the browser tells a double click from two commands.
test.describe("without a wait", () => {
  const give = { ...offer("chapel_offer", "ささげる", { amount: { type: "integer", minimum: 1, default: 10 } }, ["amount"]), category: "facility" };
  const chapel = town({ scene: { location_id: "eventplaza", kind: "facility", title: "イベント広場", data: {} }, available_actions: [give, enter, say] });
  const done = (action: string) => ({ status: 200, json: { success: true, action, result: {}, context: chapel } });

  test("a double click runs a command once, and the next one follows soon", async ({ page }) => {
    const calls = await play(page, chapel, { [actionKey]: done("chapel_offer") });
    const send = page.locator("#actions [type=submit]");
    // The second press comes as soon as the first one's reply is drawn.
    await page.evaluate(async () => {
      const press = () => document.querySelector<HTMLButtonElement>("#actions [type=submit]")!.click();
      press();
      while (document.querySelector<HTMLButtonElement>("#play-reload")!.disabled) await new Promise(requestAnimationFrame);
      press();
    });
    await expect(send).toBeEnabled();
    expect(commands(calls)).toHaveLength(1);
    await send.click();
    await expect.poll(() => commands(calls).length).toBe(2);
  });

  test("the button comes back whatever the clock says, and also when the screen could not be read", async ({ page }) => {
    await play(page, chapel, { [actionKey]: [done("chapel_offer"), { status: 200, json: { success: true, action: "chapel_offer", result: {} } }], [contextKey]: { status: 500, json: {} } });
    const send = page.locator("#actions [type=submit]");
    await page.evaluate(async () => {
      document.querySelector<HTMLButtonElement>("#actions [type=submit]")!.click();
      while (document.querySelector<HTMLButtonElement>("#play-reload")!.disabled) await new Promise(requestAnimationFrame);
      const now = Date.now;
      Date.now = () => now() - 1000; // as a timer that fires early, or a clock that is set back
    });
    await expect(send).toBeEnabled();
    await send.click();
    await expect(page.locator("#play-status")).not.toBeEmpty();
    await expect(send).toBeEnabled();
  });

  test("moving and looking again need not pause", async ({ page }) => {
    await play(page, chapel, { [actionKey]: done("scene_enter") });
    await openName(page, "Go to");
    const states = await page.evaluate(async () => {
      const bank = () => [...document.querySelectorAll<HTMLButtonElement>("#actions button")].find((node) => node.textContent === "Bank")!;
      bank().click();
      while (document.querySelector<HTMLButtonElement>("#play-reload")!.disabled) await new Promise(requestAnimationFrame);
      return bank().disabled;
    });
    expect(states).toBe(false);
  });
});

const asleep = (seconds: number, action_wait_ms = 0): Context => ({
  ...town({
    character: { is_sleeping: true, action_wait_ms }, scene: { location_id: "sleep", kind: "activity", title: "休息中", data: { activities: [] } },
    available_actions: [...(seconds ? [] : [{ ...offer("home_wake", "目を覚ます"), category: "home" }]), { ...offer("rescue_request", "緊急救出要請", { reason: { type: "string" } }, ["reason"]), category: "social" }],
  }),
  ongoing_actions: [{ action_type: "home_sleep", label: "休息中", remaining_seconds: seconds, is_ready: !seconds }] as Context["ongoing_actions"],
});
for (const [width, height] of [[360, 800], [1366, 650]] as const) {
  test(`a sleeper sees how long it takes, and wakes at one press, ${width}×${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await page.clock.install();
    const calls = await play(page, asleep(125, 3_000), { [contextKey]: [observed(asleep(122)), observed(asleep(0))], // the first when the action wait ends
      [actionKey]: { status: 200, json: { success: true, action: "home_wake", result: {}, context: shop } } });
    const left = page.getByRole("timer", { name: "Sleeping" });
    await expect(left).toHaveText(/^2:0[3-5] left$/);
    await expect(left).toBeInViewport({ ratio: 1 });
    await expect(page.locator("#timers li")).toHaveText([/^Sleeping: \d+s left\.$/]); // neither that one can act nor when
    await expect(page.locator("#actions [name=reason]")).toHaveCount(0); // help for trouble is not what a nap asks for
    await openName(page, "More");
    await expect(page.locator("#actions [name=reason]")).toBeVisible();
    await expect(page.getByRole("button", { name: "Log out" })).toBeVisible();
    await page.clock.runFor(4_000);
    await expect.poll(() => count(calls, contextKey)).toBe(1); // its reply sets the time anew
    await expect(page.locator("#play-reload")).toBeEnabled();
    await page.clock.runFor(60_000);
    await expect(left).toHaveText(/^(1:0[0-3]|0:5[89]) left$/);
    await page.clock.runFor(70_000);
    await expect(left).toHaveText("Good morning"); // and the way up opens by itself, over what was open
    await page.locator("#actions").getByRole("button", { name: "Wake up" }).click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "home_wake", params: {} }]);
  });
}
