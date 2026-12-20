import { expect, test, type Page } from "@playwright/test";
import { count, enterBodies, hero, login, presence, signedIn, stubApi, token, town, type Handlers, type Reply } from "./support";

const context = town();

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

test("a session that ends during a pending logout stays signed out when the logout then fails", async ({ page }) => {
  const calls = await stubApi(page, signedIn);
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  let endSession!: () => void;
  let failLogout!: () => void;
  const ended = new Promise<void>((resolve) => (endSession = resolve));
  const failed = new Promise<void>((resolve) => (failLogout = resolve));
  // Routes added later take precedence over the stubs.
  await page.route("**/api/v1/characters/char-1/context", async (route) => {
    await ended;
    await route.fulfill({ status: 401, json: { error: "session is invalid" } });
  });
  await page.route("**/sessions", async (route) => {
    if (route.request().method() !== "DELETE") return route.fallback();
    await failed;
    await route.fulfill({ status: 500, json: { error: "x" } });
  });
  await page.locator("#play-reload").click(); // a read already in flight
  const logout = page.waitForRequest((r) => r.method() === "DELETE");
  await page.getByRole("button", { name: "Log out" }).click();
  await logout;
  const ending = page.waitForResponse((r) => r.url().endsWith("/context"));
  endSession();
  await ending;
  const tokens = count(calls, "GET /player/tokens");
  failLogout();
  await page.waitForResponse((r) => r.request().method() === "DELETE");
  await expect(page.locator("#account-status")).toHaveText("Your login has expired. Please log in again.");
  await expect(page.getByRole("heading", { name: "Playing" })).toBeHidden();
  await expect(page.getByRole("button", { name: "@Log in" })).toBeVisible();
  expect(count(calls, "GET /player/tokens")).toBe(tokens);
});

