import { expect, test, type Page } from "@playwright/test";
import { actionKey, back, commands, contextKey, offer, play, questList, town, type Action, type Context, type Reply, speakIn, inForm, move, moves, openName } from "./support";

test.describe("Battle screen", () => {
  test.use({ locale: "en-US" });
  type Schemas = import("../src/api/schema.gen").components["schemas"];
  type Run = NonNullable<Schemas["ActivitySceneData"]["run"]>;
  type Facts = Pick<Run, "mode" | "field" | "pvp" | "gvg" | "dungeon">;

  const text = { type: "string" };
  const enumOf = (...values: string[]) => ({ enum: values });
  const actor = (id: string, name: string, extra: Partial<Schemas["RunActorView"]> = {}): Schemas["RunActorView"] => ({ id, name, icon: extra.enemy ? "mon_002" : "job_6_f", icon_url: "", team_id: "", hp: 9, max_hp: 10, hp_percent: 90, npc: false, enemy: false, leader: false, ...extra });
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
    return moves({ ...action, params_schema: { ...action.params_schema, ...(allOf && { allOf }) } });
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
    dungeon: { facts: { dungeon: { dungeon_id: "d", round: 1, round_limit: 20, floor: 1, floor_name: "地下迷路", map } }, details: ["□●□"] },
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
        const standing = page.locator("#scene-standing");
        for (const detail of [...details, ...(field ? [`Field: ${field}`] : [])]) await expect(standing).toContainText(detail);
        if (details.length === 0 && !field) await expect(standing).toBeEmpty();
        await (mode ? expect(row(page, "Mode")).toHaveText(mode) : expect(row(page, "Mode")).toHaveCount(0));
      };
      await shown();
      await expect(row(page, "CMP")).toHaveText("2 / 8");
      await page.locator("#foes button").click();
      await page.locator("#say [type=submit]").click();
      await expect(page.locator("#play-reload")).toBeEnabled();
      await page.getByRole("button", { name: "Flee" }).click();
      await expect(row(page, "CMP")).toHaveCount(0); // a spectator has no header of its own
      await shown();
      await page.getByRole("button", { name: "Back" }).click();
      await expect(page.locator("#scene-title")).toHaveText("Adventuring Parties");
      await expect(page.locator("#play-result li")).toHaveText(["シチューが届きました。"]);
      expect(commands(calls).map((c) => c.action)).toEqual(["run_operation", "run_exit", "scene_back"]);
    });
  }

  test("the header states the fighter's own stats, jobs' SP and gems", async ({ page }) => {
    const scene = fight({ field: { anti_turns: 2 } });
    Object.assign(scene.character, { sp: 12, job_id: "job-01", job_name: "戦士", old_job_id: "job-06", old_job_name: "魔法使い", old_sp: 7, tired: 30 });
    await play(page, scene);
    for (const [term, value] of [["戦士 SP", "12"], ["魔法使い SP", "7"], ["Gems", "炎の石 / 氷の石"], ["CMP recovers in", "3 turns"], ["Fatigue", "30%"]] as const) await expect(row(page, term)).toHaveText(value);
    for (const value of ["41", "42", "43"]) await expect(page.locator("#status-list")).toContainText(value);
    await expect(page.locator("#scene-standing")).toHaveText("Field effects off: 2 turns");
  });

  // An open keyboard, or a phone on its side.
  for (const height of [440, 420]) {
    test(`a low phone shows a whole row of moves, the newest line and the box, ${height} high`, async ({ page }) => {
      await page.setViewportSize({ width: 360, height });
      const scene = fight();
      const foes = ["foe", "foe-2", "foe-3"].map((id) => actor(id, id, { enemy: true }));
      (scene.scene.data as { run: Run }).run.actors = [actors[0]!, ...foes];
      scene.scene.place_log = Array.from({ length: 12 }, (_, i) => ({ occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "character", name: "ゆうしゃ", color: "", text: `line ${i}`, private: false }));
      scene.available_actions.push({ ...offer("place_say", "発言する", { text: { ...text, "x-source": "player" } }, ["text"]), category: "social" });
      await play(page, scene);
      const panel = (await page.locator("#commands").boundingBox())!;
      for (const name of ["こうげき", "メラ MP 3"]) {
        const move = (await page.locator("#actions").getByRole("button", { name, exact: true }).boundingBox())!;
        expect(move.y + move.height).toBeLessThanOrEqual(panel.y + panel.height);
      }
      await expect(page.locator("#place-log li").last()).toBeInViewport({ ratio: 0.9 });
      await expect(page.locator("#say")).toBeInViewport({ ratio: 1 });
      expect(await page.evaluate(() => { const { scrollWidth, clientWidth, scrollHeight, clientHeight } = document.documentElement; return [scrollWidth - clientWidth, scrollHeight - clientHeight]; })).toEqual([0, 0]);
    });
  }

  test("an ordinary turn has a button for each operation, with its MP cost", async ({ page }) => {
    await play(page, fight());
    await expect(page.getByRole("group", { name: "Act" }).getByRole("button")).toHaveText(["こうげき", "メラ MP 3"]);
    await expect(page.locator("#actions [name^=second_], #actions [name^=follow_up_]")).toHaveCount(0);
  });

  // Two jobs' skills and the basics, in the server's order; a skill is not offered while the MP falls short.
  const learned = ["火球", "守備低下", "閃熱", "幻惑霧", "大火球", "睡眠術", "大閃熱", "巨大火球", "いやしのまほうじん", "しょうこんのじゅじゅつ", "治癒", "旋風", "中治癒", "大旋風", "蘇生", "完全治癒"];
  const grown = (most = 30): Context => {
    const own: Run["operations"] = [
      ...learned.map((name, i) => ({ operation: `skill-${i}`, name, kind: "battle" as const, mp_cost: 2 * i || 1, submittable: true })).filter((o) => o.mp_cost <= most),
      ...[["attack", "こうげき"], ["defend", "ぼうぎょ"], ["tension", "てんしょん"]].map(([operation, name]) => ({ operation: operation!, name: name!, kind: "battle" as const, mp_cost: 0, submittable: true })),
    ];
    return fight({}, act({ operation: { ...text, ...enumOf(...own.map((o) => o.operation)) }, target_id: { ...text, ...enumOf("char-1", "foe") } }), own);
  };
  const listed = (page: Page) => page.locator("#actions .moves button");

  for (const [width, height, size, abreast] of [[320, 800, "100%", 3], [360, 800, "100%", 3], [640, 1600, "200%", 3], [1280, 800, "100%", 4]] as const) {
    test(`a grown character's moves stand in even columns, the basics first, ${width} wide at ${size}`, async ({ page }) => {
      await page.setViewportSize({ width, height });
      await play(page, grown());
      await page.evaluate((to) => void (document.documentElement.style.fontSize = to), size);
      await expect(listed(page)).toHaveCount(19);
      const boxes = await listed(page).evaluateAll((all) => all.map((node) => { const { x, y, width } = node.getBoundingClientRect(); return { x: Math.round(x), y: Math.round(y), width: Math.round(width), cut: node.scrollWidth > node.clientWidth }; }));
      expect(new Set(boxes.map((one) => one.width)).size).toBe(1);
      expect(boxes.filter((one) => one.y === boxes[0]!.y)).toHaveLength(abreast);
      expect(boxes.some((one) => one.cut)).toBe(false);
      expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBe(0);
      if (size !== "100%") return;
      for (let i = 0; i < (width === 1280 ? 19 : 9); i++) await expect(listed(page).nth(i)).toBeInViewport({ ratio: 0.95 });
    });
  }

  for (const [width, height] of [[360, 800], [1280, 800]] as const) {
    test(`the basics stay where they are while skills come and go with the MP, ${width} wide`, async ({ page }) => {
      await page.setViewportSize({ width, height });
      await play(page, grown(), { [contextKey]: { status: 200, json: grown(5) } });
      const basics = async () => Promise.all([0, 1, 2].map(async (i) => [await listed(page).nth(i).textContent(), await listed(page).nth(i).boundingBox()]));
      const before = await basics();
      expect(before.map(([name]) => name)).toEqual(["こうげき", "ぼうぎょ", "てんしょん"]);
      await page.locator("#play-reload").click();
      await expect(listed(page)).toHaveCount(6);
      expect(await basics()).toEqual(before);
    });
  }

  /** Scrolls down to the last move and presses it among more fighters than are in sight at once. */
  const chooseLast = async (page: Page) => {
    await page.setViewportSize({ width: 360, height: 800 });
    const top = () => page.locator("#commands").evaluate((node) => node.scrollTop);
    const last = page.locator("#actions").getByRole("button", { name: /^完全治癒/ });
    await last.scrollIntoViewIfNeeded();
    const before = await top();
    expect(before).toBeGreaterThan(50);
    await last.click();
    await expect(page.locator("#candidates button")).toHaveCount(16);
    expect(await page.locator("#commands").evaluate((node) => node.scrollHeight - node.clientHeight)).toBeGreaterThan(20);
    expect(await top()).toBe(0); // whom to aim at, from the first
    return { before, top };
  };
  const many = (most?: number) => {
    const context = grown(most);
    const fighters = ["char-1", "c2", "c3", "c4", ...Array.from({ length: 12 }, (_, n) => `f${n}`)].map((id, i) => actor(id, `せんし${id}`, { enemy: i > 3 }));
    (context.scene.data as { run: Run }).run.actors = fighters;
    (context.available_actions[0]!.params_schema.properties as Record<string, object>).target_id = { ...(context.available_actions[0]!.params_schema.properties as Record<string, object>).target_id, ...enumOf(...fighters.map((one) => one.id)) };
    return context;
  };

  test("the list comes back where a move was chosen, for the next turn too", async ({ page }) => {
    await play(page, many(), { [actionKey]: ok("run_operation", many(), receipt) });
    const { before, top } = await chooseLast(page);
    await page.locator("#candidates button").last().click();
    expect(await top()).toBe(before);
    await page.locator("#say [type=submit]").click();
    await expect(page.locator("#say-text")).toHaveValue("");
    await expect(page.locator("#play-reload")).toBeEnabled();
    expect(await top()).toBe(before);
  });

  test("another place's list starts at its top, whatever was being chosen", async ({ page }) => {
    // There the chosen move is unknown, so the choices close by themselves.
    const elsewhere = many(29);
    elsewhere.scene.subject = { target_kind: "room", target_id: "another" };
    await play(page, many(), { [contextKey]: { status: 200, json: elsewhere } });
    const { top } = await chooseLast(page);
    await page.locator("#play-reload").click();
    await expect(page.locator("#candidates button")).toHaveCount(0);
    await expect(listed(page)).toHaveCount(18);
    expect(await top()).toBe(0);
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
    await inForm(page, "Act").click();
    await expect.poll(() => commands(calls).map((c) => c.params)).toEqual([{ run_id: "run-1", version: 1, command_id: expect.any(String), operation: "attack", second_operation: "attack", input: "ことば" }]);
  });

  test("the recall tool takes a job by name while other operations take typed text", async ({ page }) => {
    const recall = act({}, [{ if: { properties: { operation: enumOf("magic") } }, then: { properties: { input: enumOf("job-01", "job-06"), target_id: false } } }]);
    const [attack, tool] = operations;
    const inputs = [{ value: "job-01", name: "戦士" }, { value: "job-06", name: "魔法使い" }];
    const calls = await play(page, fight({}, recall, [attack!, { ...tool!, inputs }]), { [actionKey]: ok("run_operation", fight(), receipt) });
    await page.locator("#actions summary").click();
    await expect(page.locator("input[name=input]")).toBeVisible();
    await page.locator("[name=operation]").selectOption("magic");
    await expect(page.locator("select[name=input] option")).toHaveText(["", "戦士", "魔法使い"]);
    await expect(page.locator("[name=target_id]")).toHaveCount(0);
    await page.locator("select[name=input]").selectOption({ label: "魔法使い" });
    await inForm(page, "Act").click();
    await expect.poll(() => commands(calls).map((c) => c.params)).toEqual([{ run_id: "run-1", version: 1, command_id: expect.any(String), operation: "magic", input: "job-06" }]);
  });

  /** A battle of four foes and a party of four, with every kind of state among them. */
  const foe = (n: number, extra: Partial<Schemas["RunActorView"]> = {}) => actor(`foe-${n}`, `@スライムナイト${"ABCDEFG"[n]}`, { enemy: true, npc: true, ...extra });
  const crowd = [
    actor("char-1", "ゆうしゃ", { status: "deadly_poison", temporary: "reflect_attack", extended: "frenzy", extended_turns: 4 }), actor("c2", "まほうつかい", { tension: 5 }), actor("c3", "そうりょ", { hp: 0, hp_percent: 0 }), actor("c4", "WWWWWWWW"),
    foe(0), { ...foe(1), hp: undefined, max_hp: undefined } as Schemas["RunActorView"], foe(2, { status: "sleep" }), foe(3),
  ];
  const spells: Run["operations"] = [
    ...operations,
    { operation: "guard", name: "ぼうぎょ", kind: "battle", mp_cost: 0, submittable: true },
    { operation: "tool", name: "どうぐ", kind: "battle", mp_cost: 0, submittable: true, stored_tools: [{ item_id: "item-001", name: "薬草", inputs: [{ value: "char-1", name: "ゆうしゃ" }, { value: "c2", name: "まほうつかい" }] }, { item_id: "item-066", name: "とびら" }] },
  ];
  /** The command as the server narrows it for these fighters and moves. */
  const among = (fighters: Schemas["RunActorView"][], extra: Record<string, unknown> = {}): Action => {
    const when = (values: Record<string, unknown>, then: Record<string, unknown>) => ({ if: { properties: values }, then: { properties: then } });
    const tool = enumOf("tool");
    return act({ operation: { ...text, ...enumOf(...spells.map((o) => o.operation)) }, target_id: { ...text, ...enumOf(...fighters.map((a) => a.id), "item-001", "item-066") }, ...extra }, [
      when({ operation: tool, target_id: enumOf("item-001") }, { input: enumOf("char-1", "c2") }), when({ operation: tool, target_id: enumOf("item-066") }, { input: false }), when({ operation: tool, target_id: false }, { input: false }),
      { ...when({ operation: tool }, { target_id: enumOf("item-001", "item-066") }), else: { properties: { target_id: enumOf(...fighters.map((a) => a.id)), input: { "x-source": "player" } } } },
      when({ operation: enumOf("guard") }, { target_id: false, input: false }),
    ]);
  };
  const melee = (fighters = crowd, facts: Facts = {}, extra = {}, version = 1): Context => {
    const context = fight(facts, among(fighters, extra), spells);
    Object.assign((context.scene.data as Schemas["ActivitySceneData"]).run!, { actors: fighters, version });
    context.available_actions[0] = { ...context.available_actions[0]!, params_template: { run_id: "run-1", version } };
    context.scene.place_log = Array.from({ length: 20 }, (_, i) => ({ occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "character" as const, name: "ゆうしゃ", color: "", text: `＠こうげき>@スライムナイトA ${i}`, private: false }));
    return context;
  };
  const box = (page: Page) => page.locator("#say-text");
  const send = (page: Page) => page.locator("#say [type=submit]").click();
  const cell = (page: Page, name: string) => page.locator(".place .fighter").filter({ hasText: name });
  const params = (calls: Awaited<ReturnType<typeof play>>) => commands(calls).map(({ params }) => {
    const { command_id, run_id, version, ...given } = params as Record<string, unknown>;
    return given;
  });
  const refresh = async (page: Page) => {
    const read = page.waitForResponse((r) => r.url().endsWith("/context"));
    await page.locator("#play-reload").dispatchEvent("click");
    await read;
    await expect(page.locator("#play-reload")).toBeEnabled();
  };
  const sideways = (page: Page) => page.evaluate(() => [document.documentElement.scrollWidth - innerWidth, document.documentElement.scrollHeight - innerHeight]);

  test("the two sides of a fight look at each other, whatever way they were drawn", async ({ page }) => {
    const both = [
      actor("char-1", "ゆうしゃ", { aura_effect: 2 }), actor("pet", "なかまのまもの", { icon: "mon_002", npc: true }),
      actor("rival", "あいて", { enemy: true, icon: "job_6_f", curse: 2 }), actor("foe", "てき", { enemy: true }), actor("grave", "はか", { enemy: true, icon: "chr_099", hp: 0 }),
    ];
    const context = fight();
    (context.scene.data as Schemas["ActivitySceneData"]).run!.actors = both;
    await play(page, context);
    const turned = (name: string) => cell(page, name).locator(".art > img").evaluateAll((all) => all.map((image) => getComputedStyle(image).scale === "-1 1"));
    expect(await turned("ゆうしゃ")).toEqual([false, false]); // with the aura
    expect(await turned("なかまのまもの")).toEqual([true]);
    expect(await turned("あいて")).toEqual([true, true]); // with the curse
    expect(await turned("てき")).toEqual([false]);
    expect(await turned("はか")).toEqual([false]);
    await expect(page.locator(".plate").first()).toHaveCSS("scale", "none"); // words are never mirrored
  });

  test("a match tells both sides how it stands and what to do next", async ({ page }) => {
    const start = { operation: "start", name: "かいし", kind: "room" as const, mp_cost: 0, submittable: true };
    const action = act({ operation: { ...text, ...enumOf("attack", "start") } });
    const red = { team_id: "#FF3333", name: "レッド" };
    const at = (state: "fighting" | "round_won" | "match_won" | "drawn" | "finished" | "limit" | undefined, hp = 9, kind: "pvp" | "gvg" = "pvp") => {
      const winner = state && ["round_won", "match_won", "finished"].includes(state) ? red : undefined;
      const context = fight({ [kind]: { room_name: "しあい", target_wins: 2, wins: [], ...(state && { state }), ...(winner && { winner }) } }, action, [operations[0]!, start]);
      (context.scene.data as Schemas["ActivitySceneData"]).run!.self_vitality!.hp = hp;
      return { status: 200, json: context };
    };
    const steps: [ReturnType<typeof at>, string[], boolean][] = [
      [at("fighting", 0), ["You have fallen. Waiting for the round to be decided."], false],
      [at("round_won"), ["Red wins the round! かいし goes on to the next one."], true],
      [at("round_won", 0), ["Red wins the round! かいし goes on to the next one."], true],
      [at("drawn", 0), ["A draw. かいし goes on to the next round."], true],
      [at("match_won"), ["Red wins! かいし settles the match."], true],
      [at("finished"), ["The match is over: Red won it. Flee to leave the room."], false],
      [at("finished", 0, "gvg"), ["The match is over: レッド won it. Flee to leave the room."], false],
      [at("limit"), ["The match ended undecided. Flee to leave the room."], false],
      [at(undefined), [], true],
    ];
    await play(page, at("fighting").json, { [contextKey]: steps.map(([reply]) => reply) });
    const told = page.locator("#scene-standing .notice");
    const kaishi = page.locator("#actions .moves").getByRole("button", { name: "かいし" });
    await expect(told).toHaveCount(0);
    await expect(kaishi).toHaveCount(0);
    for (const [, words, offered] of steps) {
      await refresh(page);
      await expect(told).toHaveText(words);
      await expect(kaishi).toHaveCount(offered ? 1 : 0);
    }
  });

  test("whoever can only press かいし sees no empty list while it does nothing", async ({ page }) => {
    const start = { operation: "start", name: "かいし", kind: "room" as const, mp_cost: 0, submittable: true };
    const at = (state: "fighting" | "round_won") => fight({ pvp: { room_name: "しあい", target_wins: 2, wins: [], state } }, act({ operation: { ...text, ...enumOf("start") } }), [start]);
    await play(page, at("fighting"), { [contextKey]: { status: 200, json: at("round_won") } });
    await expect(page.locator("#names button").first()).toBeVisible();
    await expect(page.locator("#actions .moves")).toHaveCount(0);
    await refresh(page);
    await expect(page.locator("#actions .moves").getByRole("button")).toHaveText(["かいし"]);
  });

  for (const [width, height] of [[360, 800], [1280, 800]] as const) {
    test(`four against four fit the screen at ${width}×${height}, and a foe is attacked in two presses`, async ({ page }) => {
      await page.setViewportSize({ width, height });
      const calls = await play(page, melee(), { [actionKey]: ok("run_operation", melee(), receipt) });
      await expect(page.locator("#foes li")).toHaveCount(4);
      const place = (await page.locator(".place").boundingBox())!;
      for (const item of await page.locator(".place .fighter > span:first-of-type").all()) {
        const { y, height: tall } = (await item.boundingBox())!; // the HP
        expect(y).toBeGreaterThanOrEqual(place.y);
        expect(y + tall).toBeLessThanOrEqual(place.y + place.height);
      }
      await expect(page.locator("#place-log li").last()).toBeInViewport({ ratio: 0.95 });
      for (const name of ["こうげき", "メラ MP 3"]) await expect(inForm(page, name)).toBeInViewport({ ratio: 1 });
      expect(await sideways(page)).toEqual([0, 0]);
      // What a colour or a gauge shows is said in words too.
      await expect(cell(page, "ゆうしゃ")).toHaveText("ゆうしゃ HP 9/10 deadly poison attack counter frenzy (4)");
      await expect(cell(page, "そうりょ")).toHaveText("そうりょ HP 0/10 fallen");
      await expect(cell(page, "ナイトB")).toHaveText("@スライムナイトB HP ???/???");
      await cell(page, "ナイトC").click();
      await expect(cell(page, "ナイトC")).toHaveAttribute("aria-pressed", "true");
      await send(page);
      await expect.poll(() => params(calls)).toEqual([{ operation: "attack", target_id: "foe-2" }]);
    });
  }

  for (const [width, height] of [[320, 568], [360, 640]] as const) {
    test(`one against one shows everyone's HP and states at once at ${width}×${height}`, async ({ page }) => {
      await page.setViewportSize({ width, height });
      await play(page, melee([crowd[0]!, foe(2, { status: "sleep", tension: 5 })]));
      const place = (await page.locator(".place").boundingBox())!;
      for (const part of await page.locator(".place .fighter > *").all()) {
        const { y, height: tall } = (await part.boundingBox())!;
        expect(y + tall).toBeLessThanOrEqual(place.y + place.height);
      }
      await expect(page.locator("#place-log li").last()).toBeInViewport({ ratio: 0.95 });
      await expect(inForm(page, "こうげき")).toBeInViewport({ ratio: 1 });
      expect(await sideways(page)).toEqual([0, 0]);
    });
  }

  test("the shade tells of a few hidden pixels and goes at the end", async ({ page, context }) => {
    const reader = await context.newPage(); // the page's own policy loads no such image
    await page.setViewportSize({ width: 320, height: 568 });
    await play(page, melee());
    const place = page.locator(".place");
    // Leaves so many pixels hidden below, whatever the font makes of the cells.
    const leave = (hidden: number) => place.evaluate((node, rest) => {
      node.scrollTop = node.scrollHeight - node.clientHeight - rest;
      return node.scrollHeight - node.clientHeight - node.scrollTop;
    }, hidden);
    expect(await leave(6)).toBe(6);
    // The brightness of the gap between the two cells at the lower edge, where only the ground is painted.
    const edge = async () => {
      const { x, y, width, height } = (await place.boundingBox())!;
      const shot = await page.screenshot({ clip: { x: x + width / 2 - 1, y: Math.floor(y + height) - 9, width: 2, height: 2 } });
      return reader.evaluate(async (data) => {
        const image = new Image();
        image.src = `data:image/png;base64,${data}`;
        await image.decode();
        const canvas = Object.assign(document.createElement("canvas"), { width: 1, height: 1 }).getContext("2d")!;
        canvas.drawImage(image, 0, 0);
        return canvas.getImageData(0, 0, 1, 1).data[0]!;
      }, shot.toString("base64"));
    };
    const shaded = await edge();
    await leave(0);
    expect(shaded).toBeGreaterThan((await edge()) + 10);
  });

  test("a chest and what is in it read as one phrase on a phone", async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 800 });
    const looted = melee([crowd[0]!]);
    (looted.scene.data as Schemas["ActivitySceneData"]).run!.boxes = [{ id: "b", name: "宝箱", item_name: "薬草" } as Schemas["RunBoxView"]];
    await play(page, looted);
    const [name, item] = await page.locator("#foes [data-kind=box] bdi").evaluateAll((nodes) => nodes.map((node) => node.getBoundingClientRect().toJSON() as DOMRect));
    expect(item!.left - name!.right).toBeLessThan(18); // the colon alone
  });

  for (const width of [320, 360, 1280]) {
    test(`one against seven can all be seen and aimed at, ${width} wide`, async ({ page }) => {
      await page.setViewportSize({ width, height: 800 });
      const arena = [actor("char-1", "ゆうしゃ", { team_id: "#66CCFF" }), ...Array.from({ length: 7 }, (_, n) => actor(`foe-${n}`, `たいせん${n}`, { enemy: true, team_id: "#FF3333", status: "deadly_poison", temporary: "reflect_attack" }))];
      await play(page, melee(arena, { pvp: match("#FF3333", "レッド") }));
      await inForm(page, "メラ MP 3").click();
      for (let n = 0; n < 7; n++) {
        const { width: wide, height: tall } = (await cell(page, `たいせん${n}`).boundingBox())!;
        expect(Math.min(wide, tall)).toBeGreaterThanOrEqual(44);
        await cell(page, `たいせん${n}`).click();
        await expect(box(page)).toHaveValue(`＠メラ>たいせん${n}`);
      }
      expect(await sideways(page)).toEqual([0, 0]);
    });
  }

  test("a move lists whom it can be aimed at, and goes without one too", async ({ page }) => {
    const calls = await play(page, melee(), { [actionKey]: ok("run_operation", melee(), receipt) });
    const picks = page.locator("#candidates button");
    await inForm(page, "メラ MP 3").click();
    await expect(box(page)).toHaveValue("＠メラ");
    await expect(picks).toHaveCount(8);
    await expect(page.locator("#say-hint")).toHaveText("You may choose: Target. It can also be sent without one.");
    await send(page);
    await expect(box(page)).toHaveValue("");
    await inForm(page, "メラ MP 3").click();
    await picks.filter({ hasText: "ナイトD" }).click();
    await send(page);
    await expect(box(page)).toHaveValue("");
    await move(page, "ぼうぎょ"); // takes nobody, so nobody is asked for
    await expect(box(page)).toHaveValue("");
    await inForm(page, "どうぐ").click();
    await expect(picks).toHaveText(["薬草", "とびら"]);
    await picks.first().click();
    await expect(picks).toHaveText(["ゆうしゃ", "まほうつかい"]);
    await picks.last().click();
    await expect(box(page)).toHaveValue("＠どうぐ>薬草 まほうつかい");
    await send(page);
    await expect.poll(() => params(calls)).toEqual([{ operation: "magic" }, { operation: "magic", target_id: "foe-3" }, { operation: "guard" }, { operation: "tool", target_id: "item-001", input: "c2" }]);
  });

  const side = (page: Page, name: string) => page.locator("#candidates").getByRole("group", { name }).getByRole("button");
  const arena = [actor("char-1", "ゆうしゃ"), ...Array.from({ length: 7 }, (_, n) => actor(`foe-${n}`, `ドットスライム${"ABCDEFG"[n]}`, { enemy: true }))];
  for (const [width, height, size] of [[320, 800, "100%"], [360, 800, "100%"], [640, 1600, "200%"], [1280, 800, "100%"]] as const) {
    for (const [name, fighters, foes] of [["four against four", crowd, 4], ["one against seven", arena, 7]] as const) {
      test(`${name}, both sides can be chosen from at once, ${width} wide at ${size}`, async ({ page }) => {
        await page.setViewportSize({ width, height });
        await play(page, melee([...fighters]));
        await page.evaluate((to) => void (document.documentElement.style.fontSize = to), size);
        await speakIn(page, "日本語");
        await page.locator("#actions").getByRole("button", { name: /^メラ/ }).click();
        await expect(side(page, "敵")).toHaveCount(foes);
        await expect(side(page, "味方")).toHaveCount(8 - foes);
        for (const label of ["敵", "味方"]) await expect(page.locator("#candidates").getByText(label, { exact: true })).toBeVisible(); // told apart by words
        const panel = (await page.locator("#commands").boundingBox())!;
        // Seven opponents' HP leave a phone no room for the one beside them, who is pressed in the place as well.
        for (const one of await (foes === 7 && width < 1280 ? side(page, "敵") : page.locator("#candidates button")).all()) {
          const box = (await one.boundingBox())!;
          expect(Math.min(box.width, box.height)).toBeGreaterThanOrEqual(44);
          expect(box.y + box.height).toBeLessThanOrEqual(panel.y + panel.height + 1);
          expect(await one.evaluate((node) => node.scrollWidth > node.clientWidth)).toBe(false);
        }
        expect(await sideways(page)).toEqual([0, 0]);
      });
    }
  }

  test("the sides are walked through by keyboard, and only whom the text fits is left", async ({ page }) => {
    await play(page, melee());
    await box(page).fill("＠メラ>");
    await expect(side(page, "Foes")).toHaveCount(4);
    await box(page).press("ArrowDown");
    await expect(side(page, "Foes").first()).toBeFocused();
    for (let i = 0; i < 4; i++) await page.keyboard.press("ArrowDown");
    await expect(side(page, "Allies").first()).toBeFocused();
    await box(page).fill("＠メラ>そう");
    await expect(page.locator("#candidates button")).toHaveText(["そうりょ"]);
    await expect(side(page, "Allies")).toHaveCount(1);
    // What can be done with someone pressed is no choice between the sides.
    await box(page).fill("");
    await cell(page, "まほうつかい").click();
    await expect(page.locator("#candidates .side")).toHaveCount(0);
  });

  test("foes who come and go leave the chosen move and a target still there", async ({ page }) => {
    const observed = (context: Context) => ({ status: 200, json: context });
    const seen = [...crowd, foe(4)];
    const calls = await play(page, melee(), { [contextKey]: [observed(melee(seen, {}, {}, 2)), observed(melee(seen.filter(({ id }) => id !== "foe-3"), {}, {}, 3))] });
    await inForm(page, "メラ MP 3").click();
    await cell(page, "ナイトD").click();
    await refresh(page);
    await expect(box(page)).toHaveValue("＠メラ>@スライムナイトD");
    await expect(cell(page, "ナイトD")).toHaveAttribute("aria-pressed", "true");
    await refresh(page);
    await expect(box(page)).toHaveValue("＠メラ>"); // it asks again, and is not sent at someone else
    await expect(page.locator("#candidates button")).toHaveCount(8);
    await send(page);
    expect(commands(calls)).toEqual([]);
  });

  test("a foe struck down by the move leaves an empty box", async ({ page }) => {
    await play(page, melee(), { [actionKey]: ok("run_operation", melee(crowd.filter(({ id }) => id !== "foe-3"), {}, {}, 2), receipt) });
    await cell(page, "ナイトD").click();
    await send(page);
    await expect(cell(page, "ナイトD")).toHaveCount(0);
    await expect(box(page)).toHaveValue("");
  });

  test("a move waiting for its target lists those who have come since", async ({ page }) => {
    await play(page, melee(), { [contextKey]: { status: 200, json: melee([...crowd, foe(4)], {}, {}, 2) } });
    await inForm(page, "メラ MP 3").click();
    await expect(page.locator("#candidates button")).toHaveCount(8);
    await refresh(page);
    await expect(box(page)).toHaveValue("＠メラ");
    await expect(page.locator("#candidates button")).toHaveCount(9);
  });

  test("a chosen tool that disappears while follow-up choices are open asks for a remaining tool", async ({ page }) => {
    const withoutHerb = fight({}, act({
      operation: { ...text, ...enumOf(...spells.map((o) => o.operation)) },
      target_id: { ...text, ...enumOf(...crowd.map((a) => a.id), "item-066") },
    }, [
      { if: { properties: { operation: enumOf("tool"), target_id: enumOf("item-066") } }, then: { properties: { input: false } } },
      { if: { properties: { operation: enumOf("tool"), target_id: false } }, then: { properties: { input: false } } },
      { if: { properties: { operation: enumOf("tool") } }, then: { properties: { target_id: enumOf("item-066") } }, else: { properties: { target_id: enumOf(...crowd.map((a) => a.id)), input: { "x-source": "player" } } } },
      { if: { properties: { operation: enumOf("guard") } }, then: { properties: { target_id: false, input: false } } },
    ]), spells.map((o) => (o.operation === "tool" ? { ...o, stored_tools: [{ item_id: "item-066", name: "とびら" }] } : o)));
    Object.assign((withoutHerb.scene.data as Schemas["ActivitySceneData"]).run!, { actors: crowd, version: 2 });
    withoutHerb.available_actions[0] = { ...withoutHerb.available_actions[0]!, params_template: { run_id: "run-1", version: 2 } };
    const calls = await play(page, melee(), { [contextKey]: { status: 200, json: withoutHerb } });
    const picks = page.locator("#candidates button");
    await inForm(page, "どうぐ").click();
    await picks.filter({ hasText: "薬草" }).click();
    await expect(box(page)).toHaveValue("＠どうぐ>薬草");
    await expect(picks).toHaveText(["ゆうしゃ", "まほうつかい"]);
    await expect(page.locator("#say-hint")).toContainText("It can also be sent without one.");
    await refresh(page);
    await expect(box(page)).toHaveValue("＠どうぐ>");
    await expect(picks).toHaveText(["とびら"]);
    await expect(picks.first()).not.toHaveAttribute("aria-pressed");
    await expect(page.locator("#say-hint")).toHaveText("Target: 1 to choose from");
    await send(page);
    expect(commands(calls)).toEqual([]);
  });

  test("the whole form keeps what was chosen while others act", async ({ page }) => {
    const twice = { second_operation: { ...text, ...enumOf("attack", "magic") }, second_target_id: { ...text, ...enumOf("foe-0", "foe-3") } };
    const calls = await play(page, melee(crowd, {}, twice), { [contextKey]: { status: 200, json: melee(crowd, {}, twice, 2) }, [actionKey]: ok("run_operation", melee(), receipt) });
    for (const [name, value] of [["operation", "tool"], ["target_id", "item-001"], ["input", "c2"], ["second_operation", "magic"], ["second_target_id", "foe-3"]]) await page.locator(`#actions select[name=${name}]`).selectOption(value!);
    await refresh(page);
    await inForm(page, "Act").click();
    await expect.poll(() => commands(calls).map((c) => c.params)).toEqual([{ run_id: "run-1", version: 2, command_id: expect.any(String), operation: "tool", target_id: "item-001", input: "c2", second_operation: "magic", second_target_id: "foe-3" }]);
  });

  test("the widest map is whole on a narrow phone, with the party in its middle", async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 800 });
    const formatted = Array.from({ length: 7 }, (_, y) => (y === 3 ? "■□□●□□■" : "■□■□■□■")).join("\n");
    await play(page, melee(crowd.filter((a) => !a.enemy), { dungeon: { dungeon_id: "d", round: 1, round_limit: 20, floor: 1, floor_name: "地下迷路", map: { ...map, radius: 3, formatted } } }));
    const drawn = page.getByRole("group", { name: "Map" });
    await expect(drawn).toBeInViewport({ ratio: 1 });
    await expect(drawn).toContainText("■□□●□□■");
    expect(await drawn.evaluate((node) => node.scrollWidth - node.clientWidth)).toBe(0);
    expect(await sideways(page)).toEqual([0, 0]);
  });

  test("the menu leaves the battle beside it as it was, and takes its place on a phone", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await play(page, melee(crowd, { dungeon: { dungeon_id: "d", round: 1, round_limit: 20, floor: 1, floor_name: "地下迷路", map } }));
    const parts = [page.locator("#foes"), page.locator("#members"), page.getByRole("group", { name: "Map" }), page.locator("#place-log-section")];
    const boxes = () => Promise.all(parts.map((part) => part.boundingBox()));
    const before = await boxes();
    await page.locator("#menu-toggle").click();
    await expect(page.locator("#play-menu")).toBeVisible();
    await expect(page.locator("#commands")).toBeHidden();
    expect(await boxes()).toEqual(before);
    await page.setViewportSize({ width: 360, height: 800 });
    for (const part of parts) await expect(part).toBeHidden();
  });

  const ways = [["west", "にし"], ["north", "きた"], ["south", "みなみ"], ["east", "ひがし"]].map(([operation, name]) => ({ operation: operation!, name: name!, kind: "room" as const, mp_cost: 0, submittable: true }));
  const maze = (radius: number, party = 1, foes = false): Context => {
    const n = 2 * radius + 1, formatted = Array.from({ length: n }, (_, y) => (y === radius ? `${"□".repeat(radius)}●${"□".repeat(radius)}` : "■".repeat(n))).join("\n");
    const ops = foes ? operations : ways;
    const context = fight({ dungeon: { dungeon_id: "d", round: 1, round_limit: 20, floor: 1, floor_name: "地下迷路", map: { ...map, radius, formatted } } }, act({ operation: { ...text, ...enumOf(...ops.map(({ operation }) => operation)) } }), ops);
    (context.scene.data as Schemas["ActivitySceneData"]).run!.actors = [...Array.from({ length: party }, (_, i) => actor(i ? `m-${i}` : "char-1", `なかま${i}`)), ...(foes ? [actor("foe", "てき", { enemy: true })] : [])];
    return context;
  };
  for (const [width, height] of [[320, 640], [360, 640], [360, 800], [1366, 650]] as const) {
    test(`the four ways stay in sight on one line, also below a refusal and after a fight, ${width}×${height}`, async ({ page }) => {
      await page.setViewportSize({ width, height });
      const refused: Reply = { status: 422, json: { success: false, error: { code: "RUN_OPERATION_UNAVAILABLE", message: "x" }, context: maze(1) } };
      await play(page, maze(1), { [actionKey]: refused, [contextKey]: [maze(1, 1, true), maze(1), maze(3, 2)].map((json) => ({ status: 200, json })) });
      const way = page.locator("#actions .moves").getByRole("button", { name: /^(にし|きた|みなみ|ひがし)$/ });
      const places = async () => {
        await expect(way).toHaveText(["にし", "きた", "みなみ", "ひがし"]);
        for (const one of await way.all()) await expect(one).toBeInViewport({ ratio: 1 });
        const boxes = await way.evaluateAll((all) => all.map((node) => { const { x, y } = node.getBoundingClientRect(); return [x, y - node.closest("#commands")!.getBoundingClientRect().y]; }));
        expect(new Set(boxes.map(([, y]) => y)).size).toBe(1);
        return boxes;
      };
      const before = await places();
      await way.first().click();
      await send(page);
      await expect(page.locator("#play-status")).not.toBeEmpty();
      await page.locator("#say-again").click();
      await places();
      await refresh(page); // a foe takes the ways' place
      await expect(way).toHaveCount(0);
      await refresh(page);
      expect(await places()).toEqual(before);
      await refresh(page); // the widest map
      await places();
    });
  }

  test("a maze's map is easy to read, and its ground ends with it", async ({ page }) => {
    for (const [width, height] of [[1366, 650], [1280, 800], [360, 640]] as const) {
      await page.setViewportSize({ width, height });
      if (width === 1366) await play(page, maze(1));
      const { map: [wide, high], cell, over } = await page.evaluate(() => {
        const map = document.querySelector(".map")!, box = map.getBoundingClientRect();
        const others = [...document.querySelectorAll(".view .plate, .view .art, #scene-title, #play-reload")].map((node) => node.getBoundingClientRect());
        return { map: [box.width, box.height], cell: parseFloat(getComputedStyle(map).fontSize), over: others.filter((o) => o.left < box.right && box.left < o.right && o.top < box.bottom && box.top < o.bottom).length };
      });
      expect(cell).toBeGreaterThan(16);
      expect(high).toBeCloseTo(3 * cell, 0);
      expect(wide).toBeLessThan(4 * cell);
      expect(over).toBe(0);
    }
  });

  test("on a PC a Replay's scene fills the screen, its log beside it, and its people keep their size and controls their place", async ({ page }) => {
    const member = (name: string, team: string) => ({ name, hp: 5, max_hp: 10, hp_percent: 50, npc: false, icon: "job_6_f", team });
    const at = (foes: number) => ({ title: "平原 1階", members: [member("ゆうしゃ", "allies"), ...Array.from({ length: foes }, (_, i) => member(`てき${i}`, "enemies"))], comments: [] });
    const context = replayAt(1, 2);
    Object.assign(context.scene.data as ReplayData, { total: 2, scenes: [at(3), at(1)], page: { mode: "offset", offset: 0, limit: 20, next: null } });
    for (const [width, height] of [[1366, 650], [1280, 800]] as const) {
      await page.setViewportSize({ width, height });
      if (width === 1366) await play(page, context);
      const { number, press } = player(page);
      const seen = () => page.evaluate(() => {
        const box = (selector: string) => document.querySelector(selector)!.getBoundingClientRect();
        const [stage, log, art, start] = [box(".shown .stage"), box(".shown .screenshot-log"), box(".shown .art"), box("#scene-details button")];
        return { stage: stage.width, beside: log.left >= stage.right, art: art.width, start: [start.x, start.y], under: document.querySelector("#commands")!.scrollHeight - document.querySelector("#commands")!.clientHeight };
      });
      await number.fill("1");
      await number.press("Enter");
      await expect(page.locator(".shown .fighter")).toHaveCount(4);
      const first = await seen();
      expect(first.stage).toBeGreaterThan(width / 2);
      expect(first).toMatchObject({ beside: true, under: 0 });
      expect(first.art).toBeGreaterThan(80);
      await expect(page.locator("#place-log-section")).toBeHidden();
      await number.fill("2");
      await number.press("Enter");
      await expect(page.locator(".shown .fighter")).toHaveCount(2);
      const second = await seen();
      expect([second.art, second.start]).toEqual([first.art, first.start]);
      await press("Stop"); // in reach without moving anything
    }
  });

  test("a Replay's people keep their size after the one large foe of the floor has fallen", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const member = (name: string, team: string, more = {}) => ({ name, hp: 5, max_hp: 10, hp_percent: 50, npc: false, icon: "job_6_f", team, ...more });
    const own = member("ゆうしゃ", "allies"), small = member("こもの", "enemies", { icon: "mon_002", npc: true }), boss = member("ボス", "enemies", { icon: "mon_002", npc: true, boss: true });
    const context = replayAt(1, 2);
    Object.assign(context.scene.data as ReplayData, { total: 2, scenes: [[own, small, small, boss], [own, small, small]].map((members) => ({ title: "平原 10階", members, comments: [] })), page: { mode: "offset", offset: 0, limit: 20, next: null } });
    await play(page, context);
    const { number } = player(page);
    const width = () => page.locator(".shown .fighter", { hasText: "ゆうしゃ" }).locator(".art").evaluate((art) => art.getBoundingClientRect().width);
    await expect(page.locator(".shown .fighter")).toHaveCount(4);
    await expect(page.locator(".shown .art.large")).toHaveCount(1);
    const before = await width();
    await number.fill("2");
    await number.press("Enter");
    await expect(page.locator(".shown .fighter")).toHaveCount(3);
    expect(await width()).toBe(before);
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
    await expect(details.locator("ul:visible").first()).toHaveClass("plain fighters");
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
    await press("Stop");
    await press("Start"); // which is forgotten once another scene is shown
    await expect(title).toHaveText("平原 2階");
    await page.clock.runFor(3000);
    await expect(title).toHaveText("平原 3階");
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
    await speakIn(page, "日本語");
    await expect(number).toHaveValue("5");
    await expect(title).toHaveText("平原 5階");
    answer();
    await expect(title).toHaveText("平原 22階");
  });

  test("leaving the Replay ends its playback", async ({ page }) => {
    const { number, press, calls } = await watch(page, replayAt(1, 20), [{ status: 200, json: { success: true, action: "scene_back", result: {}, context: town() } }]);
    await number.fill("20");
    await press("Start");
    await openName(page, "Go to");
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
