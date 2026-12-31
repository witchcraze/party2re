import type { components } from "../api/schema.gen";
import type { Bound, Offer, Pick } from "../command";
import type { Language } from "../i18n";
import { viewOf } from "../scenes";
import type { Outcome } from "../scenes/run";

export type Schemas = components["schemas"];
export type Context = Schemas["PlayerContextResponse"];
export type Action = Schemas["ContextAction"];
export type Notice = { key: string; fallback?: string };

/** A command name and what it opens. A command without inputs opens nothing: its name acts. */
export type Tab = { key: string; text: string; actions: Action[]; nodes: HTMLElement[]; act?: () => void };

export const forms = new Map<string, { from: string; node: HTMLElement | undefined }>(); // drawn controls with what they were drawn from, so that a refresh keeps what was filled in
export const sources = new WeakMap<Offer, Action>(); // which offered command each of the box's commands is

export const offerOf = (id: string) => play.context?.available_actions.find((a) => a.action === id);

/** Seconds left on a countdown observed at receivedAt. */
export const left = (seconds: number) => Math.max(0, Math.ceil(seconds - (Date.now() - play.receivedAt) / 1000));

export const waitOf = (observed: Context) => Math.max(observed.character.action_wait_ms / 1000, viewOf(observed.scene).wait?.(observed.scene) ?? 0);

/** What the play view knows and its parts share. */
export const play = {
  characterId: undefined as string | undefined,
  context: undefined as Context | undefined,
  receivedAt: 0, // when context arrived; countdowns run from here
  epoch: 0, // bumped on close, so a response for a left view changes nothing
  busy: false,
  refreshing: false, // only the screen is being read again, so an Enter is kept instead of lost
  awaiting: undefined as string | undefined, // the text that Enter was for
  held: false, // the account is signing out; background reads wait
  missed: false, // a deadline read came due while held
  ended: false, // a read found the session ended while held; the logout's own result decides whether that is reported
  notice: [] as Notice[],
  refreshEvery: 0, // the chosen 更新 interval in seconds
  refreshAt: 0, // when the next automatic GET is due; each new context restarts it, as a page load did
  poll: undefined as ReturnType<typeof setTimeout> | undefined,
  tabs: [] as Tab[], // the command names of the drawn scene
  facts: [] as HTMLElement[], // what the place says about itself, above whatever is open
  pager: [] as HTMLElement[], // turns the pages of the place's own lists
  open: undefined as string | undefined, // the opened name's key; kept while the action wait hides it
  opening: undefined as { key: string; text: string } | undefined, // what pressing a command's name wrote
  offered: undefined as string | undefined, // what the drawn controls were built from; unset to rebuild them
  outcome: undefined as Outcome | undefined, // the last command's own result
  commandsHere: [] as Offer[], // what the box can run now
  bound: undefined as Bound | undefined, // what was chosen from a list for the text in the box
  pressed: "", // what a press last wrote, which the next one may replace
  beside: undefined as { text: string; picks: Pick[]; of?: string } | undefined, // what else can be done with the person just pressed, or given to the command (of) just pressed
  asked: undefined as Action | undefined, // the command whose form the box opened
  lastSent: "",
  waitFull: 0, // the action wait when context arrived, which the gauge fills over
  language: "en" as Language,
  render: (): void => {},
  sessionEnded: (): void => {},
};
