import { expect, test, type Page } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { japanese, login, signedIn, speakIn, stubApi, logOut } from "./support";

type Character = components["schemas"]["PresenceCharacter"];

function character(overrides: Partial<Character>): Character {
  return { id: "c1", name: "アリス", color: "#ffffff", guild_id: "", guild_name: "", icon: "job_1_f", icon_url: "", aura_effect: 0, login_message: "", ...overrides };
}

async function stubPresence(page: Page, status: number, body: unknown): Promise<void> {
  await page.route("**/api/v1/presence", (route) => route.fulfill({ status, json: body }));
}

async function stubRawPresence(page: Page, status: number, contentType: string, body: string): Promise<void> {
  await page.route("**/api/v1/presence", (route) => route.fulfill({ status, contentType, body }));
}

function observation(characters: Character[]) {
  return { observed_at: "2026-12-15T00:00:00Z", online_count: characters.length, login_limit: 999, characters };
}

// Any executed payload sets window.pwned or opens a dialog.
async function watchExecution(page: Page): Promise<string[]> {
  const dialogs: string[] = [];
  page.on("dialog", (dialog) => {
    dialogs.push(dialog.message());
    void dialog.dismiss();
  });
  return dialogs;
}

async function expectNothingExecuted(page: Page, dialogs: string[]): Promise<void> {
  expect(await page.evaluate(() => (window as { pwned?: unknown }).pwned)).toBeUndefined();
  expect(dialogs).toEqual([]);
}

for (const locale of ["ja-JP", "en-US", "fr-FR"]) {
  test.describe(`a browser set to ${locale}`, () => {
    test.use({ locale, ...japanese });
    test("shows Japanese without a switch, also where English was chosen before", async ({ page }) => {
      await page.addInitScript(() => localStorage.setItem("party2.language", "en"));
      await stubPresence(page, 200, observation([character({})]));
      await page.goto("/");
      await expect(page.locator("html")).toHaveAttribute("lang", "ja");
      await expect(page.locator("#online-heading")).toHaveText("ログイン中のプレイヤー");
      await expect(page.locator("#online-count")).toHaveText("ログイン中 1 人");
      await expect(page.locator("#language")).toBeHidden();
      await page.locator("#show-register").click();
      await expect(page.locator("#language")).toBeHidden();
    });
  });
}

test.describe("presence states", () => {
  test.use({ locale: "en-US" });

  test("an empty list is distinct from a failed request", async ({ page }) => {
    await stubPresence(page, 200, observation([]));
    await page.goto("/");
    await expect(page.locator("#online-status")).toHaveText("No players are online.");
    await expect(page.locator("#online-status")).not.toHaveClass(/error/);
    await expect(page.locator("#online-count")).toHaveText("0 online");
  });

  const failures: [string, (page: Page) => Promise<void>, string][] = [
    ["server error", (page) => stubPresence(page, 500, { error: { code: "INTERNAL_SERVER_ERROR", message: "boom" } }), "Please reload in a moment."],
    ["rate limit", (page) => stubPresence(page, 429, { error: { code: "RATE_LIMIT_EXCEEDED", message: "slow down" } }), "Too many requests. Please reload in a moment."],
    ["maintenance", (page) => stubPresence(page, 503, { error: { code: "MAINTENANCE_MODE", message: "x" }, estimated_end_time: null }), "The game is under maintenance."],
    ["unknown code", (page) => stubPresence(page, 503, { error: { code: "NOT_IN_DICTIONARY", message: "x" } }), "Please reload in a moment."],
    ["prototype key", (page) => stubPresence(page, 503, { error: { code: "constructor", message: "x" } }), "Please reload in a moment."],
    ["plain-text rate limit", (page) => stubRawPresence(page, 429, "text/plain", "Too Many Requests"), "Too many requests. Please reload in a moment."],
    ["HTML proxy error", (page) => stubRawPresence(page, 502, "text/html", "<h1>502 Bad Gateway</h1>"), "Please reload in a moment."],
    ["network", async (page) => void (await page.route("**/api/v1/presence", (route) => route.abort())), "Cannot reach the server."],
  ];
  for (const [name, stub, detail] of failures) {
    test(`a ${name} failure shows a dictionary message without a list`, async ({ page }) => {
      await stub(page);
      await page.goto("/");
      await expect(page.locator("#online-status")).toHaveText(`Could not load the players online. ${detail}`);
      await expect(page.locator("#online-status")).toHaveClass(/error/);
      await expect(page.locator("#online-list li")).toHaveCount(0);
      await expect(page.locator("#online-count")).toBeEmpty();
    });
  }
});

