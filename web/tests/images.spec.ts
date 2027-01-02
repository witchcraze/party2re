// How people, foes and places look: docs/style.md.
import { expect, test, type Page } from "@playwright/test";
import manifest from "../../internal/assets/manifest.json" with { type: "json" };
import type { components } from "../src/api/schema.gen";
import { actionKey, commands, count, hero, inForm, logOut, offer, openName, play, questList, signedIn, stubApi, town, type Context, say } from "./support";

type Schemas = components["schemas"];
type Actor = Schemas["RunActorView"];

test.use({ locale: "en-US" });

const listKey = "GET /api/v1/asset-images";
const person = (name: string, looks: Partial<Schemas["PlaceMember"]> = {}): Schemas["PlaceMember"] => ({ kind: "character", name, color: "#ffffff", icon: "job_6_f", icon_url: "", aura_effect: 0, ...looks });
const actor = (id: string, looks: Partial<Actor> = {}): Actor => ({ id, name: id, icon: "job_6_f", icon_url: "", team_id: "", hp: 9, max_hp: 10, hp_percent: 90, npc: false, enemy: false, leader: false, ...looks });
const foe = (id: string, looks: Partial<Actor> = {}) => actor(id, { icon: "mon_002", npc: true, enemy: true, ...looks });

function battle(actors: Actor[], boxes: Schemas["RunBoxView"][] = [], bgimg = "bg_stage1"): Context {
  const none = { experience: 0, gold: 0, crystals: 0 };
  const at = "2026-12-16T00:00:00Z";
  const data: Schemas["ActivitySceneData"] = {
    activities: [{ kind: "adventure", id: "run-1", role: "actor", phase: "active", round: 1, revision: 0, actions: [] }],
    run: { run_id: "run-1", version: 1, round: 1, speed: 3, leader_id: "char-1", actors, boxes, operations: [], ready_at: at, idle_at: at, server_time: at, recipient: { pending: none, conditional: none, applied: none, inspected: 0 } },
  };
  return town({ scene: { location_id: "adventure", kind: "activity", title: "キノコの森", bgimg, data } });
}

test("a place shows its background and everyone's look, named once", async ({ page }) => {
  await page.route("https://i.imgur.com/**", (route) => route.abort());
  await play(page, town({ scene: { bgimg: "bg_park", members: [
    person("@町娘", { kind: "npc", icon: "chr_006" }),
    person("モデル", { icon_url: "https://i.imgur.com/AbCdE12.gif" }),
    person("ズル", { icon_url: "https://evil.example/a.gif" }),
    person("だれか", { icon: "" }),
  ] } }));
  await expect(page.locator("#stage > .backdrop")).toHaveAttribute("src", "/assets/images/bg_park?v=b1");
  const members = page.locator("#members .figure");
  await expect(members.nth(0).locator("img")).toHaveAttribute("src", "/assets/images/chr_006?v=c1");
  await expect(members.nth(2).locator("img")).toHaveAttribute("src", "/assets/images/job_6_f"); // not listed: asked for without a version
  await expect(members.nth(3).locator(".art")).toHaveCount(0);
  await expect(page.locator("#stage").getByRole("img")).toHaveCount(0); // the names say it all
  await expect(members.nth(0).getByRole("button", { name: "@町娘", exact: true })).toBeVisible();
  // An avatar that cannot be read leaves its space.
  const [own, other] = [(await members.nth(1).locator(".art").boundingBox())!, (await members.nth(2).locator(".art").boundingBox())!];
  expect([own.width, own.height]).toEqual([other.width, other.height]);
});

test("missing images and a missing list move nothing and hide no word", async ({ page, context }) => {
  const scene = battle([actor("char-1"), foe("foe")]);
  await play(page, scene);
  const whole = await page.locator("#stage").boundingBox();
  const bare = await context.newPage();
  await play(bare, scene, { [listKey]: { status: 500, json: {} }, "GET /api/v1/characters/char-1/context": { status: 200, json: scene } });
  await bare.route("**/assets/images/**", (route) => route.abort());
  const lost = bare.waitForEvent("requestfailed");
  await bare.locator("#play-reload").click();
  await lost;
  await expect(bare.locator("#foes")).toContainText("HP 9/10");
  expect(await bare.locator("#stage").boundingBox()).toEqual(whole);
});

test("sizes follow the list: a boss is large, the same foe among others is not", async ({ page }) => {
  await play(page, battle([actor("char-1"), foe("ふつう"), foe("ボス", { boss: true })]));
  const size = async (name: string) => {
    const box = (await page.locator(".fighter", { hasText: name }).locator(".art").boundingBox())!;
    return [box.width, box.height];
  };
  const { width, height } = page.viewportSize()!;
  const near = width >= 1280 ? 0.16 * height : 40; // as large as the height allows
  for (const [name, side] of [["ふつう", near], ["ボス", 2 * near]] as const) for (const length of await size(name)) expect(length).toBeCloseTo(side, 1);
});

