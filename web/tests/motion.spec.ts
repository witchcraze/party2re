// What an action changed is shown once and briefly (docs/style.md).
import { expect, test, type Page } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { contextKey, moves, offer, play, speakIn, town, type Context } from "./support";

type Schemas = components["schemas"];
type Actor = Schemas["RunActorView"];

test.use({ locale: "en-US" });

const actor = (id: string, hp: number | undefined, extra: Partial<Actor> = {}): Actor => ({ id, name: id, icon: "job_6_f", icon_url: "", team_id: "", hp, max_hp: hp === undefined ? undefined : 100, hp_percent: hp ?? 0, npc: false, enemy: false, leader: false, ...extra }) as Actor;
const foe = (id: string, hp: number | undefined, extra: Partial<Actor> = {}) => actor(id, hp, { icon: "mon_002", npc: true, enemy: true, ...extra });

function battle(actors: Actor[], round = 1): Context {
  const none = { experience: 0, gold: 0, crystals: 0 };
  const at = "2026-12-16T00:00:00Z";
  const pinned = { run_id: { type: "string", const: "run-1" }, version: { type: "integer", const: 1 } };
  const attack = offer("run_operation", "行動する", { ...pinned, operation: { type: "string", enum: ["attack"] }, target_id: { type: "string", enum: actors.map((a) => a.id) } }, ["run_id", "version", "operation"], { run_id: "run-1", version: 1 });
  const data: Schemas["ActivitySceneData"] = {
    activities: [{ kind: "adventure", id: "run-1", role: "actor", phase: "active", round, revision: 0, actions: [] }],
    run: { run_id: "run-1", version: 1, round, speed: 3, leader_id: "char-1", actors, boxes: [], operations: [{ operation: "attack", name: "こうげき", kind: "battle", mp_cost: 0, submittable: true }], ready_at: at, idle_at: at, server_time: at, recipient: { pending: none, conditional: none, applied: none, inspected: 0 } },
  };
  return town({ scene: { location_id: "adventure", kind: "activity", title: "キノコの森", bgimg: "bg_stage1", data }, available_actions: [moves(attack)] });
}
const then = (...contexts: Context[]) => ({ [contextKey]: contexts.map((json) => ({ status: 200, json })) });

/** Reads the next context and tells what moves as soon as it is drawn; the wait's gauge is not counted. */
const refresh = (page: Page) => page.evaluate(async () => {
  const button = document.querySelector<HTMLButtonElement>("#play-reload")!;
  const stage = document.querySelector("#stage")!;
  const height = () => document.querySelector(".place")!.getBoundingClientRect().height;
  const before = height();
  button.click();
  while (button.disabled) await new Promise(requestAnimationFrame);
  return {
    changes: Object.fromEntries([...stage.querySelectorAll<HTMLElement>(".art[data-change]")].map((art) => [art.closest<HTMLElement>(".who")!.dataset.value, art.dataset.change])),
    hurt: [...stage.querySelectorAll(".hurt")].map((art) => art.closest<HTMLElement>(".who")!.dataset.value),
    gauges: [...stage.querySelectorAll(".moving")].map((gauge) => gauge.closest<HTMLElement>(".who")!.dataset.value),
    fading: stage.querySelectorAll("li[inert]").length,
    moving: stage.getAnimations({ subtree: true }).length,
    grown: height() - before,
    sideways: [document.documentElement, document.querySelector(".place")!].map((node) => node.scrollWidth - node.clientWidth),
  };
});
/** Waits until coming into the place has been shown. */
const settled = (page: Page) => expect.poll(() => page.locator("#stage").evaluate((stage) => stage.getAnimations({ subtree: true }).length)).toBe(0);
/** Holds the fading still, as far as a test needs it to look around. */
const hold = (page: Page) =>
  page.evaluate(() => {
    const animate = Element.prototype.animate;
    Element.prototype.animate = function (...args) {
      const animation = animate.apply(this, args);
      if (this.matches("li")) Object.assign(window, { held: animation }), animation.pause();
      return animation;
    };
  });
const nothing = { changes: {}, hurt: [], gauges: [], fading: 0, moving: 0 };

test("only those whose HP changed move, once, and a hidden HP gives no number", async ({ page }) => {
  const after = battle([actor("char-1", 40), actor("healed", 90), actor("same", 70), foe("hidden", undefined, { hp_percent: 30 })]);
  await play(page, battle([actor("char-1", 52), actor("healed", 50), actor("same", 70), foe("hidden", undefined, { hp_percent: 80 })]), then(after));
  const marks = page.locator("#stage :is(.hurt, .moving, [data-change])");
  await expect(marks).toHaveCount(0); // coming into the battle changed nothing
  const seen = await refresh(page);
  expect(seen).toMatchObject({ changes: { "char-1": "−12", healed: "+40" }, hurt: ["hidden", "char-1"], gauges: ["hidden", "char-1", "healed"], fading: 0 });
  expect(seen.moving).toBeGreaterThan(0);
  await expect(page.locator("#members")).not.toContainText("12"); // nothing is read out beyond the HP itself
  await speakIn(page, "日本語"); // draws everyone again
  await expect(marks).toHaveCount(0);
  expect(await refresh(page)).toMatchObject(nothing);
});