test("a deadline read that came due during a failed logout runs once the play view returns", async ({ page }) => {
  await page.clock.install();
  const waiting = town({ character: { action_wait_ms: 3000 } });
  const calls = await stubApi(page, {
    ...signedIn,
    "POST /api/v1/characters/char-1/actions": { status: 200, json: { success: true, action: "presence_enter", result: {}, context: waiting } },
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  await page.getByLabel("Auto refresh").selectOption("10");
  let failLogout!: () => void;
  const failed = new Promise<void>((resolve) => (failLogout = resolve));
  await page.route("**/sessions", async (route) => {
    if (route.request().method() !== "DELETE") return route.fallback();
    await failed;
    await route.fulfill({ status: 500, json: { error: "x" } });
  });
  const logout = page.waitForRequest((r) => r.method() === "DELETE");
  await page.getByRole("button", { name: "Log out" }).click();
  await logout;
  await page.clock.fastForward(15_000); // the action wait and the refresh interval end while the logout is pending
  await expect(page.locator("#timers")).toContainText("Refresh in 0s."); // due, and not restarted by a read
  expect(count(calls, "GET /api/v1/characters/char-1/context")).toBe(0);

  failLogout();
  await expect(page.locator("#account-status")).toContainText("Could not log out.");
  await expect.poll(() => count(calls, "GET /api/v1/characters/char-1/context")).toBe(1);
});

test("a play read ended by the pending logout itself does not report an expired login", async ({ page }) => {
  await stubApi(page, signedIn);
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  let revoke!: () => void;
  const revoked = new Promise<void>((resolve) => (revoke = resolve));
  // The server revokes the session before the in-flight read is answered, and answers the logout last.
  await page.route("**/api/v1/characters/char-1/context", async (route) => {
    await revoked;
    await route.fulfill({ status: 401, json: { error: "session is invalid" } });
  });
  let answered!: () => void;
  const read = new Promise<void>((resolve) => (answered = resolve));
  await page.route("**/sessions", async (route) => {
    if (route.request().method() !== "DELETE") return route.fallback();
    revoke();
    await read;
    await route.fulfill({ status: 204 });
  });
  page.on("response", (r) => {
    if (r.url().endsWith("/context")) answered();
  });
  await page.locator("#play-reload").click(); // a read already in flight
  await page.getByRole("button", { name: "Log out" }).click();
  await expect(page.getByRole("button", { name: "@Log in" })).toBeVisible();
  await expect(page.locator("#account-status")).toBeEmpty();
});

test("a deadline read missed during a failed logout runs once a still-pending play read fails", async ({ page }) => {
  await page.clock.install();
  const waiting = town({ character: { action_wait_ms: 3000 } });
  await stubApi(page, {
    ...signedIn,
    "POST /api/v1/characters/char-1/actions": { status: 200, json: { success: true, action: "presence_enter", result: {}, context: waiting } },
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  let reads = 0; // counted here, since the stalled read below never reaches the stubs
  page.on("request", (r) => {
    if (r.url().endsWith("/api/v1/characters/char-1/context")) reads++;
  });
  let failRead!: () => void;
  const readFailed = new Promise<void>((resolve) => (failRead = resolve));
  let stalled = true;
  await page.route("**/api/v1/characters/char-1/context", async (route) => {
    if (!stalled) return route.fallback();
    stalled = false;
    await readFailed;
    await route.fulfill({ status: 500, json: { error: "x" } });
  });
  let failLogout!: () => void;
  const logoutFailed = new Promise<void>((resolve) => (failLogout = resolve));
  await page.route("**/sessions", async (route) => {
    if (route.request().method() !== "DELETE") return route.fallback();
    await logoutFailed;
    await route.fulfill({ status: 500, json: { error: "x" } });
  });
  await page.locator("#play-reload").click(); // a read already in flight
  const logout = page.waitForRequest((r) => r.method() === "DELETE");
  await page.getByRole("button", { name: "Log out" }).click();
  await logout;
  await page.clock.fastForward(5_000); // the action wait ends while the logout is pending
  failLogout();
  await expect(page.locator("#account-status")).toContainText("Could not log out.");
  expect(reads).toBe(1); // the first read is still in flight

  failRead();
  await expect.poll(() => reads).toBe(2);
});

test("a login form hidden by the restriction keeps no typed password", async ({ page }) => {
  await stubApi(page, {
    ...signedIn,
    "GET /api/v1/presence": [presence(0), presence(999)],
    "POST /api/v1/characters/char-1/actions": { status: 422, json: { success: false, error: { code: "INVALID_ACTION_PARAMS", message: "x" } } },
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#login-restricted")).toBeVisible();
  await expect(page.locator("#login-form")).toBeHidden();
  await expect(page.locator("#login-form input[type=password]")).toHaveValue("");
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

const secret = "p2_sk_0123456789abcdef";
const agentToken = { id: "tok-1", name: "<b>agent</b>", created_at: "2026-12-16T00:00:00Z", last_used_at: null };

async function createToken(page: Page, name: string): Promise<void> {
  await page.getByLabel("Token name").fill(name);
  await page.getByRole("button", { name: "Create token" }).click();
}

test("a created token is revealed once, copied only on request, and cleared on leaving", async ({ page, context: browser }) => {
  await browser.grantPermissions(["clipboard-read", "clipboard-write"]);
  const logs: string[] = [];
  page.on("console", (message) => logs.push(message.text()));
  const calls = await stubApi(page, {
    ...signedIn,
    "GET /player/tokens": [{ status: 200, json: { tokens: [] } }, { status: 200, json: { tokens: [agentToken] } }],
    "POST /player/tokens": { status: 201, json: { ...agentToken, token: secret } },
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#token-empty")).toBeVisible();
  expect(count(calls, "POST /player/tokens")).toBe(0); // entering lists but never creates

  await createToken(page, "<b>agent</b>");
  await expect(page.locator("#token-secret")).toHaveValue(secret);
  await expect(page.locator("#token-list bdi")).toHaveText(["<b>agent</b>"]);
  expect(calls.find((r) => r.method() === "POST" && r.url().endsWith("/player/tokens"))!.postDataJSON()).toEqual({ name: "<b>agent</b>" });
  expect(await page.evaluate(() => navigator.clipboard.readText())).not.toBe(secret);

  await page.getByRole("button", { name: "Copy" }).click();
  await expect(page.locator("#token-status")).toHaveText("Copied.");
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(secret);

  expect(page.url()).not.toContain(secret);
  const stored = await page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }, document.cookie]));
  expect(stored).not.toContain(secret);
  expect(logs.join("\n")).not.toContain(secret);

  await page.getByRole("button", { name: "Done" }).click();
  await expect(page.locator("#token-created")).toBeHidden();
  await expect(page.locator("#token-secret")).toHaveValue("");

  await createToken(page, "again");
  await expect(page.locator("#token-secret")).toHaveValue(secret);
  await page.getByRole("button", { name: "Log out" }).click();
  await expect(page.locator("#token-secret")).toHaveValue(""); // leaving drops the secret
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#token-list bdi")).toHaveText(["<b>agent</b>"]);
  await expect(page.locator("#token-created")).toBeHidden();
});

test("a failed copy selects the token for a manual copy", async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", { value: { writeText: () => Promise.reject(new Error("denied")) } });
  });
  await stubApi(page, { ...signedIn, "POST /player/tokens": { status: 201, json: { ...agentToken, token: secret } } });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await createToken(page, "agent");
  await page.getByRole("button", { name: "Copy" }).click();
  await expect(page.locator("#token-status")).toHaveText("Could not copy. Select the token and copy it yourself.");
  await expect(page.locator("#token-secret")).toBeFocused();
  expect(await page.locator("#token-secret").evaluate((input: HTMLInputElement) => [input.selectionStart, input.selectionEnd])).toEqual([0, secret.length]);
});

test("a copy that finishes after the token is dismissed reports nothing", async ({ page }) => {
  await page.addInitScript(() => {
    const w = window as unknown as { finishCopy?: () => void };
    const writeText = () => new Promise<void>((_, reject) => (w.finishCopy = () => reject(new Error("denied"))));
    Object.defineProperty(navigator, "clipboard", { value: { writeText } });
  });
  await stubApi(page, { ...signedIn, "POST /player/tokens": { status: 201, json: { ...agentToken, token: secret } } });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await createToken(page, "agent");
  await page.getByRole("button", { name: "Copy" }).click();
  await page.getByRole("button", { name: "Done" }).click();
  await page.evaluate(() => (window as unknown as { finishCopy: () => void }).finishCopy());
  await page.evaluate(() => new Promise((resolve) => setTimeout(resolve, 0))); // let the copy settle
  await expect(page.locator("#token-status")).toHaveText("");
  await expect(page.locator("#token-secret")).not.toBeFocused();
});

test("a lost creation response is recovered by listing, never by creating again", async ({ page }) => {
  const calls = await stubApi(page, {
    ...signedIn,
    "GET /player/tokens": [{ status: 200, json: { tokens: [] } }, { status: 200, json: { tokens: [agentToken] } }],
    "POST /player/tokens": "abort",
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await createToken(page, "agent");
  await expect(page.locator("#token-status")).toHaveText(
    "Could not confirm whether the token was created. Revoke any listed token you did not receive. Cannot reach the server.",
  );
  await expect(page.locator("#token-list bdi")).toHaveText(["<b>agent</b>"]);
  await expect(page.locator("#token-created")).toBeHidden();
  expect(count(calls, "POST /player/tokens")).toBe(1);
});

test("an invalid name stays on the form with its reason", async ({ page }) => {
  await stubApi(page, { ...signedIn, "POST /player/tokens": { status: 400, json: { error: { code: "invalid_token_name", message: "x" } } } });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await createToken(page, "agent");
  await expect(page.locator("#token-status")).toHaveText("Token names are 1 to 64 characters without control or invisible characters.");
  await expect(page.getByLabel("Token name")).toHaveValue("agent");
});

test("a blank name is refused before sending", async ({ page }) => {
  const calls = await stubApi(page, signedIn);
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await createToken(page, "   "); // passes the field's required check, but trims to nothing like the server
  await expect(page.locator("#token-status")).toHaveText("Token names are 1 to 64 characters without control or invisible characters.");
  expect(count(calls, "POST /player/tokens")).toBe(0);
});

test("a name over 64 characters is refused before sending, counted like the server", async ({ page }) => {
  const calls = await stubApi(page, {
    ...signedIn,
    "GET /player/tokens": { status: 200, json: { tokens: [] } },
    "POST /player/tokens": { status: 201, json: { ...agentToken, token: "p2_sk_x" } },
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await createToken(page, "😀".repeat(65));
  await expect(page.locator("#token-status")).toHaveText("Token names are 1 to 64 characters without control or invisible characters.");
  expect(count(calls, "POST /player/tokens")).toBe(0);
  await createToken(page, ` ${"😀".repeat(64)} `); // 128 UTF-16 units, but 64 characters once trimmed
  await expect.poll(() => count(calls, "POST /player/tokens")).toBe(1);
});

test("revocation refreshes the list; a failure stays visible and a lost response is settled by listing", async ({ page }) => {
  const calls = await stubApi(page, {
    ...signedIn,
    "GET /player/tokens": [
      { status: 200, json: { tokens: [agentToken] } },
      { status: 200, json: { tokens: [agentToken] } },
      { status: 200, json: { tokens: [agentToken] } },
      { status: 200, json: { tokens: [] } },
    ],
    "DELETE /player/tokens/tok-1": [{ status: 500, json: { error: "internal server error" } }, "abort", { status: 404, json: { error: "api token not found" } }],
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  const revoke = page.getByRole("button", { name: "Revoke <b>agent</b>" });

  await revoke.click();
  await expect(page.locator("#token-status")).toHaveText("Could not revoke the token. Please reload in a moment.");
  await expect(page.locator("#token-list bdi")).toHaveText(["<b>agent</b>"]);

  await revoke.click();
  await expect(page.locator("#token-status")).toHaveText("Could not revoke the token. Cannot reach the server.");

  await revoke.click(); // already gone after the lost response
  await expect(page.locator("#token-empty")).toBeVisible();
  await expect(page.locator("#token-status")).toHaveText("");
  expect(count(calls, "DELETE /player/tokens/tok-1")).toBe(3);
  expect(count(calls, "POST /player/tokens")).toBe(0);
});

test("an ended session while managing tokens signs out", async ({ page }) => {
  await stubApi(page, { ...signedIn, "GET /player/tokens": { status: 401, json: { error: "invalid session" } } });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#account-status")).toHaveText("Your login has expired. Please log in again.");
  await expect(page.locator("#login-form")).toBeVisible();
});

test("a failed list keeps a refresh that reads by GET", async ({ page }) => {
  await stubApi(page, {
    ...signedIn,
    "GET /player/tokens": [{ status: 503, json: { error: { code: "MAINTENANCE_MODE", message: "x" } } }, { status: 200, json: { tokens: [agentToken] } }],
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#token-status")).toHaveText("Could not load the tokens. The game is under maintenance.");
  await page.getByRole("button", { name: "Refresh tokens" }).click();
  await expect(page.locator("#token-list bdi")).toHaveText(["<b>agent</b>"]);
  await expect(page.locator("#token-status")).toHaveText("");
});

const deletion = "DELETE /players/me";

async function confirmDeletion(page: Page, password: string): Promise<void> {
  await page.getByRole("button", { name: "Delete account" }).click();
  await expect(page.locator("#deletion-form")).toContainText("cannot be undone");
  await page.locator("#deletion-password").fill(password);
  await page.getByRole("button", { name: "Delete permanently" }).click();
}

test("account deletion sends the password only after confirmation and returns to the top page", async ({ page }) => {
  const calls = await stubApi(page, { ...signedIn, [deletion]: { status: 200, json: { deleted: true, player_id: "player-1" } } });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await page.getByRole("button", { name: "Delete account" }).click();
  await page.locator("#deletion-password").fill("typed");
  await page.getByRole("button", { name: "Keep account" }).click();
  await expect(page.locator("#deletion-form")).toBeHidden();
  await expect(page.locator("#deletion-password")).toHaveValue("");
  expect(count(calls, deletion)).toBe(0);

  await confirmDeletion(page, "correct horse battery");
  await expect(page.locator("#account-status")).toHaveText("The account was deleted.");
  await expect(page.locator("#account-status")).not.toHaveClass(/error/);
  await expect(page.getByRole("button", { name: "@Log in" })).toBeVisible();
  expect(count(calls, deletion)).toBe(1);
  expect(calls.find((r) => r.method() === "DELETE")!.postDataJSON()).toEqual({ password: "correct horse battery" });
});

const character = "GET /players/me/character";
const found: Reply = { status: 200, json: hero };
const ended: Reply = { status: 401, json: { error: "invalid session" } };
const refusals: [string, Reply, Reply, string, boolean, number][] = [
  ["unfinished activity", { status: 409, json: { error: { code: "RUN_BUSY", message: "x" } } }, found, "Could not delete the account. A participant has unfinished run work.", true, 1],
  ["a wrong password", { status: 401, json: { error: { code: "wrong_password", message: "x" } } }, found, "Could not delete the account. Wrong password.", true, 1],
  ["an ended session", ended, ended, "Your login has expired. Please log in again.", false, 1],
  ["a lost reply that deleted nothing", { status: 500, json: { error: "x" } }, found, "Could not delete the account. Please reload in a moment.", true, 2],
  ["a lost reply that may have deleted", "abort", ended, "Could not confirm whether the account was deleted. Log in to check.", false, 2],
  ["a lost reply and an unreadable session", "abort", "abort", "Could not delete the account. Could not confirm whether the account was deleted. Log in to check.", true, 2],
];
for (const [name, reply, session, message, playing, characterCalls] of refusals) {
  test(`account deletion with ${name} ${playing ? "keeps the session usable" : "signs out"}`, async ({ page }) => {
    const calls = await stubApi(page, { ...signedIn, [deletion]: reply, [character]: [found, session] });
    await page.goto("/");
    await login(page, "ゆうしゃ", "");
    await confirmDeletion(page, "guess");
    await expect(page.locator("#account-status")).toHaveText(message);
    await expect(page.locator("#account-status")).toHaveClass(/error/);
    await expect(page.locator("#playing")).toBeVisible({ visible: playing });
    await expect(page.locator("#deletion-password")).toHaveValue("");
    expect(count(calls, deletion)).toBe(1);
    expect(count(calls, character)).toBe(characterCalls);
  });
}
