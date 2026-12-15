import createClient from "openapi-fetch";
import type { components, paths } from "./schema.gen";

type Schemas = components["schemas"];

/** Same-origin bindings for every published operation. */
export const api = createClient<paths>();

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