test("a changed form and a fall change only the picture and its words", async ({ page }) => {
  await play(page, battle([actor("char-1"), foe("foe")]), {
    "GET /api/v1/characters/char-1/context": { status: 200, json: battle([actor("char-1", { icon: "chr_099", hp: 0, hp_percent: 0 }), foe("foe", { icon: "chr_006" })], [{ id: "b", name: "普通の宝箱A", icon: "mon_900", defeated: false }], "") },
  });
  await expect(page.locator("#members img")).toHaveAttribute("src", "/assets/images/job_6_f");
  await page.locator("#play-reload").click();
  await expect(page.locator("#members img")).toHaveAttribute("src", "/assets/images/chr_099");
  await expect(page.locator("#members .fallen")).toBeVisible();
  await expect(page.locator("#foes img").first()).toHaveAttribute("src", "/assets/images/chr_006?v=c1");
  await expect(page.locator("#foes img").last()).toHaveAttribute("src", "/assets/images/mon_900");
  await expect(page.locator("#stage > .backdrop")).toHaveCount(0);
});

for (const width of [360, 768, 1280]) {
  test(`a full battle fits ${width}px, ${width === 768 ? "four bosses abreast beside the commands" : "four bosses abreast"}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    const names = ["一", "二", "三", "四"];
    await play(page, battle([...names.map((n) => actor(`味方${n}`, { status: "sleep" })), ...names.map((n) => foe(`とてもながいボス${n}`, { boss: true, hp: 1234, max_hp: 9999, status: "paralysis" }))]));
    // Nobody reaches over the title or the button beside it, and everyone can be scrolled to.
    const top = async (selector: string) => (await page.locator(selector).first().boundingBox())!.y;
    expect(await top("#foes .plate")).toBeGreaterThanOrEqual(await top("#stage"));
    await page.locator("#play-reload").click({ trial: true });
    if (width === 1280) {
      const [foes, stage] = [(await page.locator("#foes .fighter").last().boundingBox())!, (await page.locator("#stage").boundingBox())!];
      expect(stage.x + stage.width - foes.x - foes.width).toBeLessThan(20); // the foes keep to the right, facing the party
    }
    const tops = await page.locator("#foes .fighter").evaluateAll((cells) => new Set(cells.map((cell) => cell.getBoundingClientRect().top)).size);
    expect(tops).toBe(1);
    const side = width === 1280 ? 160 : 80;
    for (const art of await page.locator("#foes .art").all()) expect((await art.boundingBox())!.width).toBe(side);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  });
}

for (const [width, height, near] of [[1024, 768, 61], [1280, 800, 80], [1920, 1080, 80]] as const) {
  test(`a party of four and large foes stand near and whole at ${width}x${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    const four = ["一", "二", "三", "四"];
    const long = { hp: 1234, max_hp: 9999, status: "paralysis" };
    await play(page, { ...battle([...four.map((n) => actor(`味方${n}`, long)), ...four.map((n) => foe(`とてもながいボス${n}`, { boss: true, ...long }))]), available_actions: [say] });
    const widths = (side: string) => page.locator(`${side} .art`).evaluateAll((all) => [...new Set(all.map((art) => Math.round(art.getBoundingClientRect().width)))]);
    expect(await widths("#members")).toEqual([near]);
    expect(await widths("#foes")).toEqual([Math.round(2 * (near === 61 ? 61.44 : near))]);
    // Nothing of the battle is scrolled away, and the box stays in sight below the newest line.
    expect(await page.locator(".place").evaluate((place) => place.scrollHeight - place.clientHeight)).toBeLessThanOrEqual(0);
    await expect(page.locator("#say-text")).toBeInViewport({ ratio: 1 });
    expect((await page.locator(".talk").boundingBox())!.height).toBeGreaterThan(120);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  });
}

/** So many against so many, the foes all bosses or none. */
const sides = (party: number, foes: number, boss = false, round = 1): Context => {
  const long = { hp: 1234, max_hp: 9999, status: "paralysis" };
  const context = battle([...Array.from({ length: party }, (_, i) => actor(i ? `味方${i}` : "char-1", long)), ...Array.from({ length: foes }, (_, i) => foe(`とてもながい敵${i}`, { boss, ...long }))]);
  (context.scene.data as Schemas["ActivitySceneData"]).run!.round = round;
  context.available_actions = [say];
  return context;
};
// Found and measured in one step, as a redraw in between would leave a picture without any width.
const widthOf = (page: Page, side: string) => page.evaluate((art) => document.querySelector(art)!.getBoundingClientRect().width, `${side} .art`);
/** Who reaches into another one, out of the place or under its title. */
const collisions = (page: Page) => page.evaluate(() => {
  const box = (selector: string) => document.querySelector(selector)!.getBoundingClientRect();
  const view = box(".view");
  const parts = [...document.querySelectorAll(".view .plate, .view .art, .view .figure > .who, #scene-title, #play-reload")].map((node) => ({ node, rect: node.getBoundingClientRect() }));
  const out = parts.filter(({ rect }) => rect.left < view.left - 0.5 || rect.right > view.right + 0.5 || rect.top < view.top || rect.bottom > view.bottom + 0.5);
  const over = parts.flatMap((a, i) => parts.slice(i + 1).filter((b) => !a.node.contains(b.node) && a.rect.left < b.rect.right - 0.5 && b.rect.left < a.rect.right - 0.5 && a.rect.top < b.rect.bottom - 0.5 && b.rect.top < a.rect.bottom - 0.5).map((b) => `${a.node.textContent} / ${b.node.textContent}`));
  return [...out.map(({ node }) => `out: ${node.textContent}`), ...over];
});

