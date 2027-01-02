// Shared API stubs and fixtures for browser tests.
import { expect, type Page, type Request, type Route } from "@playwright/test";
import spec from "../../docs/api/openapi.json" with { type: "json" };
import type { components } from "../src/api/schema.gen";

type Character = components["schemas"]["CharacterResponse"];
export type Context = components["schemas"]["PlayerContextResponse"];

export const token = "secret-session-token";

export const hero: Character = {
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

/** A town observation; tests override what they exercise. */
// Fixtures give only the scene data a test reads.
type SceneOverrides = Omit<Partial<Context["scene"]>, "data"> & { data?: unknown };

export function town(overrides: { character?: Partial<Context["character"]>; scene?: SceneOverrides } & Partial<Omit<Context, "character" | "scene">> = {}): Context {
  const { character, scene, ...rest } = overrides;
  return {
    character: {
      id: "char-1",
      name: hero.name,
      job_id: "job-06",
      job_name: "魔法使い",
      icon: "",
      icon_url: "",
      level: 3,
      sp: 0,
      hp: 7,
      max_hp: 11,
      mp: 12,
      max_mp: 12,
      gold: 120,
      attack: 18,
      defense: 16,
      agility: 9,
      tired: 0,
      is_dead: false,
      is_sleeping: false,
      action_wait_ms: 0,
      held: { weapon: null, armor: null, item: null },
      ...character,
    },
    scene: {
      location_id: "town",
      title: "交流広場",
      bgimg: "",
      bgimg_url: "",
      dialogue: "",
      kind: "town",
      data: { destinations: [{ id: "bank", title: "銀行", enter_params: { destination: "bank" } }], page: { mode: "offset", offset: 0, limit: 20, next: null } },
      support: { observation: "controls", actions: [] },
      place_log: [],
      members: [],
      ...scene,
    } as Context["scene"],
    ongoing_actions: [],
    available_actions: [],
    ...rest,
  };
}

const context = town();

export type Reply = { status: number; json?: unknown; body?: string; headers?: Record<string, string> } | "abort";
export type Handlers = Record<string, Reply | Reply[]>; // "METHOD path" → replies in order; the last repeats

/** The images' list where a test gives none: the background, a person and a foe that is large as a boss. */
const assetImages = {
  bg_park: { version: "b1", display: "background" },
  chr_006: { version: "c1", display: "person" },
  mon_002: { version: "m1", display: "small", boss_display: "large" },
};

/** Stubs every API route; unexpected calls fail the test instead of reaching a server. */
export async function stubApi(page: Page, handlers: Handlers): Promise<Request[]> {
  const calls: Request[] = [];
  await page.route("**/assets/images/**", (route) => route.fulfill({ contentType: "image/svg+xml", body: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 9"><path d="M0 0h16v9H0z"/></svg>` }));
  const queues = new Map(Object.entries(handlers).map(([key, reply]) => [key, Array.isArray(reply) ? [...reply] : [reply]]));
  const handle = async (route: Route) => {
    const request = route.request();
    const key = `${request.method()} ${new URL(request.url()).pathname}`;
    if (key === "GET /api/v1/asset-images" && !(key in handlers)) return route.fulfill({ json: { images: assetImages } });
    calls.push(request);
    const queue = queues.get(key);
    if (!queue) return route.fulfill({ status: 599, json: { error: `unexpected ${key}` } });
    const reply = queue.length > 1 ? queue.shift()! : queue[0]!;
    if (reply === "abort") return route.abort();
    return route.fulfill({ status: reply.status, headers: reply.headers, json: reply.json, body: reply.body, contentType: reply.body ? "text/html" : undefined });
  };
  await page.route("**/api/**", handle);
  await page.route("**/players", handle);
  await page.route("**/players/**", handle);
  await page.route("**/sessions", handle);
  await page.route("**/player/token", handle);
  return calls;
}

export function presence(online_count: number, login_limit = 999): Reply {
  return { status: 200, json: { observed_at: "2026-12-15T00:00:00Z", online_count, login_limit, characters: [] } };
}

export const signedIn: Handlers = {
  "GET /api/v1/presence": presence(0),
  "POST /sessions": { status: 201, json: { id: token, player_id: "player-1", expires_at: "2026-12-16T00:00:00Z" } },
  "GET /players/me/character": { status: 200, json: hero },
  "POST /api/v1/characters/char-1/actions": { status: 200, json: { success: true, action: "presence_enter", result: {}, context } },
  "GET /api/v1/characters/char-1/context": { status: 200, json: context },
  "DELETE /sessions": { status: 204 },
  "GET /player/token": { status: 200, json: { token: null } },
};

export const count = (calls: Request[], key: string) => calls.filter((r) => `${r.method()} ${new URL(r.url()).pathname}` === key).length;
export const enterBodies = (calls: Request[]) =>
  calls.filter((r) => r.url().endsWith("/actions")).map((r) => r.postDataJSON() as { action: string; params: unknown });

export async function login(page: Page, username: string, message: string): Promise<void> {
  const form = page.locator("#login-form");
  await form.getByLabel("Player").fill(username);
  await form.getByLabel("Password", { exact: true }).fill("correct horse battery");
  await form.getByLabel("Message").fill(message);
  await page.getByRole("button", { name: "@Log in" }).click();
}

export type Action = Context["available_actions"][number];

type Declared = { "x-source"?: unknown; "x-current"?: string; items?: { properties?: Record<string, Declared> } };
type Params = { properties?: Record<string, Declared>; required?: string[]; allOf?: unknown[] };
type Command = { if: { properties: { action: { const: string } } }; then: { properties: { params?: Params } } };
const published = new Map((spec.components.schemas.CharacterActionRequest.allOf as unknown as Command[]).map((c) => [c.if.properties.action.const, c.then.properties.params ?? {}]));

/** The input with the source and current value the published schema declares for it. */
function withSource(property: object, source?: Declared): object {
  const line = (property as Declared).items?.properties;
  const items = line && { items: { ...(property as { items: object }).items, properties: Object.fromEntries(Object.entries(line).map(([name, p]) => [name, withSource(p, source?.items?.properties?.[name])])) } };
  return { ...(source?.["x-source"] !== undefined && { "x-source": source["x-source"] }), ...(source?.["x-current"] && { "x-current": source["x-current"] }), ...property, ...items };
}

/** A command offered with the whole schema published for it. */
export function offerAll(action: string, label: string, template?: Record<string, unknown>): Action {
  const { properties, required } = published.get(action)!;
  return offer(action, label, properties, required, template);
}

/** An offer in the navigation category, whose buttons run at one press; typed.spec.ts sets the others. */
export function offer(action: string, label: string, properties: Record<string, unknown> = {}, required: string[] = [], template?: Record<string, unknown>): Action {
  const params = published.get(action);
  return {
    action,
    verb: "",
    label,
    category: "navigation",
    style: "secondary",
    required_params: required,
    params_schema: { type: "object", additionalProperties: false, properties: Object.fromEntries(Object.entries(properties).map(([name, p]) => [name, withSource(p as object, params?.properties?.[name])])), required, ...(params?.allOf && { allOf: params.allOf }) },
    ...(template && { params_template: template }),
  };
}

export const enter = offer("scene_enter", "施設を選ぶ", { destination: { type: "string", enum: ["bank", "home"] } }, ["destination"]);
export const say = offer("place_say", "発言する", { text: { type: "string", minLength: 1 } }, ["text"]);
export const back = offer("scene_back", "戻る");
export const markup = `<img src=x onerror="window.pwned=1">`;

/** The same place during the action wait: everything stays offered, and what the server would refuse is marked. */
export const waiting = (context: Context, ms = 60_000): Context => ({
  ...context,
  character: { ...context.character, action_wait_ms: ms },
  available_actions: context.available_actions.map((a) => (["place_say", "rescue_request", "home_wake", "presence_enter", "presence_refresh"].includes(a.action) ? a : { ...a, waits: true })),
});

export const plaza = town({
  character: {
    action_wait_ms: 3000,
    held: {
      weapon: { instance_id: "w", definition_id: "wea-1", name: "こんぼう", custom_name: "", enhancement_level: 0, quantity: 1 },
      armor: { instance_id: "a", definition_id: "arm-1", name: "ぬののふく", custom_name: "My<b>Coat</b>", enhancement_level: 0, quantity: 1 },
      item: null,
    },
  },
  scene: {
    members: [
      { kind: "npc", name: "@ガイド", color: "#ffff00", icon: "", icon_url: "", aura_effect: 0 },
      { kind: "character", name: markup, color: "red;background:url(javascript:1)", icon: "", icon_url: "javascript:window.pwned=1", aura_effect: 0 },
    ],
    place_log: [
      { occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "character", name: markup, color: "red;background:url(javascript:1)", text: markup, private: false },
      { occurred_at: "2026-12-16T00:00:00Z", speaker_kind: "character", name: "ないしょ", color: "#ff0000", text: "こんにちは", private: true },
    ],
  },
  available_actions: [enter, say],
});

export const bank = town({ scene: { location_id: "bank", kind: "facility", title: "銀行", dialogue: "いらっしゃい", speaker: { name: "銀行員", icon: "" }, data: {} }, available_actions: [back] });

/** The quest list with nothing listed; tests override the rows they exercise. */
export const questList = { stages: [], modes: ["normal" as const], challenge_stages: [], dungeon_stages: [], match_stages: [], parties: [], runs: [], sealing_rooms: [], arenas: [], guild_battles: [] };

export const actionKey = "POST /api/v1/characters/char-1/actions";
export const contextKey = "GET /api/v1/characters/char-1/context";
export const entered = (context: Context): Reply => ({ status: 200, json: { success: true, action: "presence_enter", result: {}, context } });
export const commands = (calls: Request[]) =>
  calls
    .filter((r) => r.url().endsWith("/actions"))
    .map((r) => r.postDataJSON() as { action: string; params: unknown })
    .filter((body) => body.action !== "presence_enter");

/** Signs in and enters with the given observation; later replies follow it in order. */
export async function play(page: Page, context: Context, handlers: Handlers = {}): Promise<Request[]> {
  const later = handlers[actionKey];
  const calls = await stubApi(page, { ...signedIn, ...handlers, [actionKey]: [entered(context), ...(later ? [later].flat() : [])] });
  await page.goto("/");
  await login(page, "ゆうしゃ", "");
  await expect(page.getByRole("heading", { name: "Playing" })).toBeVisible();
  return calls;
}

/** The battle's command as the server offers it: each operation goes by its own name, and a press writes it. */
export const moves = (action: Action): Action => ({ ...action, verb: "{operation}", category: "adventure" });

/** Presses one of the battle's moves and sends what that wrote. */
export async function move(page: Page, name: string): Promise<void> {
  await page.locator("#actions").getByRole("button", { name, exact: true }).click();
  await page.locator("#say [type=submit]").click();
}

/** Opens a command by its name, which puts its choices or its form in sight. */
export const openName = (page: Page, name: string) => page.locator("#names").getByRole("button", { name, exact: true }).click();
/** The opened command's own button; its name in the row above may read the same. */
export const inForm = (page: Page, name: string) => page.locator("#actions").getByRole("button", { name });

export async function logOut(page: Page): Promise<void> {
  await openName(page, "More");
  await page.getByRole("button", { name: "Log out" }).click();
}

/** Presses a control of the play screen's menu, opening the menu first where the play screen holds it. */
export async function inMenu(page: Page, act: () => Promise<unknown>): Promise<void> {
  const toggle = page.locator("#menu-toggle");
  const inside = await toggle.isVisible();
  if (inside) await toggle.click();
  await act();
  if (inside && (await toggle.isVisible()) && (await toggle.getAttribute("aria-expanded")) === "true") await toggle.click();
}

/** Uses the language switch, which is hidden from players. */
export const speakIn = (page: Page, name: "日本語" | "English") => page.locator("[data-language]", { hasText: name }).dispatchEvent("click");
/** What a player's browser starts with; the other tests start in English. */
export const japanese = { storageState: { cookies: [], origins: [] } };
