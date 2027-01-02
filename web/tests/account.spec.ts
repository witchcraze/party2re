import { expect, test, type Page } from "@playwright/test";
import { count, enterBodies, hero, login, presence, signedIn, stubApi, token, town, type Handlers, type Reply, inMenu, speakIn, logOut, inForm, openName } from "./support";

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

  await logOut(page);
  await expect(page.getByRole("button", { name: "@Log in" })).toBeVisible();
  expect(calls.find((r) => r.method() === "DELETE")!.headers()["authorization"]).toBe(`Bearer ${token}`);
  await expect.poll(() => count(calls, "GET /api/v1/presence")).toBe(2); // the list returns with the form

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
    if (!form) {
      await speakIn(page, "日本語");
      await expect(page.locator("#login-restricted")).toContainText("999人未満");
    }
  });
}

test("a failed presence read keeps the form, since login itself is not gated", async ({ page }) => {
  await stubApi(page, { "GET /api/v1/presence": { status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "boom" } } } });
  await page.goto("/");
  await expect(page.locator("#login-form")).toBeVisible();
});

test("the message counts code points: 60 astral characters pass, 61 are refused before any request", async ({ page }) => {
  const calls = await stubApi(page, signedIn);
  await page.goto("/");
  await login(page, "ゆうしゃ", "😀".repeat(61));
  await expect(page.getByLabel("Message")).toHaveAccessibleDescription("The message is too long (60 characters at most).");
  await expect(page.getByLabel("Message")).toBeFocused();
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
  await expect(page.getByLabel("Message")).toHaveAccessibleDescription("The message contains characters that cannot be used.");
  await expect(page.getByLabel("Message")).toBeFocused();
  await expect(page.locator("#login-form")).toBeVisible();
  expect(count(calls, "DELETE /sessions")).toBe(1);
});

const failures: [string, Handlers, string][] = [
  ["wrong credentials", { "POST /sessions": { status: 401, json: { error: { code: "AUTHENTICATION_FAILED", message: "Authentication failed." } } } }, "Wrong player name or password."],
  ["banned account", { "POST /sessions": { status: 403, json: { error: { code: "PLAYER_BANNED", message: "Player account is banned." } } } }, "This account cannot be used."],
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
  const calls = await stubApi(page, { ...signedIn, "GET /players/me/character": [{ status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } }, { status: 200, json: hero }] });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#account-status")).toHaveText("Could not load your character. Please reload in a moment.");
  await page.getByRole("button", { name: "Reload" }).click();
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  expect(count(calls, "POST /sessions")).toBe(1);
  expect(enterBodies(calls)).toHaveLength(1);
});

