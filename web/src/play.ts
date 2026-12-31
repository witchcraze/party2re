import { api, call, outcomeUnknown, type Failure } from "./api/client";
import type { components } from "./api/schema.gen";
import { aim, further, readText, toward, written, type Bound, type Offer, type Pick, type Reading, type Slot } from "./command";
import { byId, element, fill, markCut, named } from "./dom";
import { t, translate, type EnglishKey, type Language, type MessageKey } from "./i18n";
import { followLog, initLog, renderLog, resetLog } from "./log";
import { art, listedImages, marks, readImages, setBackdrop } from "./images";
import { figure, playerText } from "./presence";
import { viewOf, type Entry, type SceneView } from "./scenes";
import { byKind } from "./scenes/moves";
import { nameOver } from "./scenes/records";
import { offeredActionOf, resultLines, type Outcome } from "./scenes/run";
import { tokenIssued } from "./tokens";

type Schemas = components["schemas"];
type Context = Schemas["PlayerContextResponse"];
type Action = Schemas["ContextAction"];
/** A published list to choose from: its path in the context, then the value, label, price and current-value fields of a row. */
type List = { list: string; value?: string; label?: string[]; current?: string; price?: { field: string; unit: "gold" | "coin" | "medal" | "point" | "crystal" } };
type Property = {
  type?: string;
  format?: string;
  enum?: unknown[];
  const?: unknown;
  default?: unknown;
  minimum?: number;
  maximum?: number;
  maxLength?: number;
  items?: Property;
  properties?: Record<string, Property>;
  additionalProperties?: Property;
  "x-source"?: "template" | "player" | (List | "player")[];
  "x-current"?: string;
};
type Branch = { properties: Record<string, Property | false> };
/** A schema condition on chosen values, where false tests that nothing is chosen; as an outcome, false removes an input. */
type Condition = { if: Branch; then?: Branch; else?: Branch };
/** A listed value: how it is printed with its facts, and the bare name it is typed by. */
type Choice = { value: unknown; text: string; name: string; row?: unknown };
/** One input of a command's form. Typed inputs may still list samples; the others take one of their choices. */
type Input = { name: string; property: Property; required: boolean; choices?: Choice[]; typed: boolean };
/** A drawn input and how to read it; a value read as undefined is omitted. */
type Field = { node: HTMLElement; read: () => unknown };
type Notice = { key: string; fallback?: string };
/** A command name and what it opens. A command without inputs opens nothing: its name acts. */
type Tab = { key: string; text: string; actions: Action[]; nodes: HTMLElement[]; act?: () => void };

// Every command has an English label, and every command input and word-valued choice has a dictionary label
// (en is held to ja's keys), so the type check fails before a raw schema name or Japanese command label reaches the UI.
// command_id is minted; run_id and version are templated.
type InputNames<P> = P extends unknown ? (string extends keyof P ? never : Exclude<keyof P, "command_id" | "run_id" | "version"> & string) : never;
type ChoiceKeys<P> = P extends unknown
  ? { [K in InputNames<P>]: NonNullable<P[K]> extends infer V ? (V extends string ? (string extends V ? never : `${K}.${V}`) : never) : never }[InputNames<P>]
  : never;
type ActionID = keyof Schemas["GatewayActionParams"];
type ActionInputs = NonNullable<Schemas["GatewayActionParams"][ActionID]>;
type Labelled<K extends MessageKey> = K;
type EnglishLabelled<K extends EnglishKey> = K;
export type InputLabels = Labelled<`param.${InputNames<ActionInputs>}` | ChoiceKeys<ActionInputs>>;
export type ActionLabels = EnglishLabelled<`action.${ActionID}`>;

// The original's 更新 choices in seconds; 0 is なし, its default.
const refreshChoices = [0, 10, 15, 20, 30, 60, 90];
// The original forms' order (＠パーティー, then ＠operation>target); other inputs follow in schema order.
const fieldOrder = ["name", "stage_id", "stage", "speed", "operation", "target_id", "input"];
// One command identity per submission; the browser never resends one.
const mint = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");

let characterId: string | undefined;
let context: Context | undefined;
let receivedAt = 0; // when context arrived; countdowns run from here
let epoch = 0; // bumped on close, so a response for a left view changes nothing
let busy = false;
let refreshing = false; // only the screen is being read again, so an Enter is kept instead of lost
let awaiting: string | undefined; // the text that Enter was for
let held = false; // the account is signing out; background reads wait
let missed = false; // a deadline read came due while held
let ended = false; // a read found the session ended while held; the logout's own result decides whether that is reported
let notice: Notice[] = [];
let refreshEvery = 0; // the chosen 更新 interval in seconds
let refreshAt = 0; // when the next automatic GET is due; each new context restarts it, as a page load did
let poll: ReturnType<typeof setTimeout> | undefined;
let tick: ReturnType<typeof setInterval> | undefined;
let tabs: Tab[] = []; // the command names of the drawn scene
let facts: HTMLElement[] = []; // what the place says about itself, above whatever is open
let pager: HTMLElement[] = []; // turns the pages of the place's own lists
let open: string | undefined; // the opened name's key; kept while the action wait hides it
const forms = new Map<string, { from: string; node: HTMLElement | undefined }>(); // drawn controls with what they were drawn from, so that a refresh keeps what was filled in
let opening: { key: string; text: string } | undefined; // what pressing a command's name wrote
let unfocused: HTMLElement | undefined; // the button that lost the focus to a running request
let drawn: { context: Context; language: Language; offer: Action | undefined; images: ReturnType<typeof listedImages> } | undefined;
let offered: string | undefined; // what the drawn controls were built from; unset to rebuild them
let outcome: Outcome | undefined; // the last command's own result
let shownPlace: string | undefined; // the place whose commands are drawn; another one starts over
let told: { outcome: Outcome | undefined; language: Language } | undefined; // the result last drawn
let commandsHere: Offer[] = []; // what the box can run now
let bound: Bound | undefined; // what was chosen from a list for the text in the box
let pressed = ""; // what a press last wrote, which the next one may replace
let beside: { text: string; picks: Pick[]; of?: string } | undefined; // what else can be done with the person just pressed, or given to the command (of) just pressed
let asked: Action | undefined; // the command whose form the box opened
const sources = new WeakMap<Offer, Action>(); // which offered command each of the box's commands is
let lastSent = "";
let waitFull = 0; // the action wait when context arrived, which the gauge fills over
let language: Language = "en";
let render = (): void => {};
let sessionEnded = (): void => {};

function accept(next: Context): void {
  const unfinished = context ? left(waitOf(context)) : 0;
  context = next;
  receivedAt = Date.now();
  if (!unfinished || waitOf(next) > unfinished + 1) waitFull = waitOf(next); // a refresh during a wait keeps its gauge
  refreshAt = receivedAt + refreshEvery * 1000;
  schedule();
  void readImages(() => render()); // again after a failure at the start
}

/** Reads by GET at the sleep deadline or the action wait's end. Sleep waits for an explicit Wake. */
function schedule(): void {
  clearTimeout(poll);
  const delays = context!.ongoing_actions.filter((a) => !a.is_ready).map((a) => a.remaining_seconds + 1);
  // The action wait hides gated commands; its end is read like any deadline.
  if (context!.character.action_wait_ms > 0) delays.push(context!.character.action_wait_ms / 1000 + 0.1);
  if (delays.length) poll = setTimeout(due, Math.min(...delays) * 1000);
}

function due(): void {
  if (held) missed = true;
  else if (!busy) void refresh();
}

/** Runs one request for the open view; undefined means the view closed or the session ended. */
async function run<T>(request: () => Promise<{ data?: T; error?: unknown; response: Response }>): Promise<{ ok: true; data: T } | Failure | undefined> {
  const current = epoch;
  busy = true;
  render();
  const result = await call(request);
  if (current !== epoch) return undefined;
  busy = false;
  if (!result.ok && result.status === 401) {
    // A pending logout can revoke the session before this response; a successful logout reports no expiry.
    if (held) ended = true;
    else sessionEnded();
    return undefined;
  }
  // A read missed during a logout that failed meanwhile runs after this one, unless a new context reschedules it.
  if (missed && !held) {
    missed = false;
    clearTimeout(poll);
    poll = setTimeout(due);
  }
  return result;
}

/** Reads context by GET only, keeping the given notice: the recovery for every command without a refreshed context. */
async function reload(keep: Notice[] = [], keepOutcome = false): Promise<boolean> {
  const id = characterId!;
  const result = await run(() => api.GET("/api/v1/characters/{id}/context", { params: { path: { id } } }));
  if (!result) return false;
  if (result.ok) {
    if (!keepOutcome) outcome = undefined;
    accept(result.data);
  }
  notice = result.ok ? keep : [...keep, { key: "account.contextFailed" }, { key: result.key }];
  render();
  return result.ok;
}

/** Reads the screen again, then sends what was entered meanwhile. A read that recovers from a command is not one of these: its text may already have taken effect. */
async function refresh(read: () => Promise<boolean> = reload): Promise<void> {
  const current = epoch;
  refreshing = true;
  awaiting = undefined;
  const ok = await read();
  if (current !== epoch) return;
  const text = awaiting;
  refreshing = false;
  awaiting = undefined;
  renderBox();
  if (ok && text !== undefined && text === box().value) submitBox();
}

