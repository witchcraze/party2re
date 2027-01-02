// Presentation every page shares (docs/style.md): nothing widens the page, targets are pressable, focus and text are visible.
import { expect, test, type Page } from "@playwright/test";
import { offer, play, presence, stubApi, town, type Context, openName } from "./support";

const goods = Array.from({ length: 7 }, (_, i) => ({ item_definition_id: `weapon-${i}`, name: `長い名前の品物${i}`, retail_price: 100 * i, power: i, weight: i }));
const people = ["あ", ...Array<string>(5).fill("W".repeat(8))].map((name, i) => ({ kind: "character" as const, name, color: "#ffffff", icon: "", icon_url: "", aura_effect: i }));
const product = { type: "string", "x-source": [{ list: "/scene/data/products", value: "item_definition_id", label: ["name"], price: { field: "retail_price", unit: "gold" } }] };

const shop: Context = town({
  scene: {
    location_id: "shop_weapon", kind: "facility", title: "武器屋", dialogue: "W".repeat(120), speaker: { name: "店主", icon: "" },
    data: { products: goods }, members: people,
    place_log: [{ occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "character", name: "W".repeat(8), color: "#ffffff", text: "W".repeat(500), private: true }],
  },
  available_actions: [
    offer("shop_purchase", "かう", { shop_type: { type: "string", const: "weapon" }, item_definition_id: product }, ["shop_type", "item_definition_id"]),
    offer("shop_batch_purchase", "まとめてかう", { shop_type: { type: "string", const: "weapon" }, items: { type: "array", items: { type: "object", properties: { item_definition_id: product, quantity: { type: "integer", minimum: 1, maximum: 49 } } } } }, ["shop_type", "items"]),
    offer("place_say", "発言する", { text: { type: "string", maxLength: 500, "x-source": "player" } }, ["text"]),
    offer("npc_talk", "はなす", {}, []),
  ],
});

const screens: Record<string, (page: Page) => Promise<unknown>> = {
  top: async (page) => {
    await stubApi(page, { "GET /api/v1/presence": presence(0) });
    await page.goto("/");
  },
  registration: async (page) => {
    await stubApi(page, { "GET /api/v1/presence": presence(0) });
    await page.goto("/");
    await page.getByRole("button", { name: "Register" }).click();
  },
  shop: async (page) => {
    await play(page, shop);
    await expect(page.locator("#actions button, #actions input")).toHaveCount(7 + 7 + 1); // products, their quantities and the submit button
  },
  "online players": async (page) => {
    const one = { id: "c", name: "あ", color: "#ffffff", guild_id: "", guild_name: "", icon: "", icon_url: "", aura_effect: 0, login_message: "" };
    await stubApi(page, { "GET /api/v1/presence": { status: 200, json: { observed_at: "2026-12-15T00:00:00Z", online_count: 1, login_limit: 999, characters: [one] } } });
    await page.goto("/");
    await expect(page.locator("#online-list a")).toHaveCount(1);
  },
  trajectory: async (page) => {
    await stubApi(page, { "GET /api/v1/presence": presence(0) });
    await page.route("**/characters/c/trajectory", (route) => route.fulfill({ json: { name: "あ", completion_rates: { weapon: 0, armor: 0, item: 0, alchemy: 0 }, memories: [] } }));
    await page.goto("/#player/c");
    await expect(page.locator("#page-content a")).toHaveCount(4);
  },
  "image credits": async (page) => {
    await stubApi(page, { "GET /api/v1/presence": presence(0) });
    const unit = { id: "u", methods: ["ai"], tools: [], models: [], creator: "あ", date: "2026-12-18", license: "CC0-1.0", credits: [], sources: [], images: [] };
    const records = ["https://a.example", `https://example.org/${"record/".repeat(12)}`];
    await page.route("**/api/v1/asset-packs", (route) => route.fulfill({ json: { packs: [{ id: "a", name: "Lantern", version: "1.0", units: records.map((record) => ({ ...unit, record })) }] } }));
    await page.goto("/#images");
    await expect(page.locator("#page-content dd > a")).toHaveCount(2);
  },
  "player list": async (page) => {
    await stubApi(page, { "GET /api/v1/presence": presence(0) });
    await page.route("**/rankings/player-list?*", (route) => route.fulfill({ json: { ranking_type: "x", entries: [{ character_id: "c", character_name: "あ", color: "#ffffff", gender: "m", guild_name: "", job_name: "", old_job_name: "", weapon_name: "", armor_name: "", item_name: "", last_saved_at: "" }], total: 1, limit: 50, offset: 0, calculated_at: "2026-12-18T15:00:00Z", is_snapshot: true } }));
    await page.goto("/#players");
    await expect(page.locator("#page-content th")).toHaveCount(24);
    await expect(page.locator("#page-content td a")).toHaveCount(1);
  },
};

