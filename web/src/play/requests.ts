import { api, call, type Failure, outcomeUnknown } from "../api/client";
import { readImages, wear } from "../images";
import { visited } from "../scenes/moves";
import { viewOf } from "../scenes";
import type { Outcome } from "../scenes/results";
import { tokenIssued } from "../tokens";
import { box, renderBox, submitBox, write } from "./box";
import { openMenu } from "./names";
import { type Context, forms, left, type Notice, play, type Schemas, waitOf } from "./state";

export function accept(next: Context): void {
  const unfinished = play.context ? left(waitOf(play.context)) : 0;
  // Kept apart, so that the end of a wait changes no offer and redraws nothing.
  play.waits = new Set(next.available_actions.flatMap(({ action, waits }) => (waits ? [action] : [])));
  for (const offered of next.available_actions) delete offered.waits;
  play.context = next;
  wear(next.theme);
  play.receivedAt = Date.now();
  if (!unfinished || waitOf(next) > unfinished + 1) play.waitFull = waitOf(next); // a refresh during a wait keeps its gauge
  play.refreshAt = play.receivedAt + readEvery() * 1000;
  schedule();
  void readImages(() => play.render()); // again after a failure at the start
}

/** Seconds between automatic reads: the chosen interval, else a short one where others act meanwhile, else none. */
export const readEvery = (): number => play.refreshEvery || (play.context && viewOf(play.context.scene).shared?.(play.context.scene, play.context.character) ? 5 : 0);

/** Reads by GET at the sleep deadline or the action wait's end. Sleep waits for an explicit Wake. */
function schedule(): void {
  clearTimeout(play.poll);
  const delays = play.context!.ongoing_actions.filter((a) => !a.is_ready).map((a) => a.remaining_seconds + 1);
  // What others did meanwhile is read when the character can act again.
  if (play.context!.character.action_wait_ms > 0) delays.push(play.context!.character.action_wait_ms / 1000 + 0.1);
  if (delays.length) play.poll = setTimeout(due, Math.min(...delays) * 1000);
  clearTimeout(play.lift);
  const wait = waitOf(play.context!);
  if (wait > 0) play.lift = setTimeout(() => play.render(), wait * 1000 + 150); // after that read has begun, which draws it as well
}

function due(): void {
  if (play.held) play.missed = true;
  else if (!play.busy) void refresh();
}

/** Runs one request for the open view; undefined means the view closed or the session ended. */
async function run<T>(request: () => Promise<{ data?: T; error?: unknown; response: Response }>): Promise<{ ok: true; data: T } | Failure | undefined> {
  const current = play.epoch;
  play.busy = true;
  play.render();
  const result = await call(request);
  if (current !== play.epoch) return undefined;
  play.busy = false;
  if (!result.ok && result.status === 401) {
    // A pending logout can revoke the session before this response; a successful logout reports no expiry.
    if (play.held) play.ended = true;
    else play.sessionEnded();
    return undefined;
  }
  // A read missed during a logout that failed meanwhile runs after this one, unless a new context reschedules it.
  if (play.missed && !play.held) {
    play.missed = false;
    clearTimeout(play.poll);
    play.poll = setTimeout(due);
  }
  return result;
}

/** Reads context by GET only, keeping the given notice: the recovery for every command without a refreshed context. */
async function reload(keep: Notice[] = [], keepOutcome = false): Promise<boolean> {
  const id = play.characterId!;
  const result = await run(() => api.GET("/api/v1/characters/{id}/context", { params: { path: { id } } }));
  if (!result) return false;
  if (result.ok) {
    if (!keepOutcome) play.outcome = undefined;
    accept(result.data);
  }
  play.notice = result.ok ? keep : [...keep, { key: "account.contextFailed" }, { key: result.key }];
  if (!result.ok && result.retryAfter !== undefined) {
    // Nothing that was sent is sent again.
    clearTimeout(play.poll);
    play.poll = setTimeout(due, result.retryAfter * 1000);
    play.refreshAt = Math.max(play.refreshAt, Date.now() + result.retryAfter * 1000); // the chosen interval waits as well
    play.notice = [...keep.filter(({ key }) => key !== result.key), { key: "account.contextFailed" }, { key: "play.reloadSoon" }];
  }
  play.render();
  return result.ok;
}

