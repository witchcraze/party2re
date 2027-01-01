import { expect, test } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { actionKey, commands, contextKey, markup, offer, play, town, type Action, type Context, type Reply, speakIn } from "./support";

test.describe("Town facilities", () => {
  type Schemas = components["schemas"];
  const id = { type: "string" };
  const at = "2026-12-16T12:00:00Z";
  const town_ = { parent: "town" } as const;
  const page = { mode: "offset", offset: 0, limit: 20, next: null } as const;
  const facility = (location_id: string, data: unknown, ...available_actions: Action[]) => town({ scene: { location_id, kind: "facility", title: location_id, data }, available_actions });
  const stored = { sp: 7, attack: 11, defense: 12, agility: 13 };

  const bankData: Schemas["BankSceneData"] = { ...town_, character_id: "char-1", money: 120, deposit: 5000, max_deposit: 99999999999999, npc_name: "@銀行員" };
  const claw: Schemas["BlacksmithSeal"] = { id: 1, name: "爪", crystal_cost: 50, attack_bonus: 10, weight_bonus: 0, description: "攻撃力+10" };
  const smith: Schemas["BlacksmithSceneData"] = {
    ...town_, crystal: 90, weapon: { item_definition_id: "wea-1", name: "こんぼう", custom_name: "" }, weapon_seal_id: 1, armor: null, seals: [claw], available_seals: [claw], storage_capacity: 3,
    deposits: [{ character_id: "char-1", created_at: at, custom_name: "", id: "d1", item_definition_id: "wea-2", name: "どうのつるぎ", seal_id: 0, slot: 1 }],
  };
  const altarData: Schemas["AltarSceneData"] = { ...town_, character_id: "char-1", orbs: "sr", orb_count: 2, has_all_orbs: false, ramia_awakened: false, ramia_present: false, available_items: [] };
  const well: Schemas["WishingWellSceneData"] = { ...town_, ...stored, job_memory_active: false, over_level: false, can_exchange: true };
  const gods: Schemas["GodSceneData"] = { ...town_, realm: "heaven", wishes: [{ id: "w1", name: "力を授けてください", description: "全ステータス＋40", realm: "heaven", available: true }] };
  const raffle: Schemas["LotterySceneData"] = { ...town_, tickets: 8, special: false, cost: 3, prizes: [{ rank: "特賞", color: "#FFCC33", color_name: "金", name: "しあわせのくつ" }] };
  const draw: Schemas["TakarakujiSceneData"] = {
    ...town_, draw_date: at, draw_date_label: "2026/12/20", is_sold_out: false, max_tickets: 20, remaining_tickets: 12, sold_count: 8, round_id: 1, ticket_price: 30000, purchased: false,
    prizes: [{ rank: 1, item_id: "item-129", item_name: "ほうせき", winners_count: 3 }],
  };
  const food = (id: string, name: string, order_name: string): Schemas["TavernMenuItem"] => ({ id, name, order_name, category: "Food", description: "", hp_heal: 1, mp_heal: 0, price: 20, tickets: 1 });
  const bar: Schemas["TavernSceneData"] = {
    ...town_, menu: [food("f1", "パフェ", "パフェ"), food("f2", "フルコース", "おにぎり")], is_full: true,
    delivery: { character_id: "char-1", created_at: at, item_id: "f1", item_name: "パフェ", hp_heal: 1, mp_heal: 0, price: 20, tickets: 1 },
  };
  const garden: Schemas["PlantationSceneData"] = {
    ...town_, status: "growing", plot: null, fertilizers: [{ id: "b", name: "骨粉", price: 200, prob_bonus: 1, wither_rate: 1, yield_bonus: 1, is_item: false }],
    seeds: [{ id: "s", name: "赤の種", price: 50, high_base: 1, high_rand: 1, high_rate: 1, low_base: 1, low_rand: 1 }],
  };
  const pet: Schemas["MonsterMonsterInstance"] = { id: "m1", character_id: "char-1", custom_name: "ぷるん", monster_id: "mon-1", location: "box", created_at: at, updated_at: at };
  const ranch: Schemas["FarmSceneData"] = { ...town_, box_count: 1, box_capacity: 30, home_count: 0, home_capacity: 30, box_monsters: [pet], home_monsters: [] };
  const oracle: Schemas["OracleSceneData"] = {
    ...town_, character_id: "char-1", active_costume: null, available_costumes: [{ item_no: 44, name: "うさみみ", price: 900, category: "costume" }], available_wallpapers: [{ wallpaper: "bg_forest", name: "森", price: 300 }],
  };
  const medals: Schemas["MedalSceneData"] = { ...town_, small_medals: 4, rewards: [{ cost: 3, item_id: "arm-32", item_name: "みかわしのふく" }] };
  const quests: Schemas["HelperSceneData"] = {
    ...town_, quests: [{ id: "q1", title: "たすけて", kind: 3, target_id: "item-1", target_name: "やくそう", required_count: 3, reward_item_id: "item-128", reward_name: "まほうのいと", is_guild: true, is_rare: false, created_at: at, expires_at: "2026-12-20T09:05:00Z" }],
  };
  const ballot = (voter_name: string, approve: boolean) => ({ voter_id: voter_name, voter_name, approve, voted_at: at });
  const trial: Schemas["ExileSceneData"] = {
    ...town_, board: { eligible: true, petitions: [{ id: "p1", applicant_id: "a", applicant_name: "きし", target_id: "b", target_name: "あらし", reason: markup, created_at: at, votes: [ballot("は", true), ballot("ひ", true), ballot("ふ", false)] }] },
  };
  const recipe = (recipe_id: string, result_item_name?: string): Schemas["AlchemyCompendiumEntry"] => ({ recipe_id, ingredients: [], ingredient_names: ["やくそう", "せいすい"], is_learned: true, is_crafted: Boolean(result_item_name), ...(result_item_name && { result_item_name }) });
  const lab: Schemas["AlchemySceneData"] = {
    ...town_, page, status: { character_id: "char-1", comp_alc: false, recipe_id: "r1", state: "ongoing", total_crafts: 1 },
    compendium: { comp_alc: false, completion_percentage: 12, crafted_count: 1, learned_count: 2, total_recipes: 114, entries: [recipe("r1", "エリクサー"), recipe("r2")] },
  };
  const rare = (id: string, name: string, is_u_rare: boolean) => ({ id, name, is_u_rare, cost: 5, description: "", item_definition_id: id });
  const dark: Schemas["BlackMarketSceneData"] = {
    parent: "oracle", page, character_id: "char-1", location_name: "", npc_name: "", rare_points: 9, u_rare_points: 2, prizes: [rare("r", "つるぎ", false)], u_prizes: [rare("u", "たて", true)], candidate_count: 1,
    sacrifice_candidates: [{ item_instance_id: "i1", item_definition_id: "x", item_name: "ゆびわ", source: "depot", quantity: 1, rare_points: 1, u_rare_points: 0, equipped: false }],
  };
  const secret: Schemas["SecretShopCatalogSceneData"] = {
    parent: "shop_item", title: "", npc_name: "", is_eligible: true, page,
    items: [{ id: "s1", item_definition_id: "item-10", name: "ひつじのけ", price: 70, category: "", description: "", select_params: { target_kind: "item", target_id: "s1" }, purchase_params: { item_id: "s1" } }],
  };
  const listing: Schemas["FleaMarketListing"] = { id: "l1", number: 3, created_at: at, item_category: "item", item_id: "item-1", item_name: "やくそう", price: 15, seller_character_id: "c", seller_name: "しょうにん", enhancement_level: 0 };
  const flea: Schemas["FleaMarketSceneData"] = { ...town_, page, listings: [listing], listing_count: 1, owned_listings: [], depot_items: [] };
  const gems: Schemas["GemStoreSceneData"] = {
    ...town_, gem_box: { capacity: 10, items: [{ id: "g1", definition_id: "gem-1", name: "ルビー", payout: 40 }] }, depot_items: [], catalog: [{ id: "gem-2", name: "サファイア", price: 80, description: "", mp_cost: 0, slot_cost: 1 }],
    recipes: [{ id: "k1", result_id: "gem-3", result_name: "オパール", material_1: "gem-1", material_1_name: "ルビー", material_2: "item-1", material_2_name: "やくそう" }],
  };
  const merchant: Schemas["EventPlazaSceneData"] = { ...town_, merchant_tier: 1, goods: [{ item_id: "item-72", name: "ちず", price: 60 }] };
  const prayers: Schemas["ChapelSceneData"] = { ...town_, blessing: { active_blessing: "GOLD", character_id: "char-1", prayed_at: at, updated_at: at }, available_blessings: [{ number: 1, type: "GOLD", name: "お金がほしい", description: "" }] };
  const temple: Schemas["JobTempleSceneData"] = {
    ...town_, ...stored, previous_job: { job_id: "job-01", name: "戦士", sp: 3 }, jobs: [{ job_id: "job-05", name: "僧侶" }], recall_jobs: [], recall_old_jobs: [],
    future_memories: [{ id: "fm1", job_name: "僧侶", old_job_name: "戦士", level: 40, max_hp: 300, max_mp: 200, attack: 31, defense: 32, agility: 33 }],
  };

  test.use({ locale: "en-US", timezoneId: "UTC" });

  const pick = (action: string, input: string, type = id) => offer(action, action, { [input]: type }, [input]);
  const integer = { type: "integer" };
  type Shown = { facts?: string | string[]; buttons?: string[]; tables?: string[][] };
  const jobReset = "Changing job returns you to level 1 with 0 experience and halves max HP, max MP, attack, defense and agility (10 at least).";
  const names: Schemas["NamingHallSceneData"] = { ...town_, gender: "f", name_change_cost: 500000, gender_change_cost: 10000 };
  const places: [string, Context, Shown][] = [
    ["naming hall", facility("naming_hall", names, offer("name_change", "なまえ", { name: id }, ["name"])), { facts: "Changing name: 500000G / Changing gender: 10000G", buttons: ["Change name"] }],
    ["bank", facility("bank", bankData, pick("bank_withdraw", "amount", integer)), { facts: "Savings: 5000G", buttons: ["5000G", "1000G", "Withdraw"] }],
    ["empty bank account", facility("bank", { ...bankData, deposit: 0 }, pick("bank_withdraw", "amount", integer)), { facts: "Savings: 0G", buttons: ["Withdraw"] }],
    ["blacksmith", facility("blacksmith", smith, pick("blacksmith_seal", "seal_id", integer), pick("blacksmith_withdraw", "slot", integer)), { facts: "90 crystals / Seal: 爪", buttons: ["爪 50 crystals 攻撃力+10", "どうのつるぎ"] }],
    ["altar", facility("altar", altarData), { facts: "Orbs: Silver Red" }],
    ["wishing well", facility("wishingwell", well), { facts: "SP 7 / Attack 11 Defense 12 Agility 13 (without gear)" }],
    ["god", facility("god", gods, pick("god_wish", "wish_id")), { buttons: ["力を授けてください (全ステータス＋40)"] }],
    ["other god", facility("u_god", { ...gods, realm: "underworld" }, pick("god_wish", "wish_id")), { buttons: ["力を授けてください (全ステータス＋40)"] }],
    ["lottery", facility("lottery", raffle), { facts: "Raffle tickets: 8 (3 per draw)", tables: [["Rank", "Ball", "Prize"], ["特賞", "金", "しあわせのくつ"]] }],
    ["takarakuji", facility("takarakuji", draw), { facts: "Price: 30000G", tables: [["Rank", "Prize", "Winners"], ["1", "ほうせき", "3"]] }],
    ["tavern", facility("tavern", bar, pick("tavern_order", "item_id"), pick("tavern_delivery_reserve", "item_id")), { facts: "You are full / Delivery: パフェ", buttons: ["パフェ 20G", "おにぎり 20G", "パフェ 20G", "フルコース 20G"] }],
    ["plantation", facility("plantation", garden, pick("plantation_sow", "seed_id"), pick("plantation_fertilize", "fertilizer_id")), { facts: "Growing", buttons: ["赤の種 50G", "骨粉 200G"] }],
    ["farm", facility("farm", ranch, pick("farm_release", "instance_id")), { facts: "Monsters: 1/30", buttons: ["ぷるん"] }],
    ["oracle", facility("oracle", oracle, pick("oracle_buy", "item_no", integer), pick("oracle_wallpaper", "wallpaper")), { buttons: ["うさみみ 900G", "森 300G"] }],
    ["medal castle", facility("medal", medals, pick("medal_claim", "item_id")), { facts: "4 medals", buttons: ["みかわしのふく 3 medals"] }],
    ["help quests", facility("helper", quests, pick("helper_complete", "quest_id")), { buttons: ["たすけて [Guild only] [やくそう ×3] ★まほうのいと until 12/20, 09:05 AM"] }],
    ["exile board", facility("exile", trial, pick("exile_approve", "target_name")), { buttons: [`あらし ${markup}`], tables: [["Filed by", "Accused", "Reason", "For", "Against"], ["きし", "あらし", markup, "2 は ひ", "1 ふ"]] }],
    ["closed exile board", facility("exile", { ...trial, board: { eligible: false, petitions: [] } }), {}],
    ["alchemy", facility("alchemy", lab, pick("alchemy_synthesize", "recipe_id")), { facts: "(12% complete) / Synthesis in progress", buttons: ["やくそう せいすい = エリクサー", "やくそう せいすい = ???"] }],
    ["black market", facility("blackmarket", dark, pick("blackmarket_trade", "prize_id"), pick("blackmarket_sacrifice", "item_instance_id")), { facts: "Rare points: 9 / Hidden rare points: 2", buttons: ["つるぎ 5 pt", "たて 5 pt (hidden rare points)", "ゆびわ"] }],
    ["secret shop", facility("secretshop", secret, pick("secretshop_purchase", "item_id")), { buttons: ["ひつじのけ 70G"] }],
    ["flea market", facility("fleamarket", flea, pick("fleamarket_purchase", "listing_id")), { buttons: ["やくそう 15G No.3 しょうにん 12/16/2026"] }],
    ["gem store", facility("gemstore", gems, pick("gemstore_buy", "gem_id"), pick("gemstore_sell", "item_id"), pick("gemstore_synthesize", "recipe_id")), { facts: "Gem box: 1/10", buttons: ["サファイア 80G", "ルビー 40G", "オパール = ルビー × やくそう"] }],
    ["event plaza", facility("eventplaza", merchant, pick("eventplaza_buy", "item_id")), { buttons: ["ちず 60G"] }],
    ["chapel", facility("chapel", prayers, pick("chapel_pray", "blessing")), { facts: "Prayer: お金がほしい", buttons: ["お金がほしい"] }],
    ["job temple", facility("job", temple, pick("job_change", "job_id"), pick("job_future_recall", "memory_id")), { facts: ["SP 7 / 戦士 SP 3 / Attack 11 Defense 12 Agility 13 (without gear)", jobReset], buttons: ["僧侶", "僧侶 戦士 Lv40 HP 300 MP 200 Attack 31 Defense 32 Agility 33"] }],
  ];
  for (const [name, context, { facts, buttons = [], tables = [] }] of places) {
    test(`${name} shows what the original lists before the choice`, async ({ page }) => {
      await play(page, context);
      await expect(page.locator("#actions p")).toHaveText(facts ?? []);
      const shown: string[] = [];
      for (const name of await page.locator("#names button[aria-pressed]:not([data-tab=more])").all()) {
        await name.click();
        shown.push(...(await page.locator("#actions button").allTextContents()));
      }
      expect(shown).toEqual(buttons);
      expect(await page.locator("#scene-details tr").evaluateAll((lines) => lines.map((line) => [...line.children].map((cell) => cell.textContent)))).toEqual(tables);
      await expect(page.locator("#scene-details img, #actions img")).toHaveCount(0);
    });
  }

  test("a listed amount moves that much gold", async ({ page }) => {
    const there = facility("bank", bankData, offer("bank_deposit", "銀行に預金する", { amount: integer }, ["amount"]), offer("bank_withdraw", "銀行から引き出す", { amount: integer }, ["amount"]));
    const calls = await play(page, there, { [actionKey]: { status: 200, json: { success: true, action: "bank_deposit", result: {}, context: there } } });
    await expect(page.locator("#names button")).toHaveText(["Deposit", "Withdraw", "More"]);
    await page.getByRole("button", { name: "120G" }).click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "bank_deposit", params: { amount: 120 } }]);
    await speakIn(page, "日本語");
    await expect(page.locator("#names button")).toHaveText(["銀行に預金する", "銀行から引き出す", "そのほか"]);
  });

  test("nothing is stated for facts the character does not have", async ({ page }) => {
    const empty = [
      facility("tavern", { ...bar, is_full: false, delivery: null }),
      facility("chapel", { ...prayers, blessing: { ...prayers.blessing, active_blessing: "NONE" } }),
      facility("job", { ...temple, previous_job: undefined }),
      facility("altar", { ...altarData, orbs: "" }),
      facility("blackmarket", { ...dark, u_rare_points: 0 }),
      facility("blacksmith", { ...smith, weapon: null, weapon_seal_id: 0 }),
    ];
    const shown = [[], [], ["SP 7 / Attack 11 Defense 12 Agility 13 (without gear)", jobReset], ["Orbs: None"], ["Rare points: 9"], ["90 crystals"]];
    await play(page, empty[0]!, { [contextKey]: empty.slice(1).map((json) => ({ status: 200, json })) });
    for (const [i, facts] of shown.entries()) {
      if (i > 0) await page.locator("#play-reload").click();
      await expect(page.locator("#actions p")).toHaveText(facts);
    }
  });

  test("the prize list names the raffle it belongs to", async ({ page }) => {
    await play(page, facility("lottery", raffle), { [contextKey]: { status: 200, json: facility("lottery", { ...raffle, special: true, cost: 300 }) } });
    await expect(page.locator("#scene-details caption")).toHaveText("Raffle prizes");
    await page.locator("#play-reload").click();
    await expect(page.locator("#scene-details caption")).toHaveText("Special raffle prizes");
  });

  test("the Japanese view keeps the original's marks", async ({ page }) => {
    const there = [facility("helper", quests, pick("helper_complete", "quest_id")), facility("takarakuji", draw)];
    await play(page, there[0]!, { [contextKey]: { status: 200, json: there[1] } });
    await speakIn(page, "日本語");
    await expect(page.locator("#actions button")).toHaveText(["たすけて ［ギルド専用］ 【やくそう ×3】 ★まほうのいと 〆12/20 09:05まで"]);
    await page.locator("#play-reload").click();
    await expect(page.locator("#scene-details caption")).toHaveText("2026/12/20に賞品を送ります");
    await expect(page.locator("#scene-details td")).toHaveText(["1等", "ほうせき", "3人"]);
  });

  test("the Japanese view translates shop, storage and facility refusals", async ({ page }) => {
    const there = facility("bank", bankData, pick("bank_deposit", "amount", integer));
    const cases: [string, string, string][] = [
      ["ALCHEMY_SYNTHESIS_IN_PROGRESS", "Another synthesis is in progress.", "別の錬金を進めているため、今は始められません。"],
      ["ALTAR_RAMIA_AWAKENED", "The phoenix is already awakened.", "不死鳥はすでに目覚めています。"],
      ["BANK_INSUFFICIENT_BALANCE", "Insufficient bank balance.", "預金が足りません。"],
      ["BLACKMARKET_INSUFFICIENT_RARE_POINTS", "Insufficient rare points.", "レアポイントが足りません。"],
      ["BLACKSMITH_INSUFFICIENT_CRYSTALS", "Insufficient crystals.", "刻印晶が足りません。"],
      ["CHAPEL_INVALID_BLESSING", "Select a valid prayer.", "表示されている祈りから選んでください。"],
      ["DEPOT_FULL", "Depot is full.", "預けられませんでした。預かり所に空きを作ってください。"],
      ["DEPOT_MAX_EXPANDED", "Depot is already at maximum expansion.", "預かり所の広さは上限に達しています。"],
      ["EVENTPLAZA_MERCHANT_ABSENT", "The traveling merchant is not here.", "旅の商人は今ここにいません。"],
      ["FLEAMARKET_OWN_LISTING", "You cannot buy your own listing.", "自分の出品は購入できません。"],
      ["GEMSTORE_BOX_FULL", "Gem box is full.", "入れられませんでした。宝石箱に空きを作ってください。"],
      ["GEM_BOX_FULL", "The gem box cannot take the replaced gems back.", "宝石箱に空きがないため、外した宝石を戻せません。"],
      ["GOD_WISH_REQUIREMENT", "The wish requirements are not met.", "この願いをかなえる条件を満たしていません。"],
      ["MEDAL_REWARD_NOT_FOUND", "Choose one of the observed rewards.", "表示されている賞品から選んでください。"],
      ["ORACLE_COSTUME_UNAVAILABLE", "Choose one of the observed costumes.", "表示されている衣装から選んでください。"],
      ["SECRETSHOP_ACCESS_DENIED", "Secret shop access denied.", "秘密の店は利用できません。"],
      ["SHOP_MATERIALS_NOT_FOUND", "Recipe materials are not in the depot.", "必要な素材が預かり所に足りません。"],
      ["STORE_ITEM_NOT_FOUND", "Item not found in your depot.", "そのアイテムは見つかりません。"],
      ["STORE_NOT_FOUND", "You do not own a store.", "店が見つかりません。"],
      ["STORE_OWN_LISTING", "You cannot buy from your own store.", "自分の店の商品は購入や交換ができません。"],
      ["TAKARAKUJI_ROUND_CLOSED", "The round is being drawn.", "今は抽選中のため購入できません。"],
      ["TAVERN_NO_DELIVERY", "No delivery order to cancel.", "取り消せるデリバリー予約はありません。"],
      ["WISHINGWELL_INSUFFICIENT_SP", "Not enough SP.", "SPが足りません。"],
      ["TAVERN_INSUFFICIENT_FUNDS", "Insufficient gold.", "所持金が足りません。"],
    ];
    await play(page, there, {
      [actionKey]: cases.map(([code, message]) => ({ status: 400, json: { success: false, error: { code, message }, context: there } })),
    });
    await speakIn(page, "日本語");
    for (const [, , expected] of cases) {
      await page.getByRole("button", { name: "120G" }).click();
      await expect(page.locator("#play-status")).toHaveText(expected);
    }
  });

  test("a raffle miss is answered privately, and a win is left to the place log", async ({ page }) => {
    const there = facility("lottery", raffle);
    const draw = { ...there, available_actions: [offer("lottery_raffle", "ガラガラを回す")] };
    const drawn = (tier: Schemas["LotteryRafflePrize"]["tier"], message: string): Reply => {
      const result: Schemas["LotteryRaffleResult"] = { raffle_type: "STANDARD", tickets_used: 3, roll: 1, prize: { tier, name: "", color: "", color_name: "" }, transferred_to_depot: false, remaining_tickets: 2, message };
      return { status: 200, json: { success: true, action: "lottery_raffle", result, context: draw } };
    };
    await play(page, draw, { [actionKey]: [drawn("MISS", "はずれです"), drawn("1ST_PRIZE", "一等です")] });
    const spin = page.locator("#names button").first();
    await spin.click();
    await expect(page.locator("#play-result li")).toHaveText(["はずれです"]);
    await spin.click();
    await expect(page.locator("#play-result li")).toHaveCount(0);
  });

  test("a job is changed only after a warning that it cannot be undone", async ({ page }) => {
    await play(page, facility("job", temple, { ...offer("job_change", "てんしょく", { job_id: id }, ["job_id"]), category: "growth" }));
    await expect(page.locator("#actions p").last()).toHaveText(jobReset);
    await page.locator("#actions").getByRole("button", { name: "僧侶" }).click();
    await expect(page.locator("#say-hint")).toHaveText("This cannot be undone. Send to run it.");
  });

  test("job recall offers separate current and previous job lists", async ({ page }) => {
    const recall = facility(
      "job",
      {
        ...temple,
        recall_jobs: [{ job_id: "job-02", name: "剣士" }],
        recall_old_jobs: [{ job_id: "job-02", name: "剣士" }, { job_id: "job-14", name: "踊り子" }],
        recall_item: "item-168",
      },
      offer("job_recall", "job_recall", { job_id: id, old_job_id: id }, ["job_id", "old_job_id"]),
    );
    await play(page, recall);
    await expect(page.locator("#actions select[name=job_id] option")).toHaveText(["剣士"]);
    await expect(page.locator("#actions select[name=old_job_id] option")).toHaveText(["剣士", "踊り子"]);
  });
});