/** Sends one command, which empties the box of the text that stood for it; true once it took effect and the screen shows it. */
async function execute(action: string, params: Record<string, unknown>, text?: string): Promise<boolean> {
  const id = characterId!;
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
  outcome = result.ok && !issue ? ({ action: result.data.action || action, result: result.data.result } as Outcome) : undefined;
  if (result.ok) {
    offered = undefined; // the command took effect, so its form starts over
    if (text !== undefined) {
      lastSent = text;
      if (box().value === text) write(""); // before the new scene, where whom it was aimed at may be gone
    }
    for (const key of forms.keys()) if (key.startsWith(`${action} `)) forms.delete(key);
    if (asked?.action === action || (opening && box().value === opening.text)) write("");
    if (result.data.context) {
      accept(result.data.context);
      notice = [];
      render();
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
  notice = [rejection];
  render();
  return false;
}

const offerOf = (id: string) => context?.available_actions.find((a) => a.action === id);

const box = () => byId<HTMLInputElement>("say-text");
const reading = (): Reading => readText(box().value, commandsHere, bound);

/** Logging out is the account's and waits for nothing. */
const leaving = (read: Reading) => read.kind === "ready" && read.offer.action === "logout";
/** The send button works unless a command is under way. */
const mayEnter = () => !busy || refreshing || leaving(reading());

/** Puts text into the box, with what was chosen for it. */
function write(text: string, chosen?: Bound): void {
  if (!text) opening = undefined;
  box().value = text;
  bound = chosen;
  renderBox();
}

/** Sends what the box means; text that may not have taken effect stays in it. */
async function deliver(action: Action | undefined, params: Record<string, unknown>): Promise<void> {
  if (!action || busy) return;
  followLog();
  await execute(action.action, paramsOf(action, params), box().value);
}

/** The first thing to press or fill in for the text in the box. */
const firstChoice = () => document.querySelector<HTMLElement>("#candidates button") ?? document.querySelector<HTMLElement>("#actions :is(input, select, button)");

function submitBox(): void {
  const read = reading();
  if (read.kind === "speech") void deliver(offerOf("place_say"), { text: box().value });
  else if (leaving(read)) byId("logout").click(); // the account's, not a command of the character
  else if (read.kind === "ready") void deliver(sources.get(read.offer), { ...read.offer.fixed, ...read.params });
  else if (read.kind === "form" || (read.kind === "pick" && read.picks.length)) firstChoice()?.focus();
}

/** Commands that only move or look need no second press; the rest are written into the box and sent from there. */
const atOnce = (action: Action) =>
  ["navigation", "npc"].includes(action.category) ||
  ["alchemy_recipes", "casino_room_spectate", "home_letter_read", "home_notice_ack", "home_wake", "oracle_blackmarket", "player_inspect", "presence_refresh", "run_spectate", "shop_secretshop"].includes(action.action);

/** Commands that throw away something the player cannot get back alone. */
const isGrave = (action: Action | undefined) =>
  ["blackmarket_sacrifice", "contest_photo_delete", "farm_release", "guild_disband", "guild_leave", "home_letter_delete", "home_phrase_forget", "store_interior_clean"].includes(action?.action ?? "");

/** On a touch screen the box is focused, which opens the keyboard, only when asked for. */
function rest(typing: boolean): void {
  if (typing || !matchMedia("(pointer: coarse)").matches) box().focus();
  else byId("say").querySelector<HTMLElement>("[type=submit]")!.focus();
}

/** Writes a chosen command and shows what it can still be given. */
function writeChosen(chosen: Bound): void {
  const more = further(chosen);
  beside = more ? { text: chosen.text, ...more } : beside;
  write(chosen.text, chosen);
}

function choose({ bound: chosen }: Pick): void {
  writeChosen(chosen);
  const read = reading();
  const action = read.kind === "ready" ? sources.get(read.offer) : undefined;
  if (action && atOnce(action)) submitBox();
  else rest(read.kind === "missing");
}

/** A control outlives a refresh, so its command may be an equal copy of the one offered now. */
const same = (a: Action, b: Action) => a === b || JSON.stringify(a) === JSON.stringify(b);

/** A listed thing or a command without inputs was pressed. */
function pressRow(action: Action, params: Record<string, unknown>, shown: string): void {
  const given = { ...params, ...action.params_template };
  const offer = commandsHere.find((o) => same(sources.get(o)!, action) && o.slots && Object.entries(o.fixed).every(([name, value]) => given[name] === value));
  if (!offer || atOnce(action)) return void execute(action.action, paramsOf(action, params));
  writeChosen(written(offer, given, shown));
  rest(false);
}

/** What can be done with someone or something, the likeliest first. */
function dealings({ name, value }: { name: string; value?: string }, kind: string): Bound[] {
  const foe = kind === "foe" || kind === "box";
  const listing = foe ? commandsHere.filter((o) => o.slots?.({}).some((slot) => slot.rows.some((row) => row.value === value))) : [];
  const first = listing.find((o) => (kind === "box" ? o.action === "run_chest" : o.fixed.operation === "attack")) ?? listing[0];
  const own = name === context!.character.name;
  const by = (...actions: string[]) => actions.flatMap((action) => commandsHere.find((o) => o.action === action) ?? []);
  const offers = foe ? (first ? [first] : []) : kind === "npc" ? by("npc_talk", "npc_inspect") : own ? by("player_inspect") : by("place_whisper", "player_inspect", "scene_home", "casino_room_kick");
  return offers.map((offer) => toward(offer, { name, value }));
}

/** Words, a command inside them and one that is not known here are the player's own and stay; what was sent last can be recalled again. */
function replaceable(): boolean {
  const text = box().value;
  const read = readText(text, commandsHere);
  return !text.trim() || text === pressed || text === lastSent || !(["speech", "held"].includes(read.kind) || (read.kind === "pick" && !read.picks.length && read.of === undefined));
}

/** Opens a command by its name, which is also written where one choice from the list completes it. */
function pressTab(tab: Tab): void {
  if (tab.act) return tab.act();
  show(tab.key);
  if (!replaceable()) return;
  const action = tab.key === "more" || tab.key.startsWith("＠") ? undefined : tab.actions[0]; // these are no one command
  const offer = action && commandsHere.find((o) => sources.get(o) === action && !Object.keys(o.fixed).length && o.slots?.({}).length === 1);
  const text = offer ? `＠${offer.names[0]}>` : "";
  pressed = text;
  opening = offer ? { key: tab.key, text } : undefined;
  write(text, offer && { text, offer, params: {} });
  if (offer && !matchMedia("(pointer: coarse)").matches) box().focus();
}

/** Shows one command's controls, or the place's facts alone. */
function show(key: string | undefined): void {
  const moved = open !== key;
  open = key;
  if (opening?.key !== key) opening = undefined;
  const tab = tabs.find((t) => t.key === key);
  const aside = key === "move" || key === "more"; // not what the place itself is about
  const panel = byId("actions");
  fill(panel, [...(aside ? [] : facts), ...(tab?.nodes ?? []), ...(aside ? [] : pager)]);
  for (const name of byId("names").querySelectorAll<HTMLElement>("[aria-pressed]")) {
    name.setAttribute("aria-pressed", String(name.dataset.tab === key));
    if (moved && name.dataset.tab === key) name.scrollIntoView({ block: "nearest", inline: "nearest" });
  }
  byId("scene-details").hidden = aside;
  byId("commands").classList.toggle("more", key === "more");
  for (const node of panel.querySelectorAll("button")) node.disabled = busy;
  if (moved) byId("commands").scrollTop = 0;
}

function pressWho({ name = "", value, kind = "" }: DOMStringMap): void {
  // The log writes foes as speakers with a mark before their name.
  const listed = kind === "npc" && !value ? [...document.querySelectorAll<HTMLElement>("#foes .who")].find((node) => `@${node.dataset.name}` === name.replace("＠", "@")) : undefined;
  if (listed) return pressWho(listed.dataset);
  const target = { name, value: value || undefined };
  const text = box().value;
  const aimed = aim(text, commandsHere, target, bound);
  if (aimed) return choose({ text: "", name, bound: aimed });
  const options = dealings(target, kind);
  const read = readText(text, commandsHere);
  const whisper = options.find(({ offer }) => offer.action === "place_whisper");
  if (read.kind === "speech" && whisper) {
    // Words already written become a whisper, in the original's order.
    const verb = whisper.offer.names[0];
    const chosen = aim(`${text}＠${verb}>`, commandsHere, target);
    write(chosen?.text ?? text, chosen);
    return rest(false);
  }
  if (!replaceable()) return rest(false);
  const chosen = options[0];
  beside = chosen && { text: chosen.text, picks: options.map((option) => ({ text: `＠${option.offer.names[0]}`, name, bound: option })) };
  const { kind: scene, location_id } = context!.scene;
  // A Casino room takes no whispers, so its wait brings back nothing to write.
  if (!chosen && (left(waitOf(context!)) === 0 || (scene === "activity" && location_id === "casino"))) return rest(false);
  // During the wait nothing is offered; the box then says so.
  const usual = { player: `＠ささやき>${name} `, npc: "＠はなす", box: `＠しらべる>${name}` }[kind] ?? `＠こうげき>${name}`;
  pressed = chosen?.text ?? usual;
  write(pressed, chosen);
  rest(false);
}

/** Shows what the box's text means: choices or the command's form in place of the other commands, and a line about it. */
function renderBox(): void {
  const read = reading();
  const none = read.kind === "pick" && read.picks.length === 0;
  const spoken = offerOf("place_say");
  const say = (key: string, vars?: Record<string, string | number>) => t(language, `play.${key}` as MessageKey, vars);
  const grave = read.kind === "ready" && isGrave(sources.get(read.offer));
  const hints: Record<Reading["kind"], () => string> = {
    empty: () => "",
    speech: () => (spoken ? "" : say("hint.unknown")),
    held: () => say("hint.held"),
    ready: () => (beside?.of !== undefined && beside.text === box().value ? say("hint.further", { of: beside.of }) : say(grave ? "hint.grave" : "hint.ready")),
    extra: () => say("hint.extra"),
    form: () => say("hint.form"),
    missing: () => say("hint.missing", { of: (read as Extract<Reading, { kind: "missing" }>).of }),
    pick: () => {
      const { of, picks } = read as Extract<Reading, { kind: "pick" }>;
      if (of !== undefined) return say((none ? "hint.none" : "hint.rows"), { of, count: picks.length });
      if (!none) return say("hint.commands", { count: picks.length });
      return say((left(waitOf(context!)) > 0 ? "hint.wait" : "hint.unknown"));
    },
  };
  const hint = hints[read.kind]();
  if (byId("say-hint").textContent !== hint) byId("say-hint").textContent = hint;

  if (beside && box().value !== beside.text) beside = undefined;
  // A pressed name shows its command's own list, which typing on then narrows.
  const listed = read.kind === "pick" && opening !== undefined && opening.key === open && box().value === opening.text && tabs.some((tab) => tab.key === open);
  const picks = listed ? [] : beside && read.kind !== "pick" ? beside.picks : read.kind === "pick" ? read.picks : [];
  const aloud = spoken && (read.kind === "held" || (none && read.of === undefined));
  const shown = JSON.stringify([language, picks.map((pick) => [pick.text, pick.bound.text, pick.bound.params, beside && pick.bound === bound]), aloud]);
  const candidates = byId("candidates");
  if (candidates.dataset.shown !== shown) {
    candidates.dataset.shown = shown;
    candidates.replaceChildren(
      ...picks.map((pick) => {
        const node = button(pick.text, () => choose(pick));
        if (beside) node.setAttribute("aria-pressed", String(pick.bound === bound));
        return node;
      }),
      ...(aloud ? [button(say("sayAnyway"), () => void deliver(spoken, { text: box().value }))] : []),
    );
  }
  // Whom the command is aimed at is marked where they stand.
  const aimed = read.kind === "ready" ? Object.values(read.params) : [];
  for (const node of document.querySelectorAll<HTMLElement>(".place .fighter.who")) node.setAttribute("aria-pressed", String(aimed.includes(node.dataset.value)));
  const before = asked?.action;
  asked = read.kind === "form" ? sources.get(read.offer) : undefined;
  const form = asked && tabs.find((tab) => tab.actions.includes(asked!));
  if (form && form.key !== open) show(form.key);
  const fold = asked && asked.action !== before && forms.get(foldOf(asked))?.node;
  if (fold instanceof HTMLDetailsElement) fold.open = true;
  byId("commands").classList.toggle("picking", candidates.childElementCount > 0);
  byId("playing").classList.toggle("choosing", read.kind !== "empty" && read.kind !== "speech");

  const runs = read.kind !== "empty" && read.kind !== "speech";
  const enter = byId("say").querySelector<HTMLButtonElement>("[type=submit]")!;
  enter.textContent = runs || !spoken ? say("run") : translate(language, "action.place_say", spoken.label);
  enter.classList.toggle("ready", read.kind === "ready");
  enter.classList.toggle("grave", grave);
  if (enter !== document.activeElement) enter.disabled = !mayEnter(); // renderPlay keeps the focus of one that has it
  const again = byId("say-again");
  again.hidden = box().value === "" && lastSent === "";
  again.textContent = box().value ? "×" : "↑";
  again.setAttribute("aria-label", say((box().value ? "clear" : "recall")));
}

/** The menu takes the commands' place, and on a phone the whole middle of the screen. */
export function openMenu(open: boolean): void {
  byId("play-menu").hidden = !open;
  byId("playing").classList.toggle("menu-open", open);
  byId("menu-toggle").setAttribute("aria-expanded", String(open));
}

export function openPlay(id: string, initial: Context): void {
  if (characterId === id && context) return;
  characterId = id;
  accept(initial);
  tick = setInterval(() => {
    if (refreshEvery > 0 && !busy && !held && Date.now() >= refreshAt) {
      refreshAt = Date.now() + refreshEvery * 1000; // a failed read also waits a full interval
      void refresh();
    }
    renderTimers();
  }, 1000);
}

/** Holds background reads while a logout is pending; a failed logout resumes them, or signs out if a read found the session ended. */
export function holdPlay(hold: boolean): void {
  held = hold;
  awaiting = undefined; // whoever leaves sends nothing more
  if (!hold && ended) {
    ended = false;
    return sessionEnded();
  }
  // A failed logout returns to the same play view, which does not reschedule, so a read missed meanwhile runs now.
  if (!hold && missed && !busy && context) {
    missed = false;
    void refresh();
  }
}

export function closePlay(): void {
  epoch++;
  clearTimeout(poll);
  clearInterval(tick);
  characterId = context = drawn = offered = outcome = undefined;
  busy = refreshing = held = missed = ended = false;
  awaiting = undefined;
  notice = [];
  refreshEvery = 0;
  byId<HTMLSelectElement>("play-refresh").value = "0";
  told = shownPlace = undefined;
  resetLog(); // a left view keeps no whispers
  openMenu(false);
  tabs = facts = pager = [];
  show(undefined);
  byId("names").replaceChildren();
  forms.clear(); // a left view keeps no typed password
  opening = undefined;
  unfocused = undefined;
  lastSent = "";
  commandsHere = [];
  box().value = "";
  bound = beside = undefined;
  pressed = "";
}

export function initPlay(onRender: () => void, onSessionEnded: () => void): void {
  render = onRender;
  sessionEnded = onSessionEnded;
  initLog();
  // The original's 更新 also counts as being here, which a plain read never does.
  byId("play-reload").addEventListener("click", () => void refresh(offerOf("presence_refresh") ? () => execute("presence_refresh", {}) : undefined));
  byId("menu-toggle").addEventListener("click", () => openMenu(byId("play-menu").hidden));
  // Its link back to play only closes the menu.
  byId("menu-top").addEventListener("click", () => openMenu(false));
  byId("play-menu").addEventListener("keydown", (event) => {
    if (event.key !== "Escape") return;
    openMenu(false);
    byId("menu-toggle").focus();
  });
  byId("playing").addEventListener("click", (event) => {
    const who = (event.target as HTMLElement).closest<HTMLElement>(".who");
    if (who && !busy) pressWho(who.dataset);
  });
  byId("say").addEventListener("submit", (event) => {
    event.preventDefault();
    if (busy && !leaving(reading())) awaiting = box().value;
    else submitBox();
  });
  byId("say-again").addEventListener("click", () => {
    write(box().value ? "" : lastSent);
    box().focus();
  });
  box().addEventListener("input", () => {
    if (bound && !box().value.startsWith(bound.text)) bound = undefined;
    const read = reading();
    // What follows a command that asks for a password is dropped at once.
    if (read.kind === "form" && read.offer.secret) box().value = read.keep;
    renderBox();
  });
  box().addEventListener("keydown", (event) => {
    // Safari submits on the Enter that confirms a Japanese conversion.
    if (event.key === "Enter" && (event.isComposing || event.keyCode === 229)) event.preventDefault();
    if (event.isComposing) return;
    if (event.key === "Escape") write("");
    else if (event.key === "ArrowUp" && !box().value && lastSent) write(lastSent);
    else if (event.key === "ArrowDown" && firstChoice()) firstChoice()!.focus();
    else return;
    event.preventDefault();
  });
  byId("candidates").addEventListener("keydown", (event) => {
    const step = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[event.key];
    if (event.key !== "Escape" && !step) return;
    event.preventDefault();
    const all = [...byId("candidates").children] as HTMLElement[];
    (step ? all[all.indexOf(document.activeElement as HTMLElement) + step] ?? (step < 0 ? box() : undefined) : box())?.focus();
  });
  // The browser would word a refused field in its own language.
  byId("actions").addEventListener("invalid", ({ target }) => {
    const field = target as HTMLInputElement;
    field.setCustomValidity(""); // its own fault remains, if any
    field.setCustomValidity(faultOf(field));
  }, true);
  byId("actions").addEventListener("input", ({ target }) => (target as HTMLInputElement).setCustomValidity(""));
  // A list's headings stay in sight right below the names, which take one line or more.
  new ResizeObserver(() => byId("commands").style.setProperty("--names", `${byId("names").offsetHeight}px`)).observe(byId("names"));
  // Phones that lay the keyboard over the page report it only here.
  visualViewport?.addEventListener("resize", () => document.documentElement.style.setProperty("--view", `${visualViewport!.height}px`));
  const interval = byId<HTMLSelectElement>("play-refresh");
  interval.append(...refreshChoices.map((seconds) => Object.assign(element("option"), { value: String(seconds) })));
  interval.addEventListener("change", () => {
    refreshEvery = Number(interval.value);
    refreshAt = Date.now() + refreshEvery * 1000;
    renderTimers();
  });
}

/** What to correct in a field that the browser refuses, or nothing. */
function faultOf({ validity, min, max }: HTMLInputElement): string {
  if (validity.valid) return "";
  if (validity.rangeUnderflow) return t(language, "play.fieldLeast", { min });
  if (validity.rangeOverflow) return t(language, "play.fieldMost", { max });
  return t(language, validity.stepMismatch || validity.badInput ? "play.fieldWhole" : "play.fieldEmpty");
}

/** Seconds left on a countdown observed at receivedAt. */
const left = (seconds: number) => Math.max(0, Math.ceil(seconds - (Date.now() - receivedAt) / 1000));

const waitOf = (observed: Context) => Math.max(observed.character.action_wait_ms / 1000, viewOf(observed.scene).wait?.(observed.scene) ?? 0);

function renderTimers(): void {
  if (!context) return;
  const wait = left(waitOf(context));
  const gauge = byId<HTMLProgressElement>("wait-gauge");
  gauge.max = Math.max(waitFull, 1);
  gauge.value = gauge.max - Math.min(wait, gauge.max);
  const rows = [element("li", wait > 0 ? t(language, "play.waitFor", { seconds: wait }) : t(language, "play.ready"))];
  if (wait > 0) rows[0]!.className = "waiting";
  for (const work of context.ongoing_actions) {
    const label = translate(language, `ongoing.${work.action_type}`, work.label);
    const seconds = work.is_ready ? 0 : left(work.remaining_seconds);
    rows.push(element("li", seconds > 0 ? t(language, "play.timer", { label, seconds }) : t(language, "play.due", { label })));
  }
  if (refreshEvery > 0) rows.push(element("li", t(language, "play.refreshIn", { seconds: Math.max(0, Math.ceil((refreshAt - Date.now()) / 1000)) })));
  byId("timers").replaceChildren(...rows);
}

function meter(kind: "hp" | "mp", value: number, max: number): HTMLElement {
  const bar = element("meter");
  bar.className = kind;
  bar.min = 0;
  bar.max = Math.max(max, 1);
  bar.value = value;
  bar.setAttribute("aria-hidden", "true"); // the adjacent text states the same numbers
  const cell = element("dd", `${value} / ${max} `);
  cell.append(bar);
  return cell;
}

function renderStatus(character: Context["character"], scene: Context["scene"]): void {
  const c = { ...character, ...viewOf(scene).vitality?.(scene) };
  const rows: [string, HTMLElement][] = [
    [t(language, "field.job"), element("dd", `${c.job_name} Lv${c.level}`)],
    [t(language, "stat.hp"), meter("hp", c.hp, c.max_hp)],
    [t(language, "stat.mp"), meter("mp", c.mp, c.max_mp)],
    [t(language, "stat.gold"), element("dd", `${c.gold}G`)],
    [t(language, "stat.attack"), element("dd", String(c.attack))],
    [t(language, "stat.defense"), element("dd", String(c.defense))],
    [t(language, "stat.agility"), element("dd", String(c.agility))],
  ];
  for (const hand of ["weapon", "armor", "item"] as const) {
    const held = c.held[hand];
    const cell = element("dd");
    cell.append(held ? playerText(held.custom_name || held.name) : t(language, "held.none"));
    rows.push([t(language, `held.${hand}`), cell]);
  }
  for (const [term, value] of viewOf(scene).status?.(scene, language, c) ?? []) {
    const cell = element("dd");
    cell.append(playerText(value));
    rows.push([term, cell]);
  }
  byId("status-list").replaceChildren(
    ...rows.map(([term, value], i) => {
      const row = element("div");
      row.className = ["bare", "vital", "vital", "bare"][i] ?? "extra"; // the band always shows the job, HP, MP and gold
      row.append(element("dt", term), value);
      return row;
    }),
  );
}

/** The values at a slash-separated path; "*" steps into every child, and lists there are flattened. */
function at(root: unknown, path: string): unknown[] {
  const children = (node: unknown, step: string) => (step === "*" ? Object.values(node as object) : [(node as Record<string, unknown>)[step]]);
  return path
    .split("/")
    .filter(Boolean)
    .reduce((nodes: unknown[], step) => nodes.filter((n) => typeof n === "object" && n !== null).flatMap((n) => children(n, step)), [root])
    .flat()
    .filter((n) => n !== undefined && n !== null);
}

/** A listed row's names; a nameless one is called by its value. */
function rowName(row: unknown, { label = [] }: List, value: string): string {
  const { custom_name } = row as { custom_name?: string };
  return label.flatMap((field) => (field === "name" && custom_name ? [custom_name] : at(row, field))).filter((name) => name !== "").join(" ") || value;
}

/** A listed row as the original prints it: its names, how many, its price and what the scene adds. */
function rowText(row: unknown, list: List, value: string): string {
  const { price } = list;
  const { quantity } = row as { quantity?: number };
  const amount = price && (at(row, price.field)[0] as number | undefined);
  return [
    named(rowName(row, list, value), quantity ?? 1),
    price && amount !== undefined && t(language, `unit.${price.unit}`, { price: amount }),
    viewOf(context!.scene).rowDetail?.(row, price?.field, language, context!.scene),
  ]
    .filter(Boolean)
    .join(" ");
}

/** What an input is chosen from: the rows of its published lists, its schema's enum, or both where the server narrowed the list; undefined when nothing is listed for it. */
function choicesOf(name: string, property: Property): Choice[] | undefined {
  const source = property["x-source"];
  if (property.items) {
    const key = keyOf(property.items);
    return key ? choicesOf(...key) : choicesOf(name, { ...property.items, "x-source": source });
  }
  const word = (value: unknown) => translate(language, `${name}.${String(value)}`, String(value));
  if (!Array.isArray(source)) return property.enum?.map((value) => ({ value, text: word(value), name: word(value) }));
  const rows = new Map<unknown, Omit<Choice, "value">>();
  for (const list of source) {
    if (list === "player") continue;
    for (const row of at(context, list.list)) {
      const value = list.value ? at(row, list.value)[0] : row;
      if (value === undefined || rows.has(value) || (property.enum && !property.enum.includes(value))) continue;
      rows.set(value, { text: rowText(row, list, word(value)), name: rowName(row, list, word(value)), row });
    }
  }
  return [...rows].map(([value, row]) => ({ value, ...row }));
}

/** The listed field of a batch's line, such as the product beside its quantity. */
const keyOf = (line: Property) => Object.entries(line.properties ?? {}).find(([, p]) => Array.isArray(p["x-source"]));

function button(text: string, onClick?: () => void): HTMLButtonElement {
  const node = element("button", text);
  node.type = onClick ? "button" : "submit";
  node.disabled = busy;
  if (onClick) node.addEventListener("click", onClick);
  return node;
}

/** Checked rows sent together, as the original's まとめて lists collect names; a batch of objects also takes each row's quantity. */
function checklist(legend: string, line: Property, choices: Choice[]): Field {
  const key = keyOf(line)?.[0];
  const count = Object.entries(line.properties ?? {}).find(([name]) => name !== key);
  const lines = choices.map(({ value, text }) => {
    const box = Object.assign(element("input"), { type: "checkbox" });
    const label = element("label");
    label.append(box, text);
    const node = element("div");
    node.append(label);
    if (!key || !count) return { node, box, read: () => value };
    const [name, { minimum = 1, maximum }] = count;
    const quantity = Object.assign(element("input"), { type: "number", step: "1", min: String(minimum), max: String(maximum ?? ""), value: String(minimum), required: true, disabled: true });
    quantity.setAttribute("aria-label", t(language, "play.quantityOf", { item: text }));
    box.addEventListener("change", () => (quantity.disabled = !box.checked)); // an unchecked line is neither sent nor validated
    node.append(quantity);
    return { node, box, read: () => ({ [key]: value, [name]: Number(quantity.value) }) };
  });
  return { node: group(legend, lines.map((l) => l.node)), read: () => lines.filter((l) => l.box.checked).map((l) => l.read()) };
}

/** What an input starts from: its current value in the context, else its schema's default. */
const startOf = (property: Property) => (property["x-current"] ? at(context, property["x-current"])[0] : undefined) ?? property.default;

/** A select of listed values; an optional one without a default can stay unset. */
function select({ property, required }: Input, choices: Choice[]): [HTMLSelectElement, Field["read"]] {
  const field = element("select");
  field.required = required;
  const blank = !required && property.default === undefined;
  if (blank) field.append(element("option", property["x-current"] && t(language, "held.none"))); // なし empties a set value
  field.append(...choices.map(({ value, text }) => Object.assign(element("option", text), { value: String(value) })));
  const start = startOf(property);
  const preset = choices.findIndex(({ value }) => value === start);
  if (preset >= 0) field.selectedIndex = preset + Number(blank);
  return [field, () => choices[field.selectedIndex - Number(blank)]?.value];
}

function typed({ property, required }: Input): [HTMLInputElement, Field["read"]] | undefined {
  const field = element("input");
  const start = startOf(property);
  if (property.type === "boolean") {
    Object.assign(field, { type: "checkbox", checked: start === true });
    return [field, () => field.checked];
  }
  if (property.format === "date-time") {
    Object.assign(field, { type: "datetime-local", required });
    return [field, () => (field.value === "" ? undefined : new Date(field.value).toISOString())];
  }
  const numeric = property.type === "integer" || property.type === "number";
  if (!numeric && property.type !== "string") return undefined;
  if (numeric) {
    field.type = "number";
    if (property.type === "integer") field.step = "1";
    if (property.minimum !== undefined) field.min = String(property.minimum);
    if (property.maximum !== undefined) field.max = String(property.maximum);
  } else {
    if (property.format === "password") field.type = "password";
    if (property.maxLength) field.maxLength = property.maxLength;
  }
  if (start !== undefined) field.value = String(start);
  field.autocomplete = "off";
  field.required = required;
  return [field, () => (field.value === "" ? undefined : numeric ? Number(field.value) : field.value)];
}

function labelled(text: string, field: HTMLElement): HTMLElement {
  const node = element("label");
  node.append(element("span", text), field);
  return node;
}

/** An object's entries, one per listed row and starting from the row's current value, as the original's profile form; an emptied one is omitted. */
function entries(legend: string, name: string, entry: Property, list: List): Field {
  const lines = at(context, list.list).map((row) => {
    const key = String(at(row, list.value!)[0]);
    const [field, read] = typed({ name: key, property: { ...entry, default: at(row, list.current!)[0] }, required: false, typed: true })!;
    field.name = key;
    return { key, read, node: labelled(translate(language, `${name}.${key}`, rowText(row, list, key)), field) };
  });
  return {
    node: group(legend, lines.map((l) => l.node)),
    read: () => Object.fromEntries(lines.map((l) => [l.key, l.read()]).filter(([, value]) => value !== undefined)),
  };
}

function draw(action: string, input: Input): Field | undefined {
  const { name, property, choices } = input;
  const text = inputLabel(action, name);
  if (property.items) return choices && checklist(text, property.items, choices);
  if (property.additionalProperties) return entries(text, name, property.additionalProperties, property["x-source"]![0] as List);
  const drawn = input.typed ? typed(input) : select(input, choices!);
  if (!drawn) return undefined;
  const [field, read] = drawn;
  field.name = name;
  const node = labelled(text, field);
  if (input.typed && choices?.length) {
    const samples = element("datalist");
    samples.id = `${action}-${name}`;
    samples.append(...choices.map((c) => Object.assign(element("option"), { value: String(c.value), label: c.text })));
    field.setAttribute("list", samples.id);
    node.append(samples);
  }
  return { node, read };
}

/** A titled set of controls for one command. */
function group(label: string, nodes: HTMLElement[]): HTMLElement {
  const node = element("fieldset");
  node.append(element("legend", label), ...nodes);
  return node;
}

/** The inputs while the given values are chosen: a condition that holds, or its else, narrows an input or, as false, removes it. */
function inForce(schema: Action["params_schema"], chosen: Record<string, unknown>): Record<string, Property> {
  const inputs: Record<string, Property | false> = { ...(schema.properties as Record<string, Property>) };
  for (const { if: tested, then, else: otherwise } of (schema.allOf ?? []) as Condition[]) {
    const holds = Object.entries(tested.properties).every(([name, p]) => (p ? p.enum?.includes(chosen[name]) : chosen[name] === undefined));
    for (const [name, change] of Object.entries((holds ? then : otherwise)?.properties ?? {})) {
      const input = inputs[name];
      if (input) inputs[name] = change && { ...input, ...change };
    }
  }
  return Object.fromEntries(Object.entries(inputs).filter((input): input is [string, Property] => Boolean(input[1])));
}

/** Translates a command label, preferring a template-specialized key (e.g. a hidden NPC offer) before the base command key. */
function actionLabel(action: Action, l = language): string {
  for (const value of Object.values(action.params_template ?? {})) {
    if (typeof value !== "string") continue;
    const specific = translate(l, `action.${action.action}.${value}`, "");
    if (specific) return specific;
  }
  return translate(l, `action.${action.action}`, action.label);
}

/** What is sent for a command: what was given, what the server fixed, and a new identity where it takes one. */
function paramsOf(action: Action, params: Record<string, unknown>): Record<string, unknown> {
  const properties = action.params_schema.properties as Record<string, Property>;
  // A schema constant is sent even when the template omits it, and so is what a required input starts from; the template still wins.
  const consts = Object.fromEntries(Object.entries(properties).flatMap(([name, p]) => {
    const value = "const" in p ? p.const : action.params_schema.required.includes(name) ? startOf(p) : undefined;
    return value === undefined ? [] : [[name, value]];
  }));
  return { ...consts, ...params, ...action.params_template, ...("command_id" in properties && { command_id: mint() }) };
}

const unlisted = (i: Input) => !i.typed && i.choices!.length === 0;

/** The inputs a command asks for while the given values are chosen. */
function inputsOf(action: Action, chosen: Record<string, unknown>): Input[] {
  const rank = (name: string) => (fieldOrder.includes(name) ? fieldOrder.indexOf(name) : fieldOrder.length);
  return Object.entries(inForce(action.params_schema, chosen))
    .filter(([name, p]) => name !== "command_id" && !(name in (action.params_template ?? {})) && !("const" in p) && p["x-source"] !== "template")
    .map(([name, property]): Input => {
      const choices = choicesOf(name, property);
      // Samples beside the player's own words stay typed, unless the server limits the input to them.
      return { name, property, required: action.params_schema.required.includes(name), choices, typed: !choices || (!property.enum && Boolean(property["x-source"]?.includes("player"))) };
    })
    .sort((a, b) => rank(a.name) - rank(b.name));
}

/** A form may name a shared input its own way, as the original's ＠チャレンジ and ＠闘技場 forms do. */
const inputLabel = (action: string, name: string) => translate(language, `param.${action}.${name}`, translate(language, `param.${name}`, name));

const slotKinds = ["listed", "number", "who", "words"] as const; // the order they are typed in

/** The offered command as the box reads it: under its ＠ name and its labels, or once per value where the name is a value's. */
function typedOffers(action: Action, special: boolean): Offer[] {
  if (inputsOf(action, {}).some((i) => i.required && unlisted(i))) return [];
  const label = actionLabel(action);
  const labels = [label, action.label, ...(["ja", "en"] as const).map((l) => actionLabel(action, l))];
  const secret = Object.entries(action.params_schema.properties as Record<string, Property>).some(([name, p]) => p.format === "password" && action.params_schema.required.includes(name));
  // A thing the server already settled, as the one item in hand, is still named: ＠うる>品物.
  const only = special ? [] : Object.entries(action.params_template ?? {}).flatMap(([name, value]): Input[] => {
    const property = (action.params_schema.properties as Record<string, Property>)[name];
    const choices = Array.isArray(property?.["x-source"]) ? choicesOf(name, { ...property, enum: undefined })?.filter((choice) => choice.value === value) : undefined;
    return choices?.length ? [{ name, property: property!, required: true, choices, typed: false }] : [];
  });
  const offer = (names: string[], fixed: Record<string, unknown>, title: string): Offer => {
    // What only a combined or stored operation adds is left to the form, and so is a room's optional password.
    const left = (chosen: Record<string, unknown>) => inputsOf(action, { ...fixed, ...chosen }).filter((i) => !(i.name in fixed) && !unlisted(i) && i.property.format !== "password" && !/^(second|follow_up)_/.test(i.name));
    const complex = only.length + left({}).length > 2 || left({}).some(({ property: p }) => p.items || p.additionalProperties || p.type === "boolean" || p.format === "date-time");
    const slots = (chosen: Record<string, unknown>) =>
      [...only, ...left(chosen)]
        .map(({ name, property, required, choices, typed }): Slot => ({
          name,
          label: inputLabel(action.action, name),
          required: required && (name in (action.params_template ?? {}) || startOf(property) === undefined),
          rows: choices ?? [],
          kind: !typed ? "listed" : property.type === "integer" || property.type === "number" ? "number" : /^(recipient|target|target_character|owner)_name$/.test(name) ? "who" : "words",
        }))
        .sort((a, b) => slotKinds.indexOf(a.kind) - slotKinds.indexOf(b.kind));
    const own: Offer = { action: action.action, label: title, names: [...new Set(names)].filter(Boolean), fixed, secret, slots: secret || complex ? undefined : slots };
    sources.set(own, action);
    return own;
  };
  // A case of a command that is offered as well, such as the god's hidden wish, goes by its own label; the ＠ name stays the ordinary one's.
  if (special) return [offer(labels, {}, label)];
  const named = action.verb.match(/\{(\w+)\}/)?.[1];
  if (!named) return [offer([action.verb, ...labels], {}, label)];
  const values = inputsOf(action, {}).find((i) => i.name === named)?.choices ?? [];
  return [...values.map(({ value, name, text }) => offer([action.verb.replace(`{${named}}`, name)], { [named]: value }, text)), offer(labels, {}, label)];
}

/** Everything the box can run here. ＠ほーむ alone leads to one's own home, and ＠ろぐあうと is offered wherever its button is. */
function readCommands(actions: Action[], extra: Action | undefined): Offer[] {
  const home = actions.find((a) => a.action === "scene_enter");
  const own = home && inputsOf(home, {}).some((i) => i.choices?.some(({ value }) => value === "home"));
  const alone: Offer | undefined = !own ? undefined : { action: "scene_enter", label: t(language, "destination.home"), names: ["ほーむ"], fixed: { destination: "home" }, slots: () => [] };
  if (alone) sources.set(alone, home!);
  const label = (l: Language) => t(l, "playing.logout");
  const leave: Offer = { action: "logout", label: label(language), names: [label("ja"), label("en")], fixed: {}, slots: () => [] };
  return [
    ...actions.filter((a) => a.action !== "place_say" && a.action !== "presence_enter").flatMap((a) => typedOffers(a, false)),
    ...(extra ? typedOffers(extra, actions.some((a) => a.action === extra.action)) : []),
    ...(alone ? [alone] : []),
    ...(mayLeave(context!.scene) ? [leave] : []),
  ];
}

/** Finds a chosen command and its chosen rows again after a refresh; what is gone is read from the text alone. */
function rebind({ text, offer, params }: Bound): Bound | undefined {
  const same = commandsHere.find((o) => o.action === offer.action && o.names[0] === offer.names[0] && JSON.stringify(o.fixed) === JSON.stringify(offer.fixed));
  let given: Record<string, unknown> = {};
  for (const [name, value] of Object.entries(params)) {
    const slot = same?.slots?.(given).find((s) => s.name === name);
    if (!slot || (slot.kind === "listed" && !slot.rows.some((row) => row.value === value))) return undefined;
    given = { ...given, [name]: value };
  }
  return same && { text, offer: same, params };
}

/** A button whose value is known by its looks, as the original lists guild marks, houses and interiors. */
function showing(node: HTMLButtonElement, name: string, value: unknown): HTMLButtonElement {
  const prefix = { mark: "", house_style: "house_", furniture_id: "item_" }[name];
  const picture = prefix === undefined ? undefined : art({ icon: `${prefix}${String(value)}` }, true);
  if (picture) node.prepend(picture);
  return node;
}

/** One offered command, built from its params schema; selected constants come from params_template. */
function control(action: Action): HTMLElement | undefined {
  const label = actionLabel(action);
  const submit = (params: Record<string, unknown>) => void execute(action.action, paramsOf(action, params));
  const inputs = (chosen: Record<string, unknown>) => inputsOf(action, chosen);
  const offered = inputs({});
  // Nothing to choose from: the command has no valid input now, and an optional choice is not asked.
  if (offered.some((i) => i.required && unlisted(i))) return undefined;
  const asked = offered.filter((i) => !unlisted(i));
  if (asked.length === 0) return button(label, () => pressRow(action, {}, label));

  const only = asked.length === 1 ? asked[0]! : undefined;
  if (only?.required && !only.typed && !only.property.items && !only.property.additionalProperties) {
    // One button per value, as the original lists each destination.
    return group(label, only.choices!.map(({ value, text }) => showing(button(text, () => pressRow(action, { [only.name]: value }, text)), only.name, value)));
  }
  const form = element("form");
  form.className = "action";
  const send = button(label);
  let fields = new Map<string, { input: Input; drawnFrom: string; field?: Field }>();
  const values = () => Object.fromEntries([...fields].map(([name, { field }]) => [name, field?.read()]).filter(([, value]) => value !== undefined)) as Record<string, unknown>;
  // Draws the inputs the chosen values take; one that did not change keeps its node, and so its value and focus.
  const arrange = (next: Input[]) => {
    fields = new Map(
      next.map((input) => {
        const drawnFrom = JSON.stringify(input.property);
        const kept = fields.get(input.name);
        if (kept?.drawnFrom === drawnFrom) return [input.name, kept];
        const field = only?.property.items && only.choices ? checklist(label, only.property.items, only.choices) : draw(action.action, input);
        return [input.name, { input, drawnFrom, field }];
      }),
    );
    fill(form, [...[...fields.values()].flatMap(({ field }) => field?.node ?? []), send]);
  };
  arrange(asked);
  // A required input the browser cannot render is left to the feature's own view.
  if ([...fields.values()].some(({ input, field }) => !field && input.required)) return undefined;
  if (action.params_schema.allOf) {
    const refresh = () => {
      // Redrawing an input can empty it, which changes what another one takes.
      let before: string;
      do {
        before = JSON.stringify(values());
        arrange(inputs(values()).filter((i) => !unlisted(i)));
      } while (JSON.stringify(values()) !== before);
    };
    form.addEventListener("change", refresh);
    refresh(); // a select starts on its first value
  }
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    const params = values();
    // Nothing checked in a batch: the original only lists again.
    if ([...fields.values()].some(({ input }) => input.required && Array.isArray(params[input.name]) && (params[input.name] as unknown[]).length === 0)) return;
    submit(params);
  });
  return form;
}

