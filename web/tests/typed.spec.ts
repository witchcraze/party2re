// The box runs commands (docs/style.md). What each text means is command.spec.ts's; this is what the page then shows and sends.
import { expect, test, type Page } from "@playwright/test";
import { actionKey, commands, contextKey, offer, play, say, speakIn, town, type Action, type Context, type Reply, openName, waiting } from "./support";

test.use({ locale: "en-US" });

/** An offer as the server publishes it: with its ＠ name, and a category that tells moving and looking from the rest. */
const verb = (name: string, action: Action, category = "shop"): Action => ({ ...action, verb: name, category });
const text = { type: "string" };
const products = [["w1", "ヒノキの棒", 20], ["w2", "竹の槍", 60]].map(([id, name, price]) => ({ id, name, base_price: price, retail_price: price, select_params: { target_kind: "item", target_id: id }, purchase_params: { item_definition_id: id } }));
const buy = verb("かう", offer("shop_purchase", "店でアイテム購入", { shop_type: { ...text, const: "weapon" }, item_definition_id: text }, ["shop_type", "item_definition_id"], { shop_type: "weapon" }));
const enter = verb("いどう", offer("scene_enter", "施設を選ぶ", { destination: { ...text, enum: ["bank", "home", "shop_weapon"] } }, ["destination"]), "navigation");
const whisper = verb("ささやき", offer("place_whisper", "ささやく", { recipient_name: text, text }, ["recipient_name", "text"]));
const talk = verb("はなす", offer("npc_talk", "はなす"), "npc");
const password = verb("ぱすわーど", offer("password_change", "ぱすわーど", { current_password: { ...text, format: "password" }, new_password: { ...text, format: "password" } }, ["current_password", "new_password"]));
const inspect = [verb("しらべる", offer("npc_inspect", "しらべる"), "npc"), verb("しらべる", offer("player_inspect", "しらべる", { target_character_name: text }))];
const all = [enter, buy, whisper, talk, password, ...inspect, say];
const shop = (actions = all, overrides: NonNullable<Parameters<typeof town>[0]> = {}): Context =>
  town({ scene: { location_id: "shop_weapon", kind: "facility", title: "武器屋", data: { parent: "town", title: "武器屋", shop_type: "weapon", quantity: { minimum: 1, maximum: 49 }, items: products, batch_items: [], held: [] } as never }, available_actions: actions, ...overrides });
const card = { character_id: "c2", name: "まほこ", gender: "f", level: 1, job_id: "job-01", job_name: "戦士", sp: 0, old_job_id: "", old_job_name: "", old_sp: 0, tired: 0, max_hp: 1, max_mp: 1, attack: 1, defense: 1, agility: 1, weapon: null, armor: null, accessory: null, self: false, guild_id: "", guild_name: "", gems: [], gem_names: [], login_message: "", online: true, last_updated_at: null, location: null };
const done = (action: string, context = shop()): Reply => ({ status: 200, json: { success: true, action, result: action === "player_inspect" ? card : {}, context } });

const box = (page: Page) => page.locator("#say-text");
const hint = (page: Page) => page.locator("#say-hint");
const picks = (page: Page) => page.locator("#candidates button");
const send = (page: Page, words: string) => box(page).fill(words).then(() => box(page).press("Enter"));
/** Plays in the Japanese view. */
const enterPlay = async (page: Page, handlers = {}, context = shop()) => {
  const calls = await play(page, context, handlers);
  await speakIn(page, "日本語");
  return calls;
};

test("typed commands send what their buttons would, and speech stays speech", async ({ page }) => {
  const calls = await enterPlay(page, { [actionKey]: ["shop_purchase", "scene_enter", "scene_enter", "place_whisper", "place_whisper", "npc_talk", "place_say"].map((a) => done(a)) });
  const sent: [string, string, unknown][] = [
    ["＠かう>ヒノキの棒", "shop_purchase", { shop_type: "weapon", item_definition_id: "w1" }],
    ["@いどう＞銀行", "scene_enter", { destination: "bank" }],
    ["＠ほーむ", "scene_enter", { destination: "home" }],
    ["＠ささやき>まほこ ひみつ", "place_whisper", { recipient_name: "まほこ", text: "ひみつ" }],
    ["ひみつ＠ささやき>まほこ", "place_whisper", { recipient_name: "まほこ", text: "ひみつ" }],
    ["＠はなす", "npc_talk", {}],
    [" 値段は＠20Gかな ", "place_say", { text: " 値段は＠20Gかな " }],
  ];
  for (const [words] of sent) {
    await send(page, words);
    await expect(box(page)).toHaveValue("");
  }
  expect(commands(calls)).toEqual(sent.map(([, action, params]) => ({ action, params })));
});