// Party, foes, whether those are bosses, and how large a person is then.
const near: [width: number, height: number, sizes: [number, number, boolean, number][]][] = [
  [1024, 768, [[1, 1, false, 138.2], [1, 3, false, 107.5], [4, 4, false, 61.4], [1, 1, true, 128], [3, 3, true, 92.2]]],
  [1280, 800, [[1, 1, false, 160], [1, 2, false, 160], [1, 3, false, 144], [4, 4, false, 112], [1, 1, true, 160], [3, 3, true, 128]]],
  [1366, 650, [[1, 1, false, 130], [1, 3, false, 117], [4, 4, false, 91], [1, 1, true, 101], [1, 2, true, 101], [3, 3, true, 101]]], // a boss down to its feet
  [1920, 1080, [[1, 1, false, 160], [1, 3, false, 144], [4, 4, false, 136], [1, 1, true, 160], [3, 3, true, 136]]],
  [800, 800, [[1, 1, false, 96], [1, 2, false, 88], [1, 3, false, 64], [1, 1, true, 72], [1, 2, true, 56]]], // beside the commands
  [1000, 800, [[1, 1, false, 96], [1, 1, true, 72]]],
  [360, 800, [[1, 1, false, 96], [1, 2, false, 64], [2, 3, false, 48], [1, 1, true, 72], [1, 2, true, 40]]],
];
for (const [width, height, sizes] of near) {
  test(`the fewer fight, the larger and still whole they stand at ${width}x${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    const [first, ...rest] = sizes.map(([party, foes, boss], i) => sides(party, foes, boss, i + 1));
    await play(page, first!, { "GET /api/v1/characters/char-1/context": rest.map((json) => ({ status: 200, json })) });
    for (const [i, [party, foes, boss, person]] of sizes.entries()) {
      if (i) await page.locator("#play-reload").click();
      await expect(page.locator("#foes .fighter")).toHaveCount(foes);
      await expect(page.locator("#members .fighter")).toHaveCount(party);
      await expect(page.locator("#play-reload")).toBeEnabled(); // as many may have fought before
      expect(await widthOf(page, "#members")).toBeCloseTo(person, 0);
      expect(await widthOf(page, "#foes")).toBeCloseTo(boss ? 2 * person : person, 0);
      expect(await collisions(page)).toEqual([]);
      // The frame of whoever is pointed at holds the whole picture, which stays square.
      const loose = await page.locator(".view .fighter > .art").evaluateAll((all) => all.map((art) => [art, art.parentElement!].map((node) => node.getBoundingClientRect())).filter(([art, cell]) => art!.width > cell!.width + 0.5 || Math.abs(art!.width - art!.height) > 0.5).length);
      expect(loose).toBe(0);
      expect(await page.locator(".place").evaluate((place) => place.scrollHeight - place.clientHeight)).toBeLessThanOrEqual(0);
      await expect(page.locator("#say-text")).toBeInViewport({ ratio: 1 });
      expect((await page.locator(".talk").boundingBox())!.height).toBeGreaterThan(100);
    }
  });
}

// The server drops a fallen foe from the battle, and a size that grew with every victory would make the screen jump.
test("whoever is left keeps their size when a foe falls, until the next battle", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const four = sides(1, 4);
  (four.scene.data as Schemas["ActivitySceneData"]).run!.actors[4]!.boss = true; // and the largest falls first
  const then = [sides(1, 3), sides(1, 0), sides(1, 1, false, 2)];
  await play(page, four, { "GET /api/v1/characters/char-1/context": then.map((json) => ({ status: 200, json })) });
  const sizes = [await widthOf(page, "#members")];
  for (const foes of [3, 0, 1]) {
    await page.locator("#play-reload").click();
    await expect(page.locator("#foes .fighter")).toHaveCount(foes);
    await expect(page.locator("#play-reload")).toBeEnabled();
    sizes.push(await widthOf(page, "#members"));
  }
  expect(sizes).toEqual([80, 80, 80, 160]);
});

test("a waiting room is no battle: whoever is left stands nearer again", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const room = (people: number): Context => {
    const context = sides(people, 0);
    const { run, ...data } = context.scene.data as Schemas["ActivitySceneData"];
    return { ...context, scene: { ...context.scene, location_id: "party", data: { ...data, party: { actors: run!.actors } as Schemas["MatchRoomView"] } } as Context["scene"] };
  };
  await play(page, room(4), { "GET /api/v1/characters/char-1/context": { status: 200, json: room(1) } });
  expect(await widthOf(page, "#members")).toBe(112);
  await page.locator("#play-reload").click();
  await expect(page.locator("#members .fighter")).toHaveCount(1);
  expect(await widthOf(page, "#members")).toBe(160);
});

test("an ally the game plays is as large in battle as the players", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await play(page, battle([actor("char-1"), actor("ally", { npc: true }), foe("foe")]));
  expect(await page.locator(".view .art").evaluateAll((all) => [...new Set(all.map((art) => art.getBoundingClientRect().width))])).toEqual([160]);
});

test("everything said over the picture has its own ground, the refresh button also while it waits", async ({ page }) => {
  const scene = battle([actor("char-1"), foe("foe")]);
  Object.assign((scene.scene.data as Schemas["ActivitySceneData"]).run!, { field: { id: "burn", turns: 3 }, pvp: { room_name: "しあい", target_wins: 2, wins: [{ team_id: "#FF3333", name: "レッド", wins: 1 }] } });
  await play(page, scene);
  const bare = (selector: string) => page.locator(selector).evaluateAll((all) => all.filter((node) => /^rgba\(.*, 0\)$|^transparent$/.test(getComputedStyle(node).backgroundColor)).map((node) => node.textContent));
  await expect(page.locator("#scene-standing > *")).toHaveCount(2);
  expect(await bare("#scene-title, #play-reload, #scene-standing > *")).toEqual([]);
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route("**/context", async (route) => { await held; await route.fulfill({ json: scene }); });
  await page.locator("#play-reload").click();
  await expect(page.locator("#play-reload")).toBeDisabled();
  expect(await bare("#play-reload")).toEqual([]);
  release();
  await expect(page.locator("#play-reload")).toBeEnabled();
});

test("a wider window of the same height never makes anyone smaller than on a phone", async ({ page }) => {
  const plaza = town({ scene: { bgimg: "bg_park", members: [person("@町娘", { kind: "npc", icon: "chr_006" }), person("あき"), person("なつ")] } });
  const scenes = [plaza, sides(1, 1, false, 1), sides(1, 2, false, 2), sides(1, 3, false, 3), sides(4, 4, false, 4)];
  await play(page, scenes[0]!, { "GET /api/v1/characters/char-1/context": scenes.slice(1).map((json) => ({ status: 200, json })) });
  for (const [i, scene] of scenes.entries()) {
    if (i) await page.locator("#play-reload").click();
    await expect(page.locator("#scene-title")).toHaveText(scene === plaza ? "Plaza" : scene.scene.title);
    await expect(page.locator("#play-reload")).toBeEnabled();
    await expect(page.locator("#foes .fighter")).toHaveCount([0, 1, 2, 3, 4][i]!);
    const sizes: number[] = [];
    for (const width of [360, 700, 768, 800, 1023, 1024, 1280, 1400]) {
      await page.setViewportSize({ width, height: 800 });
      sizes.push(await widthOf(page, "#members"));
      expect(await collisions(page), `${width} wide`).toEqual([]);
      if (i === 2) expect(new Set(await page.locator("#foes .art").evaluateAll((all) => all.map((art) => art.getBoundingClientRect().bottom))).size, `${width} wide`).toBe(1); // abreast
    }
    expect(Math.min(...sizes)).toBe(sizes[0]);
  }
});

test("a wide place shows what stands in it, not its ground alone", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await play(page, town({ scene: { bgimg: "bg_park", members: [person("あき")] } }));
  // Of a picture of 16:9, how far down the cut begins and ends.
  const [top, bottom] = await page.locator(".view .backdrop").evaluate((image) => {
    const { width, height } = image.getBoundingClientRect(), whole = (width * 9) / 16, [, down] = getComputedStyle(image).objectPosition.split(" ").map(parseFloat);
    const cut = ((whole - height) * down!) / 100;
    return [cut / whole, (cut + height) / whole];
  });
  expect(top).toBeLessThan(0.42);
  expect(bottom).toBeGreaterThan(0.75); // and the feet stay on the ground, which takes the lower two fifths
});

for (const [width, height] of [[360, 800], [1280, 800]] as const) {
  test(`a place's people gather in the middle, all of one size, under a title on the picture, ${width} wide`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await play(page, town({ scene: { bgimg: "bg_park", members: [person("@町娘", { kind: "npc", icon: "chr_006" }), person("あき"), person("なつ")] } }));
    const [own, guest] = await page.locator("#members .art").evaluateAll((all) => all.map((art) => art.getBoundingClientRect().width));
    expect(own).toBe(guest);
    expect(guest).toBeGreaterThan(width < 1024 ? 40 : 80);
    const { left, right } = await page.locator("#members").evaluate((list) => {
      const [view, first, last] = [list.closest(".view")!, list.firstElementChild!, list.lastElementChild!].map((node) => node.getBoundingClientRect());
      return { left: first!.left - view!.left, right: view!.right - last!.right };
    });
    expect(Math.abs(left - right)).toBeLessThan(2);
    expect(await collisions(page)).toEqual([]);
    const [play_, place, picture] = [(await page.locator("#playing").boundingBox())!, (await page.locator(".place").boundingBox())!, (await page.locator(".view .backdrop").boundingBox())!];
    expect(Math.abs(picture.y - place.y)).toBeLessThan(1); // no line of its own for the title
    expect(play_.width - picture.width).toBeLessThanOrEqual(2); // its borders
  });
}