test("the marks go by themselves, so that nothing plays again when the place comes back into sight", async ({ page }) => {
  await play(page, battle([actor("char-1", 50), foe("foe", 50)]), then(battle([actor("char-1", 40), foe("foe", 30)])));
  expect((await refresh(page)).hurt).toHaveLength(2);
  await expect(page.locator("#stage :is(.hurt, .moving, [data-change])")).toHaveCount(0);
  expect(await page.locator("#stage").evaluate((stage) => stage.getAnimations({ subtree: true }).length)).toBe(0);
});

test("a fallen foe fades in its place, and the next one can be aimed at meanwhile", async ({ page }) => {
  await play(page, battle([actor("char-1", 50), foe("first", 9), foe("second", 50)]), then(battle([actor("char-1", 50), foe("second", 50)])));
  const place = () => page.locator('#foes [data-value="second"]').evaluate((cell) => cell.getBoundingClientRect().left);
  const stood = await place();
  await hold(page);
  expect(await refresh(page)).toMatchObject({ changes: {}, hurt: [], fading: 1, grown: 0 });
  expect(await place()).toBe(stood);
  await expect(page.locator("#foes").getByRole("button")).toHaveCount(1);
  await expect(page.locator("#foes li[inert] .plate")).toBeHidden(); // its last HP is no longer true
  await expect(page.locator("#foes li[inert] .art")).toBeVisible();
  await page.locator('#foes [data-value="second"]').click();
  await expect(page.locator("#say-text")).toHaveValue("＠こうげき>second");
  await page.evaluate(() => (window as unknown as { held: Animation }).held.finish());
  await expect(page.locator("#foes li")).toHaveCount(1);
});

test("a foe who falls while another one fades keeps its place too", async ({ page }) => {
  const left = (...ids: string[]) => battle([actor("char-1", 50), ...ids.map((id) => foe(id, 50))]);
  await play(page, left("a", "b", "c"), then(left("b", "c"), left("c")));
  await hold(page);
  await refresh(page);
  await expect(page.locator("#foes li")).toHaveText([/^a /, /^b /, /^c /]);
  await refresh(page);
  await expect(page.locator("#foes li")).toHaveText([/^b /, /^c /]);
});

test("the last foe to fall leaves no empty side behind", async ({ page }) => {
  await play(page, battle([actor("char-1", 50), foe("foe", 9)]), then(battle([actor("char-1", 50)])));
  await refresh(page);
  await expect(page.locator("#foes li")).toHaveCount(0);
  await expect(page.locator("#foes")).toBeHidden();
});

test("another floor's foes are not compared with the last one's", async ({ page }) => {
  await play(page, battle([actor("char-1", 50), foe("foe-1", 9), foe("foe-2", 9)]), then(battle([actor("char-1", 80), foe("foe-1", 70)], 2)));
  await settled(page);
  expect(await refresh(page)).toMatchObject(nothing);
});

test("who asks for less motion sees only the result", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await play(page, battle([actor("char-1", 50), foe("foe", 50), foe("gone", 9)]), then(battle([actor("char-1", 40), foe("foe", 30)])));
  await settled(page);
  expect(await refresh(page)).toMatchObject(nothing);
  await expect(page.locator("#members .fighter")).toContainText("HP 40/100");
});

test("another place's background comes up, and the same one stays as it is", async ({ page }) => {
  const at = (location_id: string, bgimg: string) => town({ scene: { location_id, kind: "facility", bgimg } });
  await play(page, at("bank", "bg_park"), then(at("bank", "bg_park"), at("eventplaza", "bg_stage1")));
  await settled(page);
  expect((await refresh(page)).moving).toBe(0);
  expect((await refresh(page)).moving).toBe(1);
});

for (const width of [320, 360, 1280]) {
  test(`large numbers widen nothing, ${width} wide`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    const side = (hp: number) => battle([...["char-1", "b", "c", "d"].map((id) => actor(id, hp, { max_hp: 99999, hp_percent: hp / 1000 })), ...["e", "f", "g", "h"].map((id) => foe(id, hp, { max_hp: 99999, hp_percent: hp / 1000 }))]);
    await play(page, side(99999), then(side(10000)));
    const seen = await refresh(page);
    expect(seen).toMatchObject({ grown: 0, sideways: [0, 0] });
    expect(seen.hurt).toHaveLength(8);
  });
}