test("the one thing a command is about is still named", async ({ page }) => {
  const sell = verb("うる", offer("shop_sell", "店にアイテム売却", { shop_type: { ...text, const: "weapon" }, item_instance_id: { ...text, const: "i1" } }, ["shop_type", "item_instance_id"], { shop_type: "weapon", item_instance_id: "i1" }));
  const holding = shop([sell, say], { scene: { location_id: "shop_weapon", kind: "facility", title: "武器屋", data: { sale_offer: { item_instance_id: "i1", name: "ヒノキの棒", payout: 10 } } as never } });
  const calls = await enterPlay(page, { [actionKey]: done("shop_sell", holding) }, holding);
  await box(page).fill("＠うる");
  await expect(picks(page)).toHaveText([/^ヒノキの棒/]);
  await send(page, "＠うる>ヒノキの棒");
  await expect(box(page)).toHaveValue("");
  expect(commands(calls)).toEqual([{ action: "shop_sell", params: { shop_type: "weapon", item_instance_id: "i1" } }]);
});

test("what is used at home is an item, what is kept at the ranch a monster", async ({ page }) => {
  const use = verb("つかう", offer("home_item_use", "つかう", { instance_id: text }, ["instance_id"]));
  const release = verb("わかれる", offer("farm_release", "わかれる", { instance_id: text }, ["instance_id"]));
  const home = town({ scene: { location_id: "home", kind: "facility", title: "ゆうしゃの家", data: { view: { private: { items: [{ instance_id: "i1", name: "やくそう", quantity: 1 }, { instance_id: "i2", name: "せいすい", quantity: 1 }] } } } }, available_actions: [use, say] });
  const farm = town({ scene: { location_id: "farm", kind: "facility", title: "牧場", data: { box_monsters: [{ id: "m1", custom_name: "ぷるん" }, { id: "m2", custom_name: "ころん" }] } as never }, available_actions: [release, say] });
  await enterPlay(page, { [contextKey]: { status: 200, json: farm } }, home);
  await box(page).fill("＠つかう");
  await expect(hint(page)).toHaveText("アイテムの候補：2件");
  await box(page).fill("");
  await page.locator("#play-reload").click();
  await box(page).fill("＠わかれる");
  await expect(hint(page)).toHaveText("モンスターの候補：2件");
});

test("the lists narrow while a command is typed, and give the other commands back", async ({ page }) => {
  await enterPlay(page);
  const actions = page.locator("#actions");
  await expect(actions).toBeVisible();
  await expect(page.locator("#say [type=submit]")).toHaveText("発言する");
  await box(page).fill("＠か");
  await expect(actions).toBeHidden();
  await expect(hint(page)).toHaveText("使えるコマンド：1件");
  await expect(picks(page)).toHaveText(["＠かう 店でアイテム購入"]);
  await box(page).fill("＠かう");
  await expect(picks(page)).toHaveText(["ヒノキの棒 20G", "竹の槍 60G"].map((row) => new RegExp(`^${row}`)));
  await expect(hint(page)).toHaveText("アイテムの候補：2件");
  await expect(page.locator("#say [type=submit]")).toHaveText("実行する");
  await box(page).fill("＠かう>斧");
  await expect(hint(page)).toHaveText("アイテムの候補に、同じものがありません。");
  await box(page).press("Escape");
  await expect(box(page)).toHaveValue("");
  await expect(actions).toBeVisible();
});

test("a choice is made with the keyboard alone and then sent", async ({ page }) => {
  const calls = await enterPlay(page, { [actionKey]: done("shop_purchase") });
  await box(page).fill("＠かう");
  await box(page).press("Enter"); // an unfinished command leads to its choices
  await expect(picks(page).first()).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(picks(page).nth(1)).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("ArrowUp");
  await expect(box(page)).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await expect(box(page)).toHaveValue("＠かう>竹の槍");
  await expect(hint(page)).toHaveText("送ると実行します。");
  expect(commands(calls)).toEqual([]);
  await page.locator("#say [type=submit]").click();
  await expect(box(page)).toHaveValue("");
  expect(commands(calls)).toEqual([{ action: "shop_purchase", params: { shop_type: "weapon", item_definition_id: "w2" } }]);
});

test("text that is no usable command is kept and never said, unless the player says so", async ({ page }) => {
  const calls = await enterPlay(page, { [actionKey]: done("place_say") });
  for (const [words, told] of [["＠かつ>ヒノキの棒", "ここでは使えないコマンドです。"], ["これ＠かう>ヒノキの棒", "まだ送っていません。コマンドは文の先頭に書いてください。"], ["ひみつ＠てがみ>まほこ", "まだ送っていません。コマンドは文の先頭に書いてください。"], ["＠はなす ねえ", "コマンドの後に、余分な文があります。"], ["＠ささやき>まほこ", "続けて「発言」を入れてください。"]]) {
    await send(page, words!);
    await expect(hint(page)).toHaveText(told!);
    await expect(box(page)).toHaveValue(words!);
  }
  expect(commands(calls)).toEqual([]);
  await box(page).fill("＠町娘 こんにちは");
  await page.getByRole("button", { name: "このまま発言する" }).click();
  await expect(box(page)).toHaveValue("");
  expect(commands(calls)).toEqual([{ action: "place_say", params: { text: "＠町娘 こんにちは" } }]);
});

