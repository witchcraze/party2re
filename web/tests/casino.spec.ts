import { expect, test, type Page } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { actionKey, back, commands, markup, offerAll, play, town, type Action, type Context, type Reply, inForm, openName } from "./support";

type Schemas = components["schemas"];
type Game = Schemas["CasinoRoomSummary"]["game_type"];
type Member = Schemas["CasinoMemberObservation"];

test.describe("Casino", () => {
  test.use({ locale: "en-US" });

  const menu: Schemas["CasinoMenu"] = {
    coins: 60,
    gold_per_coin: 20,
    slot_bet_rates: [1, 10, 50, 100],
    prizes: [
      { cost_coins: 100, item_id: "item-004", item_name: "賢者の石", category: 3 },
      { cost_coins: 300, item_id: "item-012", item_name: "祈りの指輪", category: 3 },
    ],
  };
  const summary = (id: string, name: string, more: Partial<Schemas["CasinoRoomSummary"]> = {}): Schemas["CasinoRoomSummary"] => ({
    id, name, leader_name: "あるじ", member_names: ["あるじ"], game_type: "indian", speed: 18, max_players: 4, rate: 10, has_password: false, allow_spectators: true, status: "waiting", participant_count: 1, spectator_count: 0, ...more,
  });
  const select = offerAll("scene_select", "選ぶ");
  const lobby = (rooms: Schemas["CasinoRoomSummary"][] = [], ...actions: Action[]): Context => {
    const data: Schemas["CasinoLobbySceneData"] = { parent: "town", menu, rooms: rooms.map((r) => ({ ...r, select_params: { target_kind: "room", target_id: r.id } })), page: { mode: "offset", offset: 0, limit: 20, next: null }, window_limit: 100 };
    return town({ scene: { location_id: "casino", kind: "facility", title: "カジノ", data }, available_actions: [...actions, back] });
  };
  const chosen = (room: Schemas["CasinoRoomSummary"]): Context => {
    const id = { room_id: room.id };
    const data: Schemas["CasinoSelectedSceneData"] = { parent: "town", menu, room, join_params: id, spectate_params: room.allow_spectators ? id : null };
    const watch = room.allow_spectators ? [offerAll("casino_room_spectate", "部屋を観戦する", id)] : [];
    return town({ scene: { location_id: "casino", kind: "subject", title: room.name, subject: { target_kind: "room", target_id: room.id }, data }, available_actions: [offerAll("casino_room_join", "部屋に参加する", id), ...watch, back] });
  };
  const ok = (action: string, context: Context, result: unknown = { room_id: "r-1" }): Reply => ({ status: 200, json: { success: true, action, result, context } });
  const group = (page: Page, name: string) => page.getByRole("group", { name });
  const form = (page: Page, name: string) => page.locator("form", { has: page.getByRole("button", { name }) });
  const settle = (page: Page) => expect(page.locator("#play-reload")).toBeEnabled();

  test("the lobby shows coins, the exchange rate, slot stakes, prizes and each room's terms", async ({ page }) => {
    const rooms = [
      summary("r-1", markup, { has_password: true, leader_name: "ゆうしゃ", member_names: ["ゆうしゃ"] }),
      summary("r-2", "まる", { game_type: "doppel", speed: 12, rate: 30, participant_count: 2, max_players: 2, status: "in_progress", allow_spectators: false, leader_name: "あるじ", member_names: ["あるじ", "あいて"] }),
    ];
    const open = lobby(rooms, offerAll("casino_slot", "スロット"), offerAll("casino_exchange", "両替"), offerAll("casino_prize_exchange", "交換"), select);
    const spin: Schemas["CasinoSlotResult"] = { bet_coins: 50, reels: ["Note", "Star", "Note"], is_win: false, multiplier: 0, payout_coins: 0, net_coins: -50, coins: 10, message: "はずれ" };
    const calls = await play(page, open, { [actionKey]: [ok("casino_slot", open, spin), ok("casino_exchange", open), ok("casino_prize_exchange", open), ok("scene_select", chosen(rooms[0]!))] });

    await expect(page.locator("#actions > p")).toHaveText("60 coins / 1 coin for 20G");
    await expect(group(page, "Play slots").getByRole("button")).toHaveText(["1 coins", "10 coins", "50 coins", "100 coins"]);
    await openName(page, "Exchange prize");
    await expect(form(page, "Exchange prize").locator("option")).toHaveText(["賢者の石 100 coins", "祈りの指輪 300 coins"]);
    await openName(page, "Choose");
    await expect(group(page, "Choose").getByRole("button")).toHaveText([`${markup} Indian Relaxed Rate 10 [1/4] ゆうしゃ`, "まる Doppel Brisk Wager 30 [2/2] In play (no visitors) あるじ / あいて"]);

    await openName(page, "Play slots");
    await group(page, "Play slots").getByRole("button", { name: "50 coins" }).click();
    await expect(page.locator("#play-result")).toHaveText("はずれ");
    await openName(page, "Exchange coins");
    await form(page, "Exchange coins").getByLabel("Coins").fill("5");
    await inForm(page, "Exchange coins").click();
    await settle(page);
    await openName(page, "Exchange prize");
    await form(page, "Exchange prize").locator("select").selectOption({ label: "祈りの指輪 300 coins" });
    await inForm(page, "Exchange prize").click();
    await settle(page);
    await openName(page, "Choose");
    await group(page, "Choose").getByRole("button").first().click();
    await expect(page.locator("#scene-title")).toHaveText(markup);
    expect(commands(calls)).toEqual([
      { action: "casino_slot", params: { bet: 50 } },
      { action: "casino_exchange", params: { coins: 5 } },
      { action: "casino_prize_exchange", params: { cost_coins: 300, count: 1 } },
      { action: "scene_select", params: { target_kind: "room", target_id: "r-1" } },
    ]);
  });

  test("a chosen room is joined while a seat is free and watched where allowed, with its password", async ({ page }) => {
    const locked = summary("r-1", "ひみつ", { has_password: true, leader_name: "あるじ", member_names: ["あるじ", "あいて"], participant_count: 2 });
    const full = chosen(summary("r-2", "まんいん", { participant_count: 4 }));
    const closed = chosen(summary("r-3", "うちわ", { allow_spectators: false }));
    const calls = await play(page, chosen(locked), { [actionKey]: [ok("casino_room_join", chosen(locked)), ok("casino_room_spectate", full), ok("casino_room_spectate", closed), ok("casino_room_join", closed)] });
    await expect(group(page, "Join a room").getByRole("button")).toHaveText("ひみつ Indian Relaxed Rate 10 [2/4] あるじ / あいて");
    await group(page, "Join a room").getByLabel("Password for ひみつ").fill("door");
    await group(page, "Join a room").getByRole("button").click();
    await settle(page);
    await openName(page, "Watch a room");
    await group(page, "Watch a room").getByLabel("Password for ひみつ").fill("gate");
    await group(page, "Watch a room").getByRole("button").click();

    await expect(page.locator("#scene-title")).toHaveText("まんいん");
    await expect(group(page, "Join a room")).toHaveCount(0);
    await expect(page.locator("#actions input")).toHaveCount(0); // an open room asks no password
    await group(page, "Watch a room").getByRole("button").click();

    await expect(page.locator("#scene-title")).toHaveText("うちわ");
    await expect(group(page, "Watch a room")).toHaveCount(0);
    await group(page, "Join a room").getByRole("button").click();
    await expect.poll(() => commands(calls)).toEqual([
      { action: "casino_room_join", params: { room_id: "r-1", password: "door" } },
      { action: "casino_room_spectate", params: { room_id: "r-1", password: "gate" } },
      { action: "casino_room_spectate", params: { room_id: "r-2" } },
      { action: "casino_room_join", params: { room_id: "r-3" } },
    ]);
  });

  // Each table as the server publishes it to a player, to a visitor and after its settlement.
  const me = { character_id: "char-1", character_name: "ゆうしゃ", is_spectator: false };
  const peer = { character_id: "char-2", character_name: "あいて", is_spectator: false };
  const visitor: Member = { character_id: "char-3", character_name: "きゃく", is_spectator: true, action: "", card: -1 };
  const hidden = { card: -1, card_display: "？" };
  const header = ["Name", "Leader", "Move", "Card"];
  const games: {
    game: Game;
    stake: { field: string; value: number };
    actions: [value: string, label: string][];
    playing: Member[];
    player: string[][];
    watching: Member[];
    watched: string[][];
    settled: Member[];
    result: string[][];
    facts: string;
  }[] = [
    {
      game: "indian",
      stake: { field: "select[name=rate]", value: 10 },
      actions: [["call", "Continue"], ["showdown", "Showdown"], ["fold", "Fold"]],
      // The viewer's own card is the one hidden.
      playing: [{ ...me, action: "", ...hidden }, { ...peer, action: "call", card: 12, card_display: "Ｋ" }, visitor],
      player: [["ゆうしゃ", "★", "Deciding", "？"], ["あいて", "", "Continue", "Ｋ"], ["きゃく", "", "Watching", ""]],
      watching: [{ ...me, action: "", card: 0, card_display: "Ａ" }, { ...peer, action: "call", card: 12, card_display: "Ｋ" }, visitor],
      watched: [["ゆうしゃ", "★", "Deciding", "Ａ"], ["あいて", "", "Continue", "Ｋ"], ["きゃく", "", "Watching", ""]],
      settled: [{ ...me, action: "waiting", card: 0, card_display: "Ａ" }, { ...peer, action: "waiting", card: 12, card_display: "Ｋ" }],
      result: [["ゆうしゃ", "★", "Waiting", "Ａ"], ["あいて", "", "Waiting", "Ｋ"]],
      facts: "Indian / Relaxed / Rate 10 / Current rate 20 (max 50) / Pot 40",
    },
    {
      game: "highlow",
      stake: { field: "select[name=rate]", value: 10 },
      actions: [["call", "Continue"], ["high", "High"], ["low", "Low"], ["fold", "Fold"]],
      playing: [{ ...me, action: "", card: 3, card_display: "４" }, { ...peer, action: "hidden", ...hidden }, visitor],
      player: [["ゆうしゃ", "★", "Deciding", "４"], ["あいて", "", "???", "？"], ["きゃく", "", "Watching", ""]],
      watching: [{ ...me, action: "", ...hidden }, { ...peer, action: "hidden", ...hidden }, visitor],
      watched: [["ゆうしゃ", "★", "Deciding", "？"], ["あいて", "", "???", "？"], ["きゃく", "", "Watching", ""]],
      settled: [{ ...me, action: "high", card: 3, card_display: "４" }, { ...peer, action: "low", card: 1, card_display: "２" }],
      result: [["ゆうしゃ", "★", "High", "４"], ["あいて", "", "Low", "２"]],
      facts: "High & Low / Relaxed / Rate 10 / Current rate 20 (max 50) / Pot 40",
    },
    {
      game: "doppel",
      stake: { field: "input[name=rate]", value: 10 },
      actions: [["★", "★"], ["●", "●"], ["◆", "◆"]],
      playing: [{ ...me, action: "", card: -1 }, { ...peer, action: "hidden", ...hidden }, visitor],
      player: [["ゆうしゃ", "★", "Deciding", ""], ["あいて", "", "???", "？"], ["きゃく", "", "Watching", ""]],
      watching: [{ ...me, action: "", card: -1 }, { ...peer, action: "hidden", ...hidden }, visitor],
      watched: [["ゆうしゃ", "★", "Deciding", ""], ["あいて", "", "???", "？"], ["きゃく", "", "Watching", ""]],
      settled: [{ ...me, action: "waiting", card: 0, card_display: "★" }, { ...peer, action: "waiting", card: 1, card_display: "●" }],
      result: [["ゆうしゃ", "★", "Waiting", "★"], ["あいて", "", "Waiting", "●"]],
      facts: "Doppel / Relaxed / Wager 10 / Pot 40",
    },
  ];

  for (const { game, stake, actions, playing, player, watching, watched, settled, result, facts } of games) {
    const id = { room_id: "r-1" };
    const leave = offerAll("casino_room_leave", "部屋を出る", id);
    const table = (members: Member[], controls: Partial<Schemas["CasinoRoomControls"]>, round: number, offers: Action[], winners?: string[]): Context => {
      const status = round > 0 ? "in_progress" : "waiting";
      const room: Schemas["CasinoRoomObservation"] = { ...summary("r-1", "たく", { game_type: game, status, participant_count: 2 }), leader_character_id: "char-1", round, current_bet: round > 0 ? 20 : 10, max_bet: 50, pot: round > 0 ? 40 : 0, ...(winners && { winner_character_ids: winners }) };
      const casino: Schemas["CasinoRoomSceneData"] = { coins: 90, view: { room, members }, controls: { role: "leader", can_start: round === 0, actions: [], kick_targets: [], ...controls } };
      return town({ scene: { location_id: "casino", kind: "activity", title: "たく レート10枚", data: { activities: [], casino } }, available_actions: [...offers, leave] });
    };
    const rows = async (page: Page, expected: string[][]) => {
      const lines = page.locator("#scene-details tr");
      await expect(lines).toHaveCount(expected.length + 1);
      for (const [i, cells] of [header, ...expected].entries()) await expect(lines.nth(i).locator("th, td")).toHaveText(cells);
    };

    test(`${game} is created, started, played to its settlement and left`, async ({ page }) => {
      const open = lobby([], offerAll("casino_room_create", "カジノ部屋を作る"));
      const undealt: Member[] = [{ ...me, action: "waiting", card: -1 }, { ...peer, action: "waiting", card: -1 }];
      const controls = { kick_targets: [{ character_id: "char-2", name: "あいて" }] };
      const before = [offerAll("casino_room_start", "ゲームを始める", id), offerAll("casino_room_kick", "きっく", id), offerAll("casino_room_invite", "さそう", id)];
      const waiting = table(undealt, controls, 0, before);
      const started = table(playing, { can_start: false, actions: actions.map(([value]) => value) }, 2, [offerAll("casino_room_action", "ゲームの行動を選ぶ", id)]);
      const after = table(settled, controls, 0, before, ["char-2"]);
      const calls = await play(page, open, {
        [actionKey]: [ok("casino_room_create", waiting), ok("casino_room_invite", waiting, { message: "", candidates: [{ name: "ともだち" }] }), ok("casino_room_start", started), ok("casino_room_action", after), ok("casino_room_kick", after), ok("casino_room_leave", open)],
      });

      const create = form(page, "Open a room");
      await create.locator("input[name=name]").fill("たく");
      await create.locator("select[name=game_type]").selectOption({ label: { indian: "Indian", highlow: "High & Low", doppel: "Doppel" }[game] });
      if (game === "doppel") {
        await expect(create.locator(stake.field)).toHaveAttribute("min", "10");
        await expect(create.locator(stake.field)).toHaveValue("10");
      } else {
        await expect(create.locator(`${stake.field} option`)).toHaveText(["1", "5", "10", "20", "50", "100", "500", "1000", "5000"]);
        await create.locator(stake.field).selectOption("10");
      }
      await inForm(page, "Open a room").click();

      await expect(page.locator("#scene-title")).toHaveText("たく レート10枚");
      await expect(page.locator("#status-list dt", { hasText: "Coins" }).locator("+ dd")).toHaveText("90");
      await expect(page.locator("#scene-details caption")).toHaveText("Before the game");
      await rows(page, [["ゆうしゃ", "★", "Waiting", ""], ["あいて", "", "Waiting", ""]]);
      await openName(page, "Invite");
      await inForm(page, "Invite").click();
      await expect(page.locator("#play-result")).toContainText("ともだち");
      await page.getByRole("button", { name: "Start the game" }).click();

      await expect(page.locator("#scene-details caption")).toHaveText("Round 2");
      await expect(page.locator("#scene-details > p")).toHaveText(facts);
      await rows(page, player);
      await expect(group(page, "Choose a move").getByRole("button")).toHaveText(actions.map(([, label]) => label));
      await group(page, "Choose a move").getByRole("button").nth(1).click();

      await rows(page, result);
      await expect(page.locator("#scene-details > p").last()).toHaveText("Winners of the last game: あいて");
      await openName(page, "Remove a member");
      await group(page, "Remove a member").getByRole("button", { name: "あいて" }).click();
      await settle(page);
      await page.getByRole("button", { name: "Leave the room" }).click();
      await expect(page.locator("#scene-title")).toHaveText("Casino");
      expect(commands(calls)).toEqual([
        { action: "casino_room_create", params: { name: "たく", speed: 12, game_type: game, max_players: 8, rate: stake.value, allow_spectators: true } },
        { action: "casino_room_invite", params: id },
        { action: "casino_room_start", params: id },
        { action: "casino_room_action", params: { ...id, action: actions[1]![0] } },
        { action: "casino_room_kick", params: { ...id, target_character_id: "char-2" } },
        { action: "casino_room_leave", params: id },
      ]);
    });

    test(`${game} is watched without any move and left`, async ({ page }) => {
      const open = lobby();
      const seat = table(watching, { role: "spectator", can_start: false }, 2, []);
      const calls = await play(page, chosen(summary("r-1", "たく", { game_type: game })), { [actionKey]: [ok("casino_room_spectate", seat), ok("casino_room_leave", open)] });
      await openName(page, "Watch a room");
      await group(page, "Watch a room").getByRole("button").click();
      await rows(page, watched);
      await expect(page.locator("#names button")).toHaveText(["Leave the room"]);
      await page.getByRole("button", { name: "Leave the room" }).click();
      await expect(page.locator("#scene-title")).toHaveText("Casino");
      expect(commands(calls).map((c) => c.action)).toEqual(["casino_room_spectate", "casino_room_leave"]);
    });
  }
});
