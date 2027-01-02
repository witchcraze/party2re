import { expect, test, type Page } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { actionKey, commands, contextKey, markup, offer, play, town, type Action, type Context, type Reply, speakIn, openName } from "./support";

test.describe("Town district", () => {
  test.use({ locale: "en-US" });

  test("＠たてる and ＠みせ choose a listed house style and keep the templated town", async ({ page }) => {
    const style = { house_style: { type: "string" }, town_id: { type: "string" } };
    const build = offer("house_build", "たてる", style, ["house_style", "town_id"], { town_id: "town1" });
    const store = offer("store_build", "みせ", style, ["house_style", "town_id"], { town_id: "town1" });
    const terms = { price: 500, cycle_days: 5 };
    const district = town({
      scene: {
        location_id: "town1",
        kind: "facility",
        title: "メケメケ村",
        data: { parent: "town", houses: [], stores: [], town: { id: "town1", name: "メケメケ村", max_houses: 10, house_styles: ["001", "002"], ...terms }, store_terms: { max_stores: 5, house_styles: ["003"], ...terms } },
      },
      available_actions: [build, store],
    });
    const calls = await play(page, district, { [actionKey]: { status: 200, json: { success: true, action: "house_build", result: {}, context: district } } });
    await expect(page.locator("#actions input")).toHaveCount(0);
    await expect(page.getByRole("group", { name: "Build house" }).getByRole("button")).toHaveText(["001", "002"]);
    await openName(page, "Build store");
    await expect(page.getByRole("group", { name: "Build store" }).getByRole("button")).toHaveText(["003"]);
    await openName(page, "Build house");
    await page.getByRole("group", { name: "Build house" }).getByRole("button", { name: "002" }).click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "house_build", params: { house_style: "002", town_id: "town1" } }]);
  });

  test("＠ほーむ visits a home by owner name and by choosing a town house", async ({ page }) => {
    const visitHome = offer("scene_home", "ほーむ", { owner_name: { type: "string", "x-source": "player" } }, ["owner_name"]);
    const at = "2026-12-16T12:00:00Z";
    const terms = { price: 500, cycle_days: 5, house_styles: [] };
    const district = town({
      scene: {
        location_id: "town1",
        kind: "facility",
        title: "メケメケ村",
        data: {
          parent: "town",
          houses: [{ character_id: "char-2", owner_name: "となり", town_id: "town1", house_style: "001", expires_at: at }],
          stores: [],
          town: { id: "town1", name: "メケメケ村", max_houses: 10, ...terms },
          store_terms: { max_stores: 5, ...terms },
        },
      },
      available_actions: [visitHome],
    });
    const visited = town({
      scene: { location_id: "home", kind: "subject", title: "となりの家", subject: { target_kind: "home", target_id: "char-2" }, data: {} as never },
      available_actions: [visitHome],
    });
    const calls = await play(page, district, {
      [actionKey]: [
        { status: 200, json: { success: true, action: "scene_home", result: {}, context: visited } },
        { status: 200, json: { success: true, action: "scene_home", result: {}, context: visited } },
      ],
    });

    // Clicking a listed town house visits that owner's home by name.
    await page.getByRole("group", { name: "Visit home" }).getByRole("button", { name: "となり" }).click();
    await expect(page.locator("#scene-title")).toHaveText("となりの家");

    // Typing another owner's name in the ＠ほーむ form visits by owner_name.
    await page.getByLabel("Owner").fill("ともだち");
    await page.locator("#actions form.action button").click();

    await expect.poll(() => commands(calls)).toEqual([
      { action: "scene_home", params: { owner_name: "となり" } },
      { action: "scene_home", params: { owner_name: "ともだち" } },
    ]);
  });
});