/** One button per observed entry, as the original lists each item by name; a locked room's entry also asks its password. The offered template still wins. */
function choices(bound: Map<string, HTMLElement>, id: string, entries: Entry[]): HTMLElement | undefined {
  const action = context!.available_actions.find((a) => a.action === id);
  if (!action || entries.length === 0) return undefined;
  const send = (params: Record<string, unknown>) => void execute(id, { ...params, ...action.params_template, ...("command_id" in action.params_schema.properties && { command_id: mint() }) });
  const node = keep(`${id} rows`, [action, entries], () => group(
    actionLabel(action),
    entries.map(([text, params, locked, signs = []]) => {
      const row = button(text, locked === undefined ? () => pressRow(action, params, text) : undefined);
      row.prepend(...marks(signs));
      if (locked === undefined) return row;
      // The original prefills ＠あいことば> after a locked room's name.
      const password = Object.assign(element("input"), { type: "password", required: true, autocomplete: "off" });
      password.setAttribute("aria-label", t(language, "play.passwordOf", { room: locked }));
      const form = element("form");
      form.className = "action";
      form.append(row, password);
      form.addEventListener("submit", (event) => {
        event.preventDefault();
        send({ ...params, password: password.value });
      });
      return form;
    }),
  ))!;
  node.classList.toggle("grave", isGrave(action));
  bound.set(id, node);
  return node;
}