test("five foes on a side keep the usual size and width, though they are large", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const bosses = (n: number) => battle([actor("char-1"), ...Array.from({ length: n }, (_, i) => foe(`ボス${i}`, { boss: true }))]);
  await play(page, bosses(4), { "GET /api/v1/characters/char-1/context": { status: 200, json: bosses(5) } });
  const widths = () => page.locator("#foes .fighter").first().evaluate((cell) => [cell, cell.querySelector(".art")!].map((node) => node.getBoundingClientRect().width));
  expect(await widths()).toEqual([160, 160]);
  await page.locator("#play-reload").click();
  await expect(page.locator("#foes .fighter")).toHaveCount(5);
  expect(await widths()).toEqual([136, 96]);
});

test("a crowd keeps its size, so that everyone stays in sight", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  const crowd = (n: number) => town({ scene: { bgimg: "bg_park", members: Array.from({ length: n }, (_, i) => person(`客${i}`)) } });
  await play(page, crowd(8), { "GET /api/v1/characters/char-1/context": { status: 200, json: crowd(9) } });
  const width = async () => (await page.locator("#members .art").first().boundingBox())!.width;
  expect(await width()).toBe(112);
  await page.locator("#play-reload").click();
  await expect(page.locator("#members .art")).toHaveCount(9);
  expect(await width()).toBe(48);
});

