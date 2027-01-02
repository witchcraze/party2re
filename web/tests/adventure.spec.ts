import { expect, test, type Page, type Request } from "@playwright/test";
import { actionKey, back, commands, contextKey, count, entered, login, offer, play, questList, signedIn, stubApi, town, type Context, type Reply, speakIn, inForm, move, moves, openName } from "./support";

test.describe("Adventure", () => {
  test.use({ locale: "en-US" });
  type Schemas = import("../src/api/schema.gen").components["schemas"];

  const identity = { type: "string", minLength: 1, maxLength: 128 };
  const start = offer(
    "adventure_start",
    "冒険に出る",
    { allow_spectators: { type: "boolean", default: true }, command_id: identity, mode: { type: "string", enum: ["normal", "try", "calm", "hard"], default: "normal", "x-source": [{ list: "/scene/data/modes" }] }, name: { type: "string" }, password: { type: "string" }, speed: { type: "integer", enum: [3, 18, 25] }, stage_id: { type: "string" } },
    ["name", "stage_id", "speed", "command_id"],
  );
  const stages = [
    { id: "stage-00", name: "はじまりの森" },
    { id: "stage-01", name: "ゆうれいの城" },
  ];
  const quest = (list = stages) =>
    town({
      scene: { location_id: "quest", kind: "facility", title: "冒険中のパーティー", data: { ...questList, stages: list, modes: ["normal", "try", "hard"], challenge_stages: [{ id: "c-1", name: "試練" }] } },
      available_actions: [start, back],
    });

  const hero = { id: "char-1", name: "ゆうしゃ", icon: "job_6_f", icon_url: "", team_id: "", hp: 11, max_hp: 11, hp_percent: 100, npc: false, enemy: false, leader: true };
  const slime = { id: "m-1", name: "@スライム", icon: "mon_002", icon_url: "", team_id: "", hp_percent: 40, npc: true, enemy: true, leader: false };
  const chest = { id: "box-1", name: "@普通の宝箱A", icon: "mon_900", defeated: false };

  /** A solo run at a version; operations and boxes decide which run commands are offered. */
  function run(version: number, operations: [string, string][], boxes: Schemas["RunBoxView"][] = [], actors: Schemas["RunActorView"][] = [hero]): Context {
    const pinned = { run_id: { type: "string", const: "run-1" }, version: { type: "integer", const: version } };
    const template = { run_id: "run-1", version };
    const ids = operations.map(([id]) => id);
    const targets = [...actors.map((a) => a.id), ...boxes.filter((b) => !b.item_name).map((b) => b.id)];
    const choice = (enumerated: string[]) => ({ type: "string", enum: enumerated });
    const actions = [
      moves(offer("run_operation", "行動する", { ...pinned, command_id: identity, operation: choice(ids), target_id: choice(targets), input: { type: "string" } }, ["run_id", "version", "command_id", "operation"], template)),
      ...(boxes.some((b) => !b.item_name) ? [offer("run_chest", "宝箱をしらべる", { ...pinned, command_id: identity, box_id: choice(boxes.filter((b) => !b.item_name).map((b) => b.id)) }, ["run_id", "version", "command_id", "box_id"], template)] : []),
      offer("run_exit", "にげる", { ...pinned, command_id: identity }, ["run_id", "version", "command_id"], template),
    ];
    const data: Schemas["ActivitySceneData"] = {
      activities: [{ kind: "adventure", id: "run-1", role: "actor", phase: "active", round: 1, revision: version, actions: actions.map((a) => a.action) }],
      run: {
        run_id: "run-1",
        version,
        round: 1,
        speed: 3,
        leader_id: "char-1",
        actors,
        boxes,
        operations: operations.map(([operation, name]) => ({ operation, name, kind: "battle", mp_cost: 0, submittable: true })),
        recipient: { pending: { experience: 0, gold: 0, crystals: 0 }, conditional: { experience: 0, gold: 0, crystals: 0 }, applied: { experience: 0, gold: 0, crystals: 0 }, inspected: 0 },
        self_vitality: { hp: 4, max_hp: 11, mp: 9, max_mp: 12, cmp: 0, max_cmp: 0, attack: 13, defense: 14, agility: 15, gems: [] },
        ready_at: "2026-12-16T00:00:00Z",
        idle_at: "2026-12-16T00:10:00Z",
        server_time: "2026-12-16T00:00:00Z",
      },
    };
    return town({
      scene: { location_id: "adventure", kind: "activity", title: "はじまりの森 1階", data, place_log: [{ occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "npc", name: "", color: "", text: "ゆうしゃははじまりの森のさらに奥へ踏み込んだ…", private: false }] },
      available_actions: actions,
    });
  }

  const receipt = (version: number, extra: Partial<Schemas["RunReceipt"]> = {}): Schemas["RunReceipt"] => ({
    command_id: "echo",
    run_id: "run-1",
    round: 1,
    version,
    disposition: "",
    monster_tames: null,
    recipient: { pending: { experience: 0, gold: 0, crystals: 0 }, conditional: { experience: 0, gold: 0, crystals: 0 }, applied: { experience: 0, gold: 0, crystals: 0 }, inspected: 0 },
    ...extra,
  });
  const ok = (action: string, result: unknown, context: Context): Reply => ({ status: 200, json: { success: true, action, result, context } });
  const ids = (calls: Request[]) => commands(calls).map((c) => (c.params as { command_id?: string }).command_id);
  const settled = (page: Page) => expect(page.locator("#play-reload")).toBeEnabled();

  for (const [blocked_by, character, reason] of [
    ["dead", { hp: 0, is_dead: true }, "You cannot go adventuring with 0 HP. Use “Rest” at home to recover."],
    ["fatigue", { tired: 100 }, "You are too tired to adventure or gamble. Use “Rest” at home to recover."],
  ] as const) {
    test(`the quest list says why a character stays home: ${blocked_by}`, async ({ page }) => {
      const ready = quest();
      const actions = [{ action: "adventure_start", entry_eligible: false, blocked_by, verb: "パーティー" }, { action: "casino_slot", entry_eligible: false, blocked_by, verb: "＄{bet}すろっと" }, { action: "scene_back", entry_eligible: true }];
      const kept = town({ character, scene: { ...ready.scene, support: { observation: "details", actions } }, available_actions: [back] });
      await play(page, kept, { [contextKey]: { status: 200, json: ready } });
      await expect(page.locator("#actions p")).toHaveText(reason);
      const box = page.locator("#say-text");
      const hint = page.locator("#say-hint");
      for (const text of ["＠パーティー>もういちど", "@Set out", "＠＄10すろっと"]) {
        await box.fill(text);
        await expect(hint).toHaveText(reason);
      }
      for (const text of ["＠そらをとぶ", "＠パーティーごっこ", "＠＄10すろっとごっこ"]) {
        await box.fill(text);
        await expect(hint).toHaveText("This command cannot be used here.");
      }
      await box.fill("");
      await page.locator("#play-reload").click();
      await expect(page.locator("#names button").first()).toHaveText("Set out");
      await expect(page.locator("#actions p")).toHaveCount(0);
    });
  }

  test("advancing past the last floor says that the quest is over and how to leave", async ({ page }) => {
    const last = run(3, [["advance", "すすむ"]]);
    await play(page, last, { [actionKey]: { status: 422, json: { success: false, error: { code: "RUN_FINISHED", message: "x" }, context: last } } });
    await move(page, "すすむ");
    await expect(page.locator("#play-status")).toHaveText("The quest is over. Use Flee to leave the room.");
    await expect(page.locator("#names").getByRole("button", { name: "Flee" })).toBeVisible();
    await speakIn(page, "日本語");
    await expect(page.locator("#play-status")).toHaveText("冒険は終わりました。「にげる」で部屋を出てください。");
  });

  test("つくる offers only the listed stages and starts a solo run with a minted identity", async ({ page }) => {
    const floor0 = run(0, [["advance", "すすむ"]]);
    const calls = await play(page, quest(), { [actionKey]: ok("adventure_start", receipt(0, { round: 0 }), floor0) });
    await expect(page.getByLabel("Destination").locator("option")).toHaveText(["はじまりの森", "ゆうれいの城"]);
    await expect(page.getByLabel("Pace").locator("option")).toHaveText(["Brisk", "Relaxed", "Leisurely"]);
    // The original lists only the unlocked modes, from normal.
    await expect(page.getByLabel("Mode").locator("option")).toHaveText(["Normal", "Try", "Hard"]);
    await expect(page.getByLabel("Mode")).toHaveValue("normal");
    await expect(page.getByLabel("Allow spectators")).toBeChecked();
    await expect(page.locator("#actions [name=command_id]")).toHaveCount(0);

    await page.getByLabel("Party name").fill("たんけん");
    await page.getByLabel("Destination").selectOption({ label: "ゆうれいの城" });
    await page.getByLabel("Pace").selectOption({ label: "Relaxed" });
    await page.getByLabel("Mode").selectOption({ label: "Try" });
    await inForm(page, "Set out").click();

    await expect(page.locator("#scene-title")).toHaveText("はじまりの森 1階");
    await expect(page.locator("#members li")).toHaveText(["ゆうしゃ HP 11/11"]);
    await expect(page.locator("#foes")).toBeHidden();
    await expect(page.getByRole("group", { name: "Act" }).getByRole("button")).toHaveText(["すすむ"]);
    await expect(page.locator("#place-log li")).toContainText(["さらに奥へ踏み込んだ"]);
    const [body] = commands(calls);
    expect(body).toEqual({ action: "adventure_start", params: { name: "たんけん", stage_id: "stage-01", speed: 18, mode: "try", allow_spectators: true, command_id: expect.stringMatching(/^[0-9a-f]{32}$/) } });
  });

  test("without a creatable stage つくる is not offered", async ({ page }) => {
    await play(page, quest([]));
    await expect(page.getByRole("button", { name: "Back" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Set out" })).toHaveCount(0);
  });

  test("a resumed run is fought, its chest opened and left, each with its own receipt", async ({ page }) => {
    const fight = run(3, [["attack", "こうげき"], ["advance", "すすむ"]], [], [hero, slime]);
    (fight.scene.data as Schemas["ActivitySceneData"]).run!.ready_at = "2026-12-16T00:00:03Z"; // the run's own pacing
    const looted = run(4, [["advance", "すすむ"]], [chest]);
    const opened = run(5, [["advance", "すすむ"]], [{ ...chest, item_name: "やくそう", opened_by: "ゆうしゃ" }]);
    const box = { id: "box-1", name: "@普通の宝箱A", item_name: "やくそう", delivered_to: "inventory" as const };
    const exit = receipt(6, {
      disposition: "exit",
      replay: "saved",
      recipient: { ...receipt(6).recipient, applied: { experience: 30, gold: 26, crystals: 0 } },
      battle_summary: { total_damage: 140, max_damage: 90, ko_count: 1, defeated_monsters: [{ name: "@スライム", icon: "mon_001" }], experience: 25, gold: 21, crystals: 0, duration_seconds: 75 },
    });
    // Entering play reads the run, as after a reload and a new login.
    const calls = await play(page, fight, {
      [actionKey]: [ok("run_operation", receipt(4), looted), ok("run_chest", receipt(5, { box }), opened), ok("run_exit", exit, quest())],
    });
    await expect(page.locator("#foes li")).toHaveText(["@スライム HP ???/???"]);
    // The header follows the run's vitality, not the character's pre-run 7/11 HP and 12 MP.
    await expect(page.locator("#status-list dd").nth(1)).toHaveText("4 / 11 ");
    await expect(page.locator("#status-list dd").nth(2)).toHaveText("9 / 12 ");
    await expect(page.locator("#timers li").first()).toHaveText(/^Next action in [1-3]s\.$/);
    await expect(page.locator("#foes")).toHaveAttribute("aria-label", "Foes");

    await page.locator("#foes button").click();
    await page.locator("#say [type=submit]").click();
    await expect(page.locator("#foes li")).toHaveText(["@普通の宝箱A"]);
    await expect(page.locator("#play-result li")).toHaveCount(0);

    await openName(page, "Search a chest");
    await page.getByRole("group", { name: "Search a chest" }).getByRole("button", { name: "@普通の宝箱A" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["@普通の宝箱A: obtained やくそう."]);
    await expect(page.locator("#foes li")).toHaveText(["@普通の宝箱A: やくそう"]);

    await page.getByRole("button", { name: "Flee" }).click();
    await expect(page.locator("#scene-title")).toHaveText("Adventuring Parties");
    await expect(page.locator("#play-result li")).toHaveText([
      "You fled from the battle.",
      "Battle result",
      "Total damage: 140  Max damage: 90",
      "Defeated monsters: 1 (@スライム)",
      "Total experience: 25  Total gold: 21G  Total crystals: 0",
      "Battle time: 1m 15s",
      "The Replay was saved.",
    ]);
    await expect(page.locator("#foes")).toBeHidden();
    await expect(page.locator("#status-list dd").nth(1)).toHaveText("7 / 11 "); // back to the character's own HP

    const pinned = { run_id: "run-1", command_id: expect.any(String) };
    expect(commands(calls)).toEqual([
      { action: "run_operation", params: { ...pinned, version: 3, operation: "attack", target_id: "m-1" } },
      { action: "run_chest", params: { ...pinned, version: 4, box_id: "box-1" } },
      { action: "run_exit", params: { ...pinned, version: 5 } },
    ]);
    expect(new Set(ids(calls)).size).toBe(3);
  });

  test("a floor with chests and no foe opens on searching them, unless the player chose another name", async ({ page }) => {
    const moves: [string, string][] = [["attack", "こうげき"]];
    const other = { ...chest, id: "box-2", name: "@普通の宝箱B" };
    const open = (box: typeof chest) => ({ ...box, item_name: "やくそう", opened_by: "ゆうしゃ" });
    const rooms = [run(3, moves, [chest, other], [hero, slime]), run(4, moves, [chest, other]), run(5, moves, [open(chest), other]), run(6, moves, [open(chest), open(other)]), run(7, moves, [chest])];
    await play(page, rooms[0]!, { [contextKey]: rooms.slice(1).map((json) => ({ status: 200, json })) });
    const pressed = page.locator("#names [aria-pressed=true]");
    const reload = async () => {
      const read = page.waitForResponse((r) => r.url().endsWith("/context"));
      await page.locator("#play-reload").click();
      await read;
      await expect(page.locator("#play-reload")).toBeEnabled();
    };
    await expect(pressed).toHaveText("Act"); // a foe stands between them
    await reload();
    await expect(pressed).toHaveText("Search a chest");
    await expect(page.locator("#names button").first()).toHaveText("Search a chest");
    await openName(page, "Act");
    await reload();
    await expect(pressed).toHaveText("Act");
    await openName(page, "Search a chest");
    await reload();
    await expect(pressed).toHaveText("Act"); // nothing is left to search
    await reload();
    await expect(pressed).toHaveText("Search a chest"); // the next floor of chests, without a fight between
  });

  test("an empty chest is left to the log", async ({ page }) => {
    const empty = { ...chest, item_name: "", opened_by: "ゆうしゃ" };
    const calls = await play(page, run(4, [["advance", "すすむ"]], [chest]), { [actionKey]: ok("run_chest", receipt(5, { box: { id: chest.id, name: chest.name } }), run(5, [["advance", "すすむ"]], [empty])) });
    await openName(page, "Search a chest");
    await page.getByRole("group", { name: "Search a chest" }).getByRole("button", { name: chest.name }).click();
    await expect.poll(() => commands(calls)).toHaveLength(1);
    await expect(page.locator("#play-reload")).toBeEnabled();
    await expect(page.locator("#play-result li")).toHaveCount(0);
  });

  test("exit summary formats Japanese labels", async ({ page }) => {
    const advance: [string, string][] = [["advance", "すすむ"]];
    const summaryExit = receipt(4, {
      disposition: "exit",
      battle_summary: { total_damage: 140, max_damage: 90, ko_count: 0, defeated_monsters: [], experience: 25, gold: 21, crystals: 1, duration_seconds: 45 },
    });
    await play(page, run(3, advance), { [actionKey]: [ok("run_exit", summaryExit, quest())] });
    await speakIn(page, "日本語");
    await page.getByRole("button", { name: "にげる" }).click();
    await expect(page.locator("#play-result li")).toHaveText([
      "戦闘から離脱しました。",
      "戦闘結果",
      "与えた合計ダメージ：140　与えた最大ダメージ：90",
      "倒したモンスター：0 体",
      "合計取得経験値：25　合計取得ゴールド：21 G　合計取得刻印晶：1",
      "戦闘時間：45秒",
    ]);
  });

  test("exit without battle_summary omits summary and applied ledger totals", async ({ page }) => {
    const advance: [string, string][] = [["advance", "すすむ"]];
    const plainExit = receipt(4, {
      disposition: "exit",
      recipient: { ...receipt(4).recipient, applied: { experience: 99, gold: 88, crystals: 7 } },
    });
    await play(page, run(3, advance), { [actionKey]: [ok("run_exit", plainExit, quest())] });
    await page.getByRole("button", { name: "Flee" }).click();
    await expect(page.locator("#play-result li")).toHaveText(["You fled from the battle."]);
  });

  test("the status that blocked an action is named in the chosen language", async ({ page }) => {
    const advance: [string, string][] = [["advance", "すすむ"]];
    await play(page, run(3, advance), {
      [actionKey]: [ok("run_operation", receipt(4, { blocked_by_status: "paralyze" }), run(4, advance)), ok("run_operation", receipt(5, { blocked_by_status: "petrify" }), run(5, advance))],
    });
    await move(page, "すすむ");
    await expect(page.locator("#play-result li")).toHaveText(["Could not act because of paralysis."]);
    await speakIn(page, "日本語");
    await expect(page.locator("#play-result li")).toHaveText(["麻痺のため行動できなかった"]);
    await move(page, "すすむ");
    await expect(page.locator("#play-result li")).toHaveText(["petrifyのため行動できなかった"]); // an unlisted status keeps its id
  });

  test("a stale version is refreshed and an unknown outcome is read without resending", async ({ page }) => {
    const advance: [string, string][] = [["advance", "すすむ"]];
    const calls = await play(page, run(3, advance), {
      [actionKey]: [
        { status: 409, json: { success: false, error: { code: "RUN_CONFLICT", message: "x" }, context: run(4, advance) } },
        { status: 500, json: { success: false, error: { code: "EXECUTION_FAILED", message: "x" } } },
        ok("run_operation", receipt(6), run(6, advance)),
      ],
      [contextKey]: { status: 200, json: run(5, advance) },
    });
    const send = async () => {
      await page.locator("#say [type=submit]").click(); // what was refused stays in the box
      await settled(page);
    };
    await move(page, "すすむ");
    await settled(page);
    await expect(page.locator("#play-status")).toHaveText("The room has changed. Check the latest state and try again.");
    await send();
    await expect(page.locator("#play-status")).toContainText("Could not confirm the result of the command.");
    expect(count(calls, contextKey)).toBe(1);
    await send();
    await expect(page.locator("#play-status")).toBeEmpty();
    // Each submission carries the version it observed and its own identity; nothing was resent.
    expect(commands(calls).map((c) => (c.params as { version: number }).version)).toEqual([3, 4, 5]);
    expect(new Set(ids(calls)).size).toBe(3);
  });
});

test.describe("Party", () => {
  test.use({ locale: "en-US" });
  type Schemas = import("../src/api/schema.gen").components["schemas"];

  const leader = { id: "char-1", name: "ゆうしゃ", icon: "job_6_f", icon_url: "", team_id: "allies", hp: 7, max_hp: 11, hp_percent: 63, npc: false, enemy: false, leader: true };
  const ally = { id: "char-2", name: "なかま", icon: "job_6_f", icon_url: "", team_id: "allies", hp: 9, max_hp: 9, hp_percent: 100, npc: false, enemy: false, leader: false };
  const pinned = { party_id: { type: "string", const: "party-1" } };
  const template = { party_id: "party-1" };
  const create = offer(
    "party_create",
    "パーティーを作る",
    {
      allow_spectators: { type: "boolean", default: true },
      max_members: { type: "integer", minimum: 1, maximum: 4, default: 4 },
      mode: { type: "string", enum: ["normal", "try", "calm", "hard"], default: "normal", "x-source": [{ list: "/scene/data/modes" }] },
      name: { type: "string" },
      need_join: { type: "string", enum: ["joblv_3_u", "hp_100_o"] },
      password: { type: "string" },
      speed: { type: "integer", enum: [3, 18, 25] },
      stage_id: { type: "string" },
    },
    ["name", "stage_id", "speed", "max_members"],
  );
  const join = offer("party_join", "参加する", { party_id: { type: "string" }, password: { type: "string" } }, ["party_id"]);
  const start = offer("party_start", "冒険を始める", pinned, ["party_id"], template);
  const leave = offer("party_leave", "パーティーを離れる", pinned, ["party_id"], template);
  const invite = offer("party_invite", "冒険者をさそう", { ...pinned, recipient_name: { type: "string" }, text: { type: "string" } }, ["party_id"], template);
  const kick = offer("party_kick", "パーティーのメンバーを外す", { ...pinned, target_character_id: { type: "string" } }, ["party_id", "target_character_id"], template);
  const act = offer("run_operation", "行動する", { run_id: { type: "string", const: "run-1" }, version: { type: "integer", const: 0 }, command_id: { type: "string" }, operation: { type: "string", enum: ["advance"] } }, ["run_id", "version", "command_id", "operation"], { run_id: "run-1", version: 0 });

  const row = {
    id: "party-1", name: "たんけん", stage_id: "stage-00", stage_name: "はじまりの森", mode: "hard", speed: 3, status: "recruiting", max_members: 4, current_members: 1, need_join: "joblv_3_u",
    has_password: false, allow_spectators: true, leader_character_id: "char-1", leader_name: "ゆうしゃ", member_names: ["ゆうしゃ"], created_at: "2026-12-16T00:00:00Z",
    join_params: { party_id: "party-1" },
  };
  const as = (me: { id: string; name: string }) => ({ id: me.id, name: me.name });
  const quest = (me = leader, parties: unknown[] = []) =>
    town({
      character: as(me),
      scene: { location_id: "quest", kind: "facility", title: "冒険中のパーティー", data: { ...questList, stages: [{ id: "stage-00", name: "はじまりの森" }, { id: "stage-01", name: "ゆうれいの城" }], parties } },
      available_actions: [create, join, back],
    });
  /** The waiting lobby as the viewer sees it: only the leader is offered start and きっく. */
  const lobby = (me: typeof leader, actors: (typeof leader)[]) => {
    const actions = me.leader ? [leave, invite, start, kick] : [leave, invite];
    const data: Schemas["ActivitySceneData"] = {
      activities: [{ kind: "party", id: "party-1", role: me.leader ? "leader" : "member", phase: "recruiting", round: 0, actions: actions.map((a) => a.action) }],
      party: { room_name: "たんけん", actors, kick_targets: actors.filter((a) => a.id !== me.id).map((a) => ({ character_id: a.id, name: a.name })) },
    };
    return town({ character: as(me), scene: { location_id: "party", kind: "activity", title: "たんけん", data }, available_actions: actions });
  };
  const run = (me: typeof leader): Context => {
    const data: Schemas["ActivitySceneData"] = {
      activities: [{ kind: "adventure", id: "run-1", role: me.leader ? "actor" : "member", phase: "active", round: 1, revision: 0, actions: ["run_operation"] }],
      run: {
        run_id: "run-1", version: 0, round: 1, speed: 3, leader_id: "char-1", actors: [leader, ally], boxes: [],
        operations: [{ operation: "advance", name: "すすむ", kind: "battle", mp_cost: 0, submittable: true }],
        recipient: { pending: { experience: 0, gold: 0, crystals: 0 }, conditional: { experience: 0, gold: 0, crystals: 0 }, applied: { experience: 0, gold: 0, crystals: 0 }, inspected: 0 },
        ready_at: "2026-12-16T00:00:00Z", idle_at: "2026-12-16T00:10:00Z", server_time: "2026-12-16T00:00:00Z",
      },
    };
    return town({ character: as(me), scene: { location_id: "adventure", kind: "activity", title: "はじまりの森 1階", data }, available_actions: [act] });
  };
  const ok = (action: string, result: unknown, context: Context): Reply => ({ status: 200, json: { success: true, action, result, context } });
  const rejected = (code: string, context: Context): Reply => ({ status: 422, json: { success: false, error: { code, message: "x" }, context } });

  /** Signs in as the given character with its own stubs, as a second browser would. */
  async function enter(page: Page, me: typeof leader, context: Context, actions: Reply[], gets: Reply[] = [{ status: 200, json: context }]): Promise<Request[]> {
    const path = `/api/v1/characters/${me.id}`;
    const calls = await stubApi(page, {
      ...signedIn,
      "GET /players/me/character": { status: 200, json: { ...hero, ...as(me) } },
      [`POST ${path}/actions`]: [entered(context), ...actions],
      [`GET ${path}/context`]: gets,
    });
    await page.goto("/");
    await login(page, me.name, "");
    await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
    return calls;
  }
  const hero = { id: "", player_id: "player-1", name: "", job_id: "job-06", gender: "f", level: 1, experience: 0, money: 0, sp: 0, stats: { hp: 11, max_hp: 11, mp: 12, max_mp: 12, attack: 13, defense: 14, agility: 15 } };

  test("two players form, join and start one Adventure, each acting only as themselves", async ({ browser }) => {
    const pageOf = async () => (await browser.newContext()).newPage();
    const [first, second] = [await pageOf(), await pageOf()];
    const leaderCalls = await enter(first, leader, quest(), [ok("party_create", {}, lobby(leader, [leader])), ok("party_start", {}, run(leader))], [{ status: 200, json: lobby(leader, [leader, ally]) }]);
    await expect(first.getByLabel("Destination").locator("option")).toHaveText(["はじまりの森", "ゆうれいの城"]);
    await expect(first.getByLabel("Members")).toHaveValue("4"); // the original preselects the most members
    await expect(first.getByLabel("Join condition").locator("option")).toHaveText(["", "Beginners", "HP 100 or more"]);
    await first.getByLabel("Party name").fill("たんけん");
    await first.getByLabel("Pace").selectOption({ label: "Brisk" });
    await inForm(first, "Form a party").click();
    await expect(first.locator("#scene-title")).toHaveText("たんけん");
    await expect(first.locator("#members li")).toHaveText(["ゆうしゃ HP 7/11"]);
    await expect(first.getByRole("group", { name: "Remove a member" })).toHaveCount(0); // nobody else to remove

    const memberCalls = await enter(second, ally, quest(ally, [row]), [ok("party_join", {}, lobby(ally, [leader, ally]))], [{ status: 200, json: run(ally) }]);
    await second.getByRole("group", { name: "Join" }).getByRole("button", { name: "Waiting たんけん Brisk Hard はじまりの森 [1/4] Beginners ゆうしゃ" }).click();
    await expect(second.locator("#members li")).toHaveText(["ゆうしゃ HP 7/11", "なかま HP 9/9"]);
    await expect(second.getByRole("button", { name: "Start the adventure" })).toHaveCount(0);
    await expect(second.getByRole("group", { name: "Remove a member" })).toHaveCount(0);

    // The leader sees the new member by GET, may remove only them, and starts.
    await first.locator("#play-reload").click();
    await openName(first, "Remove a member");
    await expect(first.getByRole("group", { name: "Remove a member" }).getByRole("button")).toHaveText(["なかま"]);
    await first.getByRole("button", { name: "Start the adventure" }).click();
    await expect(first.locator("#scene-title")).toHaveText("はじまりの森 1階");

    // The member's waiting view moves into the same run by GET only.
    await second.locator("#play-reload").click();
    await expect(second.locator("#scene-title")).toHaveText("はじまりの森 1階");
    await expect(second.locator("#members li")).toHaveText(["ゆうしゃ HP 7/11", "なかま HP 9/9"]);
    await second.getByRole("group", { name: "Act" }).getByRole("button", { name: "すすむ" }).click();
    await expect(second.locator("#play-reload")).toBeEnabled();

    expect(commands(leaderCalls)).toEqual([
      { action: "party_create", params: { name: "たんけん", stage_id: "stage-00", speed: 3, max_members: 4, mode: "normal", allow_spectators: true } },
      { action: "party_start", params: template },
    ]);
    expect(commands(memberCalls).map((c) => c.action)).toEqual(["party_join", "run_operation"]);
    expect(commands(memberCalls)[0]!.params).toEqual(row.join_params);
    // Every command the member sends acts as the member.
    expect(memberCalls.filter((r) => r.url().endsWith("/actions")).every((r) => new URL(r.url()).pathname === "/api/v1/characters/char-2/actions")).toBe(true);
  });

  test("a stale lobby keeps the rejection with the refreshed room, and invitations list their candidates", async ({ page }) => {
    const candidates = { message: "招待する相手を選んでください。", candidates: [{ kind: "character", name: "たびびと", color: "#fff", icon: "", icon_url: "", aura_effect: 0 }] };
    await enter(page, leader, lobby(leader, [leader, ally]), [ok("party_invite", candidates, lobby(leader, [leader, ally])), ok("party_invite", { text: "＠さそう>たびびと", private: true }, lobby(leader, [leader, ally])), rejected("PARTY_NOT_MEMBER", lobby(leader, [leader]))]);
    await openName(page, "Invite");
    await inForm(page, "Invite").click();
    await expect(page.locator("#play-result li")).toHaveText(["招待する相手を選んでください。", "たびびと"]);
    await expect(page.locator("#play-result li bdi")).toHaveText(["たびびと"]); // a player name stays isolated
    await openName(page, "Invite");
    await page.locator("#actions [name=recipient_name]").fill("たびびと");
    await inForm(page, "Invite").click();
    await expect(page.locator("#play-result li")).toHaveText(["Your invitation is written at Adventuring Parties. They can read it there now, or the next time they come."]);
    await openName(page, "Remove a member");
    await page.getByRole("group", { name: "Remove a member" }).getByRole("button", { name: "なかま" }).click();
    await expect(page.locator("#play-status")).not.toBeEmpty();
    await expect(page.locator("#members li")).toHaveText(["ゆうしゃ HP 7/11"]);
  });

  test("a lost start response is read by GET and never resent", async ({ page }) => {
    const calls = await enter(page, leader, lobby(leader, [leader, ally]), ["abort"], [{ status: 200, json: run(leader) }]);
    await page.getByRole("button", { name: "Start the adventure" }).click();
    await expect(page.locator("#scene-title")).toHaveText("はじまりの森 1階");
    await expect(page.locator("#play-status")).toContainText("Could not confirm the result of the command.");
    expect(commands(calls).map((c) => c.action)).toEqual(["party_start"]);
    expect(count(calls, "GET /api/v1/characters/char-1/context")).toBe(1);
  });
});