test("an expired session during lookup returns to the form", async ({ page }) => {
  await stubApi(page, { ...signedIn, "GET /players/me/character": { status: 401, json: { error: { code: "INVALID_SESSION", message: "Invalid session." } } } });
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
    await route.fulfill({ status: 401, json: { error: { code: "INVALID_SESSION", message: "Invalid session." } } });
  });
  await page.route("**/sessions", async (route) => {
    if (route.request().method() !== "DELETE") return route.fallback();
    await failed;
    await route.fulfill({ status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } });
  });
  await page.locator("#play-reload").click(); // a read already in flight
  const logout = page.waitForRequest((r) => r.method() === "DELETE");
  await logOut(page);
  await logout;
  const ending = page.waitForResponse((r) => r.url().endsWith("/context"));
  endSession();
  await ending;
  const tokens = count(calls, "GET /player/token");
  failLogout();
  await page.waitForResponse((r) => r.request().method() === "DELETE");
  await expect(page.locator("#account-status")).toHaveText("Your login has expired. Please log in again.");
  await expect(page.getByRole("heading", { name: "Playing" })).toBeHidden();
  await expect(page.getByRole("button", { name: "@Log in" })).toBeVisible();
  expect(count(calls, "GET /player/token")).toBe(tokens);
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
  await inMenu(page, () => page.getByLabel("Auto refresh").selectOption("10"));
  let failLogout!: () => void;
  const failed = new Promise<void>((resolve) => (failLogout = resolve));
  await page.route("**/sessions", async (route) => {
    if (route.request().method() !== "DELETE") return route.fallback();
    await failed;
    await route.fulfill({ status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } });
  });
  const logout = page.waitForRequest((r) => r.method() === "DELETE");
  await logOut(page);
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
    await route.fulfill({ status: 401, json: { error: { code: "INVALID_SESSION", message: "Invalid session." } } });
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
  await logOut(page);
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
    await route.fulfill({ status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } });
  });
  let failLogout!: () => void;
  const logoutFailed = new Promise<void>((resolve) => (failLogout = resolve));
  await page.route("**/sessions", async (route) => {
    if (route.request().method() !== "DELETE") return route.fallback();
    await logoutFailed;
    await route.fulfill({ status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } });
  });
  await page.locator("#play-reload").click(); // a read already in flight
  const logout = page.waitForRequest((r) => r.method() === "DELETE");
  await logOut(page);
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
    "GET /api/v1/characters/char-1/context": [{ status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "x" } } }, { status: 200, json: context }],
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
  await page.locator("#register-form").getByLabel("Password", { exact: true }).fill("correct horse battery");
  await expect(page.getByLabel("Job").locator("option")).toHaveText(["戦士", "剣士", "騎士", "武闘家", "僧侶", "魔法使い", "商人", "遊び人", "盗賊", "羊飼い", "弓使い", "魔物使い"]);
  await page.getByLabel("Job").selectOption({ label: "魔法使い" });
  await page.getByLabel("Female").check();
  await page.getByRole("button", { name: "@Register" }).click();

  await expect(page.getByRole("heading", { name: "Registered as follows" })).toBeVisible();
  await expect(page.locator("#registered dd")).toHaveText(["ゆうしゃ", "Female", "魔法使い", "11", "12", "13", "14", "15"]);
  expect(calls.find((r) => r.url().endsWith("/players"))!.postDataJSON()).toEqual({
    username: "ゆうしゃ",
    password: "correct horse battery",
    job_id: "job-06",
    gender: "f",
  });
  expect(enterBodies(calls)).toEqual([]); // the summary is not yet entry
  await speakIn(page, "日本語");
  await expect(page.locator("#registered-job")).toHaveText("魔法使い");
  await expect(page.locator("#registered")).toContainText("登録が完了しました");
  await expect(page.locator("#registered")).toContainText("登録時のパスワード");
  await expect(page.locator("#registered")).not.toContainText("correct horse battery");

  await page.getByRole("button", { name: "＠プレイ" }).click();
  await expect(page.getByRole("heading", { name: "プレイ中" })).toBeVisible();
  expect(enterBodies(calls)).toEqual([{ action: "presence_enter", params: { login_message: "" } }]);
});

for (const language of ["日本語", "English"] as const) {
  test(`after registering, what comes next is Play, in sight on a phone, and a public page leads back, ${language}`, async ({ page }) => {
    await page.setViewportSize({ width: 360, height: 800 });
    await stubApi(page, { ...signedIn, "POST /players": { status: 201, json: { id: "player-1", username: "ゆうしゃ", created_at: "x" } } });
    await page.route("**/news?*", (route) => route.fulfill({ json: { entries: [], total: 0 } }));
    await page.goto("/");
    await page.getByRole("button", { name: "Register" }).click();
    await page.locator("#register-username").fill("ゆうしゃ");
    await page.locator("#register-form").getByLabel("Password", { exact: true }).fill("correct horse battery");
    await page.getByRole("button", { name: "@Register" }).click();
    await expect(page.locator("#registered")).toBeVisible();
    await speakIn(page, language);
    await page.evaluate(() => (document.body.style.fontFamily = '"DejaVu Sans", Verdana')); // a device may have a much wider font than the one here
    expect(await page.evaluate(() => scrollY)).toBe(0);
    await expect(page.locator("#play")).toBeInViewport({ ratio: 1 });
    await expect(page.locator("#menu-top")).toBeHidden(); // one is already there

    await page.locator('#menu a[href="#news"]').click();
    await expect(page.locator("#page")).toBeVisible();
    await expect(page.locator("#menu-top")).toHaveText(language === "English" ? "Back to your new character" : "登録結果に戻る");
    await page.locator("#menu-top").click();
    await expect(page.locator("#play")).toBeVisible();
  });
}

