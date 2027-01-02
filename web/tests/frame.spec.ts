// The play screen's frame (docs/style.md): what stays in sight, and what a refresh must not disturb.
import { expect, test, type Page } from "@playwright/test";
import { actionKey, commands, contextKey, count, enter, inMenu, login, play, say, town, type Context, logOut } from "./support";

test.use({ locale: "en-US" });

type Line = Context["scene"]["place_log"][number];
const line = (n: number, extra: Partial<Line> = {}): Line => ({ occurred_at: new Date(Date.UTC(2026, 11, 16, 0, n)).toISOString(), speaker_kind: "character", name: "まほこ", color: "#ffffff", text: `line ${n}`, private: false, ...extra });
/** A place whose log runs from one line to another, published newest first. */
const place = (last: number, first = 1, extra: Partial<Line> = {}, overrides: NonNullable<Parameters<typeof town>[0]> = {}): Context =>
  town({
    ...overrides,
    scene: {
      members: Array.from({ length: 12 }, (_, i) => ({ kind: "character" as const, name: `なかま${i}`, color: "#ffffff", icon: "", icon_url: "", aura_effect: 0 })),
      dialogue: "ようこそ。".repeat(20),
      place_log: Array.from({ length: last - first + 1 }, (_, i) => line(last - i, i === 0 ? extra : {})),
      ...overrides.scene,
    },
    available_actions: [enter, say],
  });
const observed = (context: Context) => ({ status: 200, json: context });
const box = (page: Page) => page.getByRole("textbox", { name: "Text" });
const refresh = async (page: Page) => {
  const read = page.waitForResponse((r) => r.url().endsWith("/context"));
  await page.locator("#play-reload").dispatchEvent("click"); // as an automatic refresh, without moving the focus
  await read;
  await expect(page.locator("#play-reload")).toBeEnabled();
};