for (const [name, open] of Object.entries(screens)) {
  test(`${name} fits narrow screens and enlarged text`, async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await open(page);
    const overflow = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(await overflow()).toBe(0);
    await page.setViewportSize({ width: 640, height: 640 });
    await page.evaluate(() => void (document.documentElement.style.fontSize = "200%"));
    expect(await overflow()).toBe(0);
  });

  test(`${name} has pressable controls that show focus`, async ({ page }) => {
    await open(page);
    const problems = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>("button:not(.log .who), input, select, nav a, :is(th, td) a, .crowd a, #page-content :is(p, dd) > a")].filter((node) => node.checkVisibility()).flatMap((node) => {
        // A check or a choice is pressed through its whole label.
        const { width, height } = (node.matches("[type=checkbox], [type=radio]") ? node.closest("label")! : node).getBoundingClientRect();
        node.focus({ focusVisible: true } as FocusOptions);
        const outline = getComputedStyle(node).outlineStyle;
        const label = `${node.tagName} ${node.id || node.textContent}`;
        return [...(width < 44 || height < 44 ? [`${label}: ${width}×${height}`] : []), ...(outline === "none" && !node.matches(":disabled") ? [`${label}: no focus ring`] : [])];
      }),
    );
    expect(problems).toEqual([]);
  });
}

for (const [name, entries] of [["with rows", 1], ["without rows", 0]] as const) {
  test(`a table moved sideways ${name} shades only its cut rows, until its end`, async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 800 });
    await stubApi(page, { "GET /api/v1/presence": presence(0) });
    const row = { character_id: "c", character_name: "Aki", color: "#ffffff", gender: "m", guild_name: "", job_name: "", old_job_name: "", weapon_name: "", armor_name: "", item_name: "", last_saved_at: "" };
    await page.route("**/rankings/player-list?*", (route) => route.fulfill({ json: { ranking_type: "x", entries: Array(entries).fill(row), total: entries, limit: 50, offset: 0, calculated_at: "2026-12-18T15:00:00Z", is_snapshot: false } }));
    await page.goto("/#players");
    const table = page.locator(".wide");
    const shaded = () => table.evaluate((node) => [...node.querySelectorAll("tr")].map((line) => getComputedStyle(line, "::after")).map((shade) => shade.content !== "none" && shade.backgroundImage !== "none"));
    await expect.poll(shaded).toEqual([true, entries > 0]);
    expect(await table.evaluate((node) => getComputedStyle(node).backgroundImage)).toBe("none"); // nothing behind the title
    const leave = (hidden: number) => table.evaluate((node, px) => (node.scrollLeft = node.scrollWidth - node.clientWidth - px), hidden);
    await leave(0);
    await expect.poll(shaded).toEqual([false, false]);
    await leave(4);
    await expect.poll(shaded).toEqual([true, entries > 0]);
  });
}

for (const width of [320, 360, 768, 1024, 1280]) {
  test(`the top page holds together in each of its states, ${width} wide`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    const box = async (part: string) => (await page.locator(part).boundingBox())!;
    const whole = async () => expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBe(0);
    await screens.top!(page);
    const [front, login] = [await box("#front"), await box("#login-form")];
    if (width < 768) expect(login.y).toBeGreaterThan(front.y + front.height);
    else {
      expect(login.x).toBeGreaterThanOrEqual(front.x + front.width); // beside the picture, from its top
      expect(login.y).toBeLessThan(front.y + front.height);
    }
    await whole();
    // The keyboard goes as the eye does: the introduction first, then the form.
    await page.locator("#show-register").focus();
    await page.keyboard.press("Tab");
    await expect(page.locator("#login-username")).toBeFocused();
    await page.locator("#login-form [type=submit]").click(); // with nothing filled in, each field says so
    await expect(page.locator("#login-password-fault")).not.toBeEmpty();
    await whole();
    await page.locator("#show-register").click();
    if (width >= 768) expect((await box("#register-form")).x).toBeGreaterThanOrEqual(front.x + front.width);
    await whole();

    await page.unrouteAll();
    await stubApi(page, { "GET /api/v1/presence": presence(999) });
    await page.reload();
    await expect(page.locator("#login-restricted")).toBeVisible();
    await whole();
  });
}