test("a command that takes a password opens its form and keeps nothing typed after its name", async ({ page }) => {
  const calls = await enterPlay(page, { [actionKey]: done("password_change") });
  await box(page).pressSequentially("＠ぱすわーど>hunter2");
  await expect(box(page)).toHaveValue("＠ぱすわーど"); // each letter after the name is dropped
  await expect(hint(page)).toHaveText("フォームに入れて送ってください。");
  await expect(page.locator("#actions form:visible")).toHaveCount(1);
  await box(page).press("Enter");
  await expect(page.locator("#actions [name=current_password]")).toBeFocused();
  await page.locator("#actions [name=current_password]").fill("old-password-123");
  await page.locator("#actions [name=new_password]").fill("new-password-123");
  await page.keyboard.press("Enter");
  await expect(box(page)).toHaveValue(""); // the form took effect
  expect(commands(calls)).toEqual([{ action: "password_change", params: { current_password: "old-password-123", new_password: "new-password-123" } }]);
});

test("a password command chosen from the list takes no password either", async ({ page }) => {
  await enterPlay(page);
  await box(page).fill("＠ぱ");
  await picks(page).first().click();
  await box(page).focus();
  await page.keyboard.type("hunter2");
  await expect(box(page)).toHaveValue("＠ぱすわーど");
});

test("a keeper's special offer stands beside the command it is a case of", async ({ page }) => {
  const wishes = [["wish_exp", "つよくなりたい"], ["wish_gold", "おかねがほしい"]].map(([id, name]) => ({ id, name, description: "", realm: "heaven", available: true }));
  const wish = verb("ねがう", offer("god_wish", "神の願い・限界突破", { wish_id: { ...text, enum: ["wish_exp", "wish_gold", "wish_secret_maid"], "x-source": [{ list: "/scene/data/wishes", value: "id", label: ["name"] }] } }, ["wish_id"]));
  const maid: Action = { ...wish, label: "家にメイドを迎えたい", params_template: { wish_id: "wish_secret_maid" }, params_schema: { ...wish.params_schema, properties: { wish_id: { ...text, const: "wish_secret_maid" } } } };
  const heaven = town({ scene: { location_id: "god", kind: "facility", title: "天界", data: { wishes } as never }, available_actions: [wish, inspect[0]!, say] });
  const found: Reply = { status: 200, json: { success: true, action: "npc_inspect", result: { npc_name: "@神", dialogue: "…", private: true, offered_action: maid }, context: heaven } };
  const calls = await enterPlay(page, { [actionKey]: [found, done("god_wish", heaven)] }, heaven);
  await expect(page.locator("#actions").getByRole("button", { name: "つよくなりたい" })).toBeVisible();
  await send(page, "＠しらべる");
  await expect(box(page)).toHaveValue("");
  await expect(page.locator("#actions").getByRole("button", { name: "つよくなりたい" })).toBeVisible(); // the ordinary wishes stay
  await box(page).fill("＠ねがう");
  await expect(picks(page)).toHaveText([/^つよくなりたい/, /^おかねがほしい/]);
  await box(page).fill("＠");
  await picks(page).filter({ hasText: "メイド" }).click();
  await page.locator("#say [type=submit]").click();
  await expect(box(page)).toHaveValue("");
  expect(commands(calls).at(-1)).toEqual({ action: "god_wish", params: { wish_id: "wish_secret_maid" } });
});

test("a command drawn by its scene is opened by its label too", async ({ page }) => {
  const slot = verb("＄{bet}すろっと", offer("casino_slot", "カジノスロット", { bet: { type: "integer", enum: [1, 10] } }, ["bet"]));
  const casino = town({ scene: { location_id: "casino", kind: "facility", title: "カジノ", data: { coins: 50, menu: { slot_bet_rates: [1, 10] }, prizes: [], rooms: [] } as never }, available_actions: [slot, say] });
  const calls = await enterPlay(page, { [actionKey]: done("casino_slot", casino) }, casino);
  await box(page).fill("＠カジノスロット");
  await expect(picks(page)).toHaveText(["1", "10"]);
  await send(page, "＠カジノスロット>10");
  await expect(box(page)).toHaveValue("");
  expect(commands(calls)).toEqual([{ action: "casino_slot", params: { bet: 10 } }]);
});