test("words stay readable on any background, and whoever is aimed at is framed without hiding it", async ({ page }) => {
  const teams = ["#FF3333", "#6666FF", "#CC66FF", "#CCCCCC"]; // internal/pvp's darkest among them
  await play(page, battle([...teams.map((team_id, i) => actor(`味方${i}`, { team_id, status: "sleep" })), foe("敵", { hp: 0, hp_percent: 0 })], [], "bg_park"));
  // The least contrast of any words with the opaque ground they stand on; words on the picture itself count as none.
  const least = () => page.locator("#stage").evaluate((stage) => {
    const channels = (shade: string) => shade.match(/[\d.]+/g)!.map(Number);
    const light = (shade: string) => channels(shade).slice(0, 3).map((c) => (c / 255 <= 0.04045 ? c / 255 / 12.92 : ((c / 255 + 0.055) / 1.055) ** 2.4)).reduce((sum, c, i) => sum + c * [0.2126, 0.7152, 0.0722][i]!, 0);
    const words = document.createTreeWalker(stage, NodeFilter.SHOW_TEXT);
    let worst = 21;
    while (words.nextNode()) {
      if (!words.currentNode.textContent!.trim()) continue;
      const own = words.currentNode.parentElement!;
      let ground: HTMLElement | null = own;
      while (ground && ground !== stage && (channels(getComputedStyle(ground).backgroundColor)[3] ?? 1) < 1) ground = ground.parentElement;
      if (!ground || ground === stage) return 0;
      const [a, b] = [light(getComputedStyle(own).color), light(getComputedStyle(ground).backgroundColor)].sort((x, y) => y - x) as [number, number];
      worst = Math.min(worst, (a + 0.05) / (b + 0.05));
    }
    return worst;
  });
  expect(await least()).toBeGreaterThanOrEqual(4.5);
  const cell = page.locator("#foes .who");
  await cell.evaluate((node) => node.setAttribute("aria-pressed", "true"));
  expect(await cell.evaluate((node) => [getComputedStyle(node).backgroundColor, getComputedStyle(node, "::after").borderTopWidth])).toEqual(["rgba(0, 0, 0, 0)", "3px"]);
});

test("a name stays readable while it is pressed, and a touch leaves no frame behind", async ({ page }) => {
  await play(page, town({ scene: { bgimg: "bg_park", members: [person("素", { color: "" }), person("絵なし", { color: "", icon: "" })] } }));
  const touch = await page.evaluate(() => !matchMedia("(hover: hover)").matches);
  for (const cell of await page.locator("#members .who").all()) {
    const frame = () => cell.evaluate((node) => (node.querySelector(".art") ? getComputedStyle(node, "::after").borderTopWidth : "none"));
    const pictured = (await cell.locator(".art").count()) > 0;
    await cell.hover();
    expect(await frame()).toBe(!pictured ? "none" : touch ? "0px" : "1px");
    await page.mouse.down();
    expect(await frame()).toBe(pictured ? "1px" : "none"); // a touch is answered while it lasts
    const [ink, ground] = await cell.locator("bdi").evaluate((name) => [getComputedStyle(name).color, getComputedStyle(name).backgroundColor]);
    expect(ink).not.toBe(ground);
    await page.mouse.up();
  }
});

test("the top page opens on the square, where the one being registered already stands", async ({ page }) => {
  const front = page.locator("#front");
  const cast = () => front.locator(".art > img").evaluateAll((all) => all.map((image) => image.getAttribute("src")!.split("/").pop()));
  await stubApi(page, { ...signedIn, "POST /players": { status: 201, json: hero } });
  await page.goto("/");
  await expect(front.locator(".backdrop")).toHaveAttribute("src", "/assets/images/bg_park?v=b1");
  expect(await cast()).toHaveLength(4);
  await page.getByRole("button", { name: "Register" }).click();
  expect(await cast()).toEqual(["job_1_m"]);
  await page.locator("#register-job").selectOption("job-06");
  await page.locator("#register-form input[value=f]").check();
  expect(await cast()).toEqual(["job_6_f"]);
  await page.locator("#register-username").fill("ゆうしゃ");
  await page.locator("#register-password").fill("correct horse battery");
  await page.locator("#register-form button[type=submit]").click();
  await expect(page.locator("#registered")).toBeVisible();
  expect(await cast()).toEqual(["job_6_f"]);
  await page.locator("#play").click();
  await expect(page.locator("#playing")).toBeVisible();
  await expect(front).toBeHidden();
});

