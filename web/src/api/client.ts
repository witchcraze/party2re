import createClient from "openapi-fetch";
import type { components, paths } from "./schema.gen";

type Schemas = components["schemas"];

/** Same-origin bindings for every published operation. */
export const api = createClient<paths>();

// The session secret lives only in this module: never in storage, logs or the DOM, so a reload signs out.
let session: string | undefined;

export function setSession(token: string | undefined): void {
  session = token;
}

api.use({
  onRequest({ request }) {
    if (session) request.headers.set("Authorization", `Bearer ${session}`);
  },
});

/** The machine-readable error code from a structured (`{error: {code}}`) error body. */
function errorCode(body: unknown): string | undefined {
  if (typeof body !== "object" || body === null) return undefined;
  const { error } = body as { error?: unknown };
  if (typeof error !== "object" || error === null) return undefined;
  const { code } = error as { code?: unknown };
  return typeof code === "string" ? code : undefined;
}

/** A failed request names a dictionary key; status and body are absent when no response arrived. */
export type Failure = { ok: false; key: string; status?: number; body?: unknown; /** Seconds a refused caller is asked to wait. */ retryAfter?: number };

/** A 5xx, or no response at all, leaves a mutation's outcome unknown, except maintenance, which answers before anything runs. */
export function outcomeUnknown(failure: Failure): boolean {
  return failure.status === undefined || (failure.status >= 500 && failure.key !== "error.MAINTENANCE_MODE");
}

/** Runs one request, turning every failure (including network errors and unreadable bodies) into a Failure. */
export async function call<T>(request: () => Promise<{ data?: T; error?: unknown; response: Response }>): Promise<{ ok: true; data: T } | Failure> {
  try {
    const { data, error, response } = await request();
    if (response.ok) return { ok: true, data: data as T };
    // A non-JSON error body (such as a proxy's HTML 502) arrives as a string.
    const code = errorCode(error);
    // A proxy may refuse without saying for how long; the server counts by the minute.
    const named = Number(response.headers.get("Retry-After"));
    const retryAfter = response.status !== 429 ? undefined : named > 0 ? Math.min(named, 3600) : 60;
    return { ok: false, key: code ? `error.${code}` : `error.http.${response.status}`, status: response.status, body: error, retryAfter };
  } catch (err) {
    return { ok: false, key: err instanceof TypeError ? "error.network" : "error.unknown" };
  }
}

export type Scene = Schemas["SceneSnapshot"];
type Named<K, L> = Extract<Scene, { kind: K; location_id: L }>;
// A kind's variant with location_id: string covers every location no variant names.
type Unnamed<K> = Scene extends infer S ? (S extends { kind: K; location_id: infer I } ? (string extends I ? S : never) : never) : never;
/** The published scene variant for a kind and each location, resolved one location at a time. */
export type SceneAt<K extends Scene["kind"], L extends string> = L extends string ? ([Named<K, L>] extends [never] ? Unnamed<K> : Named<K, L>) : never;

/** Narrows a scene to its published variant, so its data is typed. */
export function sceneAt<K extends Scene["kind"], L extends string>(scene: Scene, kind: K, locations: readonly L[]): scene is SceneAt<K, L> {
  return scene.kind === kind && (locations as readonly string[]).includes(scene.location_id);
}

export type ActionParams = Schemas["GatewayActionParams"];
export type ActionResults = Schemas["GatewayActionResults"];
export type ActionSuccess<A extends keyof ActionResults> = Omit<Schemas["CharacterActionSuccess"], "action" | "result"> & {
  action: A;
  result: ActionResults[A];
};

/** Runs a Gateway command whose params and result follow its ActionID's OpenAPI condition. */
export async function runAction<A extends keyof ActionParams & keyof ActionResults>(
  characterId: string,
  action: A,
  ...[params]: undefined extends ActionParams[A] ? [params?: ActionParams[A]] : [params: ActionParams[A]]
) {
  const response = await api.POST("/api/v1/characters/{id}/actions", {
    params: { path: { id: characterId } },
    // The published request schema states these per-action params only as a condition.
    body: { action, params: params as Schemas["CharacterActionRequest"]["params"] },
  });
  return response as Omit<typeof response, "data"> & { data?: ActionSuccess<A> };
}