/** Reads a chosen page; nothing is sent while another request runs. */
async function readPage(page: Schemas["GatewayActionParams"]["scene_page"]): Promise<void> {
  if (!busy && !held) await execute("scene_page", page);
}

/** Leads back from a later page, which a command may have emptied; a view that chooses its page itself needs none. */
function previousPage(scene: Context["scene"]): HTMLElement | undefined {
  const page = "page" in scene.data ? scene.data.page : undefined;
  // scene_page is offered only for a next page; scene_enter passes the same gates, so without it (as during the action wait) the server refuses both.
  if (!context!.available_actions.some((a) => a.action === "scene_enter")) return undefined;
  if (page?.mode !== "offset" || page.offset === 0 || viewOf(scene).bound?.includes("scene_page")) return undefined;
  const destination = scene.location_id as Schemas["ScenePageInput"]["destination"];
  return button(t(language, "page.previous"), () => void readPage({ destination, offset: Math.max(0, page.offset - page.limit), limit: page.limit }));
}

// What can be done anywhere. Everything not named here or in moves is the place's own; choosing one product is not, as it shows nothing its list lacks.
const asides = ["npc_talk", "npc_inspect", "place_whisper", "player_inspect", "place_screenshot", "rescue_request"];
const isAside = (a: Action) => asides.includes(a.action) || (a.action === "scene_select" && a.params_template?.target_kind === "item");
const moves = ["scene_back", "scene_enter", "scene_home"];

