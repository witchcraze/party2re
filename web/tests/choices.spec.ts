import { expect, test } from "@playwright/test";
import { actionKey, back, bank, commands, contextKey, markup, offer, play, town, type Action, type Context, type Reply, openName, logOut } from "./support";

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
    await expect(page.getByRole("group", { name: "Trade" }).getByRole("button")).toHaveText(["ふくびき券 5 pt", `${markup} 9 pt`]);
    await page.getByRole("button", { name: markup }).click();
    await expect(page.locator("#play-reload")).toBeEnabled();
    await openName(page, "Apply seal");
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
    await expect(page.locator("#play-status")).toHaveText("Enter a valid skill name.");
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
    const fields = [{ key: "hobby", label: "趣味", value: markup }, { key: "site", label: "お気に入りのサイト", value: "https://example.com" }, { key: "boast", label: "自慢", value: "" }, { key: "later", label: "あたらしい項目", value: "" }];
    const profile = at("home_profile", { parent: "home", owner_id: "char-1", fields }, update);
    const calls = await play(page, profile, { [actionKey]: [rejected("PROFILE_FIELD_INVALID", profile), ok(profile)], [contextKey]: { status: 200, json: profile } });
    await expect(page.locator("#actions form")).toHaveCount(0); // the place opens on what is written
    await page.locator("#names button").first().click();
    const form = page.getByRole("group", { name: "Profile" });
    await expect(form.locator("label span")).toHaveText(["Hobbies", "Recommended site", "Proud of", "あたらしい項目"]);
    await expect(form.getByLabel("Hobbies")).toHaveValue(markup);

    await form.getByLabel("Recommended site").fill("");
    await form.getByLabel("Proud of").fill("a;b");
    await page.locator("#actions form button").click();
    await expect(page.locator("#play-status")).toHaveText("A profile field contains characters that cannot be used.");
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
    const market = at("fleamarket", { listings: [], depot_items: [{ id: "i-1", name: "やくそう", quantity: 3, payout: 5 }, { id: "i-2", name: "こんぼう", quantity: 1, payout: 25 }] }, list);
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
    await expect(page.locator("#names button")).toHaveText(["Complete request", "Back", "More"]); // no sowing
    await openName(page, "Complete request");
    await expect.poll(() => commands(calls)).toEqual([{ action: "helper_complete", params: {} }]);
  });

  test("a narrowed list keeps the rows the server accepts, labelled by its scene", async ({ page }) => {
    const kick = offer("casino_room_action", "行動", { room_id: { type: "string", const: "r-1" }, action: text }, ["room_id", "action"], { room_id: "r-1" });
    const bet = offer("casino_slot", "スロット", { bet: { type: "integer", enum: [1, 10] } }, ["bet"]);
    // Another facility's view, so the generic controls draw both commands.
    await play(page, at("medal", { casino: { controls: { actions: ["call", "fold"] } }, menu: { slot_bet_rates: [1, 10, 100] } }, kick, bet));
    await expect(page.locator("#actions button")).toHaveText(["Continue", "Fold"]);
    await openName(page, "Play slots");
    await expect(page.locator("#actions button")).toHaveText(["1", "10"]);
  });

  test("wallpapers and marks are shown and typed by name, and sent by asset ID", async ({ page }) => {
    const paper = offer("guild_wallpaper", "かべがみ", { wallpaper: text }, ["wallpaper"]);
    const mark = offer("guild_mark", "まーく", { mark: text }, ["mark"]);
    const guild = at("join_guild", { affiliation: null, guilds: [], wallpapers: [{ wallpaper: "bg_farm", name: "farm", price: 5000 }], marks: [{ mark: "mark_012", name: "12" }] }, paper, mark);
    const calls = await play(page, guild, { [actionKey]: ok(guild) });
    await expect(page.locator("#actions button")).toHaveText(["farm 5000G"]);
    for (const typed of ["＠かべがみ>farm", "＠まーく>12"]) {
      await page.locator("#say-text").fill(typed);
      await page.locator("#say-text").press("Enter");
      await expect(page.locator("#say-text")).toHaveValue("");
    }
    expect(commands(calls)).toEqual([
      { action: "guild_wallpaper", params: { wallpaper: "bg_farm" } },
      { action: "guild_mark", params: { mark: "mark_012" } },
    ]);
  });

  test("a stored tool asks for its own recipient, destination or job by name", async ({ page }) => {
    const skill = "job-50-entry-7";
    const source = [{ list: "/scene/data/run/operations/*/stored_tools/*/inputs", value: "value", label: ["name"] }, "player"];
    const own = { "item-001": ["hero", "ally"], "item-150": ["1", "2"], "item-168": ["job-03"], "item-066": [] };
    const act = offer("run_operation", "行動する", { operation: { ...text, enum: ["attack", skill] }, target_id: { ...text, enum: ["hero", ...Object.keys(own)] }, input: { ...text, "x-source": source } }, ["operation"]);
    const stored = { operation: { enum: [skill] } };
    Object.assign(act.params_schema, {
      allOf: [
        ...Object.entries(own).map(([id, values]) => ({ if: { properties: { ...stored, target_id: { enum: [id] } }, required: ["target_id"] }, then: { properties: { input: values.length > 0 && { enum: values } } } })),
        { if: { properties: { ...stored, target_id: false } }, then: { properties: { input: false } } },
        { if: { properties: stored }, then: { properties: { target_id: { enum: Object.keys(own) } } } },
        { if: { properties: stored }, else: { properties: { target_id: { enum: ["hero"] }, input: { "x-source": "player" } } } },
      ],
    });
    const named = (value: string, name: string) => ({ value, name });
    const stored_tools = [
      { item_id: "item-001", name: "薬草", inputs: [named("hero", "Hero"), named("ally", markup)] },
      { item_id: "item-150", name: "ルーラの魔術書", inputs: [named("1", "1階"), named("2", "2階")] },
      { item_id: "item-168", name: "メモリー", inputs: [named("job-03", "騎士")] },
      { item_id: "item-066", name: "とびら" },
    ];
    const operations = [{ operation: "attack", name: "Attack" }, { operation: skill, name: "アイテムアラカルト", stored_tools }];
    const scene = at("adventure", { run: { actors: [{ id: "hero", name: "Hero" }], operations } }, act);
    const calls = await play(page, scene, { [actionKey]: ok(scene) });
    const target = page.locator("select[name=target_id]");
    const input = page.locator("#actions [name=input]");
    await expect(target.locator("option")).toHaveText(["", "Hero"]);
    await expect(page.locator("#actions datalist")).toHaveCount(0); // another operation's words get no samples
    await target.selectOption("hero");
    await page.locator("select[name=operation]").selectOption(skill);
    await expect(target).toHaveValue("");
    await expect(input).toHaveCount(0); // nothing to ask before a tool is chosen
    const choose = async (tool: string, choices: string[]) => {
      await target.selectOption({ label: tool });
      await expect(page.locator("select[name=input] option")).toHaveText(["", ...choices]);
    };
    await choose("メモリー", ["騎士"]);
    await choose("ルーラの魔術書", ["1階", "2階"]);
    await target.selectOption({ label: "とびら" });
    await expect(input).toHaveCount(0);
    await choose("薬草", ["Hero", markup]);
    await input.selectOption({ label: markup });
    await page.locator("#actions form button").click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "run_operation", params: { operation: skill, target_id: "item-001", input: "ally" } }]);
  });

  test("a typed-target operation lets the player type an item name while other operations choose from the list", async ({ page }) => {
    const sense = "job-78-entry-1";
    const source = [
      { list: "/scene/data/run/actors", value: "id", label: ["name"] },
      { list: "/scene/data/run/boxes", value: "id", label: ["name"] },
      "player",
    ];
    const act = offer("run_operation", "行動する", { operation: { ...text, enum: ["attack", sense] }, target_id: { ...text, "x-source": source } }, ["operation"]);
    Object.assign(act.params_schema, {
      allOf: [{ if: { properties: { operation: { enum: [sense] } } }, else: { properties: { target_id: { enum: ["hero", "box-1"] } } } }],
    });
    const scene = at("adventure", {
      run: {
        actors: [{ id: "hero", name: "Hero" }],
        boxes: [{ id: "box-1", name: "普通の宝箱A" }],
        operations: [{ operation: "attack", name: "Attack" }, { operation: sense, name: "トレハンのかん" }],
      },
    }, act);
    const calls = await play(page, scene, { [actionKey]: ok(scene) });
    await expect(page.locator("select[name=target_id] option")).toHaveText(["", "Hero", "普通の宝箱A"]);
    await page.locator("select[name=operation]").selectOption(sense);
    const target = page.locator("#actions input[name=target_id]");
    await expect(page.locator("#actions datalist option")).toHaveCount(2);
    await target.fill("薬草");
    await page.locator("#actions form button").click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "run_operation", params: { operation: sense, target_id: "薬草" } }]);
    await page.locator("select[name=operation]").selectOption("attack");
    await expect(page.locator("select[name=target_id]")).toHaveCount(1);
  });

  test("an operation's text is typed, with the listed values as samples", async ({ page }) => {
    const act = offer("run_operation", "行動する", { operation: { type: "string", enum: ["ＭＰ５"] }, input: text }, ["operation"]);
    const run = (inputs?: unknown[]) => at("adventure", { run: { operations: [{ operation: "ＭＰ５", name: "ＭＰ５", inputs }] } }, act);
    const calls = await play(page, run(), { [actionKey]: ok(run([{ value: "job-06", name: "魔法使い" }])) });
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
    await openName(page, "Change password");
    await expect(page.locator("#actions input[type=password]")).toHaveCount(2);
    await openName(page, "Change color");
    const field = page.locator("#actions input[name=color]");
    await expect(page.locator(`datalist#${await field.getAttribute("list")} option`)).toHaveAttribute("value", "#FF3333");
    await field.fill("#123456");
    await field.press("Enter");
    await expect.poll(() => commands(calls)).toEqual([{ action: "home_color", params: { color: "#123456" } }]);
    await expect(page.locator("#play-reload")).toBeEnabled();
    await openName(page, "Change password");
    await page.locator("#actions input[type=password]").first().fill("typed but never sent");
    await logOut(page);
    await expect(page.getByRole("button", { name: "@Log in" })).toBeVisible();
    await expect(page.locator("#actions input")).toHaveCount(0);
  });
});