test.describe("untrusted text and URLs", () => {
  test.use({ locale: "ja-JP", ...japanese });

  const markup = `<img src=x onerror="window.pwned=1">`;
  const quotes = `"'><script>window.pwned=1</script>`;
  const bidi = "‮evil‬";

  test("stored markup, quotes, bidi input and unsafe URLs stay inert", async ({ page }) => {
    const dialogs = await watchExecution(page);
    await page.route("https://i.imgur.com/**", (route) => route.fulfill({ status: 204 }));
    await stubPresence(
      page,
      200,
      observation([
        character({ id: "a", name: markup, guild_name: quotes, login_message: bidi, icon_url: "https://i.imgur.com/abcDE12.gif" }),
        character({ id: "b", name: "b", icon_url: "javascript:window.pwned=1", color: "red;background:url(javascript:window.pwned=1)" }),
        character({ id: "c", name: "c", icon_url: `https://i.imgur.com/abcde.gif" onerror="window.pwned=1` }),
        character({ id: "d", name: "d", icon_url: "https://evil.example/abcde.gif" }),
      ]),
    );
    await page.goto("/");

    const items = page.locator("#online-list li");
    await expect(items).toHaveCount(4);
    await expect(items.nth(0).locator("bdi")).toHaveText([markup, quotes, bidi]);
    await expect(items.nth(0).locator("img")).toHaveAttribute("src", "https://i.imgur.com/abcDE12.gif");
    await expect(page.locator("#online-list img:not([src^=\"/assets/images/\"])")).toHaveCount(1);
    await expect(items.nth(1)).not.toHaveAttribute("style");
    await expect(page.locator("#online-list script")).toHaveCount(0);
    await expectNothingExecuted(page, dialogs);
  });

  test("reflected markup in the URL and error bodies is not rendered", async ({ page }) => {
    const dialogs = await watchExecution(page);
    await stubPresence(page, 500, { error: { code: quotes, message: markup } });
    await page.goto(`/?q=${encodeURIComponent(markup)}#${encodeURIComponent(quotes)}`);
    await expect(page.locator("#online-status")).toHaveText(/しばらくしてから再読み込みしてください。$/);
    await expect(page.locator("body")).not.toContainText("onerror");
    await expectNothingExecuted(page, dialogs);
  });

  test("a login message follows its mark, and none leaves no mark", async ({ page }) => {
    await stubPresence(page, 200, observation([character({ name: "あ" }), character({ name: "い", guild_name: "ぎるど" }), character({ name: "う", login_message: "やあ" })]));
    await page.goto("/");
    await expect(page.locator("#online-list li")).toHaveText(["あ", "い＠ぎるど", "う＠やあ"]);
  });

  test("long unbroken player text does not widen narrow screens", async ({ page }) => {
    await stubPresence(page, 200, observation([character({ name: "W".repeat(200), login_message: "あ".repeat(60) })]));
    await page.setViewportSize({ width: 320, height: 640 });
    await page.goto("/");
    await expect(page.locator("#online-list li")).toHaveCount(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });
});

type Screenshot = components["schemas"]["ScreenshotFeedEntry"];
type Registration = components["schemas"]["RegistrationStatus"];

function screenshot(id: string, title: string, overrides: Partial<Screenshot["capture"]> = {}): Screenshot {
  return {
    id,
    created_at: "2026-12-15T00:00:00Z",
    capture: {
      title,
      members: [{ kind: "character", name: "アリス", color: "#ff0000", icon: "", icon_url: "", aura_effect: 0 }],
      logs: [{ occurred_at: "2026-12-15T00:00:00Z", speaker_kind: "character", name: "アリス", color: "#ff0000", text: "こんにちは" }],
      ...overrides,
    },
  };
}

async function stubNotice(page: Page, registration: Registration | number, shots: Screenshot[] | number): Promise<void> {
  await page.route("**/api/v1/registration", (route) =>
    route.fulfill(typeof registration === "number" ? { status: registration, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } } : { json: registration }),
  );
  await page.route("**/screenshots?*", (route) => {
    if (typeof shots === "number") return route.fulfill({ status: shots, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } });
    const query = new URL(route.request().url()).searchParams;
    const offset = Number(query.get("offset")), limit = Number(query.get("limit"));
    return route.fulfill({ json: { items: shots.slice(offset, offset + limit), total: shots.length, limit, offset } });
  });
}

