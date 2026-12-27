import { expect, test } from "@playwright/test";
import { actionKey, back, bank, commands, contextKey, count, entered, login, markup, offer, plaza, play, say, signedIn, stubApi, town, type Reply, inMenu, speakIn, logOut, openName, inForm } from "./support";

const wake = offer("home_wake", "起きる");
const rescue = offer("rescue_request", "救助", { reason: { type: "string" } }, ["reason"]);

test.describe("English", () => {
  test.use({ locale: "en-US" });

  test("shows the owned header, an inert log and the offered destinations", async ({ page }) => {
    await play(page, plaza);
    await expect(page.locator("#status-list dd")).toHaveText(["魔法使い Lv3", "7 / 11 ", "12 / 12 ", "120G", "18", "16", "9", "こんぼう", "My<b>Coat</b>", "None"]);
    await expect(page.locator("#scene-title")).toHaveText("Plaza");
    await expect(page.locator("#members li")).toHaveText(["@ガイド", markup]);
    await expect(page.locator("#members li").first()).toHaveAttribute("style", "color: rgb(255, 255, 0);");
    await expect(page.locator("#members li").nth(1)).not.toHaveAttribute("style");
    await expect(page.locator("#members img")).toHaveCount(0);
    await expect(page.locator("#timers li").first()).toHaveText(/^Next action in [1-3]s\.$/);

    const log = page.locator("#place-log li");
    await expect(log.nth(1).locator("bdi")).toHaveText([markup, markup]); // the newest line is last
    await expect(log.nth(1).locator("bdi").first()).not.toHaveAttribute("style");
    await expect(log.nth(0)).toHaveClass("whisper");
    await expect(log.nth(0)).toContainText("Whisper ないしょ: こんにちは"); // told apart by words, not only by colour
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
    await expect(page.locator("#place-log li")).toHaveCount(0);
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
      await page.locator("#names, #actions").getByRole("button", { name }).last().click();
      await expect(page.locator("#play-reload")).toBeEnabled();
    };
    await openName(page, "Join");
    await submit("Join");
    await page.locator("#actions input[name=password]").fill("secret");
    await submit("Join");
    await submit("Leave the party");
    await openName(page, "Use item");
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
      const calls = await play(page, plaza, { [actionKey]: reply, [contextKey]: [{ status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } }, { status: 200, json: bank }] });
      await page.getByRole("button", { name: "Bank" }).click();
      await expect(page.locator("#play-status")).toContainText("Could not confirm the result of the command.");
      await expect(page.locator("#play-status")).toContainText("Could not load the game state.");
      await page.locator("#play-reload").click();
      await expect(page.locator("#scene-title")).toHaveText("Bank");
      expect(commands(calls)).toHaveLength(1);
      expect(count(calls, contextKey)).toBe(2);
    });
  }

  test("a command refused by maintenance never ran, so only its reason is shown", async ({ page }) => {
    const calls = await play(page, plaza, { [actionKey]: { status: 503, json: { error: { code: "MAINTENANCE_MODE", message: "x" } } }, [contextKey]: { status: 200, json: bank } });
    await page.getByRole("button", { name: "Bank" }).click();
    await expect(page.locator("#scene-title")).toHaveText("Bank");
    await expect(page.locator("#play-status")).toHaveText("The game is under maintenance.");
    expect(commands(calls)).toHaveLength(1);
    expect(count(calls, contextKey)).toBe(1);
  });

  test("a success whose refresh failed is completed by GET only", async ({ page }) => {
    const calls = await play(page, plaza, {
      [actionKey]: { status: 200, json: { success: true, action: "scene_enter", result: {}, context: null, context_error: { code: "CONTEXT_REFRESH_FAILED", message: "Could not refresh state. Reload context without resending the action." } } },
      [contextKey]: { status: 200, json: bank },
    });
    await page.getByRole("button", { name: "Bank" }).click();
    await expect(page.locator("#scene-title")).toHaveText("Bank");
    await expect(page.locator("#play-status")).toBeEmpty();
    expect(commands(calls)).toHaveLength(1);
  });

  test("migrated rejections, session-only refusal and refresh after success localize in both locales", async ({ page }) => {
    const calls = await play(page, plaza, {
      [actionKey]: [
        { status: 409, json: { success: false, error: { code: "FARM_RECIPIENT_FULL", message: "Bob's monster box is full." }, context: plaza } },
        { status: 409, json: { success: false, error: { code: "MEDAL_INSUFFICIENT", message: "Not enough small medals (5 required)." }, context: plaza } },
        { status: 403, json: { success: false, error: { code: "SESSION_REQUIRED", message: "Sign in to do this. An API token cannot be used for this action." }, context: plaza } },
        { status: 200, json: { success: true, action: "scene_enter", result: {}, context: null, context_error: { code: "CONTEXT_REFRESH_FAILED", message: "Could not refresh state. Reload context without resending the action." } } },
      ],
      [contextKey]: [{ status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "down" } } }, { status: 200, json: bank }],
    });

    await page.getByRole("button", { name: "Bank" }).click();
    await expect(page.locator("#play-status")).toHaveText("The recipient's monster box is full.");
    await speakIn(page, "日本語");
    await expect(page.locator("#play-status")).toHaveText("相手のモンスター預かり所に空きがないため、送れません。");

    await page.getByRole("button", { name: "銀行" }).click();
    await expect(page.locator("#play-status")).toHaveText("小さなメダルが足りません。");
    await speakIn(page, "English");
    await expect(page.locator("#play-status")).toHaveText("You do not have enough small medals.");

    await page.getByRole("button", { name: "Bank" }).click();
    await expect(page.locator("#play-status")).toHaveText("Sign in to do this. An API token cannot be used for this action.");
    await speakIn(page, "日本語");
    await expect(page.locator("#play-status")).toHaveText("ログインしてから操作してください。APIトークンでは実行できません。");

    await page.getByRole("button", { name: "銀行" }).click();
    await expect(page.locator("#play-status")).toHaveText("ゲームの状態を読み込めませんでした。 しばらくしてから再読み込みしてください。");
    await speakIn(page, "English");
    await expect(page.locator("#play-status")).toHaveText("Could not load the game state. Please reload in a moment.");
    await page.locator("#play-reload").click();
    await expect(page.locator("#scene-title")).toHaveText("Bank");
    await expect(page.locator("#play-status")).toBeEmpty();
    expect(commands(calls)).toHaveLength(4);
    expect(count(calls, contextKey)).toBe(2);
  });

  test("an unavailable selection offers only its safe choices", async ({ page }) => {
    const unavailable = town({ scene: { kind: "selection_unavailable", location_id: "shop_weapon", title: "選択した対象は利用できません", dialogue: "戻って対象を選び直してください。", data: { parent: "town" } }, available_actions: [back] });
    const calls = await play(page, unavailable, { [actionKey]: { status: 200, json: { success: true, action: "scene_back", result: {}, context: plaza } } });
    await expect(page.locator("#scene-title")).toHaveText("The selected target is not available.");
    await expect(page.locator("#names button")).toHaveText(["Back", "More"]);
    await page.getByRole("button", { name: "Back" }).click();
    await expect(page.locator("#scene-title")).toHaveText("Plaza");
    expect(commands(calls)).toEqual([{ action: "scene_back", params: {} }]);
  });

  test("sleep keeps its timer, reads by GET at the deadline and wakes only on request", async ({ page }) => {
    await page.clock.install();
    const timer = { id: "sleep", action_type: "home_sleep", label: "休息中", execute_at: "2026-12-16T00:00:00Z" };
    const asleep = town({ character: { is_sleeping: true }, scene: { location_id: "sleep", kind: "activity", title: "休息中", data: { activities: [] } }, ongoing_actions: [{ ...timer, remaining_seconds: 3, is_ready: false }], available_actions: [rescue] });
    const due = { ...asleep, ongoing_actions: [{ ...timer, remaining_seconds: 0, is_ready: true }], available_actions: [wake, rescue] };
    const calls = await play(page, asleep, {
      [contextKey]: { status: 200, json: due },
      [actionKey]: [
        { status: 200, json: { success: true, action: "rescue_request", result: {}, context: asleep } },
        { status: 200, json: { success: true, action: "home_wake", result: {}, context: plaza } },
      ],
    });
    await expect(page.locator("#scene-title")).toHaveText("Sleeping");
    await expect(page.locator("#timers li").nth(1)).toHaveText("Sleeping: 3s left.");
    await page.getByLabel("Reason").fill("たすけて");
    await page.getByRole("button", { name: "Call for rescue" }).click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "rescue_request", params: { reason: "たすけて" } }]);

    await page.clock.fastForward(5000);
    await expect(page.getByRole("button", { name: "Wake up" })).toBeVisible(); // the deadline's GET offers Wake
    await expect(page.locator("#timers li").nth(1)).toHaveText("Sleeping: time is up.");
    expect(count(calls, contextKey)).toBe(1);
    await page.clock.fastForward(120_000);
    expect(count(calls, contextKey)).toBe(1); // ready sleep waits for the player, never an automatic wake
    expect(commands(calls)).toHaveLength(1);

    await page.getByRole("button", { name: "Wake up" }).click();
    await expect(page.locator("#scene-title")).toHaveText("Plaza");
    expect(commands(calls)[1]).toEqual({ action: "home_wake", params: {} });
  });

  test("generic waiting work and activity conflict titles localize while custom room titles stay verbatim", async ({ page }) => {
    const waiting = town({
      scene: { location_id: "scheduled", kind: "activity", title: "実行待ち", data: { activities: [] } },
      ongoing_actions: [{ id: "w-1", action_type: "scheduled_job", label: "実行待ち", execute_at: "2026-12-16T00:00:00Z", remaining_seconds: 0, is_ready: true }],
    });
    const conflict = town({ scene: { location_id: "activity_conflict", kind: "activity_conflict", title: "活動の状態を確認してください", data: { activities: [] } } });
    const customParty = town({ scene: { location_id: "party", kind: "activity", title: "ゆうしゃパーティー", data: { activities: [] } } });
    await play(page, waiting, { [contextKey]: [{ status: 200, json: conflict }, { status: 200, json: customParty }] });
    await expect(page.locator("#scene-title")).toHaveText("Waiting");
    await expect(page.locator("#timers li").nth(1)).toHaveText("Waiting: time is up.");
    await speakIn(page, "日本語");
    await expect(page.locator("#scene-title")).toHaveText("実行待ち");
    await expect(page.locator("#timers li").nth(1)).toHaveText("実行待ち：時間になりました");
    await speakIn(page, "English");
    await page.locator("#play-reload").click();
    await expect(page.locator("#scene-title")).toHaveText("Check activity status");
    await page.locator("#play-reload").click();
    await expect(page.locator("#scene-title")).toHaveText("ゆうしゃパーティー");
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

  test("a move that starts an action wait re-offers destination commands when the wait ends", async ({ page }) => {
    await page.clock.install();
    const readyPlaza = { ...plaza, character: { ...plaza.character, action_wait_ms: 0 } };
    const waitingBank = { ...bank, character: { ...bank.character, action_wait_ms: 4000 }, available_actions: [] };
    const readyBank = { ...bank, character: { ...bank.character, action_wait_ms: 0 }, available_actions: [back] };
    const calls = await play(page, readyPlaza, {
      [actionKey]: { status: 200, json: { success: true, action: "scene_enter", result: {}, context: waitingBank } },
      [contextKey]: { status: 200, json: readyBank },
    });
    await page.getByRole("button", { name: "Bank" }).click();
    await expect(page.locator("#scene-title")).toHaveText("Bank");
    await expect(page.getByRole("button", { name: "Back" })).toHaveCount(0);
    await page.clock.fastForward(3000);
    expect(count(calls, contextKey)).toBe(0);
    await page.clock.fastForward(2000);
    await expect(page.getByRole("button", { name: "Back" })).toBeVisible();
    expect(count(calls, contextKey)).toBe(1);
    expect(commands(calls)).toEqual([{ action: "scene_enter", params: { destination: "bank" } }]);
  });

  test("the chosen refresh interval reads by GET only, restarting with each context and pausing for a pending command", async ({ page }) => {
    await page.clock.install();
    const calm = town({ available_actions: [say] });
    const calls = await play(page, calm, { [contextKey]: { status: 200, json: calm }, [actionKey]: { status: 200, json: { success: true, action: "place_say", result: {}, context: calm } } });
    const refresh = page.getByLabel("Auto refresh");
    await expect(refresh.locator("option")).toHaveText(["Off", "10s", "15s", "20s", "30s", "60s", "90s"]);
    await page.clock.fastForward(120_000);
    expect(count(calls, contextKey)).toBe(0); // Off is the original's default
    await inMenu(page, () => refresh.selectOption("10"));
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
    await inMenu(page, () => page.getByLabel("Auto refresh").selectOption("10"));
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

    await logOut(page);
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

test.describe("Private results and offered actions", () => {
  test.use({ locale: "en-US" });
  type Schemas = import("../src/api/schema.gen").components["schemas"];

  const inspectNpc = offer("npc_inspect", "しらべる");
  const talkNpc = offer("npc_talk", "はなす");
  const inspectPlayer = offer("player_inspect", "しらべる", { target_character_name: { type: "string" } });
  const slot = offer("casino_slot", "スロット", { bet: { type: "integer", enum: [1, 10] } }, ["bet"]);
  const recipes = offer("alchemy_recipes", "れしぴ");
  const letterSend = offer("home_letter_send", "てがみ", { recipient_name: { type: "string" }, content: { type: "string" } }, ["recipient_name", "content"]);
  const withdraw = offer("depot_withdraw", "ひきだす");

  test("private NPC replies appear once in the live region while logged ones do not duplicate", async ({ page }) => {
    const scene = town({ available_actions: [inspectNpc, talkNpc] });
    const loggedReply = town({
      scene: { ...scene.scene, place_log: [{ occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "npc", name: "@ガイド", color: "#ff69b4", text: "ようこそ！", private: false }] },
      available_actions: [inspectNpc, talkNpc],
    });
    const replies: Reply[] = [
      { status: 200, json: { success: true, action: "npc_inspect", result: { npc_name: "@ガイド", dialogue: "目を引くものはありませんでした。", private: true }, context: scene } },
      { status: 200, json: { success: true, action: "npc_talk", result: { npc_name: "@ガイド", dialogue: "声をかけても、返事はありません。", private: true }, context: scene } },
      { status: 200, json: { success: true, action: "npc_talk", result: { npc_name: "@ガイド", dialogue: "ようこそ！", private: false }, context: loggedReply } },
    ];
    await play(page, scene, { [actionKey]: replies });

    await expect(page.locator("#play-result")).toHaveAttribute("aria-live", "polite");
    await openName(page, "More");
    await inForm(page, "Examine").click();
    await expect(page.locator("#play-result li")).toHaveText(["目を引くものはありませんでした。"]);

    await page.getByRole("button", { name: "Talk" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["声をかけても、返事はありません。"]);

    await page.getByRole("button", { name: "Talk" }).click();
    await expect(page.locator("#play-result li")).toHaveCount(0);
    await expect(page.locator("#place-log li")).toHaveCount(1);
  });

  test("player_inspect renders an inert player status card in the live region", async ({ page }) => {
    const scene = town({ available_actions: [inspectPlayer] });
    const card: Schemas["PlayerInspection"] = {
      character_id: "char-2",
      name: markup,
      gender: "f",
      level: 12,
      job_id: "job-06",
      job_name: "魔法使い",
      sp: 45,
      old_job_id: "job-01",
      old_job_name: "戦士",
      old_sp: 100,
      tired: 10,
      max_hp: 180,
      max_mp: 95,
      attack: 70,
      defense: 55,
      agility: 40,
      weapon: { instance_id: "w-1", definition_id: "wea-1", name: "こんぼう", custom_name: markup, enhancement_level: 0 },
      armor: null,
      accessory: { instance_id: "i-1", definition_id: "ite-1", name: "やくそう", enhancement_level: 0 },
      self: false,
      guild_id: "g-1",
      guild_name: markup,
      gems: ["gem-1"],
      gem_names: ["炎の宝石"],
      login_message: markup,
      online: true,
      last_updated_at: "2026-12-16T00:00:00Z",
      location: { kind: "home", title: `${markup}の家`, home_owner_character_id: "char-2", home_owner_name: markup },
    };
    await play(page, scene, { [actionKey]: { status: 200, json: { success: true, action: "player_inspect", result: card, context: scene } } });

    await openName(page, "More");
    await inForm(page, "Inspect player").click();
    const lines = page.locator("#play-result li");
    await expect(lines).toHaveText([
      `${markup} is at ${markup}の家.`,
      `${markup} ${markup} Female Lv12 魔法使い(SP 45) / 戦士(SP 100)`,
      "Fatigue 10%  Max HP 180  Max MP 95  Attack 70  Defense 55  Agility 40",
      `Weapon: ${markup}  Item: やくそう`,
      "Gems: 炎の宝石",
      `「${markup}」`,
    ]);
    await speakIn(page, "日本語");
    await expect(lines.first()).toHaveText(`${markup}さんの現在地は${markup}の家です。`);
    await expect(page.locator("#play-result img")).toHaveCount(0);
    expect(await page.evaluate(() => (window as { pwned?: unknown }).pwned)).toBeUndefined();
  });

  test("player_inspect omits whereabouts for an online character without a public location", async ({ page }) => {
    const scene = town({ available_actions: [inspectPlayer] });
    const card: Schemas["PlayerInspection"] = {
      character_id: "char-2",
      name: "Alice",
      gender: "f",
      level: 5,
      job_id: "job-01",
      job_name: "戦士",
      sp: 10,
      old_job_id: "",
      old_job_name: "",
      old_sp: 0,
      tired: 0,
      max_hp: 100,
      max_mp: 50,
      attack: 20,
      defense: 15,
      agility: 10,
      weapon: null,
      armor: null,
      accessory: null,
      self: false,
      guild_id: "",
      guild_name: "",
      gems: [],
      gem_names: [],
      login_message: "",
      online: true,
      last_updated_at: null,
      location: null,
    };
    await play(page, scene, { [actionKey]: { status: 200, json: { success: true, action: "player_inspect", result: card, context: scene } } });

    await openName(page, "More");
    await inForm(page, "Inspect player").click();
    const lines = page.locator("#play-result li");
    await expect(lines).toHaveText([
      "Alice Female Lv5 戦士(SP 10)",
      "Fatigue 0%  Max HP 100  Max MP 50  Attack 20  Defense 15  Agility 10",
    ]);
  });

  test("unlogged slot, alchemy recipes, wake and letter-send replies render in the live region", async ({ page }) => {
    const scene = town({ scene: { data: { destinations: [], menu: { slot_bet_rates: [1, 10] } } }, available_actions: [slot, recipes, wake, letterSend, withdraw] });
    const replies: Reply[] = [
      { status: 200, json: { success: true, action: "casino_slot", result: { bet_coins: 10, reels: ["7", "7", "7"], is_win: true, multiplier: 10, payout_coins: 100, net_coins: 90, coins: 190, message: "7 7 7 当たり！100コイン獲得！" }, context: scene } },
      {
        status: 200,
        json: {
          success: true,
          action: "alchemy_recipes",
          result: {
            compendium: {
              total_recipes: 2,
              learned_count: 2,
              crafted_count: 1,
              completion_percentage: 50,
              comp_alc: false,
              entries: [
                { recipe_id: "r1", ingredients: [], is_learned: true, is_crafted: true, ingredient_names: ["やくそう", "どくけし"], result_item_name: "上やくそう" },
                { recipe_id: "r2", ingredients: [], is_learned: true, is_crafted: false, ingredient_names: ["こんぼう", "鉄鉱石"] },
              ],
            },
            comp_alc_awarded: false,
          },
          context: scene,
        },
      },
      { status: 200, json: { success: true, action: "home_wake", result: { recovered: true, message: "よく眠れた！", character: scene.character }, context: scene } },
      {
        status: 200,
        json: {
          success: true,
          action: "home_letter_send",
          result: { id: "l-1", sender_character_id: "char-1", sender_name: "ゆうしゃ", recipient_character_id: "char-2", recipient_name: markup, content: "やあ", color: "#fff", is_read: false, is_deleted_by_sender: false, is_deleted_by_recipient: false, created_at: "2026-12-16T00:00:00Z" },
          context: scene,
        },
      },
      {
        status: 200,
        json: {
          success: true,
          action: "depot_withdraw",
          result: {
            character_id: "char-1",
            capacity: 5,
            ex_depot: 0,
            item_count: 0,
            items: [],
            collected_remittances: [
              { amount: 300, source: "store_payment", sender_name: markup },
              { amount: -50, source: "depot_transfer", sender_name: "Ann" },
            ],
          },
          context: scene,
        },
      },
    ];
    await play(page, scene, { [actionKey]: replies });

    await page.getByRole("group", { name: "Play slots" }).getByRole("button", { name: "10" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["7 7 7 当たり！100コイン獲得！"]);

    await page.getByRole("button", { name: "View recipes" }).click();
    await expect(page.locator("#play-result li")).toHaveText([
      "Alchemy recipes: 50% (1/2)",
      "やくそう × どくけし ＝ 上やくそう",
      "こんぼう × 鉄鉱石 ＝ ？？？",
    ]);

    await page.getByRole("button", { name: "Wake up" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["よく眠れた！"]);

    await openName(page, "Send letter");
    const letterForm = page.locator("form.action", { has: page.getByRole("button", { name: "Send letter" }) });
    await letterForm.locator("input[name='recipient_name']").fill(markup);
    await letterForm.locator("input[name='content']").fill("やあ");
    await letterForm.getByRole("button", { name: "Send letter" }).click();
    await expect(page.locator("#play-result li")).toHaveText([`Sent a letter to ${markup}.`]);
    await expect(page.locator("#play-result img")).toHaveCount(0);

    await page.getByRole("button", { name: "Withdraw" }).click();
    await expect(page.locator("#play-result li")).toHaveText([
      `Received 300G for store payment from ${markup}.`,
      "Paid 50G for remittance from Ann.",
    ]);
    await expect(page.locator("#play-result img")).toHaveCount(0);
  });

  test("rescue tells a completed return from one that was not needed", async ({ page }) => {
    const scene = town({ available_actions: [rescue] });
    const record = { character_id: "char-1", reason: "stuck", created_at: "2026-12-16T00:00:00Z" };
    await play(page, scene, {
      [actionKey]: [
        { status: 200, json: { success: true, action: "rescue_request", result: { ...record, id: "rescue-1", penalty_seconds: 600 }, context: scene } },
        { status: 200, json: { success: true, action: "rescue_request", result: { ...record, id: "", penalty_seconds: 0 }, context: scene } },
      ],
    });
    for (const line of ["Rescued.", "You are already in the Plaza, so no rescue was needed."]) {
      await page.getByLabel("Reason").fill("stuck");
      await page.getByRole("button", { name: "Call for rescue" }).click();
      await expect(page.locator("#play-result li")).toHaveText([line]);
    }
  });

  test("offered_action reaches the Black Market, Secret Shop and god hidden wish, and disappears on the next context", async ({ page }) => {
    const blackMarketOffer = offer("oracle_blackmarket", "やみいちば");
    const secretShopOffer = offer("shop_secretshop", "ひみつのみせ");
    const maidWishOffer = offer("god_wish", "家にメイドを迎えたい", { wish_id: { type: "string" } }, ["wish_id"], { wish_id: "wish_secret_maid" });

    const oracle = town({ scene: { location_id: "oracle", kind: "facility", title: "オラクル屋", data: { parent: "town", items: [], wallpapers: [] } }, available_actions: [inspectNpc] });
    const blackMarket = town({ scene: { location_id: "blackmarket", kind: "facility", title: "闇市場", data: { parent: "town", rare_points: 0, u_rare_points: 0, prizes: [], u_prizes: [] } }, available_actions: [back] });
    const itemShop = town({ scene: { location_id: "shop_item", kind: "facility", title: "道具屋", data: { parent: "town", title: "道具屋", shop_type: "item", items: [] } }, available_actions: [inspectNpc] });
    const secretShop = town({ scene: { location_id: "secretshop", kind: "facility", title: "秘密の店", data: { parent: "town", items: [] } }, available_actions: [back] });
    const heaven = town({ scene: { location_id: "god", kind: "facility", title: "天界", data: { parent: "town", realm: "heaven", wishes: [{ id: "w1", name: "力を授けてください", description: "全ステータス＋40", realm: "heaven", available: true }] } }, available_actions: [inspectNpc] });

    const replies: Reply[] = [
      { status: 200, json: { success: true, action: "npc_inspect", result: { npc_name: "@ラクル", dialogue: "@ラクル「ほほう、何か探し物かの？わしは裏の噂など知らんよ」", private: true, offered_action: blackMarketOffer }, context: oracle } },
      { status: 200, json: { success: true, action: "oracle_blackmarket", result: { selection: { destination: "blackmarket", subject: null, offset: 0, limit: 20 }, message: "闇市場への入り口を見つけました。" }, context: blackMarket } },
      { status: 200, json: { success: true, action: "scene_back", result: { destination: "shop_item", subject: null, offset: 0, limit: 20 }, context: itemShop } },
      { status: 200, json: { success: true, action: "npc_inspect", result: { npc_name: "@道具屋", dialogue: "@道具屋「ひみつ…」", private: true, offered_action: secretShopOffer }, context: itemShop } },
      { status: 200, json: { success: true, action: "shop_secretshop", result: { selection: { destination: "secretshop", subject: null, offset: 0, limit: 20 }, message: "秘密の店への入り口を見つけました。" }, context: secretShop } },
      { status: 200, json: { success: true, action: "scene_back", result: { destination: "god", subject: null, offset: 0, limit: 20 }, context: heaven } },
      { status: 200, json: { success: true, action: "npc_inspect", result: { npc_name: "@神", dialogue: "@神「私に頼む前に、己の手でどこまで届くか試してみよ。」", private: true, offered_action: maidWishOffer }, context: heaven } },
      { status: 200, json: { success: true, action: "god_wish", result: { character: heaven.character, wish: { id: "wish_secret_maid", name: "家にメイドを迎えたい", description: "", realm: "heaven", available: true }, refused: true, npc_speech: "まだ早い" }, context: heaven } },
      { status: 200, json: { success: true, action: "npc_inspect", result: { npc_name: "@神", dialogue: "@神「私に頼む前に、己の手でどこまで届くか試してみよ。」", private: true, offered_action: maidWishOffer }, context: heaven } },
    ];
    const calls = await play(page, oracle, { [actionKey]: replies, [contextKey]: { status: 200, json: heaven } });

    // Oracle -> Black Market
    await openName(page, "More");
    await inForm(page, "Examine").click();
    await expect(page.locator("#play-result li")).toHaveText(["@ラクル「ほほう、何か探し物かの？わしは裏の噂など知らんよ」"]);
    await page.getByRole("button", { name: "Black Market" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["闇市場への入り口を見つけました。"]);
    await expect(page.getByRole("button", { name: "Black Market" })).toHaveCount(0);

    // Item shop -> Secret Shop
    await page.getByRole("button", { name: "Back" }).click();
    await openName(page, "More");
    await inForm(page, "Examine").click();
    await page.getByRole("button", { name: "Secret Shop" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["秘密の店への入り口を見つけました。"]);
    await expect(page.getByRole("button", { name: "Secret Shop" })).toHaveCount(0);

    // Heaven -> hidden maid wish with fixed params_template, plus refused private reply
    await page.getByRole("button", { name: "Back" }).click();
    await openName(page, "More");
    await inForm(page, "Examine").click();
    await page.getByRole("button", { name: "Hire a maid" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["まだ早い"]);
    await expect(page.getByRole("button", { name: "Hire a maid" })).toHaveCount(0);

    // Next context via Reload removes offered_action and stale result (and Japanese keeps the server label)
    await openName(page, "More");
    await inForm(page, "Examine").click();
    await expect(page.getByRole("button", { name: "Hire a maid" })).toBeVisible();
    await speakIn(page, "日本語");
    await expect(page.getByRole("button", { name: "家にメイドを迎えたい" })).toBeVisible();
    await speakIn(page, "English");
    await page.locator("#play-reload").click();
    await expect(page.getByRole("button", { name: "Hire a maid" })).toHaveCount(0);
    await expect(page.locator("#play-result li")).toHaveCount(0);

    expect(commands(calls)).toEqual([
      { action: "npc_inspect", params: {} },
      { action: "oracle_blackmarket", params: {} },
      { action: "scene_back", params: {} },
      { action: "npc_inspect", params: {} },
      { action: "shop_secretshop", params: {} },
      { action: "scene_back", params: {} },
      { action: "npc_inspect", params: {} },
      { action: "god_wish", params: { wish_id: "wish_secret_maid" } },
      { action: "npc_inspect", params: {} },
    ]);
  });

  test("offered_action is removed even when a subsequent command and its recovery GET both fail", async ({ page }) => {
    const maidWishOffer = offer("god_wish", "家にメイドを迎えたい", { wish_id: { type: "string" } }, ["wish_id"], { wish_id: "wish_secret_maid" });
    const heaven = town({ scene: { location_id: "god", kind: "facility", title: "天界", data: { parent: "town", realm: "heaven", wishes: [] } }, available_actions: [inspectNpc, back] });
    const replies: Reply[] = [
      { status: 200, json: { success: true, action: "npc_inspect", result: { npc_name: "@神", dialogue: "@神「私に頼む前に、己の手でどこまで届くか試してみよ。」", private: true, offered_action: maidWishOffer }, context: heaven } },
      { status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "boom" } } },
    ];
    await play(page, heaven, { [actionKey]: replies, [contextKey]: { status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "down" } } } });

    await openName(page, "More");
    await inForm(page, "Examine").click();
    await expect(page.getByRole("button", { name: "Hire a maid" })).toBeVisible();
    await page.getByRole("button", { name: "Back" }).click();
    await expect(page.getByRole("button", { name: "Hire a maid" })).toHaveCount(0);
    await expect(page.locator("#play-result li")).toHaveCount(0);
  });
});