test("a pressed button looks different from a hovered one", async ({ page }) => {
  await screens.top!(page);
  for (const button of [page.getByRole("button", { name: "Register" }), page.getByRole("button", { name: "@Log in" })]) {
    const look = () => button.evaluate((node) => getComputedStyle(node).backgroundColor);
    const rest = await look();
    await button.hover();
    const hovered = await look();
    await page.mouse.down();
    expect([rest, hovered]).not.toContain(await look());
    await page.mouse.move(0, 0); // released elsewhere, so nothing is submitted
    await page.mouse.up();
  }
});

// The box's own button, or the entry's, is the one thing a screen is for; what else can be sent stands behind it.
for (const [width, height] of [[360, 800], [1280, 800]] as const) {
  test(`only one button is the brightest, ${width} wide`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    const brightest = () => page.evaluate(() => {
      const probe = document.createElement("i");
      document.body.append(probe);
      const main = ["var(--main)", "var(--main-hover)"].map((colour) => {
        probe.style.backgroundColor = colour;
        return getComputedStyle(probe).backgroundColor;
      });
      probe.remove();
      return [...document.querySelectorAll("button")].filter((node) => node.checkVisibility() && main.includes(getComputedStyle(node).backgroundColor)).map((node) => node.textContent);
    });
    await screens.top!(page);
    expect(await brightest()).toEqual(["@Log in"]);
    await page.getByRole("button", { name: "Register" }).click();
    expect(await brightest()).toEqual(["@Register"]);

    const text = { type: "string" };
    const party = { ...offer("party_create", "パーティーをつくる", { name: text, password: text }, ["name"]), category: "adventure" as const };
    const quest = { ...offer("party_start", "冒険に出る", { name: text, password: text }, ["name"]), category: "adventure" as const };
    await play(page, town({ available_actions: [party, quest, offer("place_say", "発言する", { text: { ...text, "x-source": "player" } }, ["text"])] }));
    const send = page.locator("#say [type=submit]");
    for (const name of await page.locator("#names button").allTextContents()) {
      await openName(page, name);
      await page.locator("#say-text").fill("");
      expect(await brightest(), name).toEqual([await send.textContent()]);
      for (const button of await page.locator(".panel [type=submit]:visible").all()) {
        await button.hover();
        expect(await brightest(), `${name}, pointed at`).toEqual([await send.textContent()]);
      }
    }
  });
}

for (const width of [360, 1280]) {
  test(`a crowd's names and the refresh button stay apart, ${width} wide`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    await play(page, town({ scene: { members: Array.from({ length: 30 }, (_, i) => ({ kind: "character" as const, name: `なまえ${i}`, color: "", icon: "", icon_url: "", aura_effect: 0 })) } }));
    const refresh = (await page.locator("#play-reload").boundingBox())!;
    for (const name of await page.locator("#members .who").all()) {
      const { x, y, width: wide } = (await name.boundingBox())!;
      expect(y >= refresh.y + refresh.height || x + wide <= refresh.x, (await name.textContent())!).toBe(true);
    }
  });
}

test("a shop's whole table and its button stand beside the log on a small PC", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await play(page, { ...shop, scene: { ...shop.scene, dialogue: "", bgimg: "bg_park" } });
  await expect(page.locator("#actions [type=submit]")).toBeInViewport({ ratio: 1 });
});

test("commands keep their own height beside a taller one", async ({ page }) => {
  await play(page, shop);
  await openName(page, "More");
  expect((await page.getByRole("button", { name: "Talk" }).boundingBox())!.height).toBeLessThan(60);
});

test("goods row-header buttons keep button framing and wrap long names", async ({ page }) => {
  await play(page, shop);
  const style = await page.locator(".goods tbody th[scope='row'] > button").first().evaluate((node) => {
    const s = getComputedStyle(node);
    return { borderTopStyle: s.borderTopStyle, backgroundColor: s.backgroundColor, whiteSpace: s.whiteSpace };
  });
  expect(style.borderTopStyle).toBe("solid");
  expect(style.backgroundColor).not.toBe("rgba(0, 0, 0, 0)");
  expect(style.whiteSpace).not.toBe("nowrap");
});

