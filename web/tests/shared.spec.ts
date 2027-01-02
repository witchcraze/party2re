// A room shared with others goes on without its viewer, who sees it without pressing anything.
import { expect, test, type Page } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { actionKey, commands, contextKey, count, inMenu, moves, offer, play, say, town, type Context } from "./support";

type Schemas = components["schemas"];
type Actor = Schemas["RunActorView"];

test.use({ locale: "en-US" });

const actor = (id: string, name: string, more: Partial<Actor> = {}): Actor => ({ id, name, icon: "job_6_f", icon_url: "", team_id: "", hp: 9, max_hp: 10, hp_percent: 90, npc: false, enemy: false, leader: false, ...more });
const me = actor("char-1", "ゆうしゃ");
const friend = actor("char-2", "なかま");
const foe = actor("foe", "てき", { npc: true, enemy: true });
const ledger = { pending: { experience: 0, gold: 0, crystals: 0 }, conditional: { experience: 0, gold: 0, crystals: 0 }, applied: { experience: 0, gold: 0, crystals: 0 }, inspected: 0 };
const line = (n: number) => ({ occurred_at: `2026-12-16T00:00:${String(n).padStart(2, "0")}Z`, speaker_kind: "character" as const, name: "なかま", color: "#ffffff", text: `line ${n}`, private: false });
/** A run at a version, which grows by one line with each. */
const run = (version: number, actors = [me, friend, foe], more: object = {}): Context => {
  const pinned = { run_id: "run-1", version };
  const given = Object.fromEntries(Object.entries(pinned).map(([key, value]) => [key, { type: typeof value === "number" ? "integer" : "string", const: value }]));
  const attack = moves(offer("run_operation", "行動する", { ...given, command_id: { type: "string" }, operation: { type: "string", enum: ["attack"] }, target_id: { type: "string", enum: ["foe"] } }, ["run_id", "version", "command_id", "operation"], pinned));
  return town({
    scene: {
      location_id: "adventure", kind: "activity", title: "たたかい", place_log: Array.from({ length: version }, (_, i) => line(version - i)),
      data: {
        activities: [], run: {
          ...pinned, round: 1, speed: 3, leader_id: "char-1", actors, boxes: [], recipient: ledger, operations: [{ operation: "attack", name: "こうげき", kind: "battle", mp_cost: 0, submittable: true }],
          ready_at: "2026-12-16T00:00:00Z", idle_at: "2026-12-16T00:10:00Z", server_time: "2026-12-16T00:00:00Z", ...more,
        },
      } as never,
    },
    available_actions: [attack, say],
  });
};
const observed = (context: Context) => ({ status: 200, json: context });
const box = (page: Page) => page.locator("#say-text");
const log = (page: Page) => page.locator("#place-log li");

test("what others do appears by itself, and disturbs neither the words, the log's place nor the focus", async ({ page }) => {
  await page.clock.install();
  await page.setViewportSize({ width: 360, height: 800 });
  const calls = await play(page, run(40), { [contextKey]: [observed(run(41)), observed(run(42)), observed(run(43))] });
  await box(page).fill("とちゅう");
  await page.clock.runFor(6_000);
  await expect(log(page).last()).toContainText("line 41");
  await expect(log(page).last()).toBeInViewport();
  await expect(box(page)).toHaveValue("とちゅう");
  await expect(box(page)).toBeFocused();

  const view = page.locator("#log-view");
  await view.evaluate((node) => (node.scrollTop = 200));
  await expect.poll(() => view.evaluate((node) => node.scrollTop)).toBe(200);
  const attack = page.locator("#actions").getByRole("button", { name: "こうげき" });
  await attack.focus();
  await page.clock.runFor(5_000);
  await expect(log(page).last()).toContainText("line 42");
  expect(await view.evaluate((node) => node.scrollTop)).toBe(200);
  await expect(page.locator("#log-new")).toBeVisible();
  await expect(attack).toBeFocused();

  // A move chosen before is still there after the next reading, and goes with the version just read.
  await box(page).fill("");
  await attack.click();
  const chosen = await box(page).inputValue();
  expect(chosen).toContain("こうげき");
  await page.clock.runFor(5_000);
  await expect(log(page).last()).toContainText("line 43");
  await expect(box(page)).toHaveValue(chosen);
  await page.locator("#say [type=submit]").click();
  await expect.poll(() => commands(calls)).toEqual([{ action: "run_operation", params: { run_id: "run-1", version: 43, command_id: expect.any(String), operation: "attack" } }]);
});

