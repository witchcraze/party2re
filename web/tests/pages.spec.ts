// The original's public side-menu pages (party2/_side_menu.cgi).
import { expect, test, type Page } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { contextKey, count, inMenu, markup, play, presence, stubApi, town, speakIn } from "./support";

type Schemas = components["schemas"];
type Answer = unknown | ((url: URL) => unknown);

test.use({ locale: "en-US" });

const at = "2026-12-18T15:00:00Z";
const capture: Schemas["ScreenshotCapture"] = { title: "Plaza", members: [{ kind: "character", name: markup, color: "red", icon: "", icon_url: "", aura_effect: 0 }], logs: [{ occurred_at: at, speaker_kind: "character", name: "a", color: "", text: markup }] };
const board = (entries: object[], total = entries.length, offset = 0) => ({ ranking_type: "x", entries, total, limit: 20, offset, calculated_at: at, is_snapshot: true });
const ranked = (rank: number, name: string, extra = {}) => ({ rank, character_id: `c${rank}`, character_name: name, guild_name: "", color: "#ff0000", icon: "job_1_m", score: 10, ...extra });
const listed = (name: string, extra = {}) => ({
  character_id: "char-9", character_name: name, color: "#ff0000", icon: "job_1_m", gender: "m", guild_name: "", level: 5, job_changes: 2,
  job_id: "job-01", job_name: "戦士", sp: 3, old_job_id: "", old_job_name: "", old_sp: 0, max_hp: 31, max_mp: 32, attack: 33, defense: 34, agility: 35,
  gold: 36, coins: 37, small_medals: 38, weapon_id: "", weapon_name: "", armor_id: "", armor_name: "", item_id: "", item_name: "",
  monster_kills: 41, player_kills: 42, seal_count: 43, release_count: 44, casino_wins: 45, ...extra,
});
const round = { round: 7, status: "active", start_time: at, end_time: at, created_at: at, updated_at: at };
const failure = (status: number) => ({ status });

/** Answers the public reads by path; an unlisted one fails, and the queries asked are returned. */
async function serve(page: Page, answers: Record<string, Answer>): Promise<string[]> {
  const asked: string[] = [];
  await page.route(
    (url) => /^\/(news|contest|guilds|challenges|rankings|legends|characters)(\/|$)/.test(url.pathname),
    (route) => {
      const url = new URL(route.request().url());
      asked.push(url.pathname + url.search);
      const answer = answers[url.pathname];
      const json = typeof answer === "function" ? (answer as (url: URL) => unknown)(url) : answer;
      const status = (json as { status?: unknown } | undefined)?.status;
      return typeof status === "number" ? route.fulfill({ status, json: { error: markup } }) : route.fulfill({ status: json === undefined ? 599 : 200, json: json === undefined ? {} : json });
    },
  );
  return asked;
}

async function openPage(page: Page, name: string): Promise<void> {
  await page.getByRole("navigation", { name: "Public pages" }).getByRole("link", { name, exact: true }).click();
  await expect(page.getByRole("heading", { level: 2, name, exact: true })).toBeVisible();
}

const challengeTiers = [{ id: "0", name: "First" }, { id: "1", name: "Second" }];
const record = {
  tier_id: "1",
  highest_round: 12,
  party_name: markup,
  party_color: "#00ff00",
  cleared_at: at,
  members: [{ character_id: "c", character_name: markup, icon: "", job_id: "job-01", job_name: "戦士", old_job_id: "job-99", old_job_name: "旧職", hp: 1, mp: 2, attack: 3, defense: 4, agility: 5 }],
};