for (const [width, height] of [[360, 800], [768, 1024], [1280, 800], [360, 420], [640, 400]] as const) {
  test(`status, place, newest line and box are in sight at ${width}×${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await play(page, place(30, 1, { name: "W".repeat(8), text: `${"W".repeat(480)} end` }));
    for (const part of [page.locator("#playing-name"), page.locator("#status-list .vital").first(), page.locator("#scene-title"), box(page), page.getByRole("button", { name: "Say" }), height < 800 ? page.locator("#names").getByRole("button", { name: "Go to" }) : page.getByRole("button", { name: "Bank" })]) {
      await expect(part).toBeInViewport({ ratio: 0.5 });
    }
    expect((await page.locator(".band").boundingBox())!.height).toBeLessThan(height < 800 || width < 768 ? 70 : 110); // the band stays a band
    await expect(page.locator("#place-log li").last()).toBeInViewport();
    expect(await page.locator("#log-view").evaluate((view) => Math.round(view.scrollHeight - view.scrollTop - view.clientHeight))).toBe(0);
    expect(await page.evaluate(() => [document.documentElement.scrollWidth - innerWidth, document.documentElement.scrollHeight - innerHeight])).toEqual([0, 0]);
  });
}

test("a refresh keeps the words being typed, the focus, and the lines already read out", async ({ page }) => {
  await play(page, place(5), { [contextKey]: [observed(place(7, 3)), observed(place(7, 3))] });
  await box(page).fill("とちゅう");
  const lines = page.locator("#place-log li");
  await lines.nth(2).evaluate((node) => (node.dataset.drawn = "before"));
  await refresh(page);
  await expect(lines).toHaveText([3, 4, 5, 6, 7].map((n) => new RegExp(`line ${n} `)));
  await expect(lines.first()).toHaveAttribute("data-drawn", "before"); // kept, not drawn again
  await expect(page.locator("#log-view")).toHaveAttribute("aria-live", "polite");
  await expect(box(page)).toHaveValue("とちゅう");
  await expect(box(page)).toBeFocused();
});

test("an older line being read stays in place, and new lines are announced by a button", async ({ page }) => {
  await play(page, place(40, 11), { [contextKey]: [observed(place(45, 16)), observed(place(45, 16))] });
  const view = page.locator("#log-view");
  await view.evaluate((node) => (node.scrollTop = 200));
  await expect.poll(() => view.evaluate((node) => node.scrollTop)).toBeGreaterThan(0);
  const read = page.locator("#place-log li", { hasText: "line 30 " });
  const before = (await read.boundingBox())!.y;
  await refresh(page);
  await expect(page.locator("#place-log li").last()).toContainText("line 45");
  expect(Math.abs((await read.boundingBox())!.y - before)).toBeLessThan(2);
  const fresh = page.getByRole("button", { name: "New lines" });
  await expect(fresh).toBeVisible();
  await fresh.click();
  await expect(page.locator("#place-log li").last()).toBeInViewport();
  await expect(fresh).toBeHidden();
  await expect(view).toBeFocused();
});

test("a keyboard or a turned phone never leaves the newest line, and a reader who scrolled back stays", async ({ page }) => {
  await play(page, place(20), { [contextKey]: [observed(place(21, 2)), observed(place(22, 3))] });
  const view = page.locator("#log-view");
  const left = () => view.evaluate((node) => Math.abs(Math.round(node.scrollHeight - node.scrollTop - node.clientHeight)));
  const settle = () => page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)))); // a scroll is reported a frame late
  const turn = async () => {
    for (const [width, height] of [[360, 420], [360, 800], [800, 360], [360, 800]] as const) {
      await page.setViewportSize({ width, height });
      await settle();
    }
  };
  for (let i = 0; i < 6; i++) {
    await turn();
    await expect.poll(left, `turn ${i}`).toBe(0);
  }
  await refresh(page);
  await expect(page.locator("#place-log li").last()).toContainText("line 21");
  await expect(page.locator("#place-log li").last()).toBeInViewport();
  await expect(page.locator("#log-new")).toBeHidden();
  await view.evaluate((node) => (node.scrollTop = 0));
  await settle();
  await turn();
  await refresh(page);
  await expect(page.locator("#log-new")).toBeVisible();
  expect(await left()).toBeGreaterThan(100);
});

test("one's own words are followed, and words that failed stay in the box", async ({ page }) => {
  const calls = await play(page, place(30), {
    [actionKey]: ["abort", { status: 200, json: { success: true, action: "place_say", result: {}, context: place(31, 2, { name: "ゆうしゃ", text: "やあ" }) } }],
    [contextKey]: observed(place(30)),
  });
  await page.locator("#log-view").evaluate((node) => (node.scrollTop = 0));
  await box(page).fill("やあ");
  await box(page).press("Enter");
  await expect(page.locator("#play-status")).toHaveText(/Could not confirm/);
  await expect(box(page)).toHaveValue("やあ");
  await expect(page.locator("#play-reload")).toBeEnabled();
  await box(page).press("Enter");
  await expect(box(page)).toHaveValue("");
  expect(await box(page).evaluate((input) => input.matches(":user-invalid"))).toBe(false);
  const own = page.locator("#place-log li").last();
  await expect(own).toHaveClass("own fresh");
  await expect(own).toBeInViewport();
  expect(commands(calls)).toEqual(Array(2).fill({ action: "place_say", params: { text: "やあ" } }));
});

test("one press shows the rest of the status and the site's tools", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await play(page, place(3));
  const toggle = page.getByRole("button", { name: "Menu" });
  const facts = page.locator("#status-list dd");
  await expect(facts.last()).toBeHidden();
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-expanded", "true");
  for (const fact of await facts.all()) await expect(fact).toBeVisible();
  await expect(page.getByLabel("Auto refresh")).toBeVisible();
  await expect(page.getByRole("link", { name: "News" })).toBeVisible();
  await expect(page.locator("#language")).toBeHidden(); // until the English view is complete
  await expect(page.getByRole("button", { name: "Bank" })).toBeHidden(); // nothing behind the menu is reachable
  await page.getByLabel("Auto refresh").press("Escape");
  await expect(toggle).toBeFocused();
  await toggle.click();
  await page.getByRole("link", { name: "Back to play" }).click();
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(page.getByRole("button", { name: "Bank" })).toBeVisible();
});

test("another place starts at the top of its commands, and a refresh of the same one does not", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 420 });
  await play(page, place(3), { [contextKey]: [observed(place(4)), observed(place(4, 1, {}, { scene: { location_id: "bank", kind: "facility" } }))] });
  const panel = page.locator("#commands");
  await panel.evaluate((node) => (node.scrollTop = 40));
  await refresh(page);
  expect(await panel.evaluate((node) => node.scrollTop)).toBe(40);
  await refresh(page);
  expect(await panel.evaluate((node) => node.scrollTop)).toBe(0);
});

test("the gauge fills while the next action is awaited", async ({ page }) => {
  await play(page, place(3, 1, {}, { character: { action_wait_ms: 60_000 } }));
  const share = () => page.locator("#wait-gauge").evaluate((gauge: HTMLProgressElement) => gauge.value / gauge.max);
  expect(await share()).toBeLessThan(0.2);
  await play(page, place(3));
  expect(await share()).toBe(1);
});

test("a refresh during a wait keeps the gauge's progress, and a new wait starts it over", async ({ page }) => {
  await page.clock.install();
  const waiting = (ms: number) => place(3, 1, {}, { character: { action_wait_ms: ms } });
  await play(page, waiting(20_000), { [contextKey]: [observed(waiting(10_000)), observed(waiting(20_000)), observed(waiting(1_000))] });
  const share = () => page.locator("#wait-gauge").evaluate((gauge: HTMLProgressElement) => gauge.value / gauge.max);
  await page.clock.runFor(10_000);
  const half = await share();
  expect(half).toBeGreaterThan(0.4);
  await refresh(page);
  expect(await share()).toBeGreaterThanOrEqual(half - 0.05); // the countdown shows whole seconds
  await page.clock.runFor(5_000);
  expect(await share()).toBeGreaterThan(half + 0.15);
  await refresh(page);
  expect(await share()).toBeLessThan(0.1);
  await page.clock.runFor(30_000);
  await refresh(page);
  expect(await share()).toBeLessThan(0.1); // even a wait shorter than the last one
});

const refused = { status: 429, headers: { "Retry-After": "17" }, json: { error: { code: "RATE_LIMIT_EXCEEDED", message: "slow down" } } };
const reloadsSoon = "Could not load the game state. Too many requests. The screen reloads by itself in a moment.";

/** Signs in under a clock that only the test moves. */
const stopped = async (page: Page, context: Context, handlers: Parameters<typeof play>[2]) => {
  await page.clock.install({ time: new Date("2026-12-16T00:00:00Z") });
  await page.clock.pauseAt(new Date("2026-12-16T01:00:00Z"));
  const calls = await play(page, context, handlers);
  return { calls, reads: () => count(calls, contextKey) };
};
/** Reads the refusal before the clock goes on, as its time counts from there. */
const isRefused = async (page: Page, reads: () => number, n: number) => {
  await expect.poll(reads).toBe(n);
  await expect(page.locator("#play-reload")).toBeEnabled();
  await expect(page.locator("#play-status")).toHaveText(reloadsSoon);
};

test("a read refused for too many requests is repeated after the time the server names", async ({ page }) => {
  const { reads } = await stopped(page, town({ character: { action_wait_ms: 1000 }, available_actions: [say] }), { [contextKey]: [refused, refused, observed(town({ available_actions: [enter, say] }))] });
  const go = page.locator("#names [data-tab=move]");
  await page.clock.runFor(1_100);
  for (const n of [1, 2]) {
    await isRefused(page, reads, n);
    await expect(go).toHaveCount(0);
    await page.clock.runFor(16_900);
    expect(reads()).toBe(n);
    await page.clock.runFor(100);
  }
  await expect(go).toHaveCount(1);
  await expect(page.locator("#play-status")).toBeEmpty();
  expect(reads()).toBe(3);
});

for (const [named, headers, wait] of [["the time the server names", { "Retry-After": "17" }, 17_000], ["a minute where no time is named", {}, 60_000]] as const) {
  test(`the automatic refresh waits ${named} as well`, async ({ page }) => {
    const here = place(3);
    const { reads } = await stopped(page, here, { [contextKey]: [{ ...refused, headers }, observed(here)] });
    await inMenu(page, () => page.getByLabel("Auto refresh").selectOption("10"));
    await page.clock.runFor(11_000);
    await isRefused(page, reads, 1);
    await page.clock.runFor(wait - 1_100);
    expect(reads()).toBe(1);
    await page.clock.runFor(1_100);
    await expect(page.locator("#play-status")).toBeEmpty();
    expect(reads()).toBe(2);
  });
}

test("a command refused for too many requests stays in the box and is not sent again", async ({ page }) => {
  const here = place(3);
  const { calls, reads } = await stopped(page, here, { [actionKey]: refused, [contextKey]: [refused, observed(here)] });
  await page.locator("#say-text").fill("hello");
  await page.locator("#say [type=submit]").click();
  await isRefused(page, reads, 1);
  await page.clock.runFor(17_000);
  await expect(page.locator("#play-status")).toBeEmpty();
  await expect(page.locator("#say-text")).toHaveValue("hello");
  expect(commands(calls)).toHaveLength(1);
});

test("the first words in a silent place are read out, and another place's log is not", async ({ page }) => {
  const silent = town({ scene: { place_log: [] }, available_actions: [say] });
  const elsewhere = place(9, 5, {}, { scene: { location_id: "bank", kind: "facility" } });
  await play(page, silent, { [contextKey]: [observed(place(1)), observed(elsewhere)] });
  const view = page.locator("#log-view");
  await expect(view).toHaveAttribute("aria-live", "off");
  await refresh(page);
  await expect(page.locator("#place-log li")).toHaveCount(1);
  await expect(view).toHaveAttribute("aria-live", "polite");
  await refresh(page);
  await expect(page.locator("#place-log li")).toHaveCount(5);
  await expect(view).toHaveAttribute("aria-live", "off");
});

test("another one's home is another place: its log is not read out, and its commands start at the top", async ({ page }) => {
  const home = (owner: string, last: number) => place(last, 1, {}, { scene: { location_id: "home", kind: "subject", subject: { target_kind: "home", target_id: owner }, ...(last === 0 && { place_log: [] }) } });
  await page.setViewportSize({ width: 360, height: 420 });
  await play(page, home("a", 0), { [contextKey]: observed(home("b", 5)) });
  const commands = page.locator("#commands");
  await commands.evaluate((node) => (node.scrollTop = 40));
  expect(await commands.evaluate((node) => node.scrollTop)).toBeGreaterThan(0);
  await refresh(page);
  await expect(page.locator("#place-log li")).toHaveCount(5);
  await expect(page.locator("#log-view")).toHaveAttribute("aria-live", "off");
  expect(await commands.evaluate((node) => node.scrollTop)).toBe(0);
});

test("what was opened at another one's home is closed at the next, however alike the two are", async ({ page }) => {
  const home = (owner: string) => place(3, 1, {}, { scene: { location_id: "home", kind: "subject", subject: { target_kind: "home", target_id: owner } } });
  await play(page, home("a"), { [contextKey]: [observed(home("a")), observed(home("b"))] });
  const more = page.locator("#names").getByRole("button", { name: "More" });
  await more.click();
  await refresh(page);
  await expect(more).toHaveAttribute("aria-pressed", "true"); // the same home keeps it
  await refresh(page);
  await expect(more).toHaveAttribute("aria-pressed", "false");
});

test("signing out leaves no log behind, and signing in again starts at the newest line", async ({ page }) => {
  await play(page, place(40, 11), { [contextKey]: observed(place(45, 16)), [actionKey]: { status: 200, json: { success: true, action: "presence_enter", result: {}, context: place(45, 16) } } });
  const view = page.locator("#log-view");
  await view.evaluate((node) => (node.scrollTop = 200));
  await refresh(page);
  await expect(page.locator("#log-new")).toBeVisible();
  await logOut(page);
  await expect(page.locator("#login-form")).toBeVisible();
  await expect(page.locator("#place-log li")).toHaveCount(0);
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#place-log li").last()).toBeInViewport();
  await expect(page.locator("#log-new")).toBeHidden();
});