test("a registration from a referral address names the referrer, also after visiting another page", async ({ page }) => {
  const calls = await stubApi(page, { ...signedIn, "POST /players": { status: 201, json: { id: "player-1", username: "ゆうしゃ", created_at: "x" } } });
  await page.route("**/guilds", (route) => route.fulfill({ status: 200, json: { generated_at: null, guilds: [] } }));
  await page.goto("/?referrer=char-9");
  await page.getByRole("link", { name: "Guild power" }).click();
  await expect(page.locator("#page-content")).toContainText("None yet.");
  await page.getByRole("link", { name: "Top page" }).click();
  await page.getByRole("button", { name: "Register" }).click();
  await page.locator("#register-username").fill("ゆうしゃ");
  await page.locator("#register-form").getByLabel("Password", { exact: true }).fill("correct horse battery");
  await page.getByRole("button", { name: "@Register" }).click();
  await expect(page.getByRole("heading", { name: "Registered as follows" })).toBeVisible();
  expect(calls.find((r) => r.url().endsWith("/players"))!.postDataJSON()).toMatchObject({ referrer_character_id: "char-9" });
});

for (const [status, code, label, message] of [
  [409, "NAME_TAKEN", "Player", "That name is already registered."],
  [422, "INVALID_NAME", "Player", "Player names are 1 to 8 characters without symbols or spaces."],
  [422, "PASSWORD_TOO_LONG", "Password", "The password is too long."],
  [422, "INVALID_STARTER_JOB", "Job", "Choose a valid job."],
] as const) {
  test(`a rejected registration (${code}) names its field, which takes the focus, and keeps what was entered`, async ({ page }) => {
    await stubApi(page, { ...signedIn, "POST /players": { status, json: { error: { code, message: "x" } } } });
    await page.goto("/");
    await page.getByRole("button", { name: "Register" }).click();
    const form = page.locator("#register-form");
    await form.getByLabel("Player").fill("ゆうしゃ");
    await form.getByLabel("Password", { exact: true }).fill("correct horse battery");
    await form.getByLabel("Job").selectOption({ label: "盗賊" });
    await form.getByLabel("Female").check();
    await page.getByRole("button", { name: "@Register" }).click();
    const field = form.getByLabel(label, { exact: true });
    await expect(field).toBeFocused();
    await expect(field).toHaveAttribute("aria-invalid", "true");
    await expect(field).toHaveAccessibleDescription(new RegExp(message));
    await expect(form.locator("[aria-invalid]")).toHaveCount(1);
    await expect(page.locator("#account-status")).toBeEmpty();
    await expect(form.getByLabel("Player")).toHaveValue("ゆうしゃ");
    await expect(form.getByLabel("Job")).toHaveValue("job-09");
    await expect(form.getByLabel("Female")).toBeChecked();
    await speakIn(page, "日本語"); // the fault follows the language, and goes once its field is changed
    await expect(form.locator(".error").filter({ hasText: /[ぁ-ん]/ })).toHaveCount(1);
    if (label === "Job") await form.locator("select").selectOption({ index: 0 });
    else await form.locator("[aria-invalid]").fill("ゆうしゃと長い合い言葉です。");
    await expect(form.locator("[aria-invalid]")).toHaveCount(0);
  });
}