/** Battle and Casino rooms replace the original's basic commands, for a spectator too; a sleeper keeps the logout button. */
const mayLeave = ({ kind, location_id }: Context["scene"]) => location_id !== "spectate" && (kind !== "activity" || location_id === "sleep");

/** The control drawn earlier, with what the player filled in, unless what it is drawn from changed. */
function keep(key: string, from: unknown, build: (old?: HTMLElement) => HTMLElement | undefined): HTMLElement | undefined {
  const text = JSON.stringify([language, Boolean(listedImages()), from]);
  const old = forms.get(key);
  if (old?.from === text) return old.node;
  const node = build(old?.node);
  forms.set(key, { from: text, node });
  return node;
}

/** Everything a command's control is drawn from: its schema, the rows it lists and the values it starts from. */
function basis(action: Action): unknown {
  const branches = ((action.params_schema.allOf ?? []) as Condition[]).flatMap(({ then, else: otherwise }) => [then, otherwise].flatMap((branch) => Object.entries(branch?.properties ?? {})));
  const inputs = [...Object.entries(action.params_schema.properties as Record<string, Property>), ...branches].filter((input): input is [string, Property] => Boolean(input[1]));
  return [action, inputs.map(([name, property]) => [choicesOf(name, property), startOf(property)])];
}