for (const [width, height] of [[360, 640], [768, 1024], [1366, 650]] as const) {
  test(`who is being registered is in sight while the job and the gender are chosen, ${width}×${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await stubApi(page, signedIn);
    await page.goto("/");
    await page.getByRole("button", { name: "Register" }).click();
    const look = page.locator("#front .art");
    for (const field of [page.locator("#register-job"), page.locator("#register-form input[value=f]")]) {
      await field.scrollIntoViewIfNeeded();
      await expect(look).toBeInViewport({ ratio: 1 });
      await expect(field).toBeInViewport({ ratio: 1 });
    }
    // Going back up by keyboard, no field hides behind the picture.
    await page.locator("#register-form [type=submit]").focus();
    for (let i = 0; i < 5; i++) {
      await page.keyboard.press("Shift+Tab");
      const covered = await page.evaluate(() => {
        const field = document.activeElement!.getBoundingClientRect();
        const top = document.elementFromPoint(field.left + field.width / 2, Math.max(field.top, 0) + 2);
        return Boolean(top?.closest("#front"));
      });
      expect(covered).toBe(false);
    }
    await expect(page.locator("#register-username")).toBeFocused();
  });
}

for (const [width, height, was] of [[1366, 650, 78], [1280, 800, 96], [1024, 768, 61], [768, 1024, 60]] as const) {
  test(`four fill the top page's picture, and the one being registered comes nearer, ${width}×${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await stubApi(page, signedIn);
    await page.goto("/");
    const seen = () => page.locator("#front").evaluate((front) => {
      const frame = front.getBoundingClientRect(), all = [...front.querySelectorAll(".art")].map((art) => art.getBoundingClientRect());
      return { size: all[0]!.width, count: all.length, rows: new Set(all.map(({ bottom }) => bottom)).size, out: all.filter((art) => art.left < frame.left || art.right > frame.right || art.top < frame.top || art.bottom > frame.bottom).length, height: frame.height };
    });
    const four = await seen();
    expect(four).toMatchObject({ count: 4, rows: 1, out: 0 });
    expect(four.size).toBeGreaterThan(was);
    await page.getByRole("button", { name: "Register" }).click();
    const one = await seen();
    expect(one).toMatchObject({ count: 1, out: 0, height: four.height });
    expect(one.size).toBeGreaterThan(four.size);
  });
}

test("above an open keyboard the picture leaves the room to the form", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 400 });
  await stubApi(page, signedIn);
  await page.goto("/");
  await page.getByRole("button", { name: "Register" }).click();
  await page.locator("#register-job").scrollIntoViewIfNeeded();
  await expect(page.locator("#front")).not.toBeInViewport();
});

test("the top page keeps its layout without the images' list", async ({ page, context }) => {
  await stubApi(page, signedIn);
  await page.goto("/");
  await expect(page.locator("#front .backdrop")).toHaveCount(1);
  const whole = await page.locator("#front").boundingBox();
  const bare = await context.newPage();
  await stubApi(bare, { ...signedIn, [listKey]: { status: 500, json: {} } });
  await bare.goto("/");
  await expect(bare.locator("#online-count")).not.toBeEmpty();
  await expect(bare.locator("#front img")).toHaveCount(0);
  expect(await bare.locator("#front").boundingBox()).toEqual(whole);
});

test("the list is read once a visit, and again only after it failed", async ({ page }) => {
  const scene = town({ scene: { bgimg: "bg_park" } });
  const calls = await play(page, scene, { [listKey]: [{ status: 500, json: {} }, { status: 200, json: { images: { bg_park: { version: "z9", display: "background" } } } }] });
  await expect(page.locator("#stage > .backdrop")).toHaveAttribute("src", "/assets/images/bg_park?v=z9");
  await page.locator("#play-reload").click();
  await expect(page.locator("#play-reload")).toBeEnabled();
  expect(count(calls, listKey)).toBe(2);
});

test("an aura and a curse lie on the picture's own space, one at a time", async ({ page }) => {
  await play(page, battle([actor("素"), actor("炎", { aura_effect: 1 }), actor("呪三", { aura_effect: 1, curse: 3 }), actor("呪二", { curse: 2 }), actor("呪一", { curse: 1 })]));
  const cell = (name: string) => page.locator(".fighter", { hasText: name });
  // From the rear one to the front one as they are painted, whatever their order in the page.
  const layers = (name: string) => cell(name).locator(".art").evaluate((frame) => {
    frame.scrollIntoView({ block: "center" });
    const { x, y, width, height } = frame.getBoundingClientRect();
    return document.elementsFromPoint(x + width / 2, y + height / 2).filter((node) => frame.contains(node) && node !== frame).map((image) => image.getAttribute("src")!.split("/").pop()).reverse();
  });
  expect(await layers("素")).toEqual(["job_6_f"]);
  expect(await layers("炎")).toEqual(["effect_01", "job_6_f"]);
  expect(await layers("呪三")).toEqual(["effect_902", "job_6_f", "effect_901"]);
  expect(await layers("呪二")).toEqual(["effect_902", "job_6_f"]);
  expect(await layers("呪一")).toEqual(["job_6_f", "effect_901"]);
  await expect(cell("呪二")).toContainText("Cursed (2 left)");
  const size = async (name: string) => {
    const { width, height } = (await cell(name).boundingBox())!;
    return [Math.round(width), Math.round(height)];
  };
  expect(await size("炎")).toEqual(await size("素")); // the larger aura moves nothing
  const [own, aura] = [(await cell("炎").locator(".art").boundingBox())!, (await cell("炎").locator(".aura").boundingBox())!];
  expect(aura.width).toBeGreaterThan(own.width);
  expect(aura.x + aura.width / 2).toBeCloseTo(own.x + own.width / 2, 0);
  expect(aura.y + aura.height).toBeCloseTo(own.y + own.height, 0);
});

