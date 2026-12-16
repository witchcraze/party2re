// Type probes for the generated Gateway bindings; checked by `npm run typecheck`, never executed.
import { runAction, type ActionSuccess } from "../src/api/client";
import type { components } from "../src/api/schema.gen";
import type en from "../src/locales/en.json";
import type ja from "../src/locales/ja.json";

export async function probes(id: string): Promise<void> {
  // Conditional params are enforced per ActionID.
  await runAction(id, "bank_deposit", { amount: 1 });
  // @ts-expect-error required params cannot be omitted
  await runAction(id, "bank_deposit");
  // @ts-expect-error params keep their schema types
  await runAction(id, "bank_deposit", { amount: "1" });
  // @ts-expect-error unknown params are rejected
  await runAction(id, "bank_deposit", { amount: 1, note: "x" });
  // @ts-expect-error the path identifies the actor
  await runAction(id, "bank_deposit", { amount: 1, character_id: "other" });
  // @ts-expect-error an unpublished ActionID has no binding
  await runAction(id, "no_such_action");
  await runAction(id, "player_inspect");

  // The result schema follows the ActionID.
  const { data } = await runAction(id, "player_inspect", { target_character_name: "x" });
  if (data) {
    const inspection: components["schemas"]["PlayerInspection"] = data.result;
    const known: ActionSuccess<"player_inspect"> = data;
    // @ts-expect-error results of other actions are not interchangeable
    const screenshot: components["schemas"]["ScreenshotResult"] = data.result;
    void [inspection, known, screenshot];
  }
}

// Every published destination has a name in both dictionaries.
type Destination = components["schemas"]["SceneDestination"]["enter_params"]["destination"];
export const destinationsNamed: `destination.${Destination}` extends keyof typeof en & keyof typeof ja ? true : never = true;