const drawnControl = (action: Action, special = false) => keep(`${action.action} ${special ? "special" : ""}`, basis(action), () => {
  const node = control(action);
  node?.classList.toggle("grave", isGrave(action));
  return node;
});

/** A command's whole form behind its name. */
function folded(text: string, node: HTMLElement): HTMLDetailsElement {
  const details = element("details");
  details.append(element("summary", text), node);
  return details;
}

/** What one of several commands under a shared name shows: a form, which does not say what it is for, goes behind its label, the first one opened. */
function underLabel({ actions: [action], nodes }: Tab, index: number): HTMLElement[] {
  const [node = drawnControl(action!)!, ...rest] = nodes;
  if (!(node instanceof HTMLFormElement)) return [node, ...rest];
  const fold = keep(foldOf(action!), basis(action!), (old) => Object.assign(folded(actionLabel(action!), node), { open: old instanceof HTMLDetailsElement ? old.open : index === 0 }))!;
  if (!fold.contains(node)) fold.append(node); // it stood alone meanwhile
  return [fold, ...rest];
}

const foldOf = (action: Action) => `${action.action} labelled`;

/** Gives a redrawn form what was chosen in the old one, as far as it is still offered. */
function refill(form: HTMLElement, old: HTMLElement): void {
  for (const { name, value } of old.querySelectorAll<HTMLInputElement | HTMLSelectElement>("[name]")) {
    const field = form.querySelector<HTMLInputElement | HTMLSelectElement>(`[name="${name}"]`);
    if (!field || (field instanceof HTMLSelectElement && ![...field.options].some((option) => option.value === value))) continue;
    field.value = value;
    field.dispatchEvent(new Event("change", { bubbles: true })); // which draws the inputs that this value takes
  }
}