test("text, borders and gauges contrast with every ground", async ({ page }) => {
  await screens.top!(page);
  const low = await page.evaluate(() => {
    const style = getComputedStyle(document.documentElement);
    const luminance = (name: string) => {
      const [r, g, b] = style.getPropertyValue(`--${name}`).match(/[0-9a-f]{2}/gi)!.map((hex) => {
        const c = parseInt(hex, 16) / 255;
        return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
    };
    const ratio = (a: string, b: string) => {
      const [high, dark] = [luminance(a), luminance(b)].sort((x, y) => y - x);
      return (high! + 0.05) / (dark! + 0.05);
    };
    const grounds = ["ground", "panel", "raised", "band", "field", "hover"];
    const pairs = [
      // A pressed button, one that is ready to send and one that cannot be undone.
      ...["line", "accent", "bad", "ink"].map((fill) => ["ground", fill, 4.5] as const),
      ...["ink-strong", "ink", "ink-soft", "accent", "link", "whisper", "bad", "recovery", "ailment", "boost", "reward"].flatMap((text) => grounds.map((ground) => [text, ground, 4.5] as const)),
      ...["main", "main-hover"].map((fill) => ["ink-strong", fill, 4.5] as const),
      ["wait", "band", 4.5] as const,
      ...grounds.map((ground) => ["line", ground, 3] as const),
      ...["hp", "mp", "wait"].map((fill) => [fill, "gauge", 3] as const),
    ];
    return pairs.filter(([a, b, least]) => ratio(a, b) < least).map(([a, b]) => `${a} on ${b}: ${ratio(a, b).toFixed(2)}`);
  });
  expect(low).toEqual([]);
});

// What tells the parts apart may not be colour alone, so these compare weight, size, lines and words.
const now = (n: number) => new Date(Date.now() - n * 1000).toISOString();
const spoken = (n: number, extra: object) => ({ occurred_at: now(n), speaker_kind: "character" as const, name: "まほこ", color: "#ffffff", text: `line ${n}`, private: false, ...extra });

test("the kinds of log lines differ without colour, and the newest stand out", async ({ page }) => {
  const kinds = [spoken(1, { speaker_kind: "npc", name: "@ガイド" }), spoken(2, { name: "ゆうしゃ" }), spoken(3, { private: true }), spoken(4, {})];
  const refresh = offer("presence_refresh", "更新");
  const first = town({ scene: { place_log: kinds }, available_actions: [refresh] });
  const next = town({ scene: { place_log: [spoken(0, { text: "newer" }), ...kinds] }, available_actions: [refresh] });
  await play(page, first, { "POST /api/v1/characters/char-1/actions": { status: 200, json: { success: true, action: "presence_refresh", result: {}, context: next } } });
  const lines = page.locator("#place-log li");
  const looks = await lines.evaluateAll((all) => all.map((node) => {
    const { borderInlineStartStyle, borderInlineStartWidth } = getComputedStyle(node);
    return `${borderInlineStartStyle} ${borderInlineStartWidth}`;
  }));
  expect(new Set(looks).size).toBe(4);
  await expect(page.locator("#place-log .fresh")).toHaveText([/line 1 /]);
  await page.locator("#play-reload").click();
  await expect(page.locator("#place-log .fresh")).toHaveText([/newer/]);
  const [text, time] = await lines.last().evaluate((node) => [node, node.querySelector("time")!].map((part) => parseFloat(getComputedStyle(part).fontSize)));
  expect(time).toBeLessThan(text!);
});

const told = [
  { kind: "plain" as const, text: "＠こうげき>@スライム " },
  { kind: "damage" as const, text: "@スライムに12のダメージ！" },
  { kind: "ailment" as const, text: "@スライムは毒にかかった！" },
  { kind: "recovery" as const, text: "まほこのＨＰが3戻った！" },
  { kind: "boost" as const, text: "まほこの攻撃力が4上がった！" },
  { kind: "reward" as const, text: "まほこは経験値5を得た。" },
];
const whole = told.map((part) => part.text).join("");

test("what a battle's line tells differs without colour, and speech worded alike does not", async ({ page }) => {
  const place_log = [spoken(1, { text: whole, parts: [] }), spoken(2, { text: whole, parts: told })];
  await play(page, town({ scene: { place_log } }));
  const [fought, said] = [page.locator("#place-log li").first(), page.locator("#place-log li").last()];
  const looks = await fought.locator("bdi span").evaluateAll((all) => all.map((node) => [getComputedStyle(node, "::before").content, getComputedStyle(node).color]));
  expect(looks).toHaveLength(5);
  for (const i of [0, 1]) expect(new Set(looks.map((look) => look[i])).size).toBe(5);
  for (const [sign] of looks) expect(sign).toMatch(/^"." \/ ""$/); // drawn, not read out
  await expect(said.locator("span")).toHaveCount(0);
  for (const line of [fought, said]) await expect(line).toContainText(`まほこ: ${whole}`);
});

test("a new battle line is added whole, so it is read out once", async ({ page }) => {
  const refresh = offer("presence_refresh", "更新");
  const before = [spoken(2, {})];
  const next = town({ scene: { place_log: [spoken(1, { text: whole, parts: told }), ...before] }, available_actions: [refresh] });
  await play(page, town({ scene: { place_log: before }, available_actions: [refresh] }), { "POST /api/v1/characters/char-1/actions": { status: 200, json: { success: true, action: "presence_refresh", result: {}, context: next } } });
  await page.locator("#place-log").evaluate((list) => {
    const added: string[] = [];
    Object.assign(window, { added });
    new MutationObserver((all) => all.forEach((one) => one.addedNodes.forEach((node) => added.push(node.nodeName)))).observe(list, { childList: true, subtree: true });
  });
  await page.locator("#play-reload").click();
  await expect(page.locator("#place-log li")).toHaveCount(2);
  expect(await page.evaluate(() => (window as unknown as { added: string[] }).added)).toEqual(["LI"]);
  await expect(page.locator("#log-view")).toHaveAttribute("aria-live", "polite");
  // One item whose words run on, without the marks.
  await expect(page.locator("#place-log")).toMatchAriaSnapshot(`- listitem: /${whole.replace(/[＠>@]/g, ".")}/`);
});

test("a place without words of its own keeps no empty line", async ({ page }) => {
  await play(page, town({ scene: { location_id: "bank", kind: "facility", title: "銀行", dialogue: "", data: {} } }));
  const taken = await page.locator("#scene-dialogue").evaluate((node) => { const s = getComputedStyle(node); return node.getBoundingClientRect().height + parseFloat(s.marginTop) + parseFloat(s.marginBottom); });
  expect(taken).toBe(0);
});

test("a log line of today shows its time, an older one its date too", async ({ page }) => {
  const old = "2026-01-02T03:04:05Z";
  await play(page, town({ scene: { place_log: [spoken(0, {}), spoken(0, { occurred_at: old })] } }));
  const times = page.locator("#place-log time");
  await expect(times.first()).toContainText("2026");
  await expect(times.last()).not.toContainText(String(new Date().getFullYear()));
});

test("the box's button stands out once a command is ready, and says what cannot be undone", async ({ page }) => {
  await play(page, town({ available_actions: [{ ...offer("guild_disband", "かいさん"), category: "social" }, { ...offer("chapel_pray", "いのる"), category: "facility" }, offer("place_say", "発言する", { text: { type: "string", "x-source": "player" } }, ["text"])] }));
  const send = page.locator("#say [type=submit]");
  const fill = () => send.evaluate((node) => getComputedStyle(node).backgroundColor);
  const idle = await fill();
  await page.locator("#say-text").fill("＠いのる");
  const ready = await fill();
  await expect(page.locator("#say-hint")).not.toContainText("cannot be undone");
  await page.locator("#say-text").fill("＠かいさん");
  await expect(page.locator("#say-hint")).toContainText("cannot be undone");
  expect(new Set([idle, ready, await fill()]).size).toBe(3);
  await page.locator("#say-text").fill("＠いのる なに");
  expect(await fill()).toBe(idle);
});

test("a form's button for what cannot be undone stays readable under the pointer", async ({ page, isMobile }) => {
  test.skip(isMobile, "a touch leaves no hover colour");
  await play(page, town({ available_actions: [{ ...offer("home_phrase_forget", "ことばをわすれさせる", { words: { type: "string" } }, ["words"]), category: "home" }] }));
  const forget = page.locator("#actions [type=submit]");
  await forget.hover();
  const hover = await page.evaluate(() => {
    const probe = Object.assign(document.createElement("i"), { className: "probe" });
    document.body.append(probe);
    probe.style.backgroundColor = getComputedStyle(document.documentElement).getPropertyValue("--hover");
    return getComputedStyle(probe).backgroundColor;
  });
  await expect(forget).toHaveCSS("background-color", hover); // the red text is checked against this ground
});