test("a registration refused for no field's sake says so in sight", async ({ page }) => {
  await stubApi(page, { ...signedIn, "POST /players": { status: 409, json: { error: { code: "REGISTRATION_LIMIT_REACHED", message: "x" } } } });
  await page.setViewportSize({ width: 360, height: 480 });
  await page.goto("/");
  await page.getByRole("button", { name: "Register" }).click();
  await page.locator("#register-username").fill("ゆうしゃ");
  await page.locator("#register-password").fill("correct horse battery");
  await page.getByRole("button", { name: "@Register" }).click();
  await expect(page.locator("#account-status")).toHaveText("Registration is closed because the game is full.");
  await expect(page.locator("#account-status")).toBeInViewport();
});

test("what is missing is told before anything is sent, first field first", async ({ page }) => {
  const calls = await stubApi(page, signedIn);
  await page.goto("/");
  await page.getByRole("button", { name: "@Log in" }).click();
  await expect(page.locator("#login-username")).toBeFocused();
  await expect(page.locator("#login-form .error")).toHaveText(["Enter your player name.", "Enter your password.", ""]);

  await page.getByRole("button", { name: "Register" }).click();
  await expect(page.locator("#register-form .error")).toHaveText(["", "", "", ""]);
  await page.locator("#register-username").fill("ゆうしゃ");
  await page.locator("#register-password").fill("😀".repeat(14)); // counted in code points
  await page.getByRole("button", { name: "@Register" }).click();
  await expect(page.locator("#register-password")).toBeFocused();
  await expect(page.locator("#register-form .error")).toHaveText(["", "Passwords need at least 15 characters and must differ from the player name.", "", ""]);
  expect(calls.filter((r) => r.method() !== "GET")).toEqual([]);
});

test("a new name over 8 characters is refused before anything is sent, and login leaves it to the server", async ({ page }) => {
  const calls = await stubApi(page, { ...signedIn, "POST /sessions": { status: 401, json: { error: { code: "UNAUTHORIZED", message: "no" } } }, "POST /players": { status: 409, json: { error: { code: "NAME_TAKEN", message: "taken" } } } });
  await page.goto("/");
  await login(page, "あ".repeat(9), "");
  await expect.poll(() => count(calls, "POST /sessions")).toBe(1);
  await page.getByRole("button", { name: "Register" }).click();
  const name = page.locator("#register-username");
  await name.fill("😀".repeat(9));
  await page.locator("#register-password").fill("correct horse battery");
  await page.getByRole("button", { name: "@Register" }).click();
  await expect(name).toHaveAccessibleDescription(/Player names are 1 to 8 characters/);
  await expect(name).toBeFocused();
  await expect(name).toHaveValue("😀".repeat(9));
  expect(count(calls, "POST /players")).toBe(0);
  await name.fill("か\u3099".repeat(8)); // eight once composed, as the server counts
  await page.getByRole("button", { name: "@Register" }).click();
  await expect.poll(() => count(calls, "POST /players")).toBe(1);
});