/** A button for each value of the input that names the command, and the whole form for what a press cannot give. */
function eachValue(action: Action): (HTMLElement | undefined)[] {
  const inputs = inputsOf(action, {}).filter((i) => !unlisted(i));
  const input = inputs.find((i) => action.verb === `{${i.name}}`);
  if (!input || inputs.length < 2) return [drawnControl(action)];
  return [
    keep(`${action.action} each`, basis(action), () => {
      const node = group(actionLabel(action), input.choices!.map(({ value, text }) => button(text, () => pressRow(action, { [input.name]: value }, text))));
      node.firstElementChild!.className = "visually-hidden"; // the opened name right above says the same
      return node;
    }),
    keep(`${action.action} form`, basis(action), (old) => {
      const form = control(action);
      if (!form) return undefined;
      const details = folded(t(language, "play.inDetail"), form);
      // Two moves at once are given only here.
      details.open = old instanceof HTMLDetailsElement ? old.open : "second_operation" in action.params_schema.properties;
      if (old) refill(form, old);
      return details;
    }),
  ];
}

/** The place's goods as one table to compare: a name takes one of them, the last column several at once. */
function goodsTable(one: Action, many: Action | undefined, columns: NonNullable<SceneView["goods"]>["columns"]): HTMLElement | undefined {
  const input = inputsOf(one, {}).find((i) => i.choices?.length);
  const batch = many && inputsOf(many, {}).find((i) => i.property.items && i.choices?.length);
  if (!input && !batch) return undefined;
  const line = batch?.property.items;
  const key = line && keyOf(line)?.[0];
  const count = key ? Object.entries(line!.properties!).find(([name]) => name !== key) : undefined;
  const priced = [one, many].flatMap((action) => (action ? Object.values(action.params_schema.properties as Record<string, Property>) : []))
    .flatMap((p) => [p, ...Object.values(p.items?.properties ?? {})]).flatMap((p) => (Array.isArray(p["x-source"]) ? p["x-source"] : [])).find((list): list is List => list !== "player" && Boolean(list.price))?.price;
  const rows = [...new Map([...(input?.choices ?? []), ...(batch?.choices ?? [])].map((choice) => [choice.value, choice])).values()];
  const cell = (content: string | HTMLElement, number = false) => {
    const node = element("td");
    node.append(content);
    if (number) node.className = "number";
    return node;
  };
  const lines: (() => unknown)[] = [];
  const several = (choice: Choice): HTMLElement => {
    if (!batch?.choices!.some(({ value }) => value === choice.value)) return cell("");
    const field = element("input");
    if (!count) {
      const label = element("label");
      Object.assign(field, { type: "checkbox" }).setAttribute("aria-label", choice.text);
      lines.push(() => (field.checked ? choice.value : undefined));
      label.append(field);
      return cell(label);
    }
    const [name, { minimum = 1, maximum }] = count;
    Object.assign(field, { type: "number", step: "1", min: String(minimum), max: String(maximum ?? ""), autocomplete: "off" }).setAttribute("aria-label", t(language, "play.quantityOf", { item: choice.name }));
    lines.push(() => (field.value === "" ? undefined : { [key!]: choice.value, [name]: Number(field.value) }));
    return cell(field);
  };
  const table = element("table");
  const heads: MessageKey[] = ["record.item", ...(priced ? ["record.price" as const] : []), ...(columns?.(rows[0]!.row).map(([term]) => term) ?? []), ...(batch ? ["play.several" as const] : [])];
  const head = element("tr");
  const end = heads.length - Number(Boolean(batch)); // between the name and the inputs stand numbers
  head.append(...heads.map((term, i) => Object.assign(element("th", t(language, term)), { scope: "col", className: i > 0 && i < end ? "number" : "" })));
  const top = element("thead");
  top.append(head);
  const body = element("tbody");
  body.append(
    ...rows.map((choice) => {
      const node = element("tr");
      const name = Object.assign(element("th"), { scope: "row" });
      const shown = named(choice.name, (choice.row as { quantity?: number }).quantity ?? 1);
      name.append(input?.choices!.some(({ value }) => value === choice.value) ? button(shown, () => pressRow(one, { [input.name]: choice.value }, choice.name)) : shown);
      const price = priced && (at(choice.row, priced.field)[0] as number | undefined);
      node.append(name, ...(priced ? [cell(price === undefined ? "" : t(language, `unit.${priced.unit}`, { price }), true)] : []), ...(columns?.(choice.row).map(([, value]) => cell(String(value), true)) ?? []), ...(batch ? [several(choice)] : []));
      return node;
    }),
  );
  table.append(element("caption", actionLabel(input ? one : many!)), top, body);
  if (!batch) return table;
  const form = element("form");
  form.className = "action goods";
  form.append(table);
  nameOver(form).append(button(actionLabel(many!)));
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    const chosen = lines.map((read) => read()).filter((value) => value !== undefined);
    if (chosen.length) void execute(many!.action, paramsOf(many!, { [batch.name]: chosen }));
  });
  return form;
}

/** Every destination in one list, by kind, with the present place marked. */
function destinations(action: Action, here: string): HTMLElement | undefined {
  const input = inputsOf(action, {}).find((i) => i.choices?.length);
  if (!input) return undefined;
  return group(
    actionLabel(action),
    byKind(input.choices!).map(([kind, places]) =>
      group(
        t(language, `play.move.${kind}`),
        places.map(({ value, text }) => {
          const node = button(text, () => pressRow(action, { [input.name]: value }, text));
          if (value === here) node.setAttribute("aria-current", "location");
          return node;
        }),
      ),
    ),
  );
}

