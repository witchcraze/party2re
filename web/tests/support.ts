// Shared API stubs and fixtures for browser tests.
import type { Page, Request, Route } from "@playwright/test";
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
      data: { destinations: [{ id: "bank", title: "銀行", supported: true, enter_params: { destination: "bank" } }], page: { mode: "offset", offset: 0, limit: 20, next: null } },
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

export type Reply = { status: number; json?: unknown; body?: string } | "abort";
export type Handlers = Record<string, Reply | Reply[]>; // "METHOD path" → replies in order; the last repeats

/** Stubs every API route; unexpected calls fail the test instead of reaching a server. */
export async function stubApi(page: Page, handlers: Handlers): Promise<Request[]> {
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
  await page.route("**/player/tokens", handle);
  await page.route("**/player/tokens/**", handle);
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
  "GET /player/tokens": { status: 200, json: { tokens: [] } },
};

export const count = (calls: Request[], key: string) => calls.filter((r) => `${r.method()} ${new URL(r.url()).pathname}` === key).length;
export const enterBodies = (calls: Request[]) =>
  calls.filter((r) => r.url().endsWith("/actions")).map((r) => r.postDataJSON() as { action: string; params: unknown });

export async function login(page: Page, username: string, message: string): Promise<void> {
  const form = page.locator("#login-form");
  await form.getByLabel("Player").fill(username);
  await form.getByLabel("Password").fill("correct horse battery");
  await form.getByLabel("Message").fill(message);
  await page.getByRole("button", { name: "@Log in" }).click();
}