const enabled: Registration = { registered_count: 12, registration_limit: 999, inactivity_retention: { days: 30, beginner_days: 7 } };

test.describe("entry notice", () => {
  test.use({ locale: "ja-JP", ...japanese });

  test("shows capacity, retention and the latest screenshot, and lists the rest in both languages", async ({ page }) => {
    await stubPresence(page, 200, observation([]));
    await stubNotice(page, enabled, [screenshot("s1", "新しい"), screenshot("s2", "古い")]);
    await page.goto("/");
    await expect(page.locator("#retention")).toHaveText("プレイを休んだ場合、データは通常30日間保存されます。まだ転職したことがなく、レベルが2以下の方は7日間です。");
    await expect(page.locator("#population")).toHaveText("定員 12 / 999人");
    const shots = page.locator("#screenshot-feed > li");
    await expect(shots).toHaveCount(1);
    await expect(shots.first()).toContainText("【新しい】");
    await expect(shots.first().locator(".screenshot-log li")).toContainText("アリス：こんにちは");

    await expect(page.getByRole("heading", { name: "みんなのスクリーンショット（新着順）" })).toBeVisible();
    await page.getByRole("button", { name: "さらに表示" }).click();
    await expect(shots).toHaveCount(2);
    await expect(page.locator("#screenshots-more")).toBeHidden();

    await speakIn(page, "English");
    await expect(page.locator("#retention")).toHaveText("Players are kept for 30 days (7 days for a character at level 2 or below that never changed job).");
    await expect(page.locator("#population")).toHaveText("Capacity 12 / 999");
  });

  test("with deletion disabled no period is shown, and an unlimited count has no limit", async ({ page }) => {
    await stubPresence(page, 200, observation([]));
    await stubNotice(page, { registered_count: 3, registration_limit: null, inactivity_retention: null }, []);
    await page.goto("/");
    await expect(page.locator("#population")).toHaveText("登録者 3人");
    await expect(page.locator("#retention")).toBeHidden();
    await expect(page.locator("#screenshots-status")).toHaveText("スクリーンショットはまだありません。");
    await expect(page.locator("#screenshots-status")).not.toHaveClass(/error/);
    await expect(page.locator("#screenshots-more")).toBeHidden();
  });

  test("failed reads are shown distinctly and keep the online list", async ({ page }) => {
    await stubPresence(page, 200, observation([character({})]));
    await stubNotice(page, 500, 500);
    await page.goto("/");
    await expect(page.locator("#online-list li")).toHaveCount(1);
    await expect(page.locator("#population")).toHaveText("定員を読み込めませんでした。 しばらくしてから再読み込みしてください。");
    await expect(page.locator("#screenshots-status")).toHaveText("スクリーンショットを読み込めませんでした。 しばらくしてから再読み込みしてください。");
    await expect(page.locator("#screenshots-status")).toHaveClass(/error/);
    await expect(page.locator("#retention")).toBeHidden();
    await expect(page.locator("#screenshots-more")).toBeVisible();
  });

  test("player text in a screenshot stays inert", async ({ page }) => {
    const dialogs = await watchExecution(page);
    const markup = `<img src=x onerror="window.pwned=1">`;
    await stubPresence(page, 200, observation([]));
    await stubNotice(page, enabled, [
      screenshot("s1", markup, {
        members: [{ kind: "character", name: markup, color: "red;background:url(javascript:window.pwned=1)", icon: "", icon_url: "javascript:window.pwned=1", aura_effect: 0 }],
        logs: [{ occurred_at: "2026-12-15T00:00:00Z", speaker_kind: "character", name: markup, color: "x", text: markup }],
      }),
    ]);
    await page.goto("/");
    const shot = page.locator("#screenshot-feed > li");
    await expect(shot.locator("bdi")).toHaveText([markup, markup, markup, markup]);
    await expect(shot.locator("img")).toHaveCount(0);
    await expect(shot.locator("[style]")).toHaveCount(0);
    await expectNothingExecuted(page, dialogs);
  });
});