// Each page with player text, what must be visible, and its empty answer.
const pages: { menu: string; tab?: string; answers: Record<string, Answer>; shows: string[]; empty: Record<string, Answer>; none: string }[] = [
  {
    menu: "News",
    answers: { "/news": { items: [{ id: "1", category: "c", title: markup, content: "first\nsecond", published_at: at }], total: 1, limit: 20, offset: 0 } },
    shows: [markup, "first\nsecond"],
    empty: { "/news": { items: [], total: 0, limit: 20, offset: 0 } },
    none: "None yet.",
  },
  {
    menu: "Photo contest",
    answers: { "/contest/venue": { active_round: round, preparing_round: null, active_entries: [{ id: "e", title: markup, capture }], entry_count: 5, min_entries: 5, is_postponed: false } },
    shows: ["Photo contest no. 7", `Entry no. 1: ${markup}`],
    empty: { "/contest/venue": { active_round: round, preparing_round: null, active_entries: null, entry_count: 2, min_entries: 5, is_postponed: true } },
    none: "Postponed until there are enough entries",
  },
  {
    menu: "Photo contest",
    tab: "Last contest",
    answers: {
      "/contest/past": {
        round,
        entries: [{ id: "e", round: 7, photo_id: "p", title: markup, capture, character_id: "c", character_name: "Aki", guild_name: "Knights", votes: 9, ranking: 1, comments: [markup], created_at: at, updated_at: at }],
      },
    },
    shows: ["Results of contest no. 7", `No. 1, 9 votes: ${markup} by Aki＠Knights`],
    empty: { "/contest/past": { round: null, entries: null } },
    none: "None yet.",
  },
  {
    menu: "Photo contest",
    tab: "Hall of fame",
    answers: { "/contest/legends": { items: [{ round: 6, entry_id: "e", title: markup, capture, character_id: "c", character_name: "Aki", guild_name: "", votes: 8, settled_at: at }], total: 1, limit: 20, offset: 0 } },
    shows: [`Contest no. 6: ${markup}, 8 votes, by Aki`],
    empty: { "/contest/legends": { items: [], total: 0, limit: 20, offset: 0 } },
    none: "None yet.",
  },
  {
    menu: "Player list",
    answers: { "/rankings/player-list": board([listed(markup, { guild_name: markup })]) },
    shows: [markup, "戦士(3)"],
    empty: { "/rankings/player-list": { ...board([]), is_snapshot: false } },
    none: "None yet.",
  },
  {
    menu: "Guild power",
    answers: { "/guilds": { generated_at: at, guilds: [{ name: markup, mark: "", color: "#00ff00", message: "Join us", points: 120, members: [{ name: "Aki", title: "Master" }, { name: "Ben", title: markup }] }] } },
    shows: [`No. 1 ${markup}`, "2 members, 120 points Join us", `Aki＠Master, Ben＠${markup}`],
    empty: { "/guilds": { generated_at: null, guilds: [] } },
    none: "None yet.",
  },
  {
    menu: "World records",
    answers: { "/challenges/tiers": challengeTiers, "/challenges/hall-of-fame": [record] },
    shows: ["【First】", `【Second】${markup} Lv.12`, "戦士 / 旧職"],
    empty: { "/challenges/tiers": challengeTiers, "/challenges/hall-of-fame": null },
    none: "None yet.",
  },
  {
    menu: "Rankings",
    tab: "Demon kings",
    answers: { "/rankings/kill_p": board([]), "/rankings/mao_c": board([ranked(1, markup, { guild_name: "Knights", message: markup })]) },
    shows: [`${markup}＠Knights`],
    empty: { "/rankings/kill_p": board([]), "/rankings/mao_c": board([]) },
    none: "None yet.",
  },
  {
    menu: "Legendary players",
    answers: { "/legends/comp_job": { category: "comp_job", title: "", description: "", total: 1, entries: [{ id: 1, category: "comp_job", character_id: "c", character_name: markup, color: "#00ff00", inducted_at: at, message: "hi" }] } },
    shows: [markup, "hi"],
    empty: { "/legends/comp_job": { category: "comp_job", title: "", description: "", total: 0, entries: null } },
    none: "None yet.",
  },
  {
    menu: "Job ranking",
    answers: { "/rankings/job-popularity": board([{ rank: 1, job_id: "job-99", job_name: "謎の職", icons: ["job_1_m", "job_1_f"], total_count: 3, male_count: 2, female_count: 1, percentage: 100 }]) },
    shows: ["謎の職", "67% male / 33% female"],
    empty: { "/rankings/job-popularity": { ...board([]), limit: 0 } },
    none: "None yet.",
  },
  {
    menu: "Weekly ranking",
    answers: { "/rankings/weekly-job-change": board([ranked(1, markup)]) },
    shows: [markup],
    empty: { "/rankings/weekly-job-change": board([]) },
    none: "None yet.",
  },
];

