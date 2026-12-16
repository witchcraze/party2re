import { expect, test, type Page, type Request, type Route } from "@playwright/test";
import type { components } from "../src/api/schema.gen";

type Character = components["schemas"]["CharacterResponse"];

const token = "secret-session-token";
const context = { scene: { kind: "town" } }; // the client keeps context opaque until it renders scenes

const hero: Character = {
  id: "char-1",
  player_id: "player-1",
  name: "ゆうしゃ",
  job_id: "job-06",
  gender: "f",
  level: 1,
  experience: 0,
  money: 0,
  sp: 0,
  stats: { hp: 11, max_hp: 11, mp: 12, max_mp: 12, attack: 13, defense: 14, agility: 15 },
};

type Reply = { status: number; json?: unknown; body?: string } | "abort";
type Handlers = Record<string, Reply | Reply[]>; // "METHOD path" → replies in order; the last repeats

/** Stubs every API route; unexpected calls fail the test instead of reaching a server. */
async function stubApi(page: Page, handlers: Handlers): Promise<Request[]> {
  const calls: Request[] = [];
  const queues = new Map(Object.entries(handlers).map(([key, reply]) => [key, Array.isArray(reply) ? [...reply] : [reply]]));
  const handle = async (route: Route) => {
    const request = route.request();
    const key = `${request.method()} ${new URL(request.url()).pathname}`;
    calls.push(request);
    const queue = queues.get(key);
    if (!queue) return route.fulfill({ status: 599, json: { error: `unexpected ${key}` } });
    const reply = queue.length > 1 ? queue.shift()! : queue[0]!;
    if (reply === "abort") return route.abort();
    return route.fulfill({ status: reply.status, json: reply.json, body: reply.body, contentType: reply.body ? "text/html" : undefined });
  };
  await page.route("**/api/**", handle);
  await page.route("**/players", handle);
  await page.route("**/players/**", handle);
  await page.route("**/sessions", handle);
  return calls;
}

function presence(online_count: number, login_limit = 999): Reply {
  return { status: 200, json: { observed_at: "2026-12-15T00:00:00Z", online_count, login_limit, characters: [] } };
}

const signedIn: Handlers = {
  "GET /api/v1/presence": presence(0),
  "POST /sessions": { status: 201, json: { id: token, player_id: "player-1", expires_at: "2026-12-16T00:00:00Z" } },
  "GET /players/me/character": { status: 200, json: hero },
  "POST /api/v1/characters/char-1/actions": { status: 200, json: { success: true, action: "presence_enter", result: {}, context } },
  "GET /api/v1/characters/char-1/context": { status: 200, json: context },
  "DELETE /sessions": { status: 204 },
};

const count = (calls: Request[], key: string) => calls.filter((r) => `${r.method()} ${new URL(r.url()).pathname}` === key).length;
const enterBodies = (calls: Request[]) =>
  calls.filter((r) => r.url().endsWith("/actions")).map((r) => r.postDataJSON() as { action: string; params: unknown });

async function login(page: Page, username: string, message: string): Promise<void> {
  const form = page.locator("#login-form");
  await form.getByLabel("Player").fill(username);
  await form.getByLabel("Password").fill("correct horse battery");
  await form.getByLabel("Message").fill(message);
  await page.getByRole("button", { name: "@Log in" }).click();
}

test.use({ locale: "en-US" });

test("login resolves the sole character and enters it explicitly, keeping the secret in memory", async ({ page }) => {
  const logs: string[] = [];
  page.on("console", (message) => logs.push(message.text()));
  const markup = `<img src=x onerror="window.pwned=1">`;
  const calls = await stubApi(page, { ...signedIn, "GET /players/me/character": { status: 200, json: { ...hero, name: markup } } });
  await page.goto("/");
  await expect(page.locator("#online")).toBeVisible();
  expect(calls.filter((r) => r.method() !== "GET")).toEqual([]); // no login or entry on passive load

  await login(page, "ゆうしゃ", "やあ");
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  await expect(page.locator("#playing-name bdi")).toHaveText(markup); // the current name comes from the lookup
  await expect(page.locator("#online")).toBeHidden();
  await expect(page.locator("#login-form")).toBeHidden();

  expect(calls.find((r) => r.method() === "POST" && r.url().endsWith("/sessions"))!.postDataJSON()).toEqual({
    username: "ゆうしゃ",
    password: "correct horse battery",
  });
  for (const r of calls.filter((r) => r.url().includes("/players/me") || r.url().endsWith("/actions"))) {
    expect(r.headers()["authorization"]).toBe(`Bearer ${token}`);
  }
  expect(enterBodies(calls)).toEqual([{ action: "presence_enter", params: { login_message: "やあ" } }]);

  const stored = await page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }, document.cookie, document.body.outerHTML]));
  expect(stored).not.toContain(token);
  expect(stored).not.toContain("correct horse battery");
  expect(logs.join("\n")).not.toContain(token);
  expect(await page.evaluate(() => (window as { pwned?: unknown }).pwned)).toBeUndefined();

  await page.getByRole("button", { name: "Log out" }).click();
  await expect(page.getByRole("button", { name: "@Log in" })).toBeVisible();
  expect(calls.find((r) => r.method() === "DELETE")!.headers()["authorization"]).toBe(`Bearer ${token}`);
  expect(count(calls, "GET /api/v1/presence")).toBe(2); // the list returns with the form

  await page.reload(); // a reload never resumes the session
  await expect(page.getByRole("button", { name: "@Log in" })).toBeVisible();
});