test.describe("entry notice freshness", () => {
  test.use({ locale: "en-US" });

  test("a screenshot taken between pages is listed once and the list still ends", async ({ page }) => {
    await stubPresence(page, 200, observation([]));
    await page.route("**/api/v1/registration", (route) => route.fulfill({ json: enabled }));
    // s2 is taken after the first page, shifting s1 into the second page.
    const pages = [
      { items: [screenshot("s1", "one")], total: 2, limit: 1, offset: 0 },
      { items: [screenshot("s1", "one"), screenshot("s0", "zero")], total: 3, limit: 20, offset: 1 },
    ];
    await page.route("**/screenshots?*", (route) => route.fulfill({ json: pages.shift() }));
    await page.goto("/");
    await expect(page.locator("#screenshot-feed > li")).toHaveCount(1);
    await page.getByRole("button", { name: "Show more" }).click();
    await expect(page.locator("#screenshot-feed > li")).toHaveText([/\[one\]/, /\[zero\]/]);
    await expect(page.locator(".screenshot-log li").first()).toContainText("アリス: こんにちは");
    await expect(page.locator("#screenshots-more")).toBeHidden();
  });

  test("returning to the top page by signing out reads the notice again", async ({ page }) => {
    await stubApi(page, {
      ...signedIn,
      "GET /api/v1/registration": [{ status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "boom" } } }, { status: 200, json: enabled }],
    });
    const pages = [[screenshot("s1", "old")], [screenshot("s2", "new"), screenshot("s1", "old")]];
    await page.route("**/screenshots?*", (route) => {
      const items = pages.length > 1 ? pages.shift()! : pages[0]!;
      return route.fulfill({ json: { items: items.slice(0, 1), total: items.length, limit: 1, offset: 0 } });
    });
    await page.goto("/");
    await expect(page.locator("#population")).toHaveClass(/error/);
    await login(page, "ゆうしゃ", "");
    await logOut(page);
    await expect(page.locator("#population")).toHaveText("Capacity 12 / 999");
    await expect(page.locator("#population")).not.toHaveClass(/error/);
    await expect(page.locator("#screenshot-feed > li")).toHaveText([/\[new\]/]);
  });
});

// 1366×650 is what a small laptop's browser leaves of its screen.
for (const [width, height] of [[360, 800], [768, 1024], [1024, 768], [1366, 650], [1280, 800]] as const) for (const locale of ["ja-JP", "en-US"]) {
  test.describe(`${width}×${height} ${locale}`, () => {
    test.use({ locale, viewport: { width, height }, ...(locale === "ja-JP" && japanese) });
    test("the introduction, the login form and the way to register are in sight at once", async ({ page }) => {
      await stubPresence(page, 200, observation(Array.from({ length: 40 }, (_, i) => character({ id: `c${i}`, name: `p${i}` }))));
      await stubNotice(page, enabled, [screenshot("s1", "one")]);
      await page.goto("/");
      await expect(page.locator("#online-list li")).toHaveCount(40);
      await page.evaluate(() => (document.body.style.fontFamily = '"DejaVu Sans", Verdana')); // a device may have a much wider font than the one here
      for (const part of ["#welcome", "#show-register", "#login-form", "#login-form [type=submit]"]) await expect(page.locator(part)).toBeInViewport({ ratio: 1 });
      await expect(page.locator("#directory small")).toHaveCount(10);
    });
  });
}
