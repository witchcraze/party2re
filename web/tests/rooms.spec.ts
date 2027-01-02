import { expect, test } from "@playwright/test";
import { actionKey, back, commands, offer, play, questList, town, type Action, type Context, type Reply, speakIn, openName, inForm, offerAll } from "./support";

test.describe("Rooms", () => {
  test.use({ locale: "en-US" });
  type Schemas = import("../src/api/schema.gen").components["schemas"];

  const room = { type: "string" };
  const challenge = offer("challenge_create", "チャレンジをつくる", { name: { type: "string" }, stage_id: { type: "string" }, speed: { type: "integer", enum: [3, 18, 25] } }, ["name", "stage_id", "speed"]);
  const dungeon = offer("dungeon_create", "ダンジョンをつくる", { name: { type: "string" }, stage_id: { type: "string" }, speed: { type: "integer", enum: [3, 18, 25] }, max_members: { type: "integer", default: 4 } }, ["name", "stage_id", "speed", "max_members"]);
  const arena = offer(
    "pvp_create",
    "闘技場をつくる",
    { name: { type: "string" }, bet: { type: "integer", minimum: 10, default: 10 }, stage: { type: "integer", minimum: 0, maximum: 27, default: 0 }, max_members: { type: "integer", minimum: 2, maximum: 8, default: 8 }, target_wins: { type: "integer", minimum: 1, maximum: 3, default: 1 } },
    ["name", "bet"],
  );
  const pvpJoin = offer("pvp_join", "闘技場にさんかする", { room_id: room, password: { type: "string" } }, ["room_id"]);
  const gvgJoin = offer("gvg_join", "ギルド戦にさんかする", { room_id: room, password: { type: "string" } }, ["room_id"]);
  const spectate = offer("run_spectate", "けんがく", { room_id: room, password: { type: "string" } }, ["room_id"]);
  const sealing = offer("sealing_join", "封印戦にさんかする", { run_id: room, command_id: { type: "string", minLength: 1 } }, ["run_id", "command_id"]);
  const join = offer("party_join", "パーティーに参加", { party_id: room, password: { type: "string" } }, ["party_id"]);
  const quest = (data: Partial<Schemas["QuestSceneData"]>, actions: Action[] = [join, pvpJoin, gvgJoin, spectate, sealing, back]) =>
    town({ scene: { location_id: "quest", kind: "facility", title: "冒険中のパーティー", data: { ...questList, ...data } }, available_actions: actions });
  const ok = (action: string, context: Context): Reply => ({ status: 200, json: { success: true, action, result: {}, context } });

  const matchRow = { leader_character_id: "c-9", leader_name: "あるじ", speed: 3, stage: 0, prize_pool: 0, target_wins: 1, status: "recruiting", round: 0, created_at: "2026-12-16T00:00:00Z", has_password: false, allow_spectators: true };
  const openArena = { ...matchRow, id: "pvp-1", name: "あそび", bet: 100, current_members: 1, max_members: 2, member_names: ["あるじ"], has_password: true, join_params: { room_id: "pvp-1" } };
  const fullArena = { ...matchRow, id: "pvp-2", name: "まんいん", bet: 50, current_members: 2, max_members: 2, member_names: ["あるじ", "きゃく"], spectate_params: { room_id: "pvp-2" } };
  const guildBattle = { ...matchRow, id: "gvg-1", name: "せんそう", current_members: 1, max_members: 4, member_names: ["あるじ"], join_params: { room_id: "gvg-1" } };
  const runRow = { round: 2, speed: 3, leader_name: "あるじ", max_members: 4, has_password: false, allow_spectators: true };
  const watchable = { ...runRow, kind: "challenge" as const, room_id: "lobby-9", name: "しれん", stage_id: "0", stage_name: "最弱逆襲", member_names: ["あるじ", "なかま"], spectate_params: { room_id: "lobby-9" } };
  const closed = { ...watchable, room_id: "lobby-8", name: "ひみつ", allow_spectators: false, spectate_params: undefined };
  const seal = { ...runRow, room_id: "seal-1", name: "封印の間", stage_id: "s-1", leader_name: "@魔王", member_names: [], join_params: { run_id: "seal-1" } };
  const fullParty = {
    id: "party-7", name: "ふかく", stage_id: "d-2", stage_name: "地下迷宮", speed: 3, status: "recruiting", max_members: 2, current_members: 2, kind: "dungeon" as const,
    has_password: true, allow_spectators: true, leader_character_id: "c-9", leader_name: "あるじ", member_names: ["あるじ", "なかま"], created_at: "2026-12-16T00:00:00Z", spectate_params: { room_id: "party-7" },
  };
  const openParty = { ...fullParty, id: "party-6", name: "あき", current_members: 1, member_names: ["あるじ"], has_password: false, join_params: { party_id: "party-6" }, spectate_params: undefined };
  const privateParty = { ...fullParty, id: "party-5", name: "うちわ", has_password: false, allow_spectators: false, spectate_params: undefined };
  const rooms = quest({ parties: [openParty, fullParty, privateParty], arenas: [openArena, fullArena], guild_battles: [guildBattle], runs: [watchable, closed], sealing_rooms: [seal] });

  test("a name input is labelled by its form, generically outside the quest and guild forms", async ({ page }) => {
    const named = (action: string) => offer(action, action, { name: { type: "string" } }, ["name"]);
    await play(page, quest({}, [named("guild_create"), named("casino_room_create"), named("name_change")]));
    const form = (name: string) => page.locator("form", { has: page.getByRole("button", { name }) });
    await expect(form("Create guild").locator("label")).toHaveText("Guild name");
    await openName(page, "Open a room");
    await expect(form("Open a room").locator("label")).toHaveText("Room name");
    await openName(page, "Change name");
    await expect(form("Change name").locator("label")).toHaveText("Name");
  });

  test("each creation form selects from its own listed stages under the original's field names and defaults", async ({ page }) => {
    const list = quest({ stages: [{ id: "0", name: "はじまりの森" }], challenge_stages: [{ id: "0", name: "最弱逆襲" }, { id: "1", name: "怒羊牧場" }], dungeon_stages: [{ id: "0", name: "地下迷宮" }], match_stages: [{ stage: 0, name: "草原" }, { stage: 3, name: "火山" }] }, [challenge, dungeon, arena]);
    const calls = await play(page, list, { [actionKey]: ok("pvp_create", list) });
    const form = (name: string) => page.locator("form", { has: page.getByRole("button", { name }) });
    await expect(form("Open a challenge").locator("select[name=stage_id] option")).toHaveText(["最弱逆襲", "怒羊牧場"]);
    await openName(page, "Open a dungeon party");
    await expect(form("Open a dungeon party").locator("select[name=stage_id] option")).toHaveText(["地下迷宮"]);
    await openName(page, "Open an arena");
    await expect(form("Open an arena").locator("select[name=stage] option")).toHaveText(["草原", "火山"]); // the original's select has no blank
    await expect(page.locator("#actions input[name=stage_id], #actions input[name=stage]")).toHaveCount(0);

    await openName(page, "Open a challenge");
    await expect(form("Open a challenge").getByLabel("Challenge name")).toBeVisible();
    await openName(page, "Open a dungeon party");
    await expect(form("Open a dungeon party").getByLabel("Party name")).toBeVisible();
    await expect(form("Open a dungeon party").getByLabel("Members")).toHaveValue("4");
    await openName(page, "Open an arena");
    await expect(form("Open an arena").getByLabel("Bet")).toHaveValue("10");
    await expect(form("Open an arena").getByLabel("Members")).toHaveValue("8");
    const wins = form("Open an arena").getByLabel("Wins needed");
    await expect(wins).toHaveValue("1");
    await expect(wins).toHaveAttribute("max", "3");

    await form("Open an arena").getByLabel("Arena name").fill("とうぎ");
    await form("Open an arena").locator("select[name=stage]").selectOption({ label: "火山" });
    await inForm(page, "Open an arena").click();
    await expect.poll(() => commands(calls)).toEqual([{ action: "pvp_create", params: { name: "とうぎ", stage: 3, bet: 10, max_members: 8, target_wins: 1 } }]);
  });

  test("a new room's password is typed in sight, in its form only", async ({ page }) => {
    await play(page, quest({}, [offerAll("gvg_create", "ギルド戦をつくる")]));
    const field = page.locator("#actions input[name=passphrase]");
    await expect(field).toHaveJSProperty("type", "text");
    await expect(field).toHaveAttribute("autocomplete", "off");
    await page.locator("#say-text").fill("＠Open a guild battle>せんそう");
    await expect(page.locator("#say-hint")).not.toContainText("Password");
  });

  test("listed rooms are joined or watched by their rows, a locked room with its password", async ({ page }) => {
    const calls = await play(page, rooms, { [actionKey]: [ok("pvp_join", rooms), ok("gvg_join", rooms), ok("run_spectate", rooms), ok("sealing_join", rooms)] });
    await expect(page.locator("#actions [name=room_id], #actions [name=run_id]")).toHaveCount(0);
    const group = (name: string) => page.getByRole("group", { name });
    await expect(page.locator("#names button").first()).toHaveText("Join"); // open at once
    await expect(group("Join")).toBeVisible();
    await openName(page, "Join an arena");
    await expect(group("Join an arena").getByRole("button")).toHaveText(["Waiting あそび Brisk Arena Bet 100G [1/2] あるじ"]);
    await openName(page, "Join a guild battle");
    await expect(group("Join a guild battle").getByRole("button")).toHaveText(["Waiting せんそう Brisk Guild battle [1/4] あるじ"]);
    await openName(page, "Join a sealing battle");
    await expect(group("Join a sealing battle").getByRole("button")).toHaveText(["Sealing 封印の間 Brisk [0/4]"]);
    // A full room allowing visitors and a started run are watched; a run closed to visitors is only listed, as 見学×.
    await openName(page, "Watch");
    await expect(group("Watch").getByRole("button")).toHaveText(["Full ふかく Brisk Dungeon 地下迷宮 [2/2] あるじ / なかま", "Full まんいん Brisk Arena Bet 50G [2/2] あるじ / きゃく", "Under way しれん Brisk Challenge 最弱逆襲 [2/4] あるじ / なかま"]);
    // A full lobby is not offered for ＠さんか: it is watched or, closed to visitors, only listed.
    await openName(page, "Join");
    await expect(group("Join").getByRole("button")).toHaveText(["Waiting あき Brisk Dungeon 地下迷宮 [1/2] あるじ"]);
    await expect(page.locator("#scene-details li")).toHaveText(["Full うちわ Brisk Dungeon 地下迷宮 [2/2] あるじ / なかま (no visitors)", "Under way ひみつ Brisk Challenge 最弱逆襲 [2/4] あるじ / なかま (no visitors)"]);

    const settle = () => expect(page.locator("#play-reload")).toBeEnabled();
    await openName(page, "Join an arena");
    const phrase = group("Join an arena").getByLabel("Password for あそび");
    await expect(phrase).toHaveJSProperty("type", "text"); // no password manager answers a word that friends share
    await expect(phrase).toHaveAttribute("autocomplete", "off");
    await phrase.fill("secret");
    await group("Join an arena").getByRole("button").click();
    await settle();
    await openName(page, "Join a guild battle");
    await group("Join a guild battle").getByRole("button").click();
    await settle();
    await openName(page, "Watch");
    await group("Watch").getByRole("button", { name: /しれん/ }).click();
    await settle();
    await openName(page, "Watch");
    await group("Watch").getByLabel("Password for ふかく").fill("door");
    await group("Watch").getByRole("button", { name: /ふかく/ }).click();
    await settle();
    await openName(page, "Join a sealing battle");
    await group("Join a sealing battle").getByRole("button").click();
    await settle();
    expect(commands(calls)).toEqual([
      { action: "pvp_join", params: { room_id: "pvp-1", password: "secret" } },
      { action: "gvg_join", params: { room_id: "gvg-1" } },
      { action: "run_spectate", params: { room_id: "lobby-9" } },
      { action: "run_spectate", params: { room_id: "party-7", password: "door" } },
      { action: "sealing_join", params: { run_id: "seal-1", command_id: expect.stringMatching(/^[0-9a-f]{32}$/) } },
    ]);
  });

  test("a stale row keeps the rejection with the refreshed list", async ({ page }) => {
    const gone = quest({ runs: [closed] });
    const calls = await play(page, rooms, { [actionKey]: { status: 422, json: { success: false, error: { code: "SPECTATE_NOT_ALLOWED", message: "x" }, context: gone } } });
    await openName(page, "Watch");
    await page.getByRole("group", { name: "Watch" }).getByRole("button", { name: /しれん/ }).click();
    await expect(page.locator("#play-status")).not.toBeEmpty();
    await expect(page.getByRole("group", { name: "Watch" })).toHaveCount(0);
    expect(commands(calls)).toEqual([{ action: "run_spectate", params: { room_id: "lobby-9" } }]);
  });

  for (const kind of ["pvp", "gvg"] as const) {
    test(`a ${kind} waiting room shows its roster and removes only another member`, async ({ page }) => {
      const leader = { id: "char-1", name: "ゆうしゃ", team_id: "red", hp: 7, max_hp: 11, hp_percent: 63, npc: false, enemy: false, leader: true };
      const guest = { ...leader, id: "char-2", name: "なかま", hp: 9, max_hp: 9, leader: false };
      const kick = offer(`${kind}_kick`, "部屋のメンバーを外す", { room_id: { type: "string", const: "room-1" }, target_character_id: room }, ["room_id", "target_character_id"], { room_id: "room-1" });
      const data: Schemas["ActivitySceneData"] = {
        activities: [{ kind, id: "room-1", role: "leader", phase: "recruiting", round: 0, actions: [kick.action] }],
        [kind]: { room_name: "あそび", target_wins: 1, actors: [leader, guest], kick_targets: [{ character_id: guest.id, name: guest.name }] },
      };
      const lobby = town({ scene: { location_id: kind, kind: "activity", title: "あそび", data }, available_actions: [kick] });
      const calls = await play(page, lobby, { [actionKey]: ok(kick.action, lobby) });
      await expect(page.locator("#members li")).toHaveText(["ゆうしゃ HP 7/11", "なかま HP 9/9"]);
      await page.getByRole("group", { name: "Remove a member" }).getByRole("button", { name: "なかま" }).click();
      await expect.poll(() => commands(calls)).toEqual([{ action: kick.action, params: { room_id: "room-1", target_character_id: "char-2" } }]);
    });
  }

  test("the Japanese view translates quest, room, Gateway and casino refusals", async ({ page }) => {
    const view = quest({ guild_battles: [guildBattle] }, [gvgJoin]);
    const cases: [number, string, string, string][] = [
      [404, "ACTION_NOT_FOUND", "Unknown action.", "その操作は存在しません。"],
      [422, "ADVENTURE_DAILY_LIMIT", "Daily adventure entry already used.", "本日の冒険はすでに終えています。"],
      [404, "CASINO_ROOM_NOT_FOUND", "casino room not found", "そのカジノの部屋は見つかりません。"],
      [422, "CASINO_INSUFFICIENT_COINS", "insufficient casino coins", "手持ちのコインでは足りません。必要な枚数を確かめてください。"],
      [400, "CASINO_INVALID_NAME", "room name must be 1 to 50 characters without whitespace or prohibited characters", "部屋名は空白や使えない文字を除き、1〜50文字で入力してください。"],
      [400, "CASINO_INVALID_RATE", "choose a listed rate, or stake at least 10 coins on doppel", "賭けるコインの枚数が正しくありません。ドッペルでは10枚以上を入力してください。"],
      [422, "CASINO_SLOT_JOB_REQUIRED", "job 46 (gambler) is required for 200 slot", "200コインスロットはギャンブラーのみ遊べます。"],
      [400, "CHALLENGE_INVALID_NAME", "Challenge name must be 1 to 50 characters without whitespace or prohibited characters.", "チャレンジ名は空白や使えない文字を除き、1〜50文字で入力してください。"],
      [409, "CONTEST_NOT_ACTIVE", "No contest is open for voting.", "今は投票を受け付けているコンテストがありません。"],
      [400, "DUNGEON_INVALID_NAME", "Room name must be 1 to 50 characters without whitespace or prohibited characters.", "部屋名は空白や使えない文字を除き、1〜50文字で入力してください。"],
      [403, "FORBIDDEN", "Character does not belong to this player.", "このキャラクターは操作できません。"],
      [403, "GVG_NOT_IN_ROOM", "Character is not in this GvG room.", "このギルド戦の部屋にいません。"],
      [400, "HELPER_QUEST_NOT_FOUND", "The request is no longer on the board. Choose one of the observed requests.", "その依頼はもうありません。表示されている依頼から選んでください。"],
      [400, "INVALID_SELECTION", "Invalid scene, subject or page.", "行き先や対象、ページの指定が正しくありません。"],
      [403, "NAVIGATION_FORBIDDEN", "Character is not owned.", "このキャラクターの画面は操作できません。"],
      [409, "PARTY_ACTOR_BUSY", "Character is already in a party or another activity.", "すでに別のパーティーや行動に参加しています。"],
      [409, "PVP_ROOM_INACTIVE", "PvP room expired due to inactivity.", "しばらく動きがなかったため、この闘技場の部屋は終了しました。"],
      [422, "PVP_ACTOR_SLEEPING", "Character is sleeping.", "睡眠中のため、闘技場には参加できません。"],
      [409, "RESCUE_ACTIVITY_REMAINING", "Feature activity remains; finish or recover it through its own actions.", "進行中の行動が残っています。それぞれの画面で終了するか、回復を行ってください。"],
      [409, "RUN_BUSY", "A participant has unfinished run work.", "未完了の進行処理が残っているため、今は行えません。"],
      [422, "RUN_NO_TREASURE", "No unopened treasure box remains.", "開けられる宝箱はもう残っていません。"],
      [422, "RUN_ROSTER_INVALID", "The run roster is not admissible.", "メンバー構成や定員の条件を満たしていないため、行えません。"],
      [404, "SELECTION_NOT_FOUND", "Selected subject is unavailable.", "選んだ対象は見つからないか、今は利用できません。"],
      [409, "HELPER_GUILD_REQUIRED", "ギルド依頼 requires guild membership.", "このギルド専用依頼を受けるにはギルドへの所属が必要です。"],
      [409, "HELPER_CONDITION_UNMET", "Not enough やくそう (3 required).", "依頼の達成条件を満たしていません。持ち物や預かり所、牧場を確認してください。"],
      [403, "PARTY_NOT_LEADER", "Only the room leader can remove members.", "この操作を行えるのはパーティーリーダーだけです。"],
    ];
    await play(page, view, {
      [actionKey]: cases.map(([status, code, message]) => ({ status, json: { success: false, error: { code, message }, context: view } })),
    });
    await speakIn(page, "日本語");
    for (const [, , , expected] of cases) {
      await page.getByRole("button", { name: /せんそう/ }).click();
      await expect(page.locator("#play-status")).toHaveText(expected);
    }
  });
});
