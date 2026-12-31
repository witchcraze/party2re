import { expect, test, type Page } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { actionKey, back, contextKey, markup, offer, plaza, play, questList, town, type Context, type Handlers, speakIn } from "./support";

test.describe("Home records", () => {
  type Schemas = components["schemas"];
  const visited = { target_kind: "home", target_id: "char-2" };
  const record = (location_id: string, data: unknown, subject?: typeof visited) =>
    town({ scene: { location_id, kind: subject ? "subject" : "facility", subject, title: location_id, data } as never, available_actions: [back] });
  const progress = (completion_percentage: number) => ({ discovered_count: 1, total_catalog_count: 3, completion_percentage, is_completed: false });
  const item = (item_name: string, stats: object = {}) => ({ character_id: "char-2", item_id: item_name, item_name, category: "weapon", discovered_at: "2026-12-16T12:00:00Z", ...stats });
  const monster = (monster_id: string, monster_name: string) => ({
    character_id: "char-2", monster_id, monster_name, habitat: "封印戦", defeated_count: 4, first_defeated_at: "2026-12-16T12:00:00Z", last_defeated_at: "2026-12-18T12:00:00Z",
    icon: "mon_999", strong: 900, hp: 10, mp: 20, attack: 30, defense: 40, agility: 50, exp_reward: 60, gold_reward: 70,
  });
  const home = { parent: "home", owner_name: markup, owner_id: "char-2" } as const;
  const profile: Schemas["HomeProfileSceneData"] = { ...home, fields: [{ key: "hobby", label: "趣味", value: markup }, { key: "age", label: "年齢", value: "" }, { key: "later", label: "あたらしい項目", value: "x" }] };
  const collection: Schemas["HomeCollectionSceneData"] = {
    ...home,
    weapons: { entries: [item("こんぼう", { power: 4, weight: 2, price: 30 }), item("むかしの剣")], progress: progress(66.67) },
    armors: { entries: [], progress: progress(0) },
    items: { entries: [item("やくそう", { price: 8 })], progress: progress(33.3) },
  };
  const book: Schemas["HomeMonsterBookSceneData"] = { ...home, entries: [monster("monster-110", "あと"), monster("monster-007", "さき"), monster("ordinary-08-monster-143", "べつ"), monster("monster-1009_EX", "えっくす")], progress: progress(1.11) };
  const job = (job_id: string, job_name: string, status: "unlearned" | "learning" | "mastered", current_sp: number) => ({ job_id, job_name, icon: status === "unlearned" ? "chr_098" : "job_1_m", status, current_sp, master_sp: 100 });
  const jobs: Schemas["HomeJobMasterSceneData"] = {
    parent: "home",
    owner_name: markup,
    mastery: { character_id: "char-2", mastery_percentage: 17, mastered_count: 1, learning_count: 1, unlearned_count: 1, all_jobs_mastered: false, jobs: [job("job-01", "戦士", "mastered", 120), job("job-06", "魔法使い", "learning", 30), job("job-99", "あたらしい職", "unlearned", 0)] },
  };
  const clears: Schemas["HomeAdventureRecordSceneData"] = { ...home, stages: [{ stage_id: "stage-01", stage_name: "平原", clear_count: 3 }, { stage_id: "stage-26", stage_name: "四季のダンジョン", season: "spring", seasonal_sub_id: 1, clear_count: 2 }], total_clears: 5 };

  const rows = (page: Page, nth = 0) => page.locator("#scene-details table").nth(nth).locator("tr").evaluateAll((lines) => lines.map((line) => [...line.children].map((cell) => cell.textContent)));
  const inert = async (page: Page) => {
    await expect(page.locator("#scene-details img:not([src^=\"/assets/images/\"])")).toHaveCount(0);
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

    test("profile http(s) URLs link after confirmation without opener or referrer; other schemes, userinfo and markup stay text", async ({ page }) => {
      const linkedProfile: Schemas["HomeProfileSceneData"] = {
        ...home,
        fields: [
          { key: "site", label: "お気に入りのサイト", value: "See https://example.com/path?a=1&b=2#top here" },
          { key: "hobby", label: "趣味", value: "http://one.example/a and https://two.example/@alice" },
          { key: "message", label: "何か一言", value: `${markup}https://example.com/safe<b>tail</b> <a href="https://example.com/in-attr">click</a>` },
          { key: "dream", label: "夢/目標", value: "javascript:alert(1) data:text/html,<script>window.pwned=1</script> ftp://example.com/file https:// https://trusted.example@evil.example/login https://example.com:99999/bad https://example.com/ok" },
        ],
      };
      const referers: (string | undefined)[] = [];
      await page.context().route("https://example.com/**", (route) => {
        referers.push(route.request().headers()["referer"]);
        return route.fulfill({ status: 200, contentType: "text/html", body: "<!doctype html><title>External</title><p>ok</p>" });
      });

      await play(page, record("home_profile", linkedProfile, visited));
      await inert(page);
      await expect(page.locator("#scene-details dd")).toHaveText([
        "See https://example.com/path?a=1&b=2#top here",
        "http://one.example/a and https://two.example/@alice",
        `${markup}https://example.com/safe<b>tail</b> <a href="https://example.com/in-attr">click</a>`,
        "javascript:alert(1) data:text/html,<script>window.pwned=1</script> ftp://example.com/file https:// https://trusted.example@evil.example/login https://example.com:99999/bad https://example.com/ok",
      ]);

      const links = page.locator("#scene-details dd a");
      await expect(links).toHaveCount(6);
      await expect(links).toHaveText([
        "https://example.com/path?a=1&b=2#top",
        "http://one.example/a",
        "https://two.example/@alice",
        "https://example.com/safe",
        "https://example.com/in-attr",
        "https://example.com/ok",
      ]);
      for (let i = 0; i < 6; i++) {
        await expect(links.nth(i)).toHaveAttribute("target", "_blank");
        await expect(links.nth(i)).toHaveAttribute("rel", "noopener noreferrer");
        await expect(links.nth(i)).toHaveAttribute("referrerpolicy", "no-referrer");
      }

      // Clicking a link opens confirmation first rather than navigating immediately.
      const popups: Page[] = [];
      page.on("popup", (p) => popups.push(p));
      await links.first().click();
      const dialog = page.locator("#scene-details dialog");
      await expect(dialog).toBeVisible();
      await expect(dialog).toHaveAttribute("aria-labelledby", "profile-link-warning");
      await expect(dialog).toHaveAttribute("aria-describedby", "profile-link-destination");
      await expect(dialog).toContainText("https://example.com/path?a=1&b=2#top");
      expect(popups).toHaveLength(0);

      // Escape closes the dialog without opening a tab.
      await page.keyboard.press("Escape");
      await expect(dialog).toBeHidden();
      expect(popups).toHaveLength(0);

      // Middle-clicking a link also opens confirmation without opening a tab.
      await links.first().click({ button: "middle" });
      await expect(dialog).toBeVisible();
      await expect(dialog).toContainText("https://example.com/path?a=1&b=2#top");
      expect(popups).toHaveLength(0);
      await dialog.getByRole("button", { name: "Cancel" }).click();
      await expect(dialog).toBeHidden();

      // Selecting another link updates the dialog destination and Cancel closes it.
      await links.nth(2).click();
      await expect(dialog).toBeVisible();
      await expect(dialog).toContainText("https://two.example/@alice");
      await expect(dialog.getByRole("link", { name: "Open in new tab" })).toHaveAttribute("href", "https://two.example/@alice");
      await dialog.getByRole("button", { name: "Cancel" }).click();
      await expect(dialog).toBeHidden();
      expect(popups).toHaveLength(0);

      // Confirming opens the full destination in a new tab without opener or referrer.
      await links.first().click();
      await expect(dialog).toBeVisible();
      const popupPromise = page.waitForEvent("popup");
      await dialog.getByRole("link", { name: "Open in new tab" }).click();
      const popup = await popupPromise;
      await popup.waitForLoadState("domcontentloaded");
      expect(popup.url()).toBe("https://example.com/path?a=1&b=2#top");
      expect(await popup.evaluate(() => window.opener)).toBeNull();
      expect(await popup.evaluate(() => document.referrer)).toBe("");
      expect(referers).toEqual([undefined]);
      await expect(dialog).toBeHidden();
      await popup.close();
    });

    test("profile URLs trim trailing sentence punctuation while keeping dots inside hostnames and paths", async ({ page }) => {
      const punctuatedProfile: Schemas["HomeProfileSceneData"] = {
        ...home,
        fields: [
          { key: "site", label: "お気に入りのサイト", value: "See https://example.com." },
          { key: "hobby", label: "趣味", value: "Visit https://sub.example.com/a.html; or https://example.com/q?a=1: is it https://example.com? Wait https://example.com..." },
          { key: "message", label: "何か一言", value: "Broken https://... stays text" },
        ],
      };

      await play(page, record("home_profile", punctuatedProfile, visited));
      await inert(page);
      await expect(page.locator("#scene-details dd")).toHaveText([
        "See https://example.com.",
        "Visit https://sub.example.com/a.html; or https://example.com/q?a=1: is it https://example.com? Wait https://example.com...",
        "Broken https://... stays text",
      ]);

      const links = page.locator("#scene-details dd a");
      await expect(links).toHaveCount(5);
      await expect(links).toHaveText([
        "https://example.com",
        "https://sub.example.com/a.html",
        "https://example.com/q?a=1",
        "https://example.com",
        "https://example.com",
      ]);
      const expectedHrefs = [
        "https://example.com/",
        "https://sub.example.com/a.html",
        "https://example.com/q?a=1",
        "https://example.com/",
        "https://example.com/",
      ];
      for (const [i, href] of expectedHrefs.entries()) {
        await expect(links.nth(i)).toHaveAttribute("href", href);
      }

      await links.first().click();
      const dialog = page.locator("#scene-details dialog");
      await expect(dialog).toBeVisible();
      await expect(dialog.locator("#profile-link-destination")).toHaveText("https://example.com/");
      await expect(dialog.getByRole("link", { name: "Open in new tab" })).toHaveAttribute("href", "https://example.com/");
      await dialog.getByRole("button", { name: "Cancel" }).click();
      await expect(dialog).toBeHidden();
    });

    test("an item collection lists what each kind shows, unknown catalog facts left blank", async ({ page }) => {
      await play(page, record("home_collection", collection, visited));
      await expect(page.locator("#scene-details h4")).toHaveText(`${markup}'s Item Collection`);
      await expect(page.locator("#scene-details caption")).toHaveText(["Weapons (66% complete)", "Armor (0% complete)", "Items (33% complete)"]);
      expect(await rows(page)).toEqual([["Name", "Strength", "Weight", "Price"], ["こんぼう", "4", "2", "30G"], ["むかしの剣", "", "", ""]]);
      expect(await rows(page, 1)).toEqual([["Name", "Strength", "Weight", "Price"], ["None yet."]]);
      expect(await rows(page, 2)).toEqual([["Name", "Price"], ["やくそう", "8G"]]);
      await inert(page);
    });

    test("a monster book is listed by number", async ({ page }) => {
      await play(page, record("home_monster_book", book, visited));
      await expect(page.locator("#scene-details caption")).toHaveText("(1% complete)");
      expect(await rows(page)).toEqual([
        ["No.", "Name", "Habitat", "Strength", "HP", "MP", "Attack", "Defense", "Agility", "EXP", "Gold", "Registered"],
        ["", "べつ", "封印戦", "900", "10", "20", "30", "40", "50", "60", "70", "12/16/2026"],
        ["7", "さき", "封印戦", "900", "10", "20", "30", "40", "50", "60", "70", "12/16/2026"],
        ["110", "あと", "封印戦", "900", "10", "20", "30", "40", "50", "60", "70", "12/16/2026"],
        ["1009", "えっくす", "封印戦", "900", "10", "20", "30", "40", "50", "60", "70", "12/16/2026"],
      ]);
    });

    test("a monster book sorts every entry by any column, pages by 30/50/100, and keeps its sort across Home refreshes", async ({ page }) => {
      const entries = Array.from({ length: 55 }, (_, i) => {
        const n = 55 - i;
        const day = String(1 + (n % 28)).padStart(2, "0");
        const month = n <= 28 ? "01" : "02";
        return {
          ...monster(`monster-${String(n).padStart(3, "0")}`, `Mob ${String(56 - n).padStart(2, "0")}`),
          habitat: n % 2 === 0 ? "Cave" : "Plains",
          strong: n === 55 ? 9999 : n === 54 ? 1 : 100 + n,
          hp: 200 - n,
          first_defeated_at: `2026-${month}-${day}T12:00:00Z`,
        };
      });
      const bigBook: Schemas["HomeMonsterBookSceneData"] = { ...home, entries, progress: progress(55) };
      const scene = record("home_monster_book", bigBook, visited);
      await play(page, scene, {
        [contextKey]: [{ status: 200, json: scene }, { status: 200, json: scene }],
        [actionKey]: { status: 200, json: { success: true, action: "scene_back", result: {}, context: plaza } },
      });

      const details = page.locator("#scene-details");
      const bodyRows = details.locator("tbody tr");
      const firstRow = () => bodyRows.first().locator("td");
      const heading = (name: string) => details.getByRole("columnheader", { name, exact: true });
      const sizeSelect = details.getByLabel("Rows per page");
      const prev = details.getByRole("button", { name: "Previous page" });
      const next = details.getByRole("button", { name: "Next page" });

      // Default: number order ascending, 50 rows per page.
      await expect(heading("No.")).toHaveAttribute("aria-sort", "ascending");
      await expect(details.locator("th[aria-sort]")).toHaveCount(1);
      await expect(sizeSelect).toHaveValue("50");
      await expect(bodyRows).toHaveCount(50);
      await expect(firstRow().first()).toHaveText("1");
      await expect(prev).toBeHidden();
      await expect(next).toBeVisible();

      // Page 2 shows the remaining 5 entries.
      await next.click();
      await expect(bodyRows).toHaveCount(5);
      await expect(firstRow().first()).toHaveText("51");
      await expect(prev).toBeVisible();
      await expect(next).toBeHidden();

      // Sorting from page 2 sorts the whole book ascending (entry #54 has lowest strength 1) and returns to page 1.
      await heading("Strength").getByRole("button").click();
      await expect(heading("Strength")).toHaveAttribute("aria-sort", "ascending");
      await expect(details.locator("th[aria-sort]")).toHaveCount(1);
      await expect(bodyRows).toHaveCount(50);
      await expect(firstRow().first()).toHaveText("54");
      await expect(firstRow().nth(3)).toHaveText("1");
      await expect(heading("Strength").getByRole("button")).toBeFocused();

      // Keyboard activation reverses the sort (entry #55 has highest strength 9999).
      await page.keyboard.press("Enter");
      await expect(heading("Strength")).toHaveAttribute("aria-sort", "descending");
      await expect(firstRow().first()).toHaveText("55");
      await expect(firstRow().nth(3)).toHaveText("9999");

      // Text and date columns also sort across the whole book.
      await heading("Name").getByRole("button").click();
      await expect(heading("Name")).toHaveAttribute("aria-sort", "ascending");
      await expect(firstRow().nth(1)).toHaveText("Mob 01");
      await heading("Registered").getByRole("button").click();
      await expect(heading("Registered")).toHaveAttribute("aria-sort", "ascending");
      await expect(firstRow().first()).toHaveText("28");

      // Move to page 2, then change page size to 30: keeps sort and returns to page 1.
      await heading("Strength").getByRole("button").click();
      await heading("Strength").getByRole("button").click();
      await next.click();
      await expect(bodyRows).toHaveCount(5);
      await sizeSelect.selectOption("30");
      await expect(heading("Strength")).toHaveAttribute("aria-sort", "descending");
      await expect(sizeSelect).toHaveValue("30");
      await expect(bodyRows).toHaveCount(30);
      await expect(firstRow().first()).toHaveText("55");
      await expect(prev).toBeHidden();
      await expect(next).toBeVisible();

      // Refreshing the same Home view keeps the sort, page size, and current page.
      await next.click();
      await expect(bodyRows).toHaveCount(25);
      await page.locator("#play-reload").click();
      await expect(heading("Strength")).toHaveAttribute("aria-sort", "descending");
      await expect(sizeSelect).toHaveValue("30");
      await expect(bodyRows).toHaveCount(25);
      await expect(prev).toBeVisible();
      await expect(next).toBeHidden();

      // Page size 100 shows all 55 entries and hides both pager buttons.
      await sizeSelect.selectOption("100");
      await expect(bodyRows).toHaveCount(55);
      await expect(prev).toBeHidden();
      await expect(next).toBeHidden();

      // Leaving the monster book and re-entering resets to default.
      await page.getByRole("button", { name: "Back" }).click();
      await expect(details).toBeEmpty();
      await page.locator("#play-reload").click();
      await expect(heading("No.")).toHaveAttribute("aria-sort", "ascending");
      await expect(sizeSelect).toHaveValue("50");
      await expect(bodyRows).toHaveCount(50);
    });

    test("a job master record shows the SP of mastered jobs only", async ({ page }) => {
      await play(page, record("home_job_master", jobs, visited));
      await expect(page.locator("#scene-details caption")).toHaveText("Mastery (17%)");
      expect(await rows(page)).toEqual([["Job", "Status"], ["戦士", "★SP120"], ["魔法使い", "Learning"], ["あたらしい職", "Not learned"]]);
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
      await speakIn(page, "日本語");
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
        await expect(page.getByText("まだありません。")).toHaveCount(sections);
      }
    });

    test("profile link confirmation uses Japanese labels", async ({ page }) => {
      const linkedProfile: Schemas["HomeProfileSceneData"] = { ...home, fields: [{ key: "site", label: "お気に入りのサイト", value: "おすすめは https://example.com/jp です" }] };
      await playInJapanese(page, record("home_profile", linkedProfile, visited));
      await page.locator("#scene-details dd a").click();
      const dialog = page.locator("#scene-details dialog");
      await expect(dialog).toBeVisible();
      await expect(dialog).toContainText("https://example.com/jp");
      await expect(dialog.getByRole("link", { name: "新しいタブで開く" })).toHaveAttribute("href", "https://example.com/jp");
      await dialog.getByRole("button", { name: "やめる" }).click();
      await expect(dialog).toBeHidden();
    });

    test("a season and a status use the original's words", async ({ page }) => {
      await playInJapanese(page, record("home_adventure_record", clears), { [contextKey]: { status: 200, json: record("home_job_master", jobs) } });
      expect(await rows(page)).toEqual([["冒険場所", "クリア回数"], ["平原", "3回"], ["四季のダンジョン 春", "2回"], ["合計", "5回"]]);
      await page.locator("#play-reload").click();
      await expect(page.locator("#scene-details caption")).toHaveText("ジョブマスター率《17％》");
      expect(await rows(page)).toEqual([["職業", "状態"], ["戦士", "★SP120"], ["魔法使い", "修得中"], ["あたらしい職", "未修得"]]);
    });

    // The original's marks stay in the Japanese view.
    test("a speaker and a room row keep the original's marks", async ({ page }) => {
      const room = { run_id: "r", room_id: "r", name: "せんそう", speed: 3, need_join: "", member_names: ["あるじ"], current_members: 1, max_members: 4, has_password: false, allow_spectators: true, id: "g1", join_params: { room_id: "g1" } };
      const join = offer("gvg_join", "ギルド戦", { room_id: { type: "string" } }, ["room_id"]);
      await playInJapanese(page, town({ scene: { location_id: "quest", kind: "facility", title: "q", dialogue: "ようこそ", speaker: { name: "店員", icon: "" }, data: { ...questList, guild_battles: [room] } }, available_actions: [join] }));
      await expect(page.locator("#scene-dialogue")).toHaveText("店員：ようこそ");
      await expect(page.getByRole("button", { name: "待機中 せんそう さくさく ギルド戦 【1/4】 あるじ" })).toBeVisible();
    });
  });
});
