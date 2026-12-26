import { expect, test, type Page } from "@playwright/test";
import { actionKey, back, commands, contextKey, offer, play, questList, town, type Action, type Context, type Reply } from "./support";

test.describe("Battle screen", () => {
  test.use({ locale: "en-US" });
  type Schemas = import("../src/api/schema.gen").components["schemas"];
  type Run = NonNullable<Schemas["ActivitySceneData"]["run"]>;
  type Facts = Pick<Run, "mode" | "field" | "pvp" | "gvg" | "dungeon">;

  const text = { type: "string" };
  const enumOf = (...values: string[]) => ({ enum: values });
  const actor = (id: string, name: string, extra: Partial<Schemas["RunActorView"]> = {}): Schemas["RunActorView"] => ({ id, name, team_id: "", hp: 9, max_hp: 10, hp_percent: 90, npc: false, enemy: false, leader: false, ...extra });
  const actors = [actor("char-1", "ゆうしゃ", { status: "sleep", temporary: "defense", extended: "frenzy", extended_turns: 4 }), actor("foe", "てき", { enemy: true, tension: 5 })];
  const operations: Run["operations"] = [
    { operation: "attack", name: "こうげき", kind: "battle", mp_cost: 0, submittable: true },
    { operation: "magic", name: "メラ", kind: "battle", mp_cost: 3, submittable: true },
  ];
  const ledger = { pending: { experience: 0, gold: 0, crystals: 0 }, conditional: { experience: 0, gold: 0, crystals: 0 }, applied: { experience: 0, gold: 0, crystals: 0 }, inspected: 0 };

  const pinned = { run_id: { type: "string", const: "run-1" }, version: { type: "integer", const: 1 }, command_id: text };
  const template = { run_id: "run-1", version: 1 };
  const exit = offer("run_exit", "にげる", pinned, ["run_id", "version", "command_id"], template);
  const act = (inputs: Record<string, unknown> = {}, allOf?: unknown[]): Action => {
    const action = offer("run_operation", "行動する", { ...pinned, operation: { ...text, ...enumOf("attack", "magic") }, target_id: { ...text, ...enumOf("char-1", "foe") }, input: text, ...inputs }, ["run_id", "version", "command_id", "operation"], template);
    return { ...action, params_schema: { ...action.params_schema, ...(allOf && { allOf }) } };
  };
  const fight = (facts: Facts = {}, action = act(), ops: Run["operations"] = operations): Context =>
    town({
      scene: {
        location_id: "adventure", kind: "activity", title: "たたかい",
        data: {
          activities: [{ kind: "adventure", id: "run-1", role: "actor", phase: "active", round: 1, revision: 1, actions: ["run_operation", "run_exit"] }],
          run: {
            run_id: "run-1", version: 1, round: 1, speed: 3, leader_id: "char-1", actors, boxes: [], operations: ops, recipient: ledger,
            self_vitality: { hp: 9, max_hp: 10, mp: 5, max_mp: 6, cmp: 2, max_cmp: 8, cmp_turns: 3, attack: 41, defense: 42, agility: 43, gems: ["炎の石", "氷の石"] },
            ready_at: "2026-12-16T00:00:00Z", idle_at: "2026-12-16T00:10:00Z", server_time: "2026-12-16T00:00:00Z", ...facts,
          },
        },
      },
      available_actions: [action, exit],
    });
  const quest = town({ scene: { location_id: "quest", kind: "facility", title: "冒険中のパーティー", data: questList } });
  const watching = (facts: Facts): Context =>
    town({
      scene: { location_id: "spectate", kind: "subject", title: "たたかい", data: { operations: [], run: { run_id: "run-1", stage_id: "s", stage_name: "", round: 1, speed: 3, actors, boxes: [], ...facts } } },
      available_actions: [back],
    });
  const ok = (action: string, context: Context, result: unknown = {}): Reply => ({ status: 200, json: { success: true, action, result, context } });
  const receipt = { command_id: "echo", run_id: "run-1", round: 1, version: 2, disposition: "", monster_tames: null, recipient: ledger };
  const row = (page: Page, term: string) => page.locator("#status-list dt", { hasText: new RegExp(`^${term}$`) }).locator("xpath=following-sibling::dd[1]");

  const map = { radius: 1, center_x: 1, center_y: 1, tiles: [["■", "□", "■"]], formatted: "■□■\n□●□\n■■■", scouting_bonus_active: false, bonus_reason: "" };
  const match = (team_id: string, name: string) => ({ room_name: "しあい", target_wins: 2, wins: [{ team_id, name, wins: 1 }] });
  const kinds: Record<string, { facts: Facts; details: string[]; mode?: string; field?: string }> = {
    normal: { facts: { mode: "try" }, details: [], mode: "Try" },
    party: { facts: { mode: "hard", field: { id: "burn", turns: 3 } }, details: [], mode: "Hard", field: "Burning land (3 turns left)" },
    challenge: { facts: {}, details: [] },
    dungeon: { facts: { dungeon: { dungeon_id: "d", round: 1, round_limit: 20, floor: 1, floor_name: "地下迷路", map } }, details: ["Map", "□●□"] },
    sealing: { facts: { field: { id: "sealed" } }, details: [], field: "Sealing barrier" },
    PvP: { facts: { pvp: match("#FF3333", "レッド") }, details: ["Wins", "Red: 1"] },
    GvG: { facts: { gvg: match("#FF3333", "まもりて") }, details: ["Wins", "まもりて: 1"] },
  };

  for (const [kind, { facts, details, mode, field }] of Object.entries(kinds)) {
    test(`a ${kind} battle is fought, left and watched with its room's facts in text`, async ({ page }) => {
      const calls = await play(page, fight(facts), { [actionKey]: [ok("run_operation", fight(facts), receipt), ok("run_exit", watching(facts), { ...receipt, disposition: "exit" }), ok("scene_back", quest, { delivery_notice: "シチューが届きました。" })] });
      const shown = async () => {
        await expect(page.locator("#members li")).toHaveText(["ゆうしゃ HP 9/10 sleep defending frenzy (4)"]);
        await expect(page.locator("#foes li")).toHaveText(["てき HP 9/10 high tension"]);
        for (const detail of details) await expect(page.locator("#scene-details")).toContainText(detail);
        if (details.length === 0) await expect(page.locator("#scene-details")).toBeEmpty();
        for (const [term, value] of [["Mode", mode], ["Field", field]] as const) await (value ? expect(row(page, term)).toHaveText(value) : expect(row(page, term)).toHaveCount(0));
      };
      await shown();
      await expect(row(page, "CMP")).toHaveText("2 / 8");
      await page.locator("#actions select[name=operation]").selectOption("attack");
      await page.locator("#actions select[name=target_id]").selectOption("foe");
      await page.getByRole("button", { name: "Act" }).click();
      await expect(page.locator("#play-reload")).toBeEnabled();
      await page.getByRole("button", { name: "Flee" }).click();
      await expect(row(page, "CMP")).toHaveCount(0); // a spectator has no header of its own
      await shown();
      await page.locator("#actions button").click();
      await expect(page.locator("#scene-title")).toHaveText("Adventuring Parties");
      await expect(page.locator("#play-result li")).toHaveText(["シチューが届きました。"]);
      expect(commands(calls).map((c) => c.action)).toEqual(["run_operation", "run_exit", "scene_back"]);
    });
  }

  test("the header states the fighter's own stats, jobs' SP and gems", async ({ page }) => {
    const scene = fight({ field: { anti_turns: 2 } });
    Object.assign(scene.character, { sp: 12, job_id: "job-01", job_name: "戦士", old_job_id: "job-06", old_job_name: "魔法使い", old_sp: 7, tired: 30 });
    await play(page, scene);
    for (const [term, value] of [["戦士 SP", "12"], ["魔法使い SP", "7"], ["Gems", "炎の石 / 氷の石"], ["CMP recovers in", "3 turns"], ["Fatigue", "30%"], ["Field effects off", "2 turns"]] as const) await expect(row(page, term)).toHaveText(value);
    for (const value of ["41", "42", "43"]) await expect(page.locator("#status-list")).toContainText(value);
  });

  test("an ordinary turn asks for one operation, listed with its MP cost", async ({ page }) => {
    await play(page, fight());
    await expect(page.locator("#actions [name=operation] option")).toHaveText(["こうげき", "メラ MP 3"]);
    await expect(page.locator("#actions [name^=second_], #actions [name^=follow_up_]")).toHaveCount(0);
  });

  test("a second operation and a follow-up are asked for where the server takes them", async ({ page }) => {
    const none = { follow_up_operation: false, follow_up_target_id: false };
    const choice = { ...text, ...enumOf("attack", "magic") };
    const extra = act({ second_operation: choice, follow_up_operation: choice, follow_up_target_id: { ...text, ...enumOf("foe") } }, [{ if: { properties: { operation: enumOf("magic") } }, else: { properties: none } }]);
    const calls = await play(page, fight({}, extra), { [actionKey]: ok("run_operation", fight(), receipt) });
    const followUp = page.locator("#actions [name^=follow_up_]");
    await expect(followUp).toHaveCount(0);
    await page.locator("[name=second_operation]").selectOption("attack");
    await page.locator("[name=input]").fill("ことば");
    await page.locator("[name=operation]").selectOption("magic");
    await expect(followUp).toHaveCount(2);
    await page.locator("[name=follow_up_operation]").selectOption("attack");
    await page.locator("[name=operation]").selectOption("attack");
    await expect(followUp).toHaveCount(0); // and what was chosen there is not sent
    await page.getByRole("button", { name: "Act" }).click();
    await expect.poll(() => commands(calls).map((c) => c.params)).toEqual([{ run_id: "run-1", version: 1, command_id: expect.any(String), operation: "attack", second_operation: "attack", input: "ことば" }]);
  });

  test("the recall tool takes a job by name while other operations take typed text", async ({ page }) => {
    const recall = act({}, [{ if: { properties: { operation: enumOf("magic") } }, then: { properties: { input: enumOf("job-01", "job-06"), target_id: false } } }]);
    const [attack, tool] = operations;
    const inputs = [{ value: "job-01", name: "戦士" }, { value: "job-06", name: "魔法使い" }];
    const calls = await play(page, fight({}, recall, [attack!, { ...tool!, inputs }]), { [actionKey]: ok("run_operation", fight(), receipt) });
    await expect(page.locator("input[name=input]")).toBeVisible();
    await page.locator("[name=operation]").selectOption("magic");
    await expect(page.locator("select[name=input] option")).toHaveText(["", "戦士", "魔法使い"]);
    await expect(page.locator("[name=target_id]")).toHaveCount(0);
    await page.locator("select[name=input]").selectOption({ label: "魔法使い" });
    await page.getByRole("button", { name: "Act" }).click();
    await expect.poll(() => commands(calls).map((c) => c.params)).toEqual([{ run_id: "run-1", version: 1, command_id: expect.any(String), operation: "magic", input: "job-06" }]);
  });

  test("a waiting room can be watched before it starts", async ({ page }) => {
    const lobby = { room_name: "たんけん", mode: "calm", actors: [actors[0]!], kick_targets: [] };
    await play(page, town({ scene: { location_id: "spectate", kind: "subject", title: "たんけん", data: { operations: [], lobby } } }));
    await expect(page.locator("#members li")).toHaveCount(1);
    await expect(row(page, "Mode")).toHaveText("Calm");
  });

  test("a sleeping character's scene shows neither a run nor a room", async ({ page }) => {
    const scene = fight({ mode: "hard" });
    await play(page, town({ scene: { ...scene.scene, location_id: "sleep", title: "睡眠中" } as Context["scene"] }));
    await expect(page.locator("#members li, #foes li")).toHaveCount(0);
    await expect(row(page, "Mode")).toHaveCount(0);
  });

  type ReplayData = Schemas["ReplaySceneData"];
  const replayAt = (from: number, to: number, data: Partial<ReplayData> = {}): Context => {
    const member = { name: "ゆうしゃ", hp: 5, max_hp: 10, hp_percent: 50, npc: false, face: "", status: "poison", team: "party" };
    const comment = { occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "character", name: "ゆうしゃ", color: "#123456", text: "＠こうげき", private: false } as const;
    const scenes = Array.from({ length: to - from + 1 }, (_, i) => ({ title: `平原 ${from + i}階`, color: "#123456", members: [member], comments: [comment] }));
    const next = to < 22 ? { destination: "replay", offset: to, limit: 20 } : null;
    return town({
      scene: { location_id: "replay", kind: "facility", title: "リプレイ", data: { parent: "quest", copy_id: "copy-1", pending: false, total: 22, scenes, page: { mode: "offset", offset: from - 1, limit: 20, next }, ...data } },
      available_actions: [offer("scene_enter", "施設を選ぶ", { destination: { type: "string", enum: ["bank"] } }, ["destination"]), ...(next ? [offer("scene_page", "ページを選ぶ", {}, [], next)] : []), back],
    });
  };
  const pageRead = (context: Context): Reply => ({ status: 200, json: { success: true, action: "scene_page", result: {}, context } });
  const refusal = (context: Context): Reply => ({ status: 409, json: { error: { code: "ACTION_UNAVAILABLE", message: "" }, context } });
  const player = (page: Page) => {
    const details = page.locator("#scene-details");
    const press = (name: string) => details.getByRole("button", { name, exact: true }).click();
    return { details, title: details.locator("h4"), number: details.getByRole("spinbutton", { name: "Scene" }), press };
  };
  /** Signs in under a clock that only the test moves. */
  const watch = async (page: Page, context: Context, replies?: Reply[], handlers = {}) => {
    await page.clock.install({ time: new Date("2026-12-16T00:00:00Z") });
    const calls = await play(page, context, { ...handlers, ...(replies && { [actionKey]: replies }) });
    await page.clock.pauseAt(new Date("2026-12-16T01:00:00Z"));
    return { ...player(page), calls };
  };

  test("the Replay shows one scene with its members and log, and plays it until stopped", async ({ page }) => {
    const { details, title, number, press, calls } = await watch(page, replayAt(1, 20, { pending: true }));
    await expect(title).toHaveText("平原 1階");
    for (const part of ["The newest Replay is not saved yet.", "ゆうしゃ HP 5/10 poison", "＠こうげき", "/ 22"]) await expect(details).toContainText(part);
    await expect(page.getByRole("button", { name: "Next page" })).toHaveCount(0);
    await page.clock.runFor(10_000);
    await expect(title).toHaveText("平原 1階"); // nothing plays before Start
    await press("Start");
    await expect(number).toBeDisabled();
    await page.clock.runFor(2000);
    await expect(title).toHaveText("平原 1階");
    await expect(details.locator("progress")).toHaveJSProperty("value", 2);
    await page.clock.runFor(1000);
    await expect(title).toHaveText("平原 2階");
    await expect(number).toHaveValue("2");
    await press("Stop");
    await expect(number).toBeEnabled();
    await page.clock.runFor(10_000);
    await expect(title).toHaveText("平原 2階");
    await press("Restart");
    await expect(title).toHaveText("平原 1階");
    await page.clock.runFor(3000);
    await expect(title).toHaveText("平原 2階"); // restarting plays on, as the original does
    expect(commands(calls)).toHaveLength(0);
  });

  test("Replay playback reads the next page, stops at the last scene and restarts from the first page", async ({ page }) => {
    const { details, title, number, press, calls } = await watch(page, replayAt(1, 20), [pageRead(replayAt(21, 22)), pageRead(replayAt(1, 20))]);
    await number.fill("20");
    await press("Start");
    await expect(title).toHaveText("平原 20階");
    await page.clock.runFor(3000);
    await expect(title).toHaveText("平原 21階");
    await expect(page.getByRole("button", { name: "Previous page" })).toHaveCount(0); // its player chooses the page
    await expect(details.getByRole("button", { name: "Start", exact: true })).toBeFocused();
    await page.clock.runFor(3000);
    await expect(title).toHaveText("平原 22階");
    await expect(number).toBeEnabled();
    await page.clock.runFor(30_000);
    await expect(title).toHaveText("平原 22階");
    await press("Restart");
    await expect(title).toHaveText("平原 1階");
    await page.clock.runFor(3000);
    await expect(title).toHaveText("平原 2階");
    expect(commands(calls)).toEqual([20, 0].map((offset) => ({ action: "scene_page", params: { destination: "replay", offset, limit: 20 } })));
  });

  test("a typed scene number shows that scene across pages, and an impossible one changes nothing", async ({ page }) => {
    const { title, number, press, calls } = await watch(page, replayAt(1, 20), [pageRead(replayAt(21, 22)), pageRead(replayAt(1, 20))]);
    const type = async (value: string) => {
      await number.fill(value);
      await number.press("Enter");
    };
    await type("7");
    await expect(title).toHaveText("平原 7階");
    await type("23");
    await type("2.5");
    await expect(title).toHaveText("平原 7階");
    expect(commands(calls)).toHaveLength(0);
    await type("22");
    await expect(title).toHaveText("平原 22階");
    await expect(number).toBeFocused();
    await type("3");
    await expect(title).toHaveText("平原 3階");
    await page.clock.runFor(10_000);
    await expect(title).toHaveText("平原 3階"); // a typed number does not play
    await type("0");
    await press("Start"); // an impossible number starts from the first scene
    await expect(title).toHaveText("平原 1階");
    await page.clock.runFor(3000);
    await expect(title).toHaveText("平原 2階");
  });

  test("a new observation ends Replay playback at its scene, and another Replay opens at its first", async ({ page }) => {
    const observed = [replayAt(1, 20), replayAt(1, 20, { copy_id: "copy-2" })].map((json): Reply => ({ status: 200, json }));
    const { title, number, press } = await watch(page, replayAt(1, 20), undefined, { [contextKey]: observed });
    await press("Start");
    await page.clock.runFor(3000);
    await page.locator("#play-reload").click();
    await expect(number).toBeEnabled();
    await page.clock.runFor(10_000);
    await expect(title).toHaveText("平原 2階");
    await page.locator("#play-reload").click();
    await expect(title).toHaveText("平原 1階");
  });

  for (const [name, reply] of [["refused", refusal(replayAt(1, 20))], ["lost", "abort"]] as [string, Reply][]) {
    test(`a ${name} page read ends Replay playback where it was`, async ({ page }) => {
      const { title, number, press, calls } = await watch(page, replayAt(1, 20), [reply], { [contextKey]: { status: 500, json: {} } });
      await number.fill("20");
      await press("Start");
      await page.clock.runFor(3000);
      await expect(page.locator("#play-status")).not.toBeEmpty();
      await expect(number).toBeEnabled();
      await expect(number).toHaveValue("20");
      await page.clock.runFor(10_000);
      await expect(title).toHaveText("平原 20階");
      expect(commands(calls)).toHaveLength(1);
    });
  }

  test("a refused jump or restart keeps the scene shown", async ({ page }) => {
    const { title, number, press, calls } = await watch(page, replayAt(1, 20), [refusal(replayAt(1, 20)), pageRead(replayAt(21, 22)), refusal(replayAt(21, 22))]);
    const jump = async () => {
      await number.fill("22");
      await number.press("Enter");
    };
    await number.fill("5");
    await number.press("Enter");
    await jump();
    await expect(page.locator("#play-status")).not.toBeEmpty();
    await expect(title).toHaveText("平原 5階");
    await expect(number).toHaveValue("5");
    await jump();
    await expect(title).toHaveText("平原 22階");
    await press("Restart");
    await expect(page.locator("#play-status")).not.toBeEmpty();
    await expect(title).toHaveText("平原 22階");
    await expect(number).toBeEnabled();
    expect(commands(calls)).toHaveLength(3);
  });

  test("changing the language while a page is read keeps the scene shown, then shows the one asked for", async ({ page }) => {
    const { details, title } = await watch(page, replayAt(1, 20));
    const number = details.getByRole("spinbutton");
    await number.fill("5");
    await number.press("Enter");
    let answer = () => {};
    const asked = new Promise<void>((resolve) => (answer = resolve));
    await page.route("**/actions", async (route) => {
      await asked;
      await route.fulfill({ json: { success: true, action: "scene_page", result: {}, context: replayAt(21, 22) } });
    });
    await number.fill("22");
    await number.press("Enter");
    await page.getByRole("button", { name: "日本語" }).click();
    await expect(number).toHaveValue("5");
    await expect(title).toHaveText("平原 5階");
    answer();
    await expect(title).toHaveText("平原 22階");
  });

  test("leaving the Replay ends its playback", async ({ page }) => {
    const { number, press, calls } = await watch(page, replayAt(1, 20), [{ status: 200, json: { success: true, action: "scene_back", result: {}, context: town() } }]);
    await number.fill("20");
    await press("Start");
    await page.getByRole("button", { name: "Back" }).click();
    await expect(page.locator("#scene-details")).toBeEmpty();
    await page.clock.runFor(30_000);
    expect(commands(calls).map((c) => c.action)).toEqual(["scene_back"]);
  });

  test("a page past the end of a shorter Replay clamps its scene number and recovers cleanly", async ({ page }) => {
    const { title, number, press } = await watch(page, replayAt(21, 20, { total: 3 }), [pageRead(replayAt(1, 3, { total: 3 }))]);
    await expect(title).toHaveCount(0);
    await expect(number).toHaveValue("3");
    expect(await number.evaluate((el: HTMLInputElement) => el.checkValidity())).toBe(true);
    await press("Start");
    await expect(title).toHaveText("平原 1階");
    await expect(number).toHaveValue("1");
  });

  test("an empty trailing Replay page stays valid and recovers via scene selection", async ({ page }) => {
    const emptyPage = replayAt(6, 5, { total: 5, page: { mode: "offset", offset: 5, limit: 5, next: null } });
    const firstPage = replayAt(1, 5, { total: 5, page: { mode: "offset", offset: 0, limit: 5, next: null } });
    const { title, number, calls } = await watch(page, emptyPage, [pageRead(firstPage)]);
    await expect(title).toHaveCount(0);
    await expect(number).toHaveValue("5");
    await expect(number).toHaveAttribute("max", "5");
    expect(await number.evaluate((el: HTMLInputElement) => el.checkValidity())).toBe(true);
    await number.fill("2");
    await number.press("Enter");
    await expect(title).toHaveText("平原 2階");
    await expect(number).toHaveValue("2");
    expect(commands(calls)).toEqual([{ action: "scene_page", params: { destination: "replay", offset: 0, limit: 5 } }]);
  });

  test("without a Replay the scene says so", async ({ page }) => {
    const { details } = await watch(page, replayAt(1, 0, { copy_id: "", total: 0 }));
    await expect(details).toHaveText("There is no Replay yet.");
  });
});