for (const { menu, tab, answers, shows, empty, none } of pages) {
  const name = tab ? `${menu} (${tab})` : menu;
  const visit = async (page: Page) => {
    await stubApi(page, { "GET /api/v1/presence": presence(0) });
    await page.goto("/");
    await openPage(page, menu);
    if (!tab) return;
    const link = page.getByRole("navigation", { name: menu }).getByRole("link", { name: tab, exact: true });
    await link.click();
    await expect(link).toHaveAttribute("aria-current", "page"); // the first tab's outcome is gone
  };

  test(`${name}: shows its entries with player text as text`, async ({ page }) => {
    await serve(page, { "/contest/venue": pages[1]!.empty["/contest/venue"], ...answers });
    await visit(page);
    for (const text of shows) await expect(page.locator("#page-content")).toContainText(text, { useInnerText: false });
    await expect(page.locator("#page-content img:not([src^=\"/assets/images/\"]), #page-content script")).toHaveCount(0);
    expect(await page.evaluate(() => (window as { pwned?: unknown }).pwned)).toBeUndefined();
    await expect(page.locator("#page-status")).toBeEmpty();
    await expect(page.locator("#page-next")).toBeHidden();
  });

  test(`${name}: an empty page says so and a failed read can be retried`, async ({ page }) => {
    let broken = true;
    const flaky = Object.fromEntries(Object.entries(empty).map(([path, body]) => [path, () => (broken ? failure(500) : body)]));
    await serve(page, { "/contest/venue": pages[1]!.empty["/contest/venue"], ...flaky });
    await visit(page);
    await expect(page.locator("#page-status")).toHaveText("Could not load the page. Please reload in a moment.");
    await expect(page.locator("#page-content")).toBeEmpty();
    broken = false;
    await page.locator("#page-retry").click();
    await expect(page.locator("#page-content")).toContainText(none);
    await expect(page.locator("#page-status")).not.toHaveClass(/error/);
    await expect(page.locator("#page-retry")).toBeHidden();
  });
}

