// What someone of a place says stands in a bubble over them; the log stays the record.
import { expect, test, type Page } from "@playwright/test";
import { actionKey, offer, play, type Reply, town } from "./support";

const talk = offer("npc_talk", "はなす");
const refresh = offer("presence_refresh", "更新");
const person = (name: string, kind: "npc" | "character" = "character") => ({ kind, name, color: "", icon: "chr_006", icon_url: "", aura_effect: 0 });
const reply = (second: number, text: string, name = "@武器屋") => ({ occurred_at: `2026-12-16T00:00:0${second}Z`, speaker_kind: "npc" as const, name, color: "#ff69b4", text, private: false });
const shop = (scene: object = {}, guests = 0) => town({
  scene: { location_id: "shop_weapon", kind: "facility", title: "武器屋", bgimg: "bg_park", data: {}, members: [person("@武器屋", "npc"), ...Array.from({ length: guests }, (_, i) => person(`なまえ${i}`))], ...scene },
  available_actions: [talk, refresh],
});
const then = (...contexts: ReturnType<typeof town>[]): Reply[] => contexts.map((context) => ({ status: 200, json: { success: true, action: "presence_refresh", result: {}, context } }));
const bubble = (page: Page) => page.locator("#stage .bubble");
const reload = async (page: Page) => {
  await page.locator("#play-reload").click();
  await expect(page.locator("#play-reload")).toBeEnabled();
};

test("a bubble shows the newer of a place's words and the replies since the player came in", async ({ page }) => {
  const before = [reply(1, "ほかの人への返事")];
  const greeting = { dialogue: "いらっしゃい", speaker: { name: "@武器屋", icon: "" } };
  await play(page, shop({ place_log: before, ...greeting }), {
    [actionKey]: then(
      shop({ place_log: [reply(3, "通りがかりの声", "@旅人"), reply(2, "剣はいかが"), ...before], ...greeting }),
      shop({ location_id: "shop_armor", title: "防具屋", members: [person("@武器屋", "npc")], place_log: [reply(4, "別の店の返事")] }),
    ),
  });
  await expect(bubble(page)).toHaveText("@武器屋: いらっしゃい");
  await expect(page.locator("#scene-dialogue")).not.toHaveAttribute("aria-hidden");

  await reload(page);
  await expect(bubble(page)).toHaveText("@武器屋: 剣はいかが"); // whoever does not stand here has no bubble
  await expect(page.locator("#scene-dialogue")).toHaveAttribute("aria-hidden", "true"); // the log reads it out
  await expect(page.locator("#place-log li")).toHaveCount(3);

  await reload(page);
  await expect(page.locator("#scene-title")).toHaveText("Armor Shop");
  await expect(bubble(page)).toHaveCount(0);
  await expect(page.locator("#scene-dialogue")).not.toHaveAttribute("aria-hidden");
});

test("words of someone who does not stand in the place stay below it", async ({ page }) => {
  await play(page, shop({ members: [person("なまえ")], dialogue: "いらっしゃい", speaker: { name: "@武器屋", icon: "" } }));
  await expect(page.locator(".place > #scene-dialogue")).toHaveText("@武器屋: いらっしゃい");
  await expect(bubble(page)).toHaveCount(0);
});

const heights = (page: Page) => page.evaluate(() => [".place", "#place-log-section", "#commands"].map((part) => document.querySelector(part)!.getBoundingClientRect().height));