test("nothing is disabled while the room is read, and a reply that a command overtook changes nothing", async ({ page }) => {
  await page.clock.install();
  await play(page, run(1), { [actionKey]: { status: 200, json: { success: true, action: "place_say", result: {}, context: run(5) } } });
  let answer = (): void => undefined;
  const asked = new Promise<void>((resolve) => (answer = resolve));
  await page.route("**/context", async (route) => {
    await asked;
    await route.fulfill({ status: 200, json: run(2) });
  });
  const reading = page.waitForRequest((r) => r.url().endsWith("/context"));
  await page.clock.runFor(6_000);
  await reading;
  await expect(page.locator("#play-reload")).toBeEnabled();
  await expect(page.locator("#actions button").first()).toBeEnabled();
  await box(page).fill("やあ");
  await box(page).press("Enter");
  await expect(log(page)).toHaveCount(5);
  const replied = page.waitForResponse((r) => r.url().endsWith("/context"));
  answer();
  await replied;
  await expect(log(page)).toHaveCount(5);
});

const table = (action: string): Context => {
  const member = (id: string, name: string, move: string): Schemas["CasinoMemberObservation"] => ({ character_id: id, character_name: name, action: move, card: -1, card_display: "", is_spectator: false, icon: "", icon_url: "", color: "#ffffff" }) as never;
  const room = { id: "r-1", name: "たく", leader_name: "ゆうしゃ", member_names: [], game_type: "indian", speed: 18, max_players: 4, rate: 10, has_password: false, allow_spectators: true, status: "in_progress", participant_count: 2, spectator_count: 0, leader_character_id: "char-1", round: 2, current_bet: 20, max_bet: 50, pot: 40 };
  return town({ scene: { location_id: "casino", kind: "activity", title: "たく", data: { activities: [], casino: { coins: 90, view: { room, members: [member("char-1", "ゆうしゃ", action), member("char-2", "あいて", "")] }, controls: { role: "leader", can_start: false, actions: [], kick_targets: [] } } } as never }, available_actions: [say] });
};

test("one's turn at the casino is told when it comes", async ({ page }) => {
  await page.clock.install();
  await play(page, table("call"), { [contextKey]: observed(table("")) });
  const turn = page.locator("#scene-standing p").last();
  await expect(turn).toHaveText("Waiting for the others.");
  await expect(page.locator("#timers")).toHaveText("Waiting for the others."); // not that one could act
  await page.clock.runFor(6_000);
  await expect(turn).toHaveText("Your turn. Choose a move.");
  await expect(page.locator("#timers")).toHaveText("Ready for the next action.");
});

test("who joined during a casino's game is told the same in the place and above the box", async ({ page }) => {
  await play(page, table("waiting"));
  const told = (await page.locator("#scene-standing p").last().textContent())!;
  expect(told).not.toBe("Waiting for the others.");
  await expect(page.locator("#timers")).toHaveText(told);
});

const plaza = town({ available_actions: [say] });
for (const [name, context, reads] of [
  ["a run with a friend", run(1), 12],
  ["a match whose opponent has fallen", run(1, [me], { pvp: { room_name: "しあい", target_wins: 2, wins: [] } }), 12],
  ["a run alone, helpers or not", run(1, [me, actor("npc", "@たすけ", { npc: true }), foe]), 0],
  ["the town", plaza, 0],
] as const) {
  test(`${name} is read ${reads} times a minute`, async ({ page }) => {
    await page.clock.install();
    const calls = await play(page, context, { [contextKey]: observed(context) });
    for (let second = 0; second < 61; second++) {
      await page.clock.runFor(1_000);
      await expect(page.locator("#play-reload")).toBeEnabled();
    }
    expect(Math.abs(count(calls, contextKey) - reads)).toBeLessThanOrEqual(reads && 2); // a second's tick more or less each time
  });
}