test.describe("Guilds, contest and stores", () => {
  type Schemas = components["schemas"];
  const id = { type: "string" };
  const at = "2026-12-16T12:00:00Z";
  const page_ = { mode: "offset", offset: 0, limit: 20, next: null } as const;
  const scene = (kind: "facility" | "subject", location_id: string, data: unknown, ...available_actions: Action[]) =>
    town({ scene: { location_id, kind, title: location_id, data, ...(kind === "subject" && { subject: { target_kind: "x", target_id: "x" } }) } as never, available_actions });
  const ok = (action: string, context: Context): Reply => ({ status: 200, json: { success: true, action, result: {}, context } });
  const rows = (page: Page, nth = 0) => page.locator("#scene-details table").nth(nth).locator("tr").evaluateAll((lines) => lines.map((line) => [...line.children].map((cell) => cell.textContent)));
  const inert = async (page: Page) => expect(await page.evaluate(() => (window as { pwned?: unknown }).pwned)).toBeUndefined();

  const guild: Schemas["Guild"] = { id: "g1", name: markup, color: "#33CCFF", leader_character_id: "char-1", points: 70, notice: "今夜<b>集合</b>", bgimg: "", mark: "0", last_active_at: at, created_at: at, updated_at: at };
  const boss: Schemas["GuildMemberView"] = { character_id: "char-1", name: "ゆうしゃ", title: "ギルマス", role: "leader", pending: false };
  const applicant: Schemas["GuildMemberView"] = { character_id: "char-2", name: "しんじん", title: "参加申請中", role: "member", pending: true };
  const view: Schemas["GuildView"] = { guild, members: [boss, applicant], decorations: [] };
  const association: Schemas["GuildAssociationSceneData"] = { parent: "town", affiliation: null, guilds: [guild], page: page_, marks: [], wallpapers: [], creation_fee: 5000 };
  const room: Schemas["GuildRoomSceneData"] = { parent: "town", view, is_leader: true, assignable: [applicant], color_samples: [] };
  const assign = offer("guild_assign", "あたえる", { member_id: id, title: id }, ["member_id", "title"]);

  const capture = (title: string): Schemas["ScreenshotCapture"] => ({
    title,
    members: [
      { kind: "character", name: markup, color: "red;background:url(javascript:1)", icon: "", icon_url: "javascript:window.pwned=1", aura_effect: 0 },
      { kind: "character", name: "モデル", color: "#ff0000", icon: "", icon_url: "https://i.imgur.com/AbCdE12.gif", aura_effect: 0 },
    ],
    logs: [{ occurred_at: at, speaker_kind: "character", name: markup, color: "#ff0000", text: markup }],
  });
  const photo = (id: string): Schemas["ContestPhoto"] => ({ id, character_id: "char-1", capture: capture("交流広場"), created_at: at, updated_at: at });
  const round: Schemas["ContestContestRound"] = { round: 3, status: "active", start_time: at, end_time: "2026-12-20T09:05:00Z", created_at: at, updated_at: at };
  const hall: Schemas["ContestSceneData"] = {
    parent: "town", active_round: round, preparing_round: null, entry_count: 1, min_entries: 5, is_postponed: true, active_entries: [{ id: "e1", title: "ゆうやけ", capture: capture("海") }], photos: [photo("p2"), photo("p1")],
  };

  const shop: Schemas["Store"] = { id: "s1", character_id: "char-2", town_id: "town1", store_name: "ねこや", house_style: "001", wallpaper: "", expires_at: "2026-12-20T09:05:00Z", created_at: at, updated_at: at };
  const sale = (slot_number: number, item_name: string, terms: Partial<Schemas["StoreSale"]>): Schemas["StoreSale"] => ({
    id: `sale-${slot_number}`, store_id: "s1", character_id: "char-2", slot_number, item_definition_id: "x", item_name, quantity: 1, enhancement_level: 0, sale_type: "gold", price: 0, wish_item_name: "", created_at: at, ...terms,
  });
  const inside = (is_owner: boolean, empty = false): Schemas["StoreSceneData"] => ({
    parent: "town1", is_owner, depot_items: [], wallpapers: [], furniture: [],
    details: { store: shop, owner_name: markup, interiors: [], max_sales: 10, gold_sales: empty ? [] : [sale(1, "やくそう", { price: 15 })], barter_sales: empty ? [] : [sale(2, "こんぼう", { sale_type: "barter", wish_item_name: "せいすい" })] },
  });
  const selectSale = { sale_id: id };
  const buy = offer("store_buy", "かう", { ...selectSale, store_id: id }, ["sale_id", "store_id"], { store_id: "s1" });
  const trade = offer("store_trade", "こうかん", { ...selectSale, store_id: id }, ["sale_id", "store_id"], { store_id: "s1" });

  test.use({ locale: "en-US", timezoneId: "UTC" });

  test("a guild is chosen from the list, then applied to with its roster in view", async ({ page }) => {
    const select = offer("scene_select", "えらぶ", { target_kind: id, target_id: id }, ["target_kind", "target_id"], { target_kind: "guild" });
    const apply = { ...offer("guild_apply", "さんか", { guild_id: id }, ["guild_id"], { guild_id: "g1" }), verb: "さんか", category: "guild" };
    const found = offer("guild_create", "つくる", { name: { type: "string" } }, ["name"]);
    const selected = scene("subject", "join_guild", { ...association, guilds: [], selected: view }, found, apply);
    const calls = await play(page, scene("facility", "join_guild", association, select), { [actionKey]: [ok("scene_select", selected), ok("guild_apply", selected)] });
    expect(await rows(page)).toEqual([["Name", "Points", "Message"], [markup, "70", "今夜<b>集合</b>"]]);
    await expect(page.locator("#actions p")).toHaveText("Founding a guild: 5000G");
    await page.locator("#actions button", { hasText: "onerror" }).click();
    await expect(page.locator("#scene-details h4")).toHaveText(markup);
    await expect(page.locator("#scene-details h4 bdi")).toHaveCSS("color", "rgb(51, 204, 255)");
    expect(await rows(page)).toEqual([["Name", "Role"], ["ゆうしゃ", "ギルマス"], ["しんじん", "Applied to join"]]);
    await expect(page.locator("#names button").first()).toHaveText("Apply to join"); // open at once, before founding another
    await expect(page.locator("#actions form")).toHaveCount(0);
    await page.getByRole("group", { name: "Apply to join" }).getByRole("button").click();
    await expect(page.locator("#say-text")).toHaveValue(/^＠さんか/); // written first, sent by the second press
    expect(commands(calls)).toHaveLength(1);
    await page.locator("#say [type=submit]").click();
    await expect.poll(() => commands(calls)).toEqual([
      { action: "scene_select", params: { target_kind: "guild", target_id: "g1" } },
      { action: "guild_apply", params: { guild_id: "g1" } },
    ]);
    await expect(page.locator("#scene-details img:not([src^=\"/assets/images/\"]), #actions img:not([src^=\"/assets/images/\"])")).toHaveCount(0);
    await inert(page);
  });

  test("the guild master admits an applicant from the room", async ({ page }) => {
    const there = scene("facility", "guild", room, assign);
    const calls = await play(page, there, { [actionKey]: ok("guild_assign", there) });
    await expect(page.locator("#scene-details p")).toHaveText(["70 points", "今夜<b>集合</b>"]);
    await expect(page.locator("#actions p")).toHaveText(["Applied to join: しんじん", /追放/]);
    await expect(page.locator("#actions option")).toHaveText(["しんじん 参加申請中"]);
    await page.getByLabel("Role").fill("見習い");
    await page.locator("#actions form button").click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "guild_assign", params: { member_id: "char-2", title: "見習い" } }]);
  });

  test("an application is told and opens the way to answer it, but never takes a form from under the master's hands", async ({ page }) => {
    const callout = offer("guild_callout", "よびかける", { text: id }, ["text"]);
    const quiet = scene("facility", "guild", { ...room, assignable: [{ ...applicant, pending: false, title: "隊長" }] }, callout, assign);
    const asked = scene("facility", "guild", room, callout, assign);
    await play(page, quiet, { [contextKey]: [quiet, asked, quiet, asked].map((json) => ({ status: 200, json })) });
    const pressed = page.locator("#names [aria-pressed=true]");
    const reload = async () => {
      const read = page.waitForResponse((r) => r.url().endsWith("/context"));
      await page.locator("#play-reload").dispatchEvent("click"); // as an automatic refresh, without moving the focus
      await read;
      await expect(page.locator("#play-reload")).toBeEnabled();
    };
    const call = (await page.locator("#names button").first().textContent())!;
    await expect(pressed).toHaveText(call);
    await expect(page.locator("#actions .notice")).toHaveCount(0);
    await page.locator("#actions [name=text]").fill("あつまれ");
    await reload();
    await reload(); // somebody applies while the master writes
    await expect(page.locator("#actions .notice")).toHaveText("Applied to join: しんじん");
    await expect(pressed).toHaveText(call);
    await expect(page.locator("#actions [name=text]")).toHaveValue("あつまれ");
    await reload();
    await page.locator("#say-text").focus();
    await reload();
    await expect(page.locator("#actions [name=member_id]")).toBeVisible();
    await expect(pressed).not.toHaveText(call);
  });

  test("letters not read yet are told at home, and one press leads to them", async ({ page }) => {
    const enter = offer("scene_enter", "いどう", { destination: { type: "string", enum: ["home_inbox", "bank"] } }, ["destination"]);
    const write = offer("home_letter_send", "てがみ", { recipient_name: id, content: id }, ["recipient_name", "content"]);
    const home = (unread_letter_count: number) => scene("facility", "home", { view: { private: { items: [], notices: [], phrases: [], unread_letter_count } } } as never, enter, write);
    const calls = await play(page, home(2), { [contextKey]: { status: 200, json: home(0) }, [actionKey]: ok("scene_enter", home(0)) });
    const told = page.getByRole("button", { name: "Unread letters: 2" });
    await expect(told).toBeInViewport();
    expect((await told.boundingBox())!.y + (await told.boundingBox())!.height).toBeLessThanOrEqual((await page.locator("#actions form").first().boundingBox())!.y); // on a line of its own, above the form
    await expect(page.locator("#actions [name=recipient_name]")).toBeVisible();
    await told.click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "scene_enter", params: { destination: "home_inbox" } }]);
    await expect(page.getByRole("button", { name: /Unread letters/ })).toHaveCount(0); // once they are read
  });

  test("nothing new is told where the way to it is not offered", async ({ page }) => {
    const enter = offer("scene_enter", "いどう", { destination: { type: "string", enum: ["bank"] } }, ["destination"]);
    await play(page, scene("facility", "home", { view: { private: { items: [], notices: [], phrases: [], unread_letter_count: 2 } } } as never, enter));
    await expect(page.locator("#names")).toBeVisible();
    await expect(page.getByRole("button", { name: /Unread letters/ })).toHaveCount(0);
  });

  test("a member sees the roster without the master's controls, and the association names the guild", async ({ page }) => {
    const member = scene("facility", "guild", { ...room, is_leader: false, assignable: [], view: { ...view, guild: { ...guild, notice: "" } } });
    const lobby = scene("facility", "join_guild", { ...association, guilds: [], affiliation: { guild, role: "member", title: "隊長" } });
    await play(page, member, { [contextKey]: { status: 200, json: lobby } });
    await expect(page.locator("#scene-details p")).toHaveText(["70 points"]);
    expect(await rows(page)).toHaveLength(3);
    await expect(page.locator("#actions p")).toHaveCount(0);
    await page.locator("#play-reload").click();
    await expect(page.locator("#actions p")).toHaveText(`Guild: ${markup}`);
    expect(await rows(page)).toEqual([["Name", "Points", "Message"], ["None yet."]]);
    await inert(page);
  });

  test("contest works and own photos are shown as taken, and chosen by name and number", async ({ page }) => {
    await page.route("https://i.imgur.com/**", (route) => route.abort());
    const vote = offer("contest_vote", "とうひょう", { entry_id: id, comment: id }, ["entry_id"]);
    const enter = offer("contest_enter", "えんとりー", { photo_id: id, title: id }, ["photo_id", "title"]);
    const there = scene("facility", "contest", hall, vote, enter);
    const calls = await play(page, there, { [actionKey]: ok("contest_vote", there) });
    await expect(page.locator("#actions p")).toHaveText("Photo contest no. 3, voting until 12/20, 09:05 AM / Postponed until there are enough entries");
    await expect(page.locator("#scene-details h5")).toHaveText(["Entry no. 1: ゆうやけ", "no. 1", "no. 2"]);
    await expect(page.locator("#scene-details .screenshots li p")).toHaveText(["[海]", "[交流広場]", "[交流広場]"]);
    await expect(page.locator("#scene-details img")).toHaveCount(3); // only the avatars the contract allows
    await expect(page.locator("#scene-details .screenshot-log").first()).toContainText(markup);
    await openName(page, "Submit entry");
    await expect(page.locator("#actions select[name=photo_id] option")).toHaveText(["交流広場 no. 1", "交流広場 no. 2"]);

    await openName(page, "Vote");
    await page.locator("#actions select[name=entry_id]").selectOption({ label: "ゆうやけ" });
    await page.locator("#actions form button").first().click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "contest_vote", params: { entry_id: "e1" } }]);
    await inert(page);
  });

  test("an empty contest says so and asks for nothing", async ({ page }) => {
    const vote = offer("contest_vote", "とうひょう", { entry_id: id }, ["entry_id"]);
    await play(page, scene("facility", "contest", { ...hall, active_round: null, active_entries: null, photos: [], entry_count: 0, is_postponed: false }, vote));
    await expect(page.locator("#scene-details p")).toHaveText(["None yet.", "None yet."]);
    await expect(page.locator("#actions").locator("p, button")).toHaveCount(0);
  });

  test("a town lists its houses and stores with owners and lease ends", async ({ page }) => {
    const terms = { price: 5000, cycle_days: 30, house_styles: [] };
    const district: Schemas["TownDistrictSceneData"] = {
      parent: "town", town: { id: "town1", name: "メケメケ村", max_houses: 10, ...terms }, store_terms: { max_stores: 5, ...terms, price: 9000 },
      houses: [{ character_id: "char-2", owner_name: "となり", town_id: "town1", house_style: "001", expires_at: at }], stores: [{ ...shop, owner_name: markup }],
    };
    await play(page, scene("facility", "town1", district), { [contextKey]: { status: 200, json: scene("facility", "town1", { ...district, houses: [], stores: [] }) } });
    await expect(page.locator("#actions p")).toHaveText(["House: 5000G / up to 10 here / owned for 30 days", "Store: 9000G / up to 5 here / owned for 30 days"]);
    expect(await rows(page)).toEqual([["Owner", "Owned until"], ["となり", "12/16, 12:00 PM"]]);
    expect(await rows(page, 1)).toEqual([["Name", "Owner", "Owned until"], ["ねこや", markup, "12/20, 09:05 AM"]]);
    await inert(page);
    await page.locator("#play-reload").click();
    await expect(page.getByText("None yet.")).toHaveCount(2);
  });

  test("a visitor buys or exchanges by what the store lists", async ({ page }) => {
    const there = scene("subject", "town1", inside(false), buy, trade);
    const calls = await play(page, there, { [actionKey]: [ok("store_buy", there), ok("store_trade", there)] });
    await expect(page.locator("#actions p")).toHaveText([`Owner: ${markup} / until 12/20, 09:05 AM`]);
    expect(await rows(page)).toEqual([["No.", "Item", "Price", "Listed"], ["1", "やくそう", "15G", "12/16/2026"]]);
    expect(await rows(page, 1)).toEqual([["No.", "Offered", "Wanted", "Listed"], ["2", "こんぼう", "せいすい", "12/16/2026"]]);
    await page.getByRole("button", { name: "やくそう 15G No.1" }).click();
    await expect(page.locator("#play-reload")).toBeEnabled();
    await openName(page, "Exchange");
    await page.getByRole("button", { name: "こんぼう for せいすい No.2" }).click();
    await expect.poll(() => commands(calls)).toEqual([
      { action: "store_buy", params: { store_id: "s1", sale_id: "sale-1" } },
      { action: "store_trade", params: { store_id: "s1", sale_id: "sale-2" } },
    ]);
    await inert(page);
  });

  test("the owner sees how much is listed, and an empty store offers nothing to buy", async ({ page }) => {
    const withdraw = offer("store_withdraw", "もどす", selectSale, ["sale_id"]);
    await play(page, scene("subject", "town1", inside(true), withdraw), { [contextKey]: { status: 200, json: scene("subject", "town1", inside(false, true), buy, trade) } });
    await expect(page.locator("#actions p").nth(1)).toHaveText("Listed: 2/10");
    await expect(page.locator("#actions button")).toHaveText(["やくそう 15G No.1", "こんぼう for せいすい No.2"]);
    await page.locator("#play-reload").click();
    await expect(page.getByText("None yet.")).toHaveCount(2);
    await expect(page.locator("#actions button")).toHaveCount(0);
  });

  test("the Japanese view keeps the original's marks", async ({ page }) => {
    await play(page, scene("facility", "contest", hall), { [contextKey]: { status: 200, json: scene("subject", "town1", inside(false), trade) } });
    await speakIn(page, "日本語");
    await expect(page.locator("#actions p")).toHaveText("第3回フォトコンテスト【投票は12/20 09:05まで】 / 応募数が足りないため、開催を延期しています。");
    await expect(page.locator("#scene-details h5")).toHaveText(["作品No.1『ゆうやけ』", "1枚目", "2枚目"]);
    await page.locator("#play-reload").click();
    await expect(page.locator("#actions button")).toHaveText(["こんぼう 求：せいすい No.2"]);
  });

  test("the Japanese view translates Home, character and guild refusals", async ({ page }) => {
    const leave = offer("guild_leave", "だったい", {}, []);
    const there = scene("facility", "guild", room, leave);
    const cases: [number, string, string, string][] = [
      [404, "CHARACTER_NOT_FOUND", "Character not found.", "キャラクターが見つかりません。"],
      [400, "CUSTOM_SKILL_TOO_MANY_SLOTS", "The gems need more than 3 slots.", "選んだ宝石の合計枠数が3枠を超えています。"],
      [409, "EXILE_JOB_LEVEL_TOO_LOW", "At least 50 job changes are required.", "転職回数が50回以上ないと行えません。"],
      [409, "EXILE_WITHDRAWAL_LOCKED", "Petitions cannot be withdrawn shortly after a vote.", "投票から間もないため、今は追放申請を取り消せません。"],
      [404, "EXILE_TARGET_NOT_FOUND", "Target character does not exist.", "対象のキャラクターが見つかりません。"],
      [409, "FARM_WRONG_LOCATION", "That monster is not where this command takes it from.", "そのモンスターは今の操作の対象場所にいません。"],
      [403, "GUILD_FORBIDDEN", "Only the guild master may do this, and never to the master.", "この操作はギルドマスターのみ行えます。また、ギルドマスター自身は対象にできません。"],
      [400, "GUILD_INVALID_INPUT", "guild name must be between 1 and 16 characters", "ギルドの入力内容が正しくありません。"],
      [409, "HOME_STILL_SLEEPING", "Sleep duration has not elapsed; recovery is not ready.", "まだ睡眠時間が終わっていないため、目覚められません。"],
      [409, "HOME_TOWN_FULL", "This town has reached its house limit.", "この町は家の数が上限に達しているため、これ以上建てられません。"],
      [403, "IMAGE_LOCKED", "This image setting is not unlocked yet.", "このイメージ設定はまだ解放されていません。"],
      [409, "JOB_REQUIRED_ARMOR", "The required armor is not equipped.", "必要な防具を装備していません。"],
      [400, "NAMING_INVALID_GENDER", "Choose m or f.", "性別は男か女を選んでください。"],
      [400, "PLANTATION_INVALID_SEED", "Choose one of the observed seeds.", "表示されている種から選んでください。"],
      [400, "PROFILE_FIELD_TOO_LONG", "Each profile field takes up to 160 characters.", "プロフィールの各項目は160文字以内で入力してください。"],
      [400, "HOME_INVALID_COLOR", "Enter a 6-digit hex color code starting with #.", "色は # に続く6桁の16進数で入力してください。"],
      [409, "HOME_NO_RESIDENTS", "There is no monster at Home to teach.", "自宅に言葉を教えられるモンスターがいません。"],
      [409, "FARM_HOME_FULL", "Your home is full. Deposit a monster first.", "これ以上モンスターを自宅へ連れて帰れません。先に預けて空きを作ってください。"],
      [400, "NAMING_INVALID_NAME", "Player name must be 1 to 8 characters without whitespace or prohibited characters.", "名前は空白や使えない文字を除き、1〜8文字で入力してください。"],
      [409, "PLANTATION_INSUFFICIENT_GOLD", "Insufficient gold.", "所持金が足りません。"],
    ];
    await play(page, there, {
      [actionKey]: cases.map(([status, code, message]) => ({ status, json: { success: false, error: { code, message }, context: there } })),
    });
    await speakIn(page, "日本語");
    for (const [, , , expected] of cases) {
      await page.getByRole("button", { name: "だったい" }).click();
      await expect(page.locator("#play-status")).toHaveText(expected);
    }
  });

  test("both locales translate migrated Gateway refusals whose server messages are English", async ({ page }) => {
    const leave = offer("guild_leave", "だったい", {}, []);
    const there = scene("facility", "guild", room, leave);
    const cases: [number, string, string, string][] = [
      // Party, naming, helper, farm, and other migrated Gateway refusal groups
      [404, "PARTY_NOT_FOUND", "That party has already disbanded. Reload the list.", "That party has already disbanded."],
      [422, "PARTY_DAILY_ONCE_USED", "You have already explored today's daily dungeon. Sleep at Home to try again.", "You have already explored today's daily dungeon. Sleep at Home to try again."],
      [409, "NAMING_IN_GUILD", "Leave your guild before changing your name.", "Leave your guild before changing your name."],
      [409, "HELPER_GUILD_REQUIRED", "ギルド依頼 requires guild membership.", "You must belong to a guild to accept this guild request."],
      [409, "HELPER_CONDITION_UNMET", "Not enough やくそう (3 required).", "You do not meet the request's requirements."],
      [404, "RECIPIENT_NOT_FOUND", "Player たろう was not found.", "That player does not exist."],
      [409, "FARM_RECIPIENT_FULL", "たろう's monster box is full.", "The recipient's monster box is full."],
      [409, "GVG_GUILD_LIMIT", "At most 4 members from the same guild can join.", "At most 4 members from the same guild can join."],
      [400, "HOME_ITEM_CANNOT_USE", "やくそう can only be used in battle.", "That item cannot be used here."],
      [409, "CONTEST_ALREADY_ENTERED", 'You have already entered this contest with "ゆうやけ".', "You have already entered this photo contest."],
      [409, "PLANTATION_ALREADY_FERTILIZED", "ひりょう has already been applied to this plot.", "Fertilizer has already been applied."],
      [422, "PVP_TEAMS_NOT_CONFIGURED", "Team not chosen yet: たろう.", "Some players have not chosen a team yet."],
      [422, "SEALING_ROOM_SEALED", "The seal is complete. Use Flee to leave the room.", "This sealing room is already sealed."],
      [403, "SPECTATE_PASSWORD_MISMATCH", "The spectator password is incorrect.", "The spectator password is incorrect."],
      [400, "ALTAR_INSUFFICIENT_ORBS", "You need all 6 orbs.", "You need all 6 orbs."],
      [409, "WISHINGWELL_JOB_MEMORY", "You cannot spend SP from a remembered job.", "You cannot spend SP from a remembered job."],
    ];
    await play(page, there, {
      [actionKey]: [
        ...cases.map(([status, code, message]) => ({ status, json: { success: false, error: { code, message }, context: there } })),
        { status: 404, json: { success: false, error: { code: "RECIPIENT_NOT_FOUND", message: "Player たろう was not found." }, context: there } },
      ],
    });
    for (const [, , , expectedEn] of cases) {
      await page.getByRole("button", { name: "Leave guild" }).click();
      await expect(page.locator("#play-status")).toHaveText(expectedEn);
    }
    await speakIn(page, "日本語");
    await page.getByRole("button", { name: "だったい" }).click();
    await expect(page.locator("#play-status")).toHaveText("指定したプレイヤーは見つかりません。名前を確認してください。");
  });
});