for (const [width, height, size] of [[320, 640, "100%"], [360, 800, "100%"], [640, 1280, "200%"], [1280, 800, "100%"]] as const) {
  for (const guests of [0, 3, 7, 9]) {
    test(`fifty letters stand clear of every name and move nothing, ${width} wide at ${size} beside ${guests}`, async ({ page }) => {
      await page.setViewportSize({ width, height });
      await play(page, shop({}, guests), { [actionKey]: then(shop({ place_log: [reply(1, "あ".repeat(50))] }, guests), shop({}, guests)) });
      await page.evaluate((to) => void (document.documentElement.style.fontSize = to), size);
      const silent = await heights(page);
      await reload(page);
      await expect(bubble(page)).toBeVisible();
      // A line in the log changes none of the three.
      expect(await heights(page)).toEqual(silent);
      const faults = await page.evaluate(() => {
        const box = document.querySelector("#stage .bubble")!;
        const own = box.getBoundingClientRect();
        const place = document.querySelector(".place")!.getBoundingClientRect();
        const met = [...document.querySelectorAll("#members bdi, #scene-title, #play-reload")].filter((node) => {
          const other = node.getBoundingClientRect();
          return own.left < other.right && other.left < own.right && own.top < other.bottom && other.top < own.bottom;
        });
        const out = own.left < place.left || own.right > place.right || own.top < place.top || own.bottom > place.bottom;
        const npc = document.querySelector("#members [data-kind=npc]")!.getBoundingClientRect();
        const tail = own.left + parseFloat(getComputedStyle(box).getPropertyValue("--at"));
        return [
          ...met.map((node) => `over ${node.textContent}`),
          ...(out || box.scrollWidth > box.clientWidth ? ["cut"] : []),
          ...(document.documentElement.scrollWidth > innerWidth ? ["wide"] : []),
          ...(Math.abs(tail - npc.left - npc.width / 2) > 2 ? ["points elsewhere"] : []),
          ...(getComputedStyle(box).backgroundColor.startsWith("rgba") ? ["see-through"] : []),
        ];
      });
      expect(faults).toEqual([]);
      await reload(page);
      await expect(bubble(page)).toHaveCount(0);
      expect(await heights(page)).toEqual(silent);
    });
  }
}

test("on a phone the plaza's words leave the log more room than a line below the place did", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 });
  await play(page, shop({ dialogue: "広場へようこそ。次の行動を選んでください。", speaker: { name: "@武器屋", icon: "" } }));
  await expect(bubble(page)).toBeVisible();
  expect((await heights(page))[1]).toBeGreaterThan(111);
});

test("a low phone shows whoever speaks down to their feet", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 640 });
  await play(page, shop({ dialogue: "あ".repeat(50), speaker: { name: "@武器屋", icon: "" } }, 3));
  await expect(page.locator("#members [data-kind=npc] .art")).toBeInViewport({ ratio: 0.95 });
});

// Alone, and at both ends of the two ranges in which a few people stand nearer.
for (const guests of [0, 3, 4, 7, 8]) {
  test(`beside goods a bubble leaves the picture as low as without one, over ${guests} guests`, async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const goods = { data: { products: [{ item_definition_id: "w", name: "剣", retail_price: 1, power: 1, weight: 1 }] } };
    await play(page, shop({ ...goods, members: [] }), { [actionKey]: then(shop({ ...goods, dialogue: "あ".repeat(50), speaker: { name: "@武器屋", icon: "" } }, guests)) });
    const [without] = await heights(page);
    await reload(page);
    await expect(bubble(page)).toBeVisible();
    expect((await heights(page))[0]).toBe(without);
  });
}

test("beside goods a place where nobody answers stays as low, however near its few people stand", async ({ page }) => {
  await page.setViewportSize({ width: 1366, height: 650 });
  const goods = { data: { products: [{ item_definition_id: "w", name: "剣", retail_price: 1, power: 1, weight: 1 }] } };
  const few = { members: shop({}, 3).scene.members!.filter((member) => member.kind !== "npc") };
  await play(page, shop({ ...goods, members: [] }), { [actionKey]: then(shop({ ...goods, ...few })) });
  const [empty] = await heights(page);
  await reload(page);
  await expect(page.locator("#members .art")).toHaveCount(few.members.length);
  expect((await heights(page))[0]).toBe(empty);
});