test("rooms carry marks before the words that say the same, and every image named here is one a pack can draw", async ({ page }) => {
  const asked = new Set<string>();
  page.on("request", (request) => {
    const [, id] = /\/assets\/images\/([^?]+)/.exec(request.url()) ?? [];
    if (id) asked.add(id);
  });
  const room = { round: 0, max_members: 4, has_password: false, allow_spectators: true, member_names: ["あるじ"], leader_name: "あるじ", current_members: 1, created_at: "2026-12-16T00:00:00Z", status: "recruiting" };
  const party = { ...room, id: "p", leader_character_id: "c", stage_id: "d", stage_name: "地下迷宮", kind: "dungeon" as const, speed: 18, mode: "hard", join_params: { party_id: "p" }, name: "ふかく" };
  const run = { ...room, room_id: "r", kind: "challenge" as const, stage_id: "0", stage_name: "最弱逆襲", speed: 25, name: "しれん", spectate_params: { room_id: "r" } };
  const id = { type: "string" };
  await play(page, town({
    scene: { location_id: "quest", kind: "facility", title: "q", data: { ...questList, parties: [party], runs: [run] } },
    available_actions: [offer("party_join", "さんか", { party_id: id }, ["party_id"]), offer("run_spectate", "けんがく", { room_id: id }, ["room_id"])],
  }));
  const row = (name: string) => page.locator("#actions").getByRole("button", { name });
  const signs = (name: string) => row(name).locator("img").evaluateAll((all) => all.map((image) => image.getAttribute("src")!.split("/").pop()));
  await openName(page, "Join");
  await expect(row("ふかく")).toHaveAccessibleName("Waiting ふかく Relaxed Hard Dungeon 地下迷宮 [1/4] あるじ");
  expect(await signs("ふかく")).toEqual(["state_waiting", "state_speed_mattari", "state_mode_hard", "state_dungeon"]);
  expect((await row("ふかく").locator(".art").first().boundingBox())!.width).toBe(16);
  await openName(page, "Watch");
  expect(await signs("しれん")).toEqual(["state_playing", "state_speed_jikkuri", "state_challenge"]);
  await expect.poll(() => asked.size).toBeGreaterThan(5);
  expect([...asked].filter((image) => !(image in manifest.images))).toEqual([]);
});

test("the top page is drawn by the pack of the hour on the player's clock", async ({ page }) => {
  const hours = [{ from: 4, pack: "dewdrop" }, { from: 9, pack: "sunflower" }, { from: 19, pack: "moonflower" }];
  const images = { bg_park: { version: "b1", display: "background" } };
  await stubApi(page, { ...signedIn, [listKey]: { status: 200, json: { images, hours } } });
  const sources = () => page.locator("#front img").evaluateAll((all) => [...new Set(all.map((image) => image.getAttribute("src")!.split("?")[1]))]);
  // Before the first hour, the last pack of the day before still stands.
  for (const [clock, pack] of [["03:59", "moonflower"], ["04:00", "dewdrop"], ["08:59", "dewdrop"], ["09:00", "sunflower"], ["19:00", "moonflower"], ["00:00", "moonflower"]]) {
    await page.clock.setFixedTime(new Date(`2026-12-16T${clock}:00`));
    await page.goto("/");
    await expect(page.locator("#front .art")).toHaveCount(4);
    expect(await sources(), clock).toEqual([`pack=${pack}`]);
  }
  // A page left open follows at its next drawing.
  await page.clock.setFixedTime(new Date("2026-12-16T09:00:00"));
  await page.evaluate(() => void (location.hash = "#jobs"));
  await expect(page.locator("#page")).toBeVisible();
  await page.goBack();
  await expect.poll(sources).toEqual(["pack=sunflower"]);
});

test("the top page shows its pictures on a later visit when the list failed at first", async ({ page }) => {
  const calls = await stubApi(page, { ...signedIn, [listKey]: [{ status: 503, json: {} }, { status: 200, json: { images: { bg_park: { version: "z9", display: "background" } } } }] });
  await page.goto("/");
  await expect(page.locator("#online-count")).not.toBeEmpty();
  await expect(page.locator("#front img")).toHaveCount(0);
  await page.evaluate(() => void (location.hash = "#jobs"));
  await expect(page.locator("#page")).toBeVisible();
  await page.goBack();
  await expect(page.locator("#front .backdrop")).toHaveAttribute("src", "/assets/images/bg_park?v=z9");
  expect(count(calls, listKey)).toBe(2);
});