test("a form stays while its request runs and is not sent twice", async ({ page }) => {
  const calls = await stubApi(page, signedIn);
  let answer = (): void => {};
  const held = new Promise<void>((resolve) => (answer = resolve));
  let sent = 0;
  await page.route("**/sessions", async (route) => {
    sent++;
    await held;
    await route.fallback();
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#account-status")).toHaveText("Connecting…");
  await page.getByRole("button", { name: "@Log in" }).click();
  await page.getByRole("button", { name: "Register" }).click();
  await expect(page.locator("#login-form")).toBeVisible();
  answer();
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  expect(sent).toBe(1);
  expect(enterBodies(calls)).toHaveLength(1);
});

test("a password can be shown, and a form that is left hides it again", async ({ page }) => {
  await stubApi(page, signedIn);
  await page.goto("/");
  for (const [form, hint] of [["login", "current-password"], ["register", "new-password"]] as const) {
    if (form === "register") await page.getByRole("button", { name: "Register" }).click();
    const password = page.locator(`#${form}-password`);
    await expect(password).toHaveAttribute("autocomplete", hint);
    await expect(page.locator(`#${form}-username`)).toHaveAttribute("autocomplete", "username");
    await password.fill("correct horse battery");
    await page.locator(`#${form}-form`).getByLabel("Show password").check();
    await expect(password).toHaveAttribute("type", "text");
  }
  await page.getByRole("button", { name: "Back" }).click();
  await expect(page.locator("#login-password")).toHaveAttribute("type", "password");
  await expect(page.locator("#login-password")).toHaveValue("");
});

test("the chosen job tells what grows", async ({ page }) => {
  await stubApi(page, signedIn);
  await page.goto("/");
  await page.getByRole("button", { name: "Register" }).click();
  const job = page.getByLabel("Job");
  await expect(job).toHaveAccessibleDescription(/Grows quickly: HP, Defense\. Grows slowly: MP\./);
  await job.selectOption({ label: "僧侶" });
  await expect(page.locator("#register-job-growth")).toHaveText("Grows quickly: MP.");
});

test("an unknown registration outcome sends the player to log in instead of resending", async ({ page }) => {
  const calls = await stubApi(page, { ...signedIn, "POST /players": "abort" });
  await page.goto("/");
  await page.getByRole("button", { name: "Register" }).click();
  await page.locator("#register-username").fill("ゆうしゃ");
  await page.locator("#register-form").getByLabel("Password", { exact: true }).fill("correct horse battery");
  await page.getByRole("button", { name: "@Register" }).click();
  await expect(page.locator("#account-status")).toHaveText("Could not confirm the registration. Log in to check. Cannot reach the server.");
  await expect(page.locator("#login-username")).toHaveValue("ゆうしゃ");
  expect(count(calls, "POST /players")).toBe(1);
  await expect(page.locator("#register-form input[type=password]")).toHaveValue(""); // a left form keeps no password
});

const secret = "p2_sk_0123456789abcdef";
const held = { created_at: "2026-12-16T00:00:00Z", last_used_at: null };
const actions = "POST /api/v1/characters/char-1/actions";
const metadata = (token: typeof held | null): Reply => ({ status: 200, json: { token } });

/** The player's own home, which offers the command that issues the token. */
const home = town({
  scene: { kind: "facility", location_id: "home" },
  available_actions: [
    {
      action: "home_token_issue", verb: "", label: "とーくん", category: "home", style: "secondary", required_params: [],
      params_schema: { type: "object", additionalProperties: false, properties: { expires_at: { type: "string", format: "date-time", "x-source": "player" } }, required: [] },
    },
  ],
});
const atHome: Handlers = { ...signedIn, "GET /api/v1/characters/char-1/context": { status: 200, json: home } };
const enterPlay: Reply = { status: 200, json: { success: true, action: "presence_enter", result: {}, context: home } };
const issued: Reply = { status: 200, json: { success: true, action: "home_token_issue", result: { secret, created_at: held.created_at }, context: home } };
/** Opens or closes the play screen's menu, where the token is managed. */
const menu = (page: Page) => page.locator("#menu-toggle").click();
const issue = (page: Page) => inForm(page, "Issue API token").click();

test("a token issued at home is revealed once, copied only on request, and cleared on leaving", async ({ page, context: browser }) => {
  await browser.grantPermissions(["clipboard-read", "clipboard-write"]);
  const logs: string[] = [];
  page.on("console", (message) => logs.push(message.text()));
  const calls = await stubApi(page, { ...atHome, "GET /player/token": [metadata(null), metadata(held)], [actions]: [enterPlay, issued, issued, enterPlay] });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(inForm(page, "Issue API token")).toBeVisible();
  await expect(page.locator("#tokens")).toBeHidden(); // nothing to manage until a token is held

  await page.getByLabel("Expires (blank for never)").fill("2099-01-02T03:04");
  await issue(page);
  await expect(page.locator("#token-secret")).toHaveValue(secret);
  const sent = calls.filter((r) => r.method() === "POST" && r.url().endsWith("/actions")).at(-1)!.postDataJSON();
  expect(sent).toEqual({ action: "home_token_issue", params: { expires_at: await page.evaluate(() => new Date(2099, 0, 2, 3, 4).toISOString()) } });
  await expect(page.locator("#token-meta")).toContainText("last used never.");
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
  await menu(page);
  await expect(page.locator("#token-secret")).toHaveValue("");

  await issue(page);
  await expect(page.locator("#token-secret")).toHaveValue(secret);
  await menu(page);
  await logOut(page);
  await expect(page.locator("#token-secret")).toHaveValue(""); // leaving drops the secret
  await login(page, "ゆうしゃ", "");
  await menu(page);
  await expect(page.locator("#token-held")).toBeVisible();
  await expect(page.locator("#token-created")).toBeHidden();
});

test("a failed copy selects the token for a manual copy", async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", { value: { writeText: () => Promise.reject(new Error("denied")) } });
  });
  await stubApi(page, { ...atHome, [actions]: [enterPlay, issued] });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await issue(page);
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
  await stubApi(page, { ...atHome, [actions]: [enterPlay, issued] });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await issue(page);
  await page.getByRole("button", { name: "Copy" }).click();
  await page.getByRole("button", { name: "Done" }).click();
  await page.evaluate(() => (window as unknown as { finishCopy: () => void }).finishCopy());
  await page.evaluate(() => new Promise((resolve) => setTimeout(resolve, 0))); // let the copy settle
  await expect(page.locator("#token-status")).toHaveText("");
  await expect(page.locator("#token-secret")).not.toBeFocused();
});