let watched: Context | undefined; // the screen that a reading of what others did is under way for

/** Reads what others did, one reading at a time however slow. Unlike a refresh it disables nothing and keeps the last result and notice; its reply is dropped when a command or another read overtook it, or when it would redraw a button under the finger. */
export async function watch(): Promise<void> {
  const { epoch, context, characterId } = play;
  if (watched === context) return;
  watched = context;
  const result = await call(() => api.GET("/api/v1/characters/{id}/context", { params: { path: { id: characterId! } } }));
  if (watched === context) watched = undefined;
  if (epoch !== play.epoch || context !== play.context || play.busy || document.querySelector("button:active")) return;
  if (result.ok) {
    accept(result.data);
    play.render();
  } else if (result.status === 401) {
    if (play.held) play.ended = true;
    else play.sessionEnded();
  } else if (result.retryAfter !== undefined) play.refreshAt = Math.max(play.refreshAt, Date.now() + result.retryAfter * 1000);
}

/** Reads the screen again, then sends what was entered meanwhile. A read that recovers from a command is not one of these: its text may already have taken effect. */
export async function refresh(read: () => Promise<boolean> = reload): Promise<void> {
  const current = play.epoch;
  play.refreshing = true;
  play.awaiting = undefined;
  const ok = await read();
  if (current !== play.epoch) return;
  const text = play.awaiting;
  play.refreshing = false;
  play.awaiting = undefined;
  renderBox();
  if (ok && text !== undefined && text === box().value) submitBox();
}

/** Sends one command, which empties the box of the text that stood for it; true once it took effect and the screen shows it. */
export async function execute(action: string, params: Record<string, unknown>, text?: string): Promise<boolean> {
  const id = play.characterId!;
  const result = await run(() =>
    api.POST("/api/v1/characters/{id}/actions", {
      params: { path: { id } },
      body: { action: action as Schemas["CharacterActionRequest"]["action"], params: params as Schemas["CharacterActionRequest"]["params"] },
    }),
  );
  if (!result) return false;
  const issue = action === "home_token_issue";
  if (issue && (result.ok || outcomeUnknown(result))) {
    tokenIssued(result.ok ? (result.data.result as Schemas["HomeTokenIssueResult"]).secret : undefined);
    openMenu(true); // the token is shown once, in the menu
  }
  play.outcome = result.ok && !issue ? ({ action: result.data.action || action, result: result.data.result } as Outcome) : undefined;
  if (result.ok) {
    if (action === "scene_enter") visited(String(params.destination));
    clearTimeout(play.settling);
    play.settling = setTimeout(() => {
      play.settling = undefined;
      play.render();
    }, 300);
    play.offered = undefined; // the command took effect, so its form starts over
    if (text !== undefined) {
      play.lastSent = text;
      if (box().value === text) write(""); // before the new scene, where whom it was aimed at may be gone
    }
    for (const key of forms.keys()) if (key.startsWith(`${action} `)) forms.delete(key);
    if (play.asked?.action === action || (play.opening && box().value === play.opening.text)) write("");
    if (result.data.context) {
      accept(result.data.context);
      play.notice = [];
      play.render();
      return true;
    }
    return reload([], true); // the command succeeded; only the refresh is repeated
  }
  // An unknown outcome is never resent: GET shows whether the command took effect.
  if (outcomeUnknown(result)) {
    await reload([{ key: "play.unknown" }, { key: result.key }]);
    return false;
  }
  const body = (result.body ?? {}) as { error?: { message?: unknown }; context?: Context | null };
  const rejection = { key: result.key, fallback: typeof body.error?.message === "string" ? body.error.message : undefined };
  if (!body.context) {
    await reload([rejection]);
    return false;
  }
  accept(body.context);
  play.notice = [rejection];
  play.render();
  return false;
}