test("the image credits show how, by whom and under which terms every image was made", async ({ page }) => {
  await stubApi(page, { "GET /api/v1/presence": presence(0) });
  const terms = `First term.\n\n${markup}`;
  const unit = {
    id: "u", methods: ["ai", "adapt"], tools: ["editor"], models: ["model 1"], creator: markup, date: "2026-12-18", license: "CC0-1.0",
    credits: [], sources: [{ ref: "pen", terms: "CC-BY-4.0" }], record: "https://example.org/record", images: ["bg_farm"],
  } satisfies Schemas["AssetCredit"];
  const packs = [
    { id: "a", name: "Lantern", version: "1.0", units: [unit, { ...unit, id: "v", license: "LicenseRef-A", license_text: terms, credits: ["Thanks to B"], record: "https://example.org:99999/", images: ["mon_190", "chr_012"] }] },
    { id: "b", name: "Replaced", version: "2.0", units: [] },
  ] satisfies Schemas["AssetPack"][];
  await page.route("**/api/v1/asset-packs", (route) => route.fulfill({ json: { packs } }));
  const asked: string[] = [];
  await page.route("**/assets/images/*", (route) => {
    asked.push(new URL(route.request().url()).pathname);
    return route.fulfill({ contentType: "image/svg+xml", body: '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"/>' });
  });
  await page.goto("/");
  await openPage(page, "Image credits");
  const content = page.locator("#page-content");
  await expect(content.getByRole("heading")).toHaveText(["Lantern 1.0"]);
  const [first, second] = [content.locator(".credit").nth(0), content.locator(".credit").nth(1)];
  for (const text of ["AI generation + adapting existing material / model 1, editor", `${markup} (2026-12-18)`, "CC0-1.0", "pen (CC-BY-4.0)"]) await expect(first).toContainText(text);
  await expect(first.getByText("Full license text")).toHaveCount(0);
  await expect(first.getByRole("link")).toHaveAttribute("href", "https://example.org/record");
  await expect(second).toContainText("Thanks to B");
  await expect(second).toContainText("https://example.org:99999/"); // no address a browser can open
  await expect(second.getByRole("link")).toHaveCount(0);
  await second.getByText("Full license text").click();
  await expect(second.locator("details p")).toHaveText(terms, { useInnerText: true });
  await expect(content.locator("img")).toHaveCount(0); // no image is asked for before its list is opened
  expect(asked).not.toContain("/assets/images/mon_190"); // read only once they are opened
  asked.length = 0;
  await second.getByText("Images in use (2)").click();
  await expect(second.locator("li")).toHaveText(["mon_190", "chr_012"]);
  await expect.poll(() => asked.sort()).toEqual(["/assets/images/chr_012", "/assets/images/mon_190"]);
  expect(await page.evaluate(() => (window as { pwned?: unknown }).pwned)).toBeUndefined();
});

test("pages through a paged route and back", async ({ page }) => {
  await stubApi(page, { "GET /api/v1/presence": presence(0) });
  const asked = await serve(page, {
    "/news": (url: URL) => {
      const offset = Number(url.searchParams.get("offset"));
      return { items: [{ id: `${offset}`, category: "c", title: `Story ${offset}`, content: `Story ${offset}`, published_at: at }], total: 41, limit: 20, offset };
    },
  });
  await page.goto("/#news");
  const content = page.locator("#page-content li");
  await expect(content).toContainText("Story 0");
  await expect(content.locator("p")).toHaveCount(0); // news whose text repeats its title is printed once
  await expect(page.getByRole("button", { name: "Previous page" })).toBeHidden();
  await page.getByRole("button", { name: "Next page" }).click();
  await expect(content).toContainText("Story 20");
  await page.getByRole("button", { name: "Next page" }).click();
  await expect(content).toContainText("Story 40");
  await expect(page.getByRole("button", { name: "Next page" })).toBeHidden();
  await page.getByRole("button", { name: "Previous page" }).click();
  await expect(content).toContainText("Story 20");
  expect(asked).toEqual([0, 20, 40, 20].map((offset) => `/news?limit=20&offset=${offset}`));
});

test("the player list shows every column, pages by 50 and links each name to its trajectory", async ({ page }) => {
  await stubApi(page, { "GET /api/v1/presence": presence(0) });
  const gear = { weapon_name: "銅の剣", armor_name: "布の服", item_name: "薬草", old_job_id: "job-99", old_job_name: "旧職", old_sp: 6, last_saved_at: at };
  const asked = await serve(page, {
    "/rankings/player-list": (url: URL) => {
      const offset = Number(url.searchParams.get("offset"));
      return { ...board([listed(offset ? "Ben" : "Aki", { guild_name: "Knights", ...gear })], 51, offset), limit: 50 };
    },
    "/characters/char-9/trajectory": { name: "Ben", completion_rates: { weapon: 0, armor: 0, item: 0, alchemy: 0 }, memories: [] },
  });
  await page.goto("/#players");
  const cells = page.locator("#page-content tr").nth(1).locator("td");
  const saved = await page.evaluate((time) => new Date(time).toLocaleString("en"), at);
  const numbers = (from: number, to: number) => Array.from({ length: to - from + 1 }, (_, i) => `${from + i}`);
  await expect(cells).toHaveText(["Aki", "Male", "Knights", "5", "2", "戦士(3)", "旧職(6)", ...numbers(31, 38), "銅の剣", "布の服", "薬草", ...numbers(41, 45), saved]);
  await expect(page.locator("#page-content th")).toHaveCount(await cells.count());
  await expect(page.locator("#page-content")).toContainText(`Updated ${saved}`);
  await page.getByRole("button", { name: "Next page" }).click();
  await expect(cells.first()).toHaveText("Ben");
  await page.getByRole("button", { name: "Previous page" }).click();
  await expect(cells.first()).toHaveText("Aki");
  expect(asked).toEqual([0, 50, 0].map((offset) => `/rankings/player-list?limit=50&offset=${offset}`));
  await page.getByRole("link", { name: "Aki" }).click();
  await expect(page.getByRole("heading", { level: 2, name: "Trajectory" })).toBeVisible();
});