test("during the wait speech is sent and a command stays until it can run", async ({ page }) => {
  const calls = await enterPlay(page, { [actionKey]: done("place_say", waiting(shop())), [contextKey]: { status: 200, json: shop() } }, waiting(shop()));
  await send(page, "まってるよ");
  await expect(box(page)).toHaveValue("");
  await send(page, "＠かう>ヒノキの棒");
  await expect(hint(page)).toHaveText("次の行動まで、コマンドは送れません。");
  await expect(page.locator("#timers li").first()).toHaveText(/^次の行動まで \d+ 秒$/);
  await send(page, "ひみつ＠ささやき>まほこ"); // the whisper waits as well, and is not said aloud
  await expect(box(page)).toHaveValue("ひみつ＠ささやき>まほこ");
  await box(page).fill("＠かう>ヒノキの棒");
  await page.locator("#play-reload").dispatchEvent("click");
  await expect(hint(page)).toHaveText("送ると実行します。");
  expect(commands(calls).map((c) => c.action)).toEqual(["place_say"]);
});

test("logging out is typed like any command, also during the wait and asleep", async ({ page }) => {
  const asleep = town({ scene: { kind: "activity", location_id: "sleep" }, character: { is_sleeping: true } });
  for (const [context, words] of [[shop(), "＠ろぐあうと"], [waiting(shop()), "@Log out"], [asleep, "＠ろぐあうと"]] as const) {
    const calls = await enterPlay(page, {}, context);
    await box(page).fill(words.slice(0, 3));
    await expect(picks(page).filter({ hasText: "ろぐあうと" })).toHaveCount(1);
    await send(page, words);
    await expect(page.locator("#login-form")).toBeVisible();
    expect(calls.filter((r) => r.method() === "DELETE")).toHaveLength(1);
    expect(commands(calls)).toEqual([]);
    await expect(box(page)).toHaveValue(""); // the text does not outlive the play it ended
    await page.unrouteAll();
    await speakIn(page, "English");
  }
});

/** Holds the replies to a request until told to let them go. */
const hold = async (page: Page, url: string) => {
  let go = (): void => {};
  const held = new Promise<void>((resolve) => (go = resolve));
  await page.route(url, async (route) => (await held, route.fallback()));
  return go;
};

test("an Enter while the screen is read again counts once it is there", async ({ page }) => {
  const calls = await enterPlay(page, { [contextKey]: { status: 200, json: shop() }, [actionKey]: ["place_say", "shop_purchase"].map((a) => done(a)) });
  for (const words of ["こんにちは", "＠かう>ヒノキの棒"]) {
    const go = await hold(page, "**/context");
    await page.locator("#play-reload").click();
    await send(page, words);
    await box(page).press("Enter");
    expect(commands(calls)).toHaveLength(words.startsWith("＠") ? 1 : 0);
    go();
    await expect(box(page)).toHaveValue("");
  }
  expect(commands(calls).map((c) => c.action)).toEqual(["place_say", "shop_purchase"]);
});

test("an Enter during a refresh is dropped when its text changed, its command is gone or the read failed", async ({ page }) => {
  const calls = await enterPlay(page, { [contextKey]: [{ status: 200, json: shop() }, { status: 200, json: shop([say]) }, { status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } }] });
  for (const [first, then, shows] of [["こんにちは", "こんにちはー", ""], ["＠かう>ヒノキの棒", "＠かう>ヒノキの棒", "ここでは使えないコマンドです。"], ["こんばんは", "こんばんは", ""]] as const) {
    const go = await hold(page, "**/context");
    await page.locator("#play-reload").click();
    await send(page, first);
    await box(page).fill(then);
    go();
    await expect(page.locator("#play-reload")).toBeEnabled();
    await expect(box(page)).toHaveValue(then);
    await expect(hint(page)).toHaveText(shows);
  }
  expect(commands(calls)).toEqual([]);
});

test("logging out drops an Enter that waited for a refresh, also when the logout fails", async ({ page }) => {
  const calls = await enterPlay(page, { [contextKey]: { status: 200, json: shop() }, [actionKey]: done("place_say"), "DELETE /sessions": { status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } } });
  const look = await hold(page, "**/context");
  const leave = await hold(page, "**/sessions");
  await page.locator("#names").getByRole("button", { name: "そのほか" }).click();
  await page.locator("#play-reload").click();
  await send(page, "こんにちは");
  await page.locator("#logout").click();
  const read = page.waitForResponse("**/context");
  look();
  await (await read).finished();
  leave();
  await expect(page.locator("#account-status")).toContainText("ログアウトできませんでした。");
  await expect(page.locator("#play-reload")).toBeEnabled();
  await expect(box(page)).toHaveValue("こんにちは");
  expect(commands(calls)).toEqual([]);
});