test("a chosen interval takes the place of the room's own, and a limited read waits as it is told", async ({ page }) => {
  await page.clock.install();
  const calls = await play(page, run(1), { [contextKey]: [{ status: 429, headers: { "Retry-After": "20" }, json: { error: { code: "RATE_LIMITED", message: "x" } } }, observed(run(2))] });
  await page.clock.runFor(6_000);
  await expect.poll(() => count(calls, contextKey)).toBe(1);
  await expect(page.locator("#play-status")).toBeEmpty(); // nobody asked for this read
  await page.clock.runFor(17_000);
  expect(count(calls, contextKey)).toBe(1);
  await page.clock.runFor(5_000);
  await expect(log(page)).toHaveCount(2);
  await inMenu(page, () => page.getByLabel("Auto refresh").selectOption("30"));
  const before = count(calls, contextKey);
  await page.clock.runFor(28_000);
  expect(count(calls, contextKey)).toBe(before);
  await page.clock.runFor(3_000);
  await expect.poll(() => count(calls, contextKey)).toBe(before + 1);
});

test("a person and a field of the detailed form keep the focus and the value while the battle is drawn anew", async ({ page }) => {
  await page.clock.install();
  const hurt = (version: number) => run(version, [me, friend, { ...foe, hp: 10 - version, hp_percent: 100 - 10 * version }]);
  await play(page, hurt(1), { [contextKey]: [observed(hurt(2)), observed(hurt(3))] });
  const target = page.locator("#foes .who");
  await target.focus();
  await page.clock.runFor(6_000);
  await expect(log(page)).toHaveCount(2);
  await expect(target).toBeFocused();

  await page.locator("#actions summary").click();
  const aim = page.locator("#actions details [name=target_id]");
  await aim.selectOption("foe");
  await aim.focus();
  await page.clock.runFor(6_000);
  await expect(log(page)).toHaveCount(3);
  await expect(aim).toBeFocused();
  await expect(aim).toHaveValue("foe");
});

test("a slow reading is not joined by another, and a command starts the readings anew", async ({ page }) => {
  await page.clock.install();
  const calls = await play(page, run(1), { [actionKey]: { status: 200, json: { success: true, action: "place_say", result: {}, context: run(5) } } });
  await page.route("**/context", () => {}); // never answered
  const asked = () => count(calls, contextKey);
  const started = { reads: 0 };
  page.on("request", (r) => void (r.url().endsWith("/context") && started.reads++));
  await page.clock.runFor(30_000);
  await expect.poll(() => started.reads).toBe(1);
  await box(page).fill("やあ");
  await box(page).press("Enter");
  await expect(log(page)).toHaveCount(5);
  await page.clock.runFor(12_000);
  await expect.poll(() => started.reads).toBe(2);
  expect(asked()).toBe(0); // the stub saw none of them
});

test("a tab in the background reads nothing, and choosing no interval waits for the room's own", async ({ page }) => {
  await page.clock.install();
  const calls = await play(page, run(1), { [contextKey]: observed(run(1)) });
  const hide = (hidden: boolean) => page.evaluate((value) => Object.defineProperty(document, "hidden", { value, configurable: true }), hidden);
  await hide(true);
  await page.clock.runFor(20_000);
  expect(count(calls, contextKey)).toBe(0);
  await hide(false);
  await page.clock.runFor(1_100);
  await expect.poll(() => count(calls, contextKey)).toBe(1);

  await inMenu(page, () => page.getByLabel("Auto refresh").selectOption("30"));
  await page.clock.runFor(10_000);
  await inMenu(page, () => page.getByLabel("Auto refresh").selectOption("0"));
  await page.clock.runFor(3_500);
  expect(count(calls, contextKey)).toBe(1);
  await page.clock.runFor(3_000);
  await expect.poll(() => count(calls, contextKey)).toBe(2);
});