test("the player list's headings sort the whole list, also by keyboard, and its page size keeps the sort", async ({ page }) => {
  await stubApi(page, { "GET /api/v1/presence": presence(0) });
  const asked = await serve(page, {
    "/rankings/player-list": ({ searchParams: q }: URL) => ({
      ...board([listed(`${q.get("sort")} ${q.get("order")} ${q.get("offset")}`)], 101, Number(q.get("offset"))),
      limit: Number(q.get("limit")),
    }),
  });
  await page.goto("/#players");
  const first = page.locator("#page-content td").first();
  const sorted = page.locator("#page-content th[aria-sort]");
  const heading = (name: string) => page.getByRole("columnheader", { name, exact: true });
  await expect(heading("Job changes")).toHaveAttribute("aria-sort", "descending");
  await heading("Gold").getByRole("link").click();
  await expect(first).toHaveText("gold asc 0");
  await expect(heading("Gold")).toHaveAttribute("aria-sort", "ascending");
  await expect(heading("Gold").getByRole("link")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(first).toHaveText("gold desc 0");
  await expect(heading("Gold")).toHaveAttribute("aria-sort", "descending");
  await expect(sorted).toHaveCount(1);
  await page.getByRole("button", { name: "Next page" }).click();
  await expect(first).toHaveText("gold desc 50");
  await page.getByLabel("Rows per page").selectOption("30");
  await expect(first).toHaveText("gold desc 0");
  await expect(page.getByLabel("Rows per page")).toHaveValue("30");
  await page.goBack();
  await expect(page.getByLabel("Rows per page")).toHaveValue("50");
  expect(asked).toEqual([
    "limit=50&offset=0",
    "limit=50&offset=0&sort=gold&order=asc",
    "limit=50&offset=0&sort=gold&order=desc",
    "limit=50&offset=50&sort=gold&order=desc",
    "limit=30&offset=0&sort=gold&order=desc",
    "limit=50&offset=0&sort=gold&order=desc",
  ].map((query) => `/rankings/player-list?${query}`));
});

test("the online list opens a character's trajectory, and Back returns to a freshly read top page", async ({ page }) => {
  const online = { id: "char-9", name: "アリス", color: "#ffffff", guild_id: "", guild_name: "", icon: "", icon_url: "", aura_effect: 0, login_message: "" };
  const calls = await stubApi(page, { "GET /api/v1/presence": { status: 200, json: { observed_at: at, online_count: 1, login_limit: 999, characters: [online] } } });
  await serve(page, {
    "/characters/char-9/trajectory": {
      name: "アリス",
      completion_rates: { weapon: 12, armor: 0, item: 100, alchemy: 3 },
      memories: [{ kind: "birth", content: markup, name: "アリス", guild_name: "Knights", color: "#ff0000", level: 4, job_id: "job-99", job_name: "謎の職", gender: "f", sp: 6, created_at: at }],
    },
  });
  await page.goto("/");
  await page.getByRole("link", { name: "アリス" }).click();
  const content = page.locator("#page-content");
  await expect(content).toContainText("Weapons");
  await expect(content).toContainText("12%");
  await expect(content.locator("li")).toContainText(`アリス＠Knights: Lv4 謎の職(6) ${markup}`);
  await expect(content.locator("img")).toHaveCount(0);
  await page.goBack();
  await expect(page.locator("#login-form")).toBeVisible();
  await expect(page.locator("#page")).toBeHidden();
  expect(count(calls, "GET /api/v1/presence")).toBe(2);
});

test("a trajectory links the character's profile, monster book, cards and referral address", async ({ page }) => {
  await stubApi(page, { "GET /api/v1/presence": presence(0) });
  const monster = {
    character_id: "char-9", monster_id: "monster-007", monster_name: markup, habitat: "平原", defeated_count: 1, first_defeated_at: at, last_defeated_at: at,
    icon: "", strong: 900, hp: 10, mp: 20, attack: 30, defense: 40, agility: 50, exp_reward: 60, gold_reward: 70,
  } satisfies Schemas["CollectionMonsterBookEntry"];
  await serve(page, {
    "/characters/char-9/trajectory": { name: markup, completion_rates: { weapon: 0, armor: 0, item: 0, alchemy: 0 }, memories: [] },
    "/characters/char-9/profile": {
      character: { name: markup },
      profile: { avatar_url: "", aura_effect: 0, fields: [{ key: "hobby", label: "趣味", value: `${markup} https://example.com/a` }, { key: "age", label: "年齢", value: "" }] },
    } satisfies Schemas["CharacterProfileView"],
    "/characters/char-9/monster-book": { name: markup, entries: [monster], progress: { discovered_count: 1, total_catalog_count: 4, completion_percentage: 25, is_completed: false } },
  });
  await page.goto("/?referrer=char-2#player/char-9");
  const content = page.locator("#page-content");
  const origin = new URL(page.url()).origin;
  await expect(page.getByLabel("Referral link")).toHaveValue(`${origin}/?referrer=char-9`);
  for (const [name, path] of [["Character card", "characters"], ["Home card", "homes"]] as const) {
    const link = content.getByRole("link", { name });
    await expect(link).toHaveAttribute("href", `${origin}/share/${path}/char-9`);
    await expect(link).toHaveAttribute("target", "_blank");
  }

  await content.getByRole("link", { name: "Profile" }).click();
  await expect(page.getByRole("heading", { level: 2, name: "Profile" })).toBeVisible();
  await expect(content.locator("dt")).toHaveText(["Hobbies"]);
  await expect(content.locator("dd")).toHaveText([`${markup} https://example.com/a`]);
  await content.locator("dd a").click();
  await expect(content.locator("dialog")).toBeVisible();
  await content.getByRole("button", { name: "Cancel" }).click();
  await content.getByRole("link", { name: "Trajectory" }).click();

  await content.getByRole("link", { name: "Monster Book" }).click();
  await expect(content.locator("caption")).toHaveText("(25% complete)");
  await expect(content.locator("td").nth(1)).toHaveText(markup);
  await expect(content.locator("img")).toHaveCount(0);
  await content.getByRole("link", { name: "Trajectory" }).click();
  await expect(page.getByRole("heading", { level: 2, name: "Trajectory" })).toBeVisible();
});

test("the public monster book sorts every entry by any column, also by keyboard, and pages by 30/50/100", async ({ page }) => {
  await stubApi(page, { "GET /api/v1/presence": presence(0) });
  const entries: Schemas["CollectionMonsterBookEntry"][] = Array.from({ length: 55 }, (_, i) => {
    const n = 55 - i;
    return {
      character_id: "char-9",
      monster_id: `monster-${String(n).padStart(3, "0")}`,
      monster_name: `Mob ${String(56 - n).padStart(2, "0")}`,
      habitat: "Plains",
      defeated_count: 1,
      first_defeated_at: at,
      last_defeated_at: at,
      icon: "",
      strong: n === 55 ? 9999 : n === 54 ? 1 : 100 + n,
      hp: 10,
      mp: 20,
      attack: 30,
      defense: 40,
      agility: 50,
      exp_reward: 60,
      gold_reward: 70,
    };
  });
  const asked = await serve(page, {
    "/characters/char-9/monster-book": {
      name: "アリス",
      entries,
      progress: { discovered_count: 55, total_catalog_count: 100, completion_percentage: 55, is_completed: false },
    },
  });

  await page.goto("/#monster-book/char-9");
  const content = page.locator("#page-content");
  const bodyRows = content.locator("tbody tr");
  const firstRow = () => bodyRows.first().locator("td");
  const heading = (name: string) => content.getByRole("columnheader", { name, exact: true });
  const sizeSelect = content.getByLabel("Rows per page");
  const prev = content.getByRole("button", { name: "Previous page" });
  const next = content.getByRole("button", { name: "Next page" });

  await expect(heading("No.")).toHaveAttribute("aria-sort", "ascending");
  await expect(sizeSelect).toHaveValue("50");
  await expect(bodyRows).toHaveCount(50);
  await expect(firstRow().first()).toHaveText("1");
  await expect(prev).toBeHidden();
  await expect(next).toBeVisible();

  await next.click();
  await expect(bodyRows).toHaveCount(5);
  await expect(firstRow().first()).toHaveText("51");

  await heading("Strength").getByRole("button").click();
  await expect(heading("Strength")).toHaveAttribute("aria-sort", "ascending");
  await expect(bodyRows).toHaveCount(50);
  await expect(firstRow().first()).toHaveText("54");
  await expect(heading("Strength").getByRole("button")).toBeFocused();

  await page.keyboard.press("Enter");
  await expect(heading("Strength")).toHaveAttribute("aria-sort", "descending");
  await expect(firstRow().first()).toHaveText("55");

  await next.click();
  await expect(bodyRows).toHaveCount(5);
  await sizeSelect.selectOption("30");
  await expect(heading("Strength")).toHaveAttribute("aria-sort", "descending");
  await expect(bodyRows).toHaveCount(30);
  await expect(firstRow().first()).toHaveText("55");

  // Switching language keeps the active sort and page size without refetching.
  await speakIn(page, "日本語");
  await expect(heading("強さ")).toHaveAttribute("aria-sort", "descending");
  await expect(content.getByLabel("1ページの表示数")).toHaveValue("30");
  await expect(bodyRows).toHaveCount(30);
  await expect(firstRow().first()).toHaveText("55");
  await speakIn(page, "English");
  await expect(heading("Strength")).toHaveAttribute("aria-sort", "descending");

  await sizeSelect.selectOption("100");
  await expect(bodyRows).toHaveCount(55);
  await expect(prev).toBeHidden();
  await expect(next).toBeHidden();
  expect(asked).toEqual(["/characters/char-9/monster-book"]);
});

test("a page opens during play and returns to the same play without a new entry", async ({ page }) => {
  const calls = await play(page, town(), { [contextKey]: { status: 200, json: town() } });
  await serve(page, { "/guilds": { generated_at: null, guilds: [] } });
  const before = calls.length;
  await page.locator("#menu-toggle").click();
  await expect(page.locator("#menu a").last()).toBeVisible();
  await expect(page.locator("#menu small:visible")).toHaveCount(0); // only the top page introduces the pages
  await page.locator("#menu-toggle").click();
  await inMenu(page, () => openPage(page, "Guild power"));
  await expect(page.locator("#playing")).toBeHidden();
  await page.getByRole("link", { name: "Back to play" }).click();
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  expect(calls.length).toBe(before);
});

test("a slow answer for a left page changes nothing", async ({ page }) => {
  await stubApi(page, { "GET /api/v1/presence": presence(0) });
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await serve(page, { "/guilds": { generated_at: null, guilds: [] } });
  await page.route("**/news?*", async (route) => {
    await held;
    await route.fulfill({ status: 200, json: { items: [{ id: "1", category: "", title: "late", content: "late", published_at: at }], total: 1, limit: 20, offset: 0 } });
  });
  await page.goto("/#news");
  await openPage(page, "Guild power");
  await expect(page.locator("#page-content")).toContainText("None yet.");
  const late = page.waitForResponse("**/news?*");
  release();
  await (await late).finished();
  await expect(page.locator("#page-content")).not.toContainText("late");
});

test("every public page says where one is and reaches the others in one press", async ({ page }) => {
  await stubApi(page, { "GET /api/v1/presence": presence(0) });
  await serve(page, {});
  await page.goto("/");
  await expect(page).toHaveTitle("Party2");
  const links = page.getByRole("navigation", { name: "Public pages" }).getByRole("link");
  await page.getByRole("link", { name: "Weekly ranking" }).scrollIntoViewIfNeeded();
  const names = await links.allTextContents();
  for (const name of names.slice(1)) {
    await openPage(page, name);
    await expect(page).toHaveTitle(`${name} - Party2`);
    await expect(page.locator("#menu [aria-current]")).toHaveText(name);
    await expect(links).toHaveCount(11);
    for (const link of await links.all()) await expect(link).toBeInViewport({ ratio: 1 });
  }
  await page.getByRole("link", { name: "Top page" }).click();
  await expect(page.locator("#login-form")).toBeVisible();
});

test("the player list keeps each name in sight while its values move", async ({ page }) => {
  await stubApi(page, { "GET /api/v1/presence": presence(0) });
  await serve(page, { "/rankings/player-list": board([listed("Aki")]) });
  await page.goto("/#players");
  const name = page.getByRole("link", { name: "Aki" });
  await page.locator(".wide").evaluate((node) => (node.scrollLeft = 300));
  await expect(name).toBeInViewport({ ratio: 1 });
});

for (const width of [320, 360, 412, 768]) test(`rankings are read without moving them sideways, ${width} wide`, async ({ page }) => {
  await page.setViewportSize({ width, height: 640 });
  await stubApi(page, { "GET /api/v1/presence": presence(0) });
  const long = { guild_name: "W".repeat(16), message: "W".repeat(60), score: 123456789 };
  const rows = [ranked(100, "W".repeat(8), long)];
  await serve(page, {
    "/rankings/kill_p": board(rows),
    "/rankings/weekly-job-change": board(rows),
    "/rankings/job-popularity": board([{ rank: 1, job_id: "", job_name: "魔物使い", icons: ["job_12_m", "job_12_f"], total_count: 123456, male_count: 1, female_count: 1, percentage: 1 }]),
    "/legends/comp_job": { category: "comp_job", title: "", description: "", total: 1, entries: [{ id: 1, category: "comp_job", inducted_at: at, ...rows[0] }] },
    "/challenges/tiers": challengeTiers,
    "/challenges/hall-of-fame": [{ ...record, members: record.members.map((m) => ({ ...m, character_name: "W".repeat(8), hp: 999, mp: 999, attack: 999, defense: 999, agility: 999 })) }],
  });
  for (const name of ["rankings", "weekly", "jobs", "legends", "challenge"]) {
    await page.goto(`/#${name}`);
    await expect(page.locator("#page-content tbody tr")).toHaveCount(1);
    const over = () => page.evaluate(() => [document.documentElement, ...document.querySelectorAll(".scroll")].filter((node) => node.scrollWidth > node.clientWidth).length);
    expect(await over(), name).toBe(0);
    // A device may have a much wider font than the one here.
    await page.evaluate(() => (document.body.style.fontFamily = '"DejaVu Sans", Verdana'));
    expect(await over(), `${name} in a wide font`).toBe(0);
  }
});
