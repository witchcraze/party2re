// Type probes for the generated Gateway bindings; checked by `npm run typecheck`, never executed.
import { runAction, sceneAt, type ActionSuccess, type Scene } from "../src/api/client";
import type { components } from "../src/api/schema.gen";
import type en from "../src/locales/en.json";
import type ja from "../src/locales/ja.json";
import type { SceneViews } from "../src/scenes";
import type { ResultViews } from "../src/scenes/results";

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

// Every published Gateway command has an English label.
type CommandID = keyof components["schemas"]["GatewayActionParams"];
export const commandsLabelled: `action.${CommandID}` extends keyof typeof en ? true : never = true;
// @ts-expect-error a command missing from en.json fails
export const missingCommandLabel: `action.${CommandID}` extends Exclude<keyof typeof en, "action.bank_deposit"> ? true : never = true;

// Scene data follows the published kind and location_id branches.
export function sceneProbes(scene: Scene): void {
  if (sceneAt(scene, "facility", ["bank"])) {
    const bank: components["schemas"]["BankSceneData"] = scene.data;
    // @ts-expect-error a location's data is not another's
    const depot: components["schemas"]["DepotSceneData"] = scene.data;
    void [bank, depot];
  }
  if (sceneAt(scene, "subject", ["quest"])) {
    const quest: components["schemas"]["QuestSelectedSceneData"] = scene.data;
    void quest;
  }
  // A kind-only branch covers locations no branch names.
  if (sceneAt(scene, "activity", ["sleep"])) {
    const activity: components["schemas"]["ActivitySceneData"] = scene.data;
    void activity;
  }
  // A mix of named and unnamed locations keeps both variants.
  if (sceneAt(scene, "activity", ["casino", "sleep"])) {
    // @ts-expect-error the location may be sleep
    const casino: "casino" = scene.location_id;
    void casino;
  }
  // @ts-expect-error a facility location's data does not belong to its subject scene
  if (sceneAt(scene, "subject", ["bank"])) void (scene.data satisfies components["schemas"]["BankSceneData"]);
}

// Every published scene needs an entry in the view registry.
// @ts-expect-error a scene left out fails
export const missingView: SceneViews = {} as Omit<SceneViews, "facility/bank">;
// A destination OpenAPI does not name would fall to "facility/*" unnoticed; the Auction venue has no data of its own.
export const destinationsViewed: `facility/${Exclude<Destination, "town" | "auction">}` extends keyof SceneViews ? true : never = true;

// Every published action result needs an explicit logged/shown choice.
// @ts-expect-error an action result left out fails
export const missingResult: ResultViews = {} as Omit<ResultViews, "npc_inspect">;