test("an Enter is dropped when 更新 counted but the screen could not be read", async ({ page }) => {
  const here = shop([...all, offer("presence_refresh", "更新")]);
  const stale: Reply = { status: 200, json: { success: true, action: "presence_refresh", result: {}, context: null, context_error: { code: "CONTEXT_REFRESH_FAILED", message: "x" } } };
  const calls = await enterPlay(page, { [actionKey]: [stale, done("place_say")], [contextKey]: { status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } } }, here);
  const go = await hold(page, "**/actions");
  await page.locator("#play-reload").click();
  await send(page, "こんにちは");
  go();
  await expect(page.locator("#play-status")).toContainText("ゲームの状態を読み込めませんでした。");
  await expect(page.locator("#play-reload")).toBeEnabled();
  await expect(box(page)).toHaveValue("こんにちは");
  expect(commands(calls).map((c) => c.action)).toEqual(["presence_refresh"]);
});

test("a second Enter never sends a command again, not even while its unknown result is looked up", async ({ page }) => {
  const calls = await enterPlay(page, { [actionKey]: "abort", [contextKey]: { status: 200, json: shop() } });
  const answer = await hold(page, "**/actions");
  const look = await hold(page, "**/context");
  await send(page, "＠かう>ヒノキの棒");
  await box(page).press("Enter");
  const lookup = page.waitForRequest("**/context");
  answer();
  await lookup;
  await box(page).press("Enter");
  look();
  await expect(page.locator("#play-status")).toHaveText(/^コマンドの結果を確認できませんでした。/);
  await expect(page.locator("#play-reload")).toBeEnabled();
  expect(commands(calls)).toHaveLength(1);
});

test("logging out by typing waits for no other request", async ({ page }) => {
  await enterPlay(page, { [actionKey]: done("place_say") });
  await hold(page, "**/actions");
  await send(page, "こんにちは");
  await send(page, "＠ろぐあうと");
  await expect(page.locator("#login-form")).toBeVisible();
});

test("the send button keeps the focus over the command it sent", async ({ page }) => {
  await enterPlay(page, { [actionKey]: done("npc_talk") });
  const go = await hold(page, "**/actions");
  await box(page).fill("＠はなす");
  const button = page.locator("#say [type=submit]");
  await button.focus();
  await page.keyboard.press("Enter");
  await expect(button).toBeDisabled();
  go();
  await expect(box(page)).toHaveValue("");
  await expect(button).toBeFocused();
});

test("the send button has a name where nobody can speak", async ({ page }) => {
  await enterPlay(page, {}, shop([enter]));
  await expect(page.locator("#say [type=submit]")).toHaveText("実行する");
});

test("a failed typed logout says so, and where nobody may leave it is no command", async ({ page }) => {
  const calls = await enterPlay(page, { "DELETE /sessions": { status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } } });
  await send(page, "＠ろぐあうと");
  await expect(page.locator("#account-status")).toContainText("ログアウトできませんでした。");
  await expect(page.locator("#playing")).toBeVisible();
  await page.unrouteAll();
  await speakIn(page, "English");
  const watching = await enterPlay(page, {}, town({ scene: { kind: "facility", location_id: "spectate" }, available_actions: [say] }));
  await expect(page.locator("#logout")).toBeHidden();
  await send(page, "＠ろぐあうと");
  await expect(hint(page)).toHaveText("ここでは使えないコマンドです。");
  expect([...calls, ...watching].filter((r) => r.method() === "DELETE")).toHaveLength(1);
});

test("a failed or unknown command keeps its text and is not sent again by itself", async ({ page }) => {
  const calls = await enterPlay(page, { [actionKey]: [{ status: 409, json: { error: { code: "INSUFFICIENT_GOLD", message: "x" }, context: shop() } }, "abort"], [contextKey]: { status: 200, json: shop() } });
  await send(page, "＠かう>竹の槍");
  await expect(page.locator("#play-status")).not.toBeEmpty();
  await expect(box(page)).toHaveValue("＠かう>竹の槍");
  await expect(page.locator("#play-reload")).toBeEnabled();
  await box(page).press("Enter");
  await expect(page.locator("#play-status")).toHaveText(/^コマンドの結果を確認できませんでした。/);
  await expect(box(page)).toHaveValue("＠かう>竹の槍");
  expect(commands(calls)).toHaveLength(2);
});

test("the last line sent comes back, and the box is emptied in one press", async ({ page }) => {
  await enterPlay(page, { [actionKey]: [done("place_say"), done("place_say")] });
  const again = page.locator("#say-again");
  await expect(again).toBeHidden();
  await send(page, "やあ");
  await expect(box(page)).toHaveValue("");
  await again.click();
  await expect(box(page)).toHaveValue("やあ");
  await again.click();
  await expect(box(page)).toHaveValue("");
  await box(page).press("ArrowUp");
  await expect(box(page)).toHaveValue("やあ");
});

