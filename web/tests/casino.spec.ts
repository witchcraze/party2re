import { expect, test, type Page } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { actionKey, back, commands, contextKey, markup, offerAll, play, say, town, type Action, type Context, type Reply, inForm, openName, speakIn } from "./support";

type Schemas = components["schemas"];
type Game = Schemas["CasinoLobbyRoom"]["game_type"];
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
  const summary = (id: string, name: string, more: Partial<Schemas["CasinoLobbyRoom"]> = {}): Schemas["CasinoLobbyRoom"] => ({
    id, name, leader_name: "あるじ", member_names: ["あるじ"], game_type: "indian", speed: 18, max_players: 4, rate: 10, has_password: false, allow_spectators: true, status: "waiting", participant_count: 1, spectator_count: 0, ...more,
  });
  /** A command as the server publishes it: under its ＠ name, and written into the box by a press. */
  const published = (action: string, label: string, verb: string, template?: Record<string, unknown>): Action => ({ ...offerAll(action, label, template), verb, category: "social" });
  const slot = published("casino_slot", "カジノスロット", "＄{bet}すろっと");
  const joining = published("casino_room_join", "部屋に参加する", "さんか");
  const visiting = published("casino_room_spectate", "部屋を観戦する", "けんがく");
  const lobby = (rooms: Schemas["CasinoLobbyRoom"][] = [], ...actions: Action[]): Context => {
    const data: Schemas["CasinoLobbySceneData"] = { parent: "town", menu, rooms: rooms.map((r) => ({ ...r, ...(r.participant_count < r.max_players && { join_params: { room_id: r.id } }), ...(r.allow_spectators && { spectate_params: { room_id: r.id } }) })), page: { mode: "offset", offset: 0, limit: 20, next: null }, window_limit: 100 };
    return town({ scene: { location_id: "casino", kind: "facility", title: "カジノ", data }, available_actions: [...actions, back] });
  };
  const ok = (action: string, context: Context, result: unknown = { room_id: "r-1" }): Reply => ({ status: 200, json: { success: true, action, result, context } });
  const group = (page: Page, name: string) => page.getByRole("group", { name });
  const form = (page: Page, name: string) => page.locator("form", { has: page.getByRole("button", { name }) });
  const send = (page: Page) => page.locator("#say [type=submit]").click();
  const settle = (page: Page) => expect(page.locator("#play-reload")).toBeEnabled();

  test("the lobby shows coins, the exchange rate, slot stakes, prizes and each room's terms", async ({ page }) => {
    const rooms = [
      summary("r-1", markup, { has_password: true, leader_name: "ゆうしゃ", member_names: ["ゆうしゃ"] }),
      summary("r-2", "まる", { game_type: "doppel", speed: 12, rate: 30, participant_count: 2, max_players: 2, status: "in_progress", allow_spectators: false, leader_name: "あるじ", member_names: ["あるじ", "あいて"] }),
    ];
    const open = lobby(rooms, slot, published("casino_exchange", "両替", "りょうがえ"), published("casino_prize_exchange", "交換", "こうかん"), joining, visiting);
    const spin: Schemas["CasinoSlotResult"] = { bet_coins: 50, reels: ["Note", "Star", "Note"], is_win: false, multiplier: 0, payout_coins: 0, net_coins: -50, coins: 10, message: "はずれ" };
    const calls = await play(page, open, { [actionKey]: [ok("casino_slot", open, spin), ok("casino_exchange", open), ok("casino_prize_exchange", open), ok("casino_room_join", open)] });

    await expect(page.locator("#actions > p")).toHaveText("60 coins / 1 coin for 20G");
    await expect(group(page, "Play slots").getByRole("button")).toHaveText(["1 coins", "10 coins", "50 coins", "100 coins"]);
    await openName(page, "Exchange prize");
    await expect(form(page, "Exchange prize").locator("option")).toHaveText(["賢者の石 100 coins", "祈りの指輪 300 coins"]);
    await openName(page, "Join a room");
    await expect(group(page, "Join a room").getByRole("button")).toHaveText([`${markup} Indian Relaxed Rate 10 [1/4] Waiting ゆうしゃ`]);
    await expect(page.locator("#scene-details li")).toHaveText(["まる Doppel Brisk Wager 30 [2/2] In play (no visitors) あるじ / あいて"]);

    await openName(page, "Play slots");
    await group(page, "Play slots").getByRole("button", { name: "50 coins" }).click();
    await send(page);
    await expect(page.locator("#play-result")).toHaveText("はずれ");
    await openName(page, "Exchange coins");
    await form(page, "Exchange coins").getByLabel("Coins").fill("5");
    await inForm(page, "Exchange coins").click();
    await settle(page);
    await openName(page, "Exchange prize");
    await form(page, "Exchange prize").locator("select").selectOption({ label: "祈りの指輪 300 coins" });
    await inForm(page, "Exchange prize").click();
    await settle(page);
    await openName(page, "Join a room");
    await group(page, "Join a room").getByLabel(`Password for ${markup}`).fill("door");
    await group(page, "Join a room").getByRole("button").click();
    await settle(page);
    expect(commands(calls)).toEqual([
      { action: "casino_slot", params: { bet: 50 } },
      { action: "casino_exchange", params: { coins: 5 } },
      { action: "casino_prize_exchange", params: { cost_coins: 300, count: 1 } },
      { action: "casino_room_join", params: { room_id: "r-1", password: "door" } },
    ]);
  });

  test("a listed room is joined while a seat is free and watched where allowed", async ({ page }) => {
    const rooms = lobby([summary("r-2", "まんいん", { participant_count: 4 }), summary("r-3", "うちわ", { allow_spectators: false }), summary("r-1", "ひみつ", { has_password: true })], slot, joining, visiting);
    const calls = await play(page, rooms, { [actionKey]: [ok("casino_room_spectate", rooms), ok("casino_room_spectate", rooms), ok("casino_room_join", rooms)] });
    await openName(page, "Watch a room");
    await expect(group(page, "Watch a room").getByRole("button")).toHaveText([/^まんいん/, /^ひみつ/]);
    await group(page, "Watch a room").getByLabel("Password for ひみつ").fill("gate");
    await group(page, "Watch a room").getByRole("button", { name: /ひみつ/ }).click();
    await settle(page);
    await openName(page, "Watch a room");
    await group(page, "Watch a room").getByRole("button", { name: /まんいん/ }).click(); // an open room asks no password, and watching goes at one press
    await settle(page);
    await openName(page, "Join a room");
    await expect(group(page, "Join a room").getByRole("button")).toHaveText([/^うちわ/, /^ひみつ/]);
    await group(page, "Join a room").getByRole("button", { name: /うちわ/ }).click();
    await expect(page.locator("#say-text")).toHaveValue("＠さんか>うちわ"); // written first, as in the original's list
    await send(page);
    await expect.poll(() => commands(calls)).toEqual([
      { action: "casino_room_spectate", params: { room_id: "r-1", password: "gate" } },
      { action: "casino_room_spectate", params: { room_id: "r-2" } },
      { action: "casino_room_join", params: { room_id: "r-3" } },
    ]);
  });

  // Each table as the server publishes it to a player, to a visitor and after its settlement.
  const me = { character_id: "char-1", character_name: "ゆうしゃ", icon: "job_6_f", is_spectator: false };
  const peer = { character_id: "char-2", character_name: "あいて", icon: "job_6_f", is_spectator: false };
  const visitor: Member = { character_id: "char-3", character_name: "きゃく", icon: "job_6_f", is_spectator: true, action: "", card: -1 };
  const hidden = { card: -1, card_display: "？" };
  const games: {
    game: Game;
    stake: { field: string; value: number };
    actions: [value: string, label: string][];
    playing: Member[];
    player: string[];
    watching: Member[];
    watched: string[];
    settled: Member[];
    result: string[];
    facts: string;
  }[] = [
    {
      game: "indian",
      stake: { field: "select[name=rate]", value: 10 },
      actions: [["call", "Continue"], ["showdown", "Showdown"], ["fold", "Fold"]],
      // The viewer's own card is the one hidden.
      playing: [{ ...me, action: "", ...hidden }, { ...peer, action: "call", card: 12, card_display: "Ｋ" }, visitor],
      player: ["ゆうしゃ Leader ？ Deciding", "あいて Ｋ Continue", "きゃく Watching"],
      watching: [{ ...me, action: "", card: 0, card_display: "Ａ" }, { ...peer, action: "call", card: 12, card_display: "Ｋ" }, visitor],
      watched: ["ゆうしゃ Leader Ａ Deciding", "あいて Ｋ Continue", "きゃく Watching"],
      settled: [{ ...me, action: "waiting", card: 0, card_display: "Ａ" }, { ...peer, action: "waiting", card: 12, card_display: "Ｋ" }],
      result: ["ゆうしゃ Leader Ａ Waiting", "あいて Ｋ Waiting"],
      facts: "Round 2 / Pot 40 / You have 90 coins / Current rate 20 (max 50) / Indian / Relaxed",
    },
    {
      game: "highlow",
      stake: { field: "select[name=rate]", value: 10 },
      actions: [["call", "Continue"], ["high", "High"], ["low", "Low"], ["fold", "Fold"]],
      playing: [{ ...me, action: "", card: 3, card_display: "４" }, { ...peer, action: "hidden", ...hidden }, visitor],
      player: ["ゆうしゃ Leader ４ Deciding", "あいて ？ ???", "きゃく Watching"],
      watching: [{ ...me, action: "", ...hidden }, { ...peer, action: "hidden", ...hidden }, visitor],
      watched: ["ゆうしゃ Leader ？ Deciding", "あいて ？ ???", "きゃく Watching"],
      settled: [{ ...me, action: "high", card: 3, card_display: "４" }, { ...peer, action: "low", card: 1, card_display: "２" }],
      result: ["ゆうしゃ Leader ４ High", "あいて ２ Low"],
      facts: "Round 2 / Pot 40 / You have 90 coins / Current rate 20 (max 50) / High & Low / Relaxed",
    },
    {
      game: "doppel",
      stake: { field: "input[name=rate]", value: 10 },
      actions: [["★", "★"], ["●", "●"], ["◆", "◆"]],
      playing: [{ ...me, action: "", card: -1 }, { ...peer, action: "hidden", ...hidden }, visitor],
      player: ["ゆうしゃ Leader Deciding", "あいて ？ ???", "きゃく Watching"],
      watching: [{ ...me, action: "", card: -1 }, { ...peer, action: "hidden", ...hidden }, visitor],
      watched: ["ゆうしゃ Leader Deciding", "あいて ？ ???", "きゃく Watching"],
      settled: [{ ...me, action: "waiting", card: 0, card_display: "★" }, { ...peer, action: "waiting", card: 1, card_display: "●" }],
      result: ["ゆうしゃ Leader ★ Waiting", "あいて ● Waiting"],
      facts: "Round 2 / Pot 40 / You have 90 coins / Wager 10 / Doppel / Relaxed",
    },
  ];

  const id = { room_id: "r-1" };
  const leave = published("casino_room_leave", "部屋を出る", "にげる", id);
  const move = (moves: string[]): Action => {
    const action = published("casino_room_action", "ゲームの行動を選ぶ", "{action}", id);
    (action.params_schema.properties as Record<string, unknown>).action = { type: "string", enum: moves };
    return action;
  };
  const table = (game: Game, members: Member[], controls: Partial<Schemas["CasinoRoomControls"]>, round: number, offers: Action[], winners?: string[]): Context => {
    const status = round > 0 ? "in_progress" : "waiting";
    const room: Schemas["CasinoRoomObservation"] = { ...summary("r-1", "たく", { game_type: game, status, participant_count: 2 }), leader_character_id: "char-1", round, current_bet: round > 0 ? 20 : 10, max_bet: 50, pot: round > 0 ? 40 : 0, ...(winners && { winner_character_ids: winners }) };
    const casino: Schemas["CasinoRoomSceneData"] = { coins: 90, view: { room, members }, controls: { role: "leader", can_start: round === 0, actions: [], kick_targets: [], ...controls } };
    return town({ scene: { location_id: "casino", kind: "activity", title: "たく レート10枚", data: { activities: [], casino } }, available_actions: [...offers, leave] });
  };
  const seats = (page: Page) => page.locator("#members .fighter");
  const standing = (page: Page) => page.locator("#scene-standing p");
  const box = (page: Page) => page.locator("#say-text");

  for (const { game, stake, actions, playing, player, watching, watched, settled, result, facts } of games) {
    test(`${game} is created, started, played to its settlement and left`, async ({ page }) => {
      const open = lobby([], published("casino_room_create", "カジノ部屋を作る", "{game_type}"));
      const undealt: Member[] = [{ ...me, action: "waiting", card: -1 }, { ...peer, action: "waiting", card: -1 }];
      const controls = { kick_targets: [{ character_id: "char-2", name: "あいて" }] };
      const before = [published("casino_room_start", "ゲームを始める", "かいし", id), published("casino_room_kick", "きっく", "きっく", id), published("casino_room_invite", "さそう", "さそう", id)];
      const waiting = table(game, undealt, controls, 0, before);
      const started = table(game, playing, { can_start: false, actions: actions.map(([value]) => value) }, 2, [move(actions.map(([value]) => value))]);
      const after = table(game, settled, controls, 0, before, ["char-2"]);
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
      await expect(standing(page)).toHaveText(/^Before the game \/ You have 90 coins/); // and no turn to take
      await expect(seats(page)).toHaveText(["ゆうしゃ Leader Waiting", "あいて Waiting"]);
      await openName(page, "Invite");
      await inForm(page, "Invite").click();
      await expect(page.locator("#play-result")).toContainText("ともだち");
      await openName(page, "Start the game");
      await send(page);

      await expect(standing(page)).toHaveText([facts, "Your turn. Choose a move."]);
      await expect(page.locator("#timers")).toHaveText("Ready for the next action.");
      await expect(seats(page)).toHaveText(player);
      await expect(group(page, "Choose a move").getByRole("button")).toHaveText(actions.map(([, label]) => label));
      await group(page, "Choose a move").getByRole("button").nth(1).click();
      await send(page);

      await expect(seats(page)).toHaveText(result);
      await expect(standing(page).last()).toHaveText("Winners of the last game: あいて");
      await expect(page.locator(".card.back")).toHaveCount(0);
      // Pressing a member the leader may remove writes that command, which goes on the second press.
      await seats(page).filter({ hasText: "あいて" }).click();
      await expect(box(page)).toHaveValue("＠きっく>あいて");
      await send(page);
      await settle(page);
      await openName(page, "Leave the room");
      await send(page);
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
      const seat = table(game, watching, { role: "spectator", can_start: false }, 2, []);
      seat.character = { ...seat.character, id: "char-3", name: "きゃく" };
      const calls = await play(page, lobby([summary("r-1", "たく", { game_type: game })], visiting), { [actionKey]: [ok("casino_room_spectate", seat), ok("casino_room_leave", open)] });
      await openName(page, "Watch a room");
      await group(page, "Watch a room").getByRole("button").click();
      await expect(seats(page)).toHaveText(watched);
      await expect(standing(page)).toHaveText([facts]); // a visitor has no turn
      await expect(page.locator("#names button")).toHaveText(["Leave the room"]);
      await openName(page, "Leave the room");
      await send(page);
      await expect(page.locator("#scene-title")).toHaveText("Casino");
      expect(commands(calls).map((c) => c.action)).toEqual(["casino_room_spectate", "casino_room_leave"]);
    });

    for (const [width, height] of [[360, 800], [1280, 800]] as const) {
      test(`${game} for eight fits the screen at ${width}×${height}`, async ({ page }) => {
        await page.setViewportSize({ width, height });
        const moves = game === "doppel" ? ["★", "●", "◆", "♪", "■", "▲", "†", "▼"] : actions.map(([value]) => value);
        const full = [playing[0]!, ...Array.from({ length: 7 }, (_, n): Member => ({ character_id: `p-${n}`, character_name: n ? `まほうつかい${n}` : "WWWWWWWW", icon: "job_6_f", is_spectator: false, action: game === "indian" ? "showdown" : "hidden", ...hidden })), visitor];
        const context = table(game, full, { actions: moves }, 2, [move(moves), say]);
        context.scene.bgimg = "bg_casino";
        context.scene.title = "ながいなまえのたく レート5000枚（現在20000枚、上限25000枚）";
        context.scene.place_log = Array.from({ length: 20 }, (_, i) => ({ occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "character" as const, name: "WWWWWWWW", color: "", text: `＠つづける ${i}`, private: false }));
        await play(page, context);
        await expect(seats(page)).toHaveCount(9);
        const place = (await page.locator(".place").boundingBox())!;
        for (const part of [...(await standing(page).all()), ...(await seats(page).all()).slice(0, 8)]) {
          const { y, height: tall } = (await part.boundingBox())!;
          expect(y).toBeGreaterThanOrEqual(place.y);
          expect(y + tall).toBeLessThanOrEqual(place.y + place.height);
        }
        for (const button of await group(page, "Choose a move").getByRole("button").all()) await expect(button).toBeInViewport({ ratio: 1 });
        await expect(page.locator("#place-log li").last()).toBeInViewport({ ratio: 0.95 });
        expect(await page.evaluate(() => [document.documentElement.scrollWidth - innerWidth, document.documentElement.scrollHeight - innerHeight])).toEqual([0, 0]);
      });
    }
  }

  test("the table says whose move is awaited, and a hidden card is face down", async ({ page }) => {
    const at = (action: Member["action"]) => ({ status: 200, json: table("highlow", [{ ...me, action, card: 3, card_display: "４" }, { ...peer, action: "hidden", ...hidden }], {}, 2, []) });
    const moved = at("high").json;
    moved.scene.place_log = [{ occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "character", name: "あいて", color: "", text: "＠？？？", private: false }];
    await play(page, moved, { [contextKey]: [at("waiting"), at("")] });
    await expect(standing(page).last()).toHaveText("Waiting for the others.");
    await expect(page.getByRole("img", { name: "Face-down card" })).toHaveText("？");
    await expect(page.locator("#members .who")).toHaveCount(0); // nothing is done with a name during a game
    await expect(page.locator("#members [aria-pressed]")).toHaveCount(0);
    await page.locator("#place-log .who").click();
    await expect(box(page)).toHaveValue("");
    await page.locator("#play-reload").click();
    await expect(standing(page).last()).toHaveText("You can play from the next game.");
    await page.locator("#play-reload").click();
    await expect(standing(page).last()).toHaveText("Your turn. Choose a move.");
  });

  test("a name pressed in the log of a table writes no whisper", async ({ page }) => {
    const paced = table("indian", [{ ...me, action: "call", ...hidden }, { ...peer, action: "", card: 12, card_display: "Ｋ" }], {}, 2, []);
    paced.character.action_wait_ms = 60_000;
    paced.available_actions = [];
    paced.scene.place_log = [{ occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "character", name: "あいて", color: "", text: "＠つづける", private: false }];
    await play(page, paced);
    await expect(page.locator("#timers li").first()).not.toHaveText("Ready for the next action.");
    await page.locator("#place-log .who").click();
    await expect(box(page)).toHaveValue("");
  });

  test("the leader's mark keeps to one line among four seats of a phone", async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 800 });
    const others = ["あいて", "きゃく", "まほう"].map((name, i): Member => ({ ...peer, character_id: `p-${i}`, character_name: name, action: "waiting", card: -1 }));
    await play(page, table("indian", [{ ...me, action: "waiting", card: -1 }, ...others], {}, 0, []));
    await speakIn(page, "日本語");
    const mark = page.locator("#members .pictured", { hasText: "リーダー" });
    const lines = await mark.evaluate((node) => { const range = document.createRange(); range.selectNodeContents(node); return new Set([...range.getClientRects()].filter(({ width }) => width > 0).map(({ bottom }) => Math.round(bottom / 12))).size; });
    expect(lines).toBe(1);
  });

  for (const width of [360, 1280]) {
    test(`the slots stay where they are through losses and wins, ${width} wide`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      const spun = (coins: number, message: string) => {
        const context = lobby([summary("r-1", "たく")], slot, joining);
        (context.scene.data as Schemas["CasinoLobbySceneData"]).menu = { ...menu, coins };
        return ok("casino_slot", context, { bet_coins: 50, reels: ["Seven", "Seven", "Seven"], is_win: true, multiplier: 100, payout_coins: 5000, net_coins: 4950, coins, message });
      };
      const lines = ["コイン50枚を賭けました。\n【７】【★】【♪】\n外れました。賭けたコインは戻りません。", "コイン50枚を賭けました。\n【７】【７】【７】\n当たり！ ７が三つ並びました。払い戻しはコイン5000枚です。\n祈りの効果で、払い戻しが少し増えました。"];
      const calls = await play(page, lobby([summary("r-1", "たく")], slot, joining), { [actionKey]: lines.map((line, n) => spun(n ? 7460 : 10, line)) });
      const bets = group(page, "Play slots").getByRole("button");
      const boxes = () => bets.evaluateAll((nodes) => nodes.map((node) => JSON.stringify(node.getBoundingClientRect())));
      const before = await boxes();
      for (const line of lines) {
        await bets.nth(2).click();
        expect(await boxes()).toEqual(before);
        await send(page);
        await expect(page.locator("#play-result li")).toHaveText(line);
        expect(await boxes()).toEqual(before);
      }
      expect(commands(calls)).toEqual(lines.map(() => ({ action: "casino_slot", params: { bet: 50 } })));
    });
  }
});