/** Draws the command names, the place's own first, with what each one opens. A command this client does not know is the place's own. */
function drawNames(scene: Context["scene"], view: SceneView, actions: Action[], extra: Action | undefined): void {
  const bound = new Map<string, HTMLElement>(); // the lists that the scene draws itself
  const rows = view.controls?.(scene, { language, choices: (id, entries) => choices(bound, id, entries) }) ?? [];
  facts = rows.filter((node) => node !== undefined && ![...bound.values()].includes(node)) as HTMLElement[];
  const find = (id: string) => actions.find((a) => a !== extra && a.action === id);
  const goods = view.goods && find(view.goods.one) ? view.goods : undefined;
  const plain = (action: Action) => !bound.has(action.action) && !view.bound?.includes(action.action) && inputsOf(action, {}).every((i) => !i.required && unlisted(i));
  const act = (action: Action) => () => pressRow(action, {}, actionLabel(action));
  const nodesOf = (action: Action) => {
    if (goods?.one === action.action) {
      const many = find(goods.many);
      return [keep(`${many?.action ?? action.action} goods`, [basis(action), many && basis(many)], () => goodsTable(action, many, goods.columns))];
    }
    if (view.each?.includes(action.action)) return eachValue(action);
    return [bound.get(action.action), view.bound?.includes(action.action) ? undefined : drawnControl(action, action === extra)];
  };
  const drawn = (nodes: (HTMLElement | undefined)[]) => nodes.filter((node) => node !== undefined);

  const hidden = ["place_say", "presence_enter", "presence_refresh", "scene_page", ...(goods ? [goods.many] : [])];
  const isMove = ({ action }: Action) => moves.includes(action) && !bound.has(action); // a district's houses are its own
  const first = (action: Action) => (view.first?.includes(action.action) ? view.first.indexOf(action.action) : (view.first?.length ?? 0));
  const own = actions
    .filter((a) => a === extra || !(hidden.includes(a.action) || isMove(a) || isAside(a)))
    .sort((a, b) => first(a) - first(b))
    .flatMap((action): Tab[] => {
      const key = action === extra ? `${action.action}+` : action.action;
      const several = goods?.one === action.action ? find(goods.many) : undefined;
      if (plain(action)) return [{ key, text: "", actions: [action], nodes: [], act: act(action) }];
      const nodes = drawn(nodesOf(action));
      return nodes.length ? [{ key, text: "", actions: several ? [action, several] : [action], nodes }] : [];
    });
  // The Japanese names are the ＠ names; commands that share one stand under it together, each by its label.
  const verbOf = ({ actions: [action] }: Tab) => (language === "ja" && action !== extra && !action!.verb.includes("{") ? action!.verb : "");
  const named = own.flatMap((tab): Tab[] => {
    const verb = verbOf(tab);
    const alike = verb ? own.filter((other) => verbOf(other) === verb) : [tab];
    if (alike.length === 1) return [{ ...tab, text: verb || actionLabel(tab.actions[0]!) }];
    if (tab !== alike[0]) return [];
    const [main = [], ...others] = alike.map(underLabel);
    // An opened form comes after the other labels, which would be out of sight below it.
    const nodes = (main[0] instanceof HTMLDetailsElement ? [...others, main] : [main, ...others]).flat();
    return [{ key: `＠${verb}`, text: verb, actions: alike.flatMap(({ actions }) => actions), nodes }];
  });

  const going = moves.flatMap((id) => find(id) ?? []).filter(isMove);
  const here = scene.subject ? "" : scene.location_id;
  const move = drawn(going.map((action) => (action.action === "scene_enter" ? keep("scene_enter move", [basis(action), here], () => destinations(action, here)) : drawnControl(action))));
  const aside = asides.flatMap((id) => find(id) ?? []);
  const picking = actions.filter((a) => a !== extra && isAside(a) && !asides.includes(a.action)).flatMap((action) => {
    const fold = () => {
      const node = control(action);
      return node && folded(actionLabel(action), node);
    };
    return keep(`${action.action} fold`, basis(action), fold) ?? [];
  });
  tabs = [
    ...named,
    ...(going.length === 1 && going[0]!.action === "scene_back" ? [{ key: "move", text: actionLabel(going[0]!), actions: going, nodes: [], act: act(going[0]!) }] : move.length ? [{ key: "move", text: (language === "ja" && find("scene_enter")?.verb) || actionLabel(find("scene_enter") ?? going[0]!), actions: going.filter((a) => a.action === "scene_enter"), nodes: move }] : []),
  ];
  const rest = [...drawn(aside.map((action) => drawnControl(action))), ...picking];
  if (rest.length || mayLeave(scene)) tabs.push({ key: "more", text: t(language, "play.more"), actions: aside, nodes: rest });
  const next = view.bound?.includes("scene_page") ? undefined : find("scene_page");
  pager = drawn([previousPage(scene), next && button(actionLabel(next), () => pressRow(next, {}, actionLabel(next)))]);

  const names = byId("names");
  const focused = names.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.tab : undefined;
  const strip = (some: Tab[]) => {
    const node = element("div");
    node.append(
      ...some.map((tab) => {
        const name = button(tab.text, () => pressTab(tab));
        name.dataset.tab = tab.key;
        name.classList.toggle("grave", tab.key !== "more" && tab.actions.length > 0 && tab.actions.every(isGrave));
        if (!tab.act) {
          name.setAttribute("aria-pressed", "false");
          name.disabled = false; // opening sends nothing, so it never waits for a reply
        }
        return name;
      }),
    );
    return node;
  };
  names.replaceChildren(markCut(strip(named)), strip(tabs.slice(named.length)));
  if (focused) names.querySelector<HTMLElement>(`[data-tab="${CSS.escape(focused)}"]`)?.focus();
}

function renderScene(scene: Context["scene"]): void {
  const view = viewOf(scene);
  const place = JSON.stringify([scene.kind, scene.location_id, scene.subject]);
  const moved = place !== shownPlace;
  // Only a facility's default title is translated; a selected Home, room or store keeps its own.
  const key = scene.kind === "selection_unavailable" ? "play.unavailable" : `destination.${scene.location_id}`;
  const generic = scene.kind === "selection_unavailable" || scene.title === translate("ja", key, "");
  byId("scene-title").replaceChildren(generic ? translate(language, key, scene.title) : playerText(scene.title));
  const roster = view.roster?.(scene, language, context!.character);
  const dialogue = byId("scene-dialogue");
  dialogue.replaceChildren();
  // Fighters stand where nobody has a line to say; the server's general words would only push them out of sight.
  if (scene.dialogue && !roster) {
    if (scene.speaker) dialogue.append(playerText(scene.speaker.name), t(language, "mark.colon"));
    dialogue.append(playerText(scene.dialogue));
  }
  const extra = offeredActionOf(outcome);
  // The same offers keep their controls, so a rejection or a refresh loses nothing the player typed.
  const offers = JSON.stringify([language, Boolean(listedImages()), place, scene.data, context!.character.held, context!.available_actions, extra]);
  if (offers !== offered) {
    offered = offers;
    const next = extra ? [...context!.available_actions, extra] : context!.available_actions;
    if (moved) {
      forms.clear();
      open = undefined;
      opening = undefined;
    }
    drawNames(scene, view, next, extra);
    commandsHere = readCommands(context!.available_actions, extra);
    let kept = bound && rebind(bound);
    if (bound && !kept && Object.keys(bound.params).length && box().value === bound.text) {
      // Who or what was chosen is gone; its command asks again instead of going without.
      kept = rebind({ text: `＠${bound.offer.names[0]}>`, offer: bound.offer, params: {} });
      if (kept) box().value = kept.text;
    }
    if (beside?.of !== undefined) {
      const more = kept?.text === beside.text ? further(kept) : undefined;
      beside = more && { text: beside.text, ...more };
    } else if (beside) {
      const picks = beside.picks.flatMap((pick) => {
        const again = pick.bound === bound ? kept : rebind(pick.bound);
        return again ? [{ ...pick, bound: again }] : [];
      });
      beside = { ...beside, picks };
    }
    bound = kept;
  }
  shownPlace = place;
  const details = view.details?.(scene, language, readPage) ?? [];
  byId("scene-details").replaceChildren(...details);
  // The action wait hides most commands; what was open comes back at its end, and a place just entered opens then.
  const gated = context!.character.action_wait_ms > 0 && (open !== undefined || tabs.length < 2);
  if (!tabs.some((tab) => tab.key === open) && !gated) {
    // The place opens on what it is for; with nothing of its own, on where to go next.
    const own = tabs.filter((tab) => tab.key !== "move" && tab.key !== "more");
    const move = tabs.find((tab) => tab.key === "move" && tab.nodes.length);
    const idle = !own.length && !details.length && !pager.length && !facts.length;
    const start = view.first?.length === 0 ? undefined : view.first?.[0] === "scene_enter" && move ? move : own.find((tab) => tab.nodes.length);
    open = (start ?? (idle ? move ?? tabs.find((tab) => tab.nodes.length) : undefined))?.key;
  }
  show(open);
  if (moved) byId("commands").scrollTop = 0;
  byId("playing").classList.toggle("detailed", details.length > 0); // more to read than to say
  byId("scene-standing").replaceChildren(...(view.standing?.(scene, language, context!.character) ?? []));
  byId("members").replaceChildren(...(roster?.members ?? scene.members.map(figure)));
  const foes = byId("foes");
  foes.className = byId("members").className = roster ? "plain fighters" : "plain row";
  foes.setAttribute("aria-label", t(language, "play.foes"));
  foes.replaceChildren(...(roster?.foes ?? []));
  foes.hidden = foes.childElementCount === 0;
  setBackdrop(byId("stage"), scene.bgimg);
  renderLog(scene.place_log, context!.character.name, language, moved);
  const say = offerOf("place_say");
  byId("say").hidden = !say && commandsHere.length === 0;
  const { maxLength } = (say?.params_schema.properties as Record<string, Property> | undefined)?.text ?? {};
  if (maxLength) box().maxLength = maxLength;
  else box().removeAttribute("maxlength");
}

export function renderPlay(current: Language): void {
  language = current;
  const status = byId("play-status");
  status.textContent = notice.map(({ key, fallback }) => translate(language, key, fallback ?? t(language, "error.unknown"))).join(" ");
  status.classList.toggle("error", notice.length > 0);
  byId<HTMLButtonElement>("play-reload").disabled = busy;
  for (const option of byId<HTMLSelectElement>("play-refresh").options) option.text = option.value === "0" ? t(language, "play.refreshOff") : t(language, "play.seconds", { seconds: option.value });
  if (!context) return;
  byId("logout").hidden = !mayLeave(context.scene);
  const offer = offeredActionOf(outcome);
  // Rebuilding only for a new observation keeps typed input across unrelated renders.
  if (drawn?.context !== context || drawn.language !== language || drawn.offer !== offer || drawn.images !== listedImages()) {
    drawn = { context, language, offer, images: listedImages() };
    renderStatus(context.character, context.scene);
    renderScene(context.scene);
  }
  if (told?.outcome !== outcome || told?.language !== language) {
    told = { outcome, language };
    byId("play-result").replaceChildren(
      ...resultLines(outcome, language).map((line) => {
        const item = element("li");
        item.append(line);
        return item;
      }),
    );
  }
  renderBox();
  // Disabling a button takes its focus away; one still there after the reply gets it back, unless the player moved on.
  const active = document.activeElement;
  for (const node of document.querySelectorAll<HTMLButtonElement>("#names button:not([aria-pressed]), #actions button, #candidates button, #say button")) {
    const off = node.type === "submit" && node.form?.id === "say" ? !mayEnter() : busy;
    if (off && node === active) unfocused = node;
    node.disabled = off;
  }
  if (!busy) {
    if (document.activeElement === document.body) unfocused?.focus({ preventScroll: true });
    unfocused = undefined;
  }
  renderTimers();
}
