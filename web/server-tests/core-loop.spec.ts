// The core loop through the served client against a real server: no stubs, so the client must accept what the server sends.
import { expect, test, type Page } from "@playwright/test";

const name = `b${Math.random().toString(36).slice(2, 9)}`;
const password = "browser-smoke-password";

// Waits for the last command's response, then for the interval the server paces the next one by.
async function ready(page: Page): Promise<void> {
  await expect(page.locator("#play-reload")).toBeEnabled();
  await expect(page.locator("#timers li").first()).toHaveText("Ready for the next action.");
}
const options = (page: Page, input: string) => page.locator(`#actions select[name=${input}] option`).allTextContents();

async function goTo(page: Page, facility: string): Promise<void> {
  await ready(page);
  const destinations = page.getByRole("group", { name: "Go to" });
  // The Plaza lists its facilities over two pages.
  if (!(await destinations.getByRole("button", { name: facility, exact: true }).isVisible())) await page.getByRole("button", { name: "Next page" }).click();
  await destinations.getByRole("button", { name: facility, exact: true }).click();
  await expect(page.locator("#scene-title")).toHaveText(facility);
  await ready(page);
}

test.afterAll(async ({ request }) => {
  // The browser offers no account deletion; the run removes the player it registered.
  const session = await request.post("/sessions", { data: { username: name, password } });
  if (!session.ok()) return;
  const { id } = (await session.json()) as { id: string };
  expect((await request.delete("/players/me", { headers: { Authorization: `Bearer ${id}` }, data: { password } })).status()).toBe(200);
});

test("a new player registers, shops, fights a solo Adventure either way and logs out", async ({ page }) => {
  const problems: string[] = [];
  page.on("pageerror", (error) => problems.push(error.message));
  page.on("console", (message) => void (message.type() === "error" && problems.push(message.text())));

  await page.goto("/");
  await page.getByRole("button", { name: "Register" }).click();
  await page.locator("#register-username").fill(name);
  await page.locator("#register-form").getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "@Register" }).click();
  await page.getByRole("button", { name: "@Play" }).click();
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  await expect(page.locator("#scene-title")).toHaveText("Plaza");

  const gold = page.locator("#status-list dd").nth(3);
  const weapon = page.locator("#status-list dd").nth(7);
  await goTo(page, "Weapon Shop");
  const before = parseInt(await gold.innerText());
  const product = page.getByRole("group", { name: "Buy" }).getByRole("button").first();
  await expect(product).toBeVisible();
  const [item, price] = (await product.innerText()).split(" ");
  await product.click(); // writes the purchase into the box; only sending it buys
  await expect(page.locator("#say-text")).toHaveValue(`＠かう>${item}`);
  await expect(gold).toHaveText(`${before}G`);
  await page.getByRole("button", { name: "Run", exact: true }).click();
  await expect(weapon).toHaveText(item!);
  await expect(gold).toHaveText(`${before - parseInt(price!)}G`);

  // The same by typing alone: move, buy and speak.
  const type = async (text: string) => {
    await ready(page);
    await page.locator("#say-text").fill(text);
    await page.locator("#say-text").press("Enter");
    await expect(page.locator("#say-text")).toHaveValue("");
  };
  await type("＠いどう>Item Shop");
  await expect(page.locator("#scene-title")).toHaveText("Item Shop");
  await ready(page);
  await page.locator("#say-text").fill("＠かう");
  const goods = page.locator("#candidates button");
  await expect(goods.first()).toBeVisible();
  const [tool, cost] = (await goods.first().innerText()).split(" ");
  const left = parseInt(await gold.innerText());
  await type(`＠かう>${tool}`);
  await expect(page.locator("#status-list dd").nth(9)).toHaveText(tool!);
  await expect(gold).toHaveText(`${left - parseInt(cost!)}G`);
  await type("こんにちは");
  await expect(page.locator("#place-log li").last()).toContainText("こんにちは");
  await type("＠いどう>Plaza");
  await expect(page.locator("#scene-title")).toHaveText("Plaza");
  await goTo(page, "Adventuring Parties");
  const start = page.locator("form", { has: page.getByRole("button", { name: "Set out" }) });
  await start.getByLabel("Party name").fill("smoke");
  await start.getByLabel("Pace").selectOption({ label: "Brisk" });
  await start.getByRole("button", { name: "Set out" }).click();
  await expect(page.getByRole("button", { name: "Flee" })).toBeVisible();

  // Advance into the first battle and attack until it is decided: no foe left to attack, or the character has fallen.
  let rounds = 0;
  await ready(page);
  for (;;) {
    const operations = await options(page, "operation");
    const foes = (await options(page, "target_id")).filter((target) => target && target !== name);
    if (rounds > 0 && !(operations.includes("こうげき") && foes.length)) break;
    expect(rounds++, "the first battle should be decided within 40 actions").toBeLessThan(40);
    const attack = operations.includes("こうげき") && foes.length > 0;
    if (attack) {
      await page.locator("#foes").getByRole("button", { name: foes[0]!, exact: true }).click();
      await expect(page.locator("#say-text")).toHaveValue(`＠こうげき>${foes[0]}`);
      await page.getByRole("button", { name: "Run", exact: true }).click();
      await expect(page.locator("#say-text")).toHaveValue("");
    } else {
      await page.locator("#actions select[name=operation]").selectOption({ label: "すすむ" });
      await page.getByRole("button", { name: "Act" }).click();
    }
    await ready(page);
    await expect(page.locator("#play-status")).toBeEmpty();
  }

  await page.getByRole("button", { name: "Flee" }).click();
  await page.getByRole("button", { name: "Run", exact: true }).click();
  await expect(page.locator("#scene-title")).toHaveText("Adventuring Parties");
  await page.getByRole("button", { name: "Log out" }).click();
  await expect(page.getByRole("button", { name: "@Log in" })).toBeVisible();
  expect(problems).toEqual([]);
});