for (const [name, online, form] of [["below", 998, true], ["at", 999, false], ["above", 1000, false]] as const) {
  test(`a count ${name} the login limit ${form ? "shows the form" : "shows the restriction notice"}`, async ({ page }) => {
    await stubApi(page, { "GET /api/v1/presence": presence(online) });
    await page.goto("/");
    await expect(page.locator("#online-count")).toHaveText(`${online} online`);
    await expect(page.locator("#login-form")).toBeVisible({ visible: form });
    await expect(page.locator("#login-restricted")).toBeVisible({ visible: !form });
    if (!form) await expect(page.locator("#login-restricted")).toContainText("fewer than 999");
    await expect(page.getByRole("button", { name: "Register" })).toBeVisible();
  });
}

test("a failed presence read keeps the form, since login itself is not gated", async ({ page }) => {
  await stubApi(page, { "GET /api/v1/presence": { status: 500, json: { error: "boom" } } });
  await page.goto("/");
  await expect(page.locator("#login-form")).toBeVisible();
});

test("the message counts code points: 60 astral characters pass, 61 are refused before any request", async ({ page }) => {
  const calls = await stubApi(page, signedIn);
  await page.goto("/");
  await login(page, "ゆうしゃ", "😀".repeat(61));
  await expect(page.locator("#account-status")).toHaveText("The message is too long (60 characters at most).");
  expect(count(calls, "POST /sessions")).toBe(0);

  await login(page, "ゆうしゃ", "😀".repeat(60));
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  expect(enterBodies(calls)).toEqual([{ action: "presence_enter", params: { login_message: "😀".repeat(60) } }]);
});