const names = ["朝のしずく", "昼のひまわり", "夕暮れのランタン", "月夜のよるがお", ...Array.from({ length: 10 }, (_, i) => `とても長い名前のけしきその${i + 1}番目`)];
const themes = [{ id: "@default", name: "おまかせ" }, { id: "@hours", name: "時間帯にあわせる" }, ...names.map((name, i) => ({ id: `p${i}`, name }))];
/** One's own home with the themes on offer, while one of them is worn. */
function atHome(theme?: string): Context {
  const choose = { ...offer("home_theme", "けしき", { theme: { type: "string" } }, ["theme"]), verb: "けしき", category: "home" };
  return town({ theme, scene: { location_id: "home", kind: "facility", title: "ゆうしゃの家", bgimg: "bg_park", members: [person("だれか")], data: { themes } }, available_actions: [choose, offer("place_say", "発言する", { text: { type: "string", minLength: 1 } }, ["text"])] });
}
const done = (theme: string) => ({ status: 200, json: { success: true, action: "home_theme", result: themes.find(({ id }) => id === theme)!, context: atHome(theme === "@default" ? undefined : theme) } });
const packs = (page: Page, where: string) => page.locator(`${where} img`).evaluateAll((all) => [...new Set(all.map((image) => new URL((image as HTMLImageElement).src).searchParams.get("pack")))]);

test("a theme is chosen by its looks at one press, and then draws the whole screen", async ({ page }) => {
  const calls = await play(page, atHome(), { [actionKey]: [done("p2"), done("@default")] });
  await openName(page, "Change theme");
  const choice = (name: string) => inForm(page, name);
  await expect(page.locator("#actions .theme")).toHaveCount(themes.length);
  await expect(choice("おまかせ")).toHaveAttribute("aria-pressed", "true");
  expect(await packs(page, "#stage")).toEqual([null]);
  expect(await packs(page, "#actions .theme:nth-of-type(5)")).toEqual(["p2"]); // each shows its own pictures
  await choice("夕暮れのランタン").click();
  await expect(choice("夕暮れのランタン")).toHaveAttribute("aria-pressed", "true");
  await expect(choice("おまかせ")).toHaveAttribute("aria-pressed", "false");
  expect(commands(calls)).toEqual([{ action: "home_theme", params: { theme: "p2" } }]);
  expect(await packs(page, "#stage")).toEqual(["p2"]);
  await expect(page.locator("#play-result")).toHaveText("Your screen now shows “夕暮れのランタン”.");
  await choice("おまかせ").click();
  await expect.poll(() => packs(page, "#stage")).toEqual([null]);
});

test("more than ten themes stay in reach, and typing narrows them by a part of the name", async ({ page }) => {
  const calls = await play(page, atHome("p13"), { [actionKey]: done("p3") });
  await openName(page, "Change theme");
  const last = page.locator("#actions .theme").last();
  await last.scrollIntoViewIfNeeded();
  await expect(last).toBeInViewport();
  await expect(last).toHaveAttribute("aria-pressed", "true");
  for (const kept of ["#say-text", "#stage"]) await expect(page.locator(kept)).toBeInViewport(); // only the list scrolls
  for (const box of await page.locator("#actions .theme").evaluateAll((all) => all.map((node) => [node.scrollWidth - node.clientWidth, node.clientHeight, node.clientWidth]))) {
    expect(box[0], "a name is cut").toBeLessThanOrEqual(0);
    expect(Math.min(box[1]!, box[2]!)).toBeGreaterThanOrEqual(44);
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
  await page.locator("#say-text").fill("＠けしき>よるがお");
  await expect(page.locator("#candidates button")).toHaveText(["月夜のよるがお"]);
  await page.locator("#candidates button").click();
  await expect.poll(() => commands(calls)).toEqual([{ action: "home_theme", params: { theme: "p3" } }]);
});

test("the theme keeps its pictures by version, loads none twice and ends with the visit", async ({ page }) => {
  const asked: string[] = [];
  page.on("request", (request) => void (request.url().includes("/assets/images/bg_park") && asked.push(new URL(request.url()).search)));
  await play(page, atHome("lantern"), { "GET /api/v1/characters/char-1/context": { status: 200, json: atHome("lantern") } });
  await expect.poll(() => packs(page, "#stage")).toEqual(["lantern"]);
  const first = asked.filter((search) => search.includes("lantern")).length;
  await page.locator("#play-reload").click();
  await expect(page.locator("#play-reload")).toBeEnabled();
  expect(asked.filter((search) => search.includes("lantern"))).toHaveLength(first);
  await logOut(page);
  await expect(page.getByRole("button", { name: "@Log in" })).toBeVisible();
  expect(await packs(page, "#front")).toEqual([null]);
});

test("the mark follows a theme changed elsewhere, even to one that looks the same now", async ({ page }) => {
  const list = { status: 200, json: { images: { bg_park: { version: "b1", display: "background" } }, hours: [{ from: 0, pack: "p2" }] } };
  await play(page, atHome("p2"), { [listKey]: list, "GET /api/v1/characters/char-1/context": { status: 200, json: atHome("@hours") } });
  await openName(page, "Change theme");
  await expect(inForm(page, "夕暮れのランタン")).toHaveAttribute("aria-pressed", "true");
  await page.locator("#play-reload").click();
  await expect(inForm(page, "時間帯にあわせる")).toHaveAttribute("aria-pressed", "true");
  await expect(inForm(page, "夕暮れのランタン")).toHaveAttribute("aria-pressed", "false");
});