test("a lost reissue is never resent and hides the secret it may have replaced", async ({ page }) => {
  const calls = await stubApi(page, { ...atHome, "GET /player/token": [metadata(null), metadata(held)], [actions]: [enterPlay, issued, "abort"] });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await issue(page);
  await expect(page.locator("#token-secret")).toHaveValue(secret);
  await menu(page);
  await issue(page);
  await expect(page.locator("#play-status")).toHaveText("Could not confirm the result of the command. Cannot reach the server.");
  await expect(page.locator("#token-created")).toBeHidden();
  await expect(page.locator("#token-held")).toBeVisible(); // what is held now can be revoked
  expect(count(calls, actions)).toBe(3);
});

test("a held token can be revoked from any scene, asleep too, until the server confirms it", async ({ page }) => {
  const calls = await stubApi(page, {
    ...signedIn,
    "GET /api/v1/characters/char-1/context": { status: 200, json: town({ character: { is_sleeping: true }, scene: { kind: "activity", location_id: "sleep" } }) },
    "GET /player/token": metadata(held),
    "DELETE /player/token": [{ status: 500, json: { error: { code: "INTERNAL_SERVER_ERROR", message: "Internal server error." } } }, "abort", { status: 204 }],
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  const revoke = page.getByRole("button", { name: "Revoke" });
  await menu(page);

  await revoke.click();
  await expect(page.locator("#token-status")).toHaveText("Could not revoke the token. Please reload in a moment.");
  await revoke.click();
  await expect(page.locator("#token-status")).toHaveText("Could not revoke the token. Cannot reach the server.");
  await revoke.click();
  await expect(page.locator("#tokens")).toBeHidden();
  expect(count(calls, "DELETE /player/token")).toBe(3);
});

test("an ended session while checking the token signs out", async ({ page }) => {
  await stubApi(page, { ...signedIn, "GET /player/token": { status: 401, json: { error: { code: "INVALID_SESSION", message: "Invalid session." } } } });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#account-status")).toHaveText("Your login has expired. Please log in again.");
  await expect(page.locator("#login-form")).toBeVisible();
});

test("a failed token check is reported and can be repeated", async ({ page }) => {
  await stubApi(page, {
    ...signedIn,
    "GET /player/token": [{ status: 503, json: { error: { code: "MAINTENANCE_MODE", message: "x" } } }, metadata(held)],
  });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.locator("#token-status")).toHaveText("Could not check your API token. The game is under maintenance.");
  await menu(page);
  await page.getByRole("button", { name: "Check again" }).click();
  await expect(page.getByRole("button", { name: "Revoke" })).toBeVisible();
  await expect(page.locator("#token-status")).toHaveText("");
  await expect(page.getByRole("button", { name: "Check again" })).toBeHidden();
});

test("a failed token check after issuing keeps a way to repeat it, also once the secret is dismissed", async ({ page }) => {
  await stubApi(page, { ...atHome, "GET /player/token": [metadata(null), { status: 503, json: { error: { code: "MAINTENANCE_MODE", message: "x" } } }, metadata(held)], [actions]: [enterPlay, issued] });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await issue(page);
  await expect(page.locator("#token-status")).toHaveText("Could not check your API token. The game is under maintenance.");
  await page.getByRole("button", { name: "Done" }).click();
  await page.getByRole("button", { name: "Check again" }).click();
  await expect(page.getByRole("button", { name: "Revoke" })).toBeVisible();
});

test("a token check answered late does not undo a newer one", async ({ page }) => {
  await stubApi(page, { ...atHome, "GET /player/token": metadata(held), [actions]: [enterPlay, issued] });
  let answerFirst = (): void => {};
  await page.route(
    "**/player/token",
    async (route) => {
      await new Promise<void>((resolve) => (answerFirst = resolve));
      await route.fulfill({ json: { token: null } });
    },
    { times: 1 },
  );
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await issue(page);
  await expect(page.getByRole("button", { name: "Revoke" })).toBeVisible();
  const late = page.waitForResponse((r) => r.url().endsWith("/player/token"));
  answerFirst();
  await (await late).finished();
  await page.evaluate(() => new Promise((resolve) => setTimeout(resolve, 50))); // let the page handle it
  await expect(page.getByRole("button", { name: "Revoke" })).toBeVisible();
});

test("logging out is offered beside the scene's commands, asleep or waiting too, but not in a battle or Casino room", async ({ page }) => {
  const lobby = { room_name: "たんけん", mode: "calm", actors: [], kick_targets: [] };
  const observed: [offered: boolean, overrides: NonNullable<Parameters<typeof town>[0]>][] = [
    [false, { scene: { kind: "activity", location_id: "casino" } }],
    [true, { character: { is_sleeping: true }, scene: { kind: "activity", location_id: "sleep", data: { activities: [] } } }],
    [false, { scene: { kind: "subject", location_id: "spectate", data: { operations: [], lobby } } }],
    [true, { character: { action_wait_ms: 60_000 } }],
  ];
  await stubApi(page, { ...signedIn, "GET /api/v1/characters/char-1/context": observed.map(([, o]) => ({ status: 200, json: town({ ...o, scene: { title: "", ...o.scene } }) })) });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  const logout = page.getByRole("region", { name: "Commands" }).getByRole("button", { name: "Log out" });
  await openName(page, "More");
  await expect(logout).toBeVisible();
  for (const [offered] of observed) {
    const read = page.waitForResponse((r) => r.url().endsWith("/context"));
    await page.locator("#play-reload").click();
    await read;
    await expect(page.locator("#names").getByRole("button", { name: "More" })).toBeVisible({ visible: offered });
    if (offered) await openName(page, "More");
    await expect(logout).toBeVisible({ visible: offered });
  }
});