test("the Enter that confirms a Japanese conversion sends nothing", async ({ page }) => {
  const calls = await enterPlay(page);
  await box(page).fill("こんにちは");
  const passed = await box(page).evaluate((input) => input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", keyCode: 229, bubbles: true, cancelable: true } as KeyboardEventInit)));
  expect(passed).toBe(false); // the browser's own submit is stopped
  expect(commands(calls)).toEqual([]);
});

test("the English view takes its own labels beside the ＠ names", async ({ page }) => {
  const calls = await play(page, shop(), { [actionKey]: [done("scene_enter"), done("shop_purchase")] });
  await send(page, "@go to>Bank");
  await expect(box(page)).toHaveValue("");
  await send(page, "@buy>竹の槍");
  await expect(box(page)).toHaveValue("");
  expect(commands(calls).map((c) => c.action)).toEqual(["scene_enter", "shop_purchase"]);
});

test("a battle's moves are commands of their own, with the target each one takes", async ({ page }) => {
  const act = verb("{operation}", offer("run_operation", "行動する", { run_id: { ...text, const: "r" }, version: { type: "integer", const: 1 }, command_id: text, operation: { ...text, enum: ["attack", "guard"] }, target_id: { ...text, enum: ["foe-a", "foe-b"] }, input: text }, ["run_id", "version", "command_id", "operation"], { run_id: "r", version: 1 }));
  act.params_schema = { ...act.params_schema, allOf: [{ if: { properties: { operation: { enum: ["guard"] } } }, then: { properties: { target_id: false, input: false } } }] };
  const actor = (id: string, name: string, enemy: boolean) => ({ id, name, team_id: "", hp: 5, max_hp: 5, hp_percent: 100, npc: enemy, enemy, leader: false });
  const operations = [["attack", "こうげき"], ["guard", "ぼうぎょ"]].map(([operation, name]) => ({ operation, name, kind: "battle", mp_cost: 0, submittable: true }));
  const fight = town({ scene: { location_id: "adventure", kind: "activity", title: "たたかい", data: { activities: [], run: { run_id: "r", version: 1, round: 1, speed: 3, actors: [actor("me", "ゆうしゃ", false), actor("foe-a", "スライムA", true), actor("foe-b", "スライムB", true)], boxes: [], operations, ready_at: "2026-12-16T00:00:00Z", server_time: "2026-12-16T00:00:00Z" } } as never }, available_actions: [act, say] });
  const calls = await enterPlay(page, { [actionKey]: [done("run_operation", fight), done("run_operation", fight), done("run_operation", fight)] }, fight);
  await box(page).fill("＠こうげき>");
  await expect(picks(page)).toHaveText(["スライムA", "スライムB"]);
  for (const words of ["＠こうげき>スライムB", "＠こうげき", "＠ぼうぎょ"]) {
    await send(page, words);
    await expect(box(page)).toHaveValue("");
  }
  const sent = commands(calls).map((c) => c.params as Record<string, unknown>);
  expect(sent.map(({ operation, target_id }) => [operation, target_id])).toEqual([["attack", "foe-b"], ["attack", undefined], ["guard", undefined]]);
  expect(new Set(sent.map((p) => p.command_id)).size).toBe(3);
});

const person = (name: string, kind: "character" | "npc" = "character") => ({ kind, name, color: "", icon: "", icon_url: "", aura_effect: 0 });
const who = (page: Page, name: string) => page.locator("#members .who, #foes .who").filter({ hasText: name });
const visit = verb("ほーむ", offer("scene_home", "ほーむ", { owner_name: text }, ["owner_name"]), "navigation");
const crowded = shop([...all, visit], { scene: { members: [person("@ブッキー", "npc"), person("ゆうしゃ"), person("まほこ")], place_log: [{ occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "character", name: "ナイト", color: "", text: "やあ", private: false }], data: { products: [], items: products, batch_items: [], held: [] } as never } });

test("a listed thing is written into the box and bought only by sending", async ({ page }) => {
  const calls = await enterPlay(page, { [actionKey]: [done("shop_purchase"), done("scene_enter")] });
  await page.locator("#actions").getByRole("button", { name: /^竹の槍/ }).click();
  await expect(box(page)).toHaveValue("＠かう>竹の槍");
  await expect(hint(page)).toHaveText("送ると実行します。");
  expect(commands(calls)).toEqual([]);
  await page.locator("#say [type=submit]").click();
  await expect(box(page)).toHaveValue("");
  await openName(page, "いどう");
  await page.locator("#actions").getByRole("button", { name: "銀行" }).click(); // moving needs no second press
  await expect.poll(() => commands(calls)).toEqual([
    { action: "shop_purchase", params: { shop_type: "weapon", item_definition_id: "w2" } },
    { action: "scene_enter", params: { destination: "bank" } },
  ]);
});

test("a command that cannot be taken back waits for the send button", async ({ page }) => {
  const leave = verb("だったい", offer("guild_leave", "だったい"), "guild");
  const calls = await enterPlay(page, { [actionKey]: done("guild_leave", shop([leave, say])) }, shop([leave, say]));
  await page.locator("#names").getByRole("button", { name: "だったい" }).click();
  await expect(box(page)).toHaveValue("＠だったい");
  expect(commands(calls)).toEqual([]);
  await page.locator("#say [type=submit]").click();
  await expect.poll(() => commands(calls)).toEqual([{ action: "guild_leave", params: {} }]);
});

test("pressing someone starts a whisper and offers what else can be done", async ({ page, isMobile }) => {
  const calls = await enterPlay(page, { [actionKey]: [done("place_whisper", crowded), done("scene_home", crowded)] }, crowded);
  await who(page, "まほこ").click();
  await expect(box(page)).toHaveValue("＠ささやき>まほこ ");
  await expect(picks(page)).toHaveText(["＠ささやき", "＠しらべる", "＠ほーむ"]);
  await expect(picks(page).first()).toHaveAttribute("aria-pressed", "true");
  if (isMobile) await expect(box(page)).not.toBeFocused(); // no keyboard over the choices
  await box(page).fill("＠ささやき>まほこ ひみつ");
  await box(page).press("Enter");
  await expect(box(page)).toHaveValue("");
  await who(page, "まほこ").click();
  await picks(page).nth(2).click(); // a visit is a move
  await expect.poll(() => commands(calls)).toEqual([
    { action: "place_whisper", params: { recipient_name: "まほこ", text: "ひみつ" } },
    { action: "scene_home", params: { owner_name: "まほこ" } },
  ]);
});

test("a pressed name completes the command being written, and never replaces words", async ({ page }) => {
  const calls = await enterPlay(page, { [actionKey]: [done("player_inspect", crowded), done("place_whisper", crowded)] }, crowded);
  await box(page).fill("＠しらべる>");
  await who(page, "まほこ").click(); // looking needs no second press
  await expect.poll(() => commands(calls)).toEqual([{ action: "player_inspect", params: { target_character_name: "まほこ" } }]);
  await box(page).fill("ひみつ");
  await page.locator("#place-log .who").click(); // also from the log
  await expect(box(page)).toHaveValue("ひみつ＠ささやき>ナイト");
  await page.locator("#say [type=submit]").click();
  await expect.poll(() => commands(calls).at(-1)).toEqual({ action: "place_whisper", params: { recipient_name: "ナイト", text: "ひみつ" } });
  await box(page).fill("ひみつ");
  await who(page, "@ブッキー").click();
  await expect(box(page)).toHaveValue("ひみつ");
  await box(page).fill("");
  await who(page, "@ブッキー").click();
  await expect(box(page)).toHaveValue("＠はなす");
  await expect(picks(page)).toHaveText(["＠はなす", "＠しらべる"]);
  await who(page, "ゆうしゃ").click(); // oneself
  await expect(box(page)).toHaveValue("＠しらべる>ゆうしゃ");
});

test("everyone present is pressed by keyboard too", async ({ page }) => {
  await enterPlay(page, {}, crowded);
  await who(page, "まほこ").focus();
  await page.keyboard.press("Enter");
  await expect(box(page)).toHaveValue("＠ささやき>まほこ ");
});

test("pressing a foe attacks it, by any name, and another one takes its place", async ({ page }) => {
  const act = verb("{operation}", offer("run_operation", "行動する", { run_id: { ...text, const: "r" }, version: { type: "integer", const: 1 }, command_id: text, operation: { ...text, enum: ["magic", "attack"] }, target_id: { ...text, enum: ["foe-a", "foe-b"] } }, ["run_id", "version", "command_id", "operation"], { run_id: "r", version: 1 }), "adventure");
  const actor = (id: string, name: string, enemy: boolean) => ({ id, name, team_id: "", hp: 5, max_hp: 5, hp_percent: 100, npc: enemy, enemy, leader: false });
  const operations = [["magic", "メラ"], ["attack", "こうげき"]].map(([operation, name]) => ({ operation, name, kind: "battle", mp_cost: 0, submittable: true }));
  const fight = town({ scene: { location_id: "adventure", kind: "activity", title: "たたかい", place_log: [{ occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "npc", name: "@スライムA", color: "", text: "＠こうげき", private: false }], data: { activities: [], run: { run_id: "r", version: 1, round: 1, speed: 3, actors: [actor("me", "ゆうしゃ", false), actor("foe-a", "スライムA", true), actor("foe-b", "a > b ＠c", true)], boxes: [], operations, ready_at: "2026-12-16T00:00:00Z", server_time: "2026-12-16T00:00:00Z" } } as never }, available_actions: [act, say] });
  const calls = await enterPlay(page, { [actionKey]: [done("run_operation", fight), done("run_operation", fight)] }, fight);
  await page.locator("#place-log .who").click(); // the log's @スライムA is the foe of that name
  await expect(box(page)).toHaveValue("＠こうげき>スライムA");
  await who(page, "a > b ＠c").click();
  await expect(box(page)).toHaveValue("＠こうげき>a > b ＠c");
  await page.locator("#say [type=submit]").click();
  await expect(box(page)).toHaveValue("");
  await box(page).fill("＠メラ");
  await who(page, "スライムA").click();
  await page.locator("#say [type=submit]").click();
  await expect(box(page)).toHaveValue("");
  expect(commands(calls).map(({ params }) => [(params as Record<string, unknown>).operation, (params as Record<string, unknown>).target_id])).toEqual([["attack", "foe-b"], ["magic", "foe-a"]]);
});

test("collecting money at the Depot is written and sent like any other command", async ({ page }) => {
  const withdraw = verb("ひきだす", offer("depot_withdraw", "ひきだす", { item_id: text }, []), "economy");
  const depot = town({ scene: { location_id: "depot", kind: "facility", title: "預かり所", data: { items: [{ id: "i1", definition_id: "item-001", name: "やくそう", custom_name: "", quantity: 1, enhancement_level: 0 }], pending_remittances: [{ amount: 5 }], item_count: 1, capacity: 5, ex_depot: 0 } as never }, available_actions: [withdraw, say] });
  const calls = await enterPlay(page, { [actionKey]: done("depot_withdraw", depot) }, depot);
  await page.locator("#actions").getByRole("button").first().click();
  await expect(box(page)).toHaveValue("＠ひきだす");
  await page.locator("#say [type=submit]").click();
  await expect(box(page)).toHaveValue("");
  expect(commands(calls)).toEqual([{ action: "depot_withdraw", params: {} }]);
});

test("words already written survive every press", async ({ page }) => {
  await enterPlay(page, {}, crowded);
  await box(page).fill("ひみつ");
  await page.locator("#place-log .who").click();
  await who(page, "まほこ").click();
  await expect(box(page)).toHaveValue("ひみつ＠ささやき>まほこ"); // the wrong person was pressed first
  for (const words of ["これ＠かう>ヒノキの棒", "＠町娘 こんにちは"]) {
    await box(page).fill(words);
    await who(page, "@ブッキー").click();
    await expect(box(page)).toHaveValue(words);
  }
});

test("a refresh keeps what was pressed and drops what is no longer offered", async ({ page }) => {
  const odd = { ...products[1]!, id: "w3", name: "竹の槍", select_params: { target_kind: "item", target_id: "w3" }, purchase_params: { item_definition_id: "w3" } };
  const stall = (actions = [buy, whisper, ...inspect, visit, say]) => shop(actions, { scene: { members: [person("まほこ")], data: { items: [...products, odd], batch_items: [], held: [] } as never } });
  const calls = await enterPlay(page, { [actionKey]: done("shop_purchase", stall()), [contextKey]: [{ status: 200, json: { ...stall(), scene: { ...stall().scene, title: "べつの名前" } } }, { status: 200, json: stall([whisper, ...inspect, say]) }, { status: 200, json: stall([say]) }] }, stall());
  const refresh = async () => {
    const read = page.waitForResponse((r) => r.url().endsWith("/context"));
    await page.locator("#play-reload").dispatchEvent("click");
    await read;
    await expect(page.locator("#play-reload")).toBeEnabled();
  };
  await openName(page, "かう");
  await page.locator("#actions").getByRole("button", { name: /^竹の槍/ }).last().click();
  await refresh();
  await expect(hint(page)).toHaveText("送ると実行します。");
  await page.locator("#say [type=submit]").click();
  await expect(box(page)).toHaveValue("");
  expect(commands(calls)).toEqual([{ action: "shop_purchase", params: { shop_type: "weapon", item_definition_id: "w3" } }]);
  await who(page, "まほこ").click();
  await expect(picks(page)).toHaveCount(3);
  await refresh();
  await expect(picks(page)).toHaveText(["＠ささやき", "＠しらべる"]);
  await expect(picks(page).first()).toHaveAttribute("aria-pressed", "true");
  await refresh();
  await expect(picks(page).filter({ hasText: "しらべる" })).toHaveCount(0);
});

test("during the wait a press writes its command as at any time", async ({ page }) => {
  await enterPlay(page, {}, waiting(crowded));
  await who(page, "@ブッキー").click();
  await expect(box(page)).toHaveValue("＠はなす");
  await expect(hint(page)).toHaveText("次の行動まで、コマンドは送れません。");
  await who(page, "まほこ").click(); // what a press wrote, the next press replaces
  await expect(box(page)).toHaveValue("＠ささやき>まほこ ");
});