test("a rejected message ends the new session and returns to the form", async ({ page }) => {
  const calls = await stubApi(page, {
    ...signedIn,
    "POST /api/v1/characters/char-1/actions": {
      status: 400,
      json: { success: false, error: { code: "INVALID_ACTION_PARAMS", message: "Invalid action parameters." } },
    },
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "a\u0007b");
  await expect(page.locator("#account-status")).toHaveText("The message contains characters that cannot be used.");
  await expect(page.locator("#login-form")).toBeVisible();
  expect(count(calls, "DELETE /sessions")).toBe(1);
});

const failures: [string, Handlers, string][] = [
  ["wrong credentials", { "POST /sessions": { status: 401, json: { error: "authentication failed" } } }, "Wrong player name or password."],
  ["banned account", { "POST /sessions": { status: 403, json: { error: "player account is banned" } } }, "This account cannot be used."],
  ["unreachable server", { "POST /sessions": "abort" }, "Cannot reach the server."],
];
for (const [name, handlers, message] of failures) {
  test(`login shows ${name} on the form`, async ({ page }) => {
    await stubApi(page, { ...signedIn, ...handlers });
    await page.goto("/");
    await login(page, "ゆうしゃ", "");
    await expect(page.locator("#account-status")).toHaveText(message);
    await expect(page.locator("#login-username")).toHaveValue("ゆうしゃ");
  });
}

test("a failed lookup resumes with GET and never logs in again", async ({ page }) => {
  const calls = await stubApi(page, { ...signedIn, "GET /players/me/character": [{ status: 500, json: { error: "x" } }, { status: 200, json: hero }] });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#account-status")).toHaveText("Could not load your character. Please reload in a moment.");
  await page.getByRole("button", { name: "Reload" }).click();
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  expect(count(calls, "POST /sessions")).toBe(1);
  expect(enterBodies(calls)).toHaveLength(1);
});

test("an expired session during lookup returns to the form", async ({ page }) => {
  await stubApi(page, { ...signedIn, "GET /players/me/character": { status: 401, json: { error: "session is invalid" } } });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#account-status")).toHaveText("Your login has expired. Please log in again.");
  await expect(page.locator("#login-form")).toBeVisible();
});

const unknown: [string, Reply][] = [
  ["server error", { status: 500, json: { success: false, error: { code: "EXECUTION_FAILED", message: "x" } } }],
  ["proxy page", { status: 502, body: "<h1>502</h1>" }],
  ["lost response", "abort"],
];
for (const [name, reply] of unknown) {
  test(`an unknown entry outcome (${name}) is recovered by GET context, never by resending`, async ({ page }) => {
    const calls = await stubApi(page, { ...signedIn, "POST /api/v1/characters/char-1/actions": reply });
    await page.goto("/");
    await login(page, "ゆうしゃ", "");
    await expect(page.locator("#account-status")).toContainText("Could not confirm the login result.");
    await page.getByRole("button", { name: "Reload" }).click();
    await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
    expect(enterBodies(calls)).toHaveLength(1);
    expect(count(calls, "GET /api/v1/characters/char-1/context")).toBe(1);
  });
}

test("a known entry whose refresh failed keeps the success and reads context by GET", async ({ page }) => {
  const calls = await stubApi(page, {
    ...signedIn,
    "POST /api/v1/characters/char-1/actions": {
      status: 200,
      json: { success: true, action: "presence_enter", result: {}, context: null, context_error: { code: "CONTEXT_REFRESH_FAILED", message: "x" } },
    },
    "GET /api/v1/characters/char-1/context": [{ status: 500, json: { error: "x" } }, { status: 200, json: context }],
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#account-status")).toHaveText("Could not load the game state. Please reload in a moment.");
  await page.getByRole("button", { name: "Reload" }).click();
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  expect(enterBodies(calls)).toHaveLength(1);
  expect(count(calls, "GET /api/v1/characters/char-1/context")).toBe(2);
});

test("registration signs in, shows the new character and enters on Play", async ({ page }) => {
  const calls = await stubApi(page, { ...signedIn, "POST /players": { status: 201, json: { id: "player-1", username: "ゆうしゃ", created_at: "x" } } });
  await page.goto("/");
  await page.getByRole("button", { name: "Register" }).click();
  await expect(page.locator("#register-username")).toBeFocused();
  await page.locator("#register-username").fill("ゆうしゃ");
  await page.locator("#register-form").getByLabel("Password").fill("correct horse battery");
  await page.getByLabel("Job").selectOption({ label: "Mage" });
  await page.getByLabel("Female").check();
  await page.getByRole("button", { name: "@Register" }).click();

  await expect(page.getByRole("heading", { name: "Registered as follows" })).toBeVisible();
  await expect(page.locator("#registered dd")).toHaveText(["ゆうしゃ", "Female", "Mage", "11", "12", "13", "14", "15"]);
  expect(calls.find((r) => r.url().endsWith("/players"))!.postDataJSON()).toEqual({
    username: "ゆうしゃ",
    password: "correct horse battery",
    job_id: "job-06",
    gender: "f",
  });
  expect(enterBodies(calls)).toEqual([]); // the summary is not yet entry

  await page.getByRole("button", { name: "@Play" }).click();
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  expect(enterBodies(calls)).toEqual([{ action: "presence_enter", params: { login_message: "" } }]);
});

for (const [status, code, message] of [
  [409, "name_taken", "That name is already registered."],
  [422, "invalid_password", "Passwords need at least 15 characters and must differ from the player name."],
] as const) {
  test(`a rejected registration (${code}) stays on its form`, async ({ page }) => {
    await stubApi(page, { ...signedIn, "POST /players": { status, json: { error: { code, message: "x" } } } });
    await page.goto("/");
    await page.getByRole("button", { name: "Register" }).click();
    await page.locator("#register-username").fill("ゆうしゃ");
    await page.locator("#register-form").getByLabel("Password").fill("correct horse battery");
    await page.getByRole("button", { name: "@Register" }).click();
    await expect(page.locator("#account-status")).toHaveText(message);
    await expect(page.locator("#register-form")).toBeVisible();
  });
}

test("an unknown registration outcome sends the player to log in instead of resending", async ({ page }) => {
  const calls = await stubApi(page, { ...signedIn, "POST /players": "abort" });
  await page.goto("/");
  await page.getByRole("button", { name: "Register" }).click();
  await page.locator("#register-username").fill("ゆうしゃ");
  await page.locator("#register-form").getByLabel("Password").fill("correct horse battery");
  await page.getByRole("button", { name: "@Register" }).click();
  await expect(page.locator("#account-status")).toHaveText("Could not confirm the registration. Log in to check. Cannot reach the server.");
  await expect(page.locator("#login-username")).toHaveValue("ゆうしゃ");
  expect(count(calls, "POST /players")).toBe(1);
  await expect(page.locator("#register-form input[type=password]")).toHaveValue(""); // a left form keeps no password
});
