import type { components } from "../api/schema.gen";
import type { Bound, Offer, Pick } from "../command";
import type { Language } from "../i18n";
import { viewOf } from "../scenes";
import type { Outcome } from "../scenes/results";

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

/** Seconds until the character can act again, by the action wait or the run's pace. */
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
  lift: undefined as ReturnType<typeof setTimeout> | undefined, // draws the end of a wait that no read follows
  tabs: [] as Tab[], // the command names of the drawn scene
  facts: [] as HTMLElement[], // what the place says about itself, above whatever is open
  pager: [] as HTMLElement[], // turns the pages of the place's own lists
  open: undefined as string | undefined, // the opened name's key
  leftAt: undefined as { key: string | undefined; top: number } | undefined, // the open list and its scroll position, while choices stand in its place
  now: undefined as string | undefined, // the command that something here waited for when last drawn
  opening: undefined as { key: string; text: string } | undefined, // what pressing a command's name wrote
  offered: undefined as string | undefined, // what the drawn controls were built from; unset to rebuild them
  outcome: undefined as Outcome | undefined, // the last command's own result
  commandsHere: [] as Offer[], // what the box can run now
  bound: undefined as Bound | undefined, // what was chosen from a list for the text in the box
  pressed: "", // what a press last wrote, which the next one may replace
  beside: undefined as { text: string; picks: Pick[]; of?: string } | undefined, // what else can be done with the person just pressed, or given to the command (of) just pressed
  asked: undefined as Action | undefined, // the command whose form the box opened
  lastSent: "",
  waits: new Set<string>(), // the offered commands that can be chosen now and run once the wait is over
  settling: undefined as ReturnType<typeof setTimeout> | undefined, // runs while a second press of the button that sent the last command may still come
  waitFull: 0, // the action wait when context arrived, which the gauge fills over
  language: "en" as Language,
  render: (): void => {},
  sessionEnded: (): void => {},
};

/** Whether the command is refused until the wait is over, as is one that only the last result offers. */
export const resting = (action: string) => play.context !== undefined && left(waitOf(play.context)) > 0 && (play.waits.has(action) || !offerOf(action));

// What only writes into the box can be prepared at any time, so it sends nothing.
const senders = new WeakMap<Element, () => string | undefined>();

/** Notes which command a press of the button sends by itself. */
export function sending<T extends HTMLElement>(node: T, command: () => string | undefined): T {
  senders.set(node, command);
  return node;
}

/** The command that a press of the button sends by itself. */
export const sentBy = (node: Element): string | undefined => senders.get(node)?.();
