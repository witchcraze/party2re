import { aim, type Bound, commands, further, type Offer, type Pick, type Reading, readText, toward, written } from "../command";
import { byId, element } from "../dom";
import { type MessageKey, t, translate } from "../i18n";
import { followLog } from "../log";
import { viewOf } from "../scenes";
import { foldOf } from "./controls";
import { button } from "./fields";
import { paramsOf } from "./inputs";
import { show } from "./names";
import { execute } from "./requests";
import { type Action, forms, offerOf, play, resting, sending, sentBy, sources, waitOf } from "./state";

export const box = () => byId<HTMLInputElement>("say-text");
export const reading = (): Reading => readText(box().value, play.commandsHere, play.bound);

/** Logging out is the account's and waits for nothing. */
export const leaving = (read: Reading) => read.kind === "ready" && read.offer.action === "logout";
/** The send button works unless a command is under way. */
export const mayEnter = () => !play.busy || play.refreshing || leaving(reading());

/** Puts text into the box, with what was chosen for it. */
export function write(text: string, chosen?: Bound): void {
  if (!text) play.opening = undefined;
  box().value = text;
  play.bound = chosen;
  renderBox();
}

/** Sends what the box means; text that may not have taken effect stays in it. */
async function deliver(action: Action | undefined, params: Record<string, unknown>): Promise<void> {
  if (!action || play.busy || resting(action.action)) return;
  followLog();
  await execute(action.action, paramsOf(action, params), box().value);
}

/** The first thing to press or fill in for the text in the box. */
export const firstChoice = () => document.querySelector<HTMLElement>("#candidates button") ?? [...document.querySelectorAll<HTMLElement>("#actions :is(input, select, button)")].find((node) => node.checkVisibility());

export function submitBox(): void {
  const read = reading();
  if (read.kind === "speech") void deliver(offerOf("place_say"), { text: box().value });
  else if (leaving(read)) byId("logout").click(); // the account's, not a command of the character
  else if (read.kind === "ready") void deliver(sources.get(read.offer), { ...read.offer.fixed, ...read.params });
  else if (read.kind === "form" || (read.kind === "pick" && read.picks.length)) firstChoice()?.focus();
}

/** Commands that only move or look, or change only the look, need no second press; the rest are written into the box and sent from there. */
const atOnce = (action: Action) =>
  ["navigation", "npc"].includes(action.category) ||
  ["alchemy_recipes", "casino_room_spectate", "home_letter_read", "home_notice_ack", "home_theme", "home_wake", "oracle_blackmarket", "player_inspect", "presence_refresh", "run_spectate", "shop_secretshop"].includes(action.action);

/** Whether a press of the button would be refused, lost, or the second one of a double click: a server without waits would run the command twice. */
export function unpressable(node: Element): boolean {
  if (play.busy) return true;
  const command = sentBy(node);
  if (command === undefined) return false;
  const offer = offerOf(command);
  return resting(command) || (play.settling !== undefined && !(offer && atOnce(offer)));
}

/** Commands that lose something the player cannot get back alone. */
export const isGrave = (action: Action | undefined) =>
  ["blackmarket_sacrifice", "contest_photo_delete", "farm_release", "guild_disband", "guild_leave", "home_letter_delete", "home_phrase_forget", "job_change", "store_interior_clean"].includes(action?.action ?? "");

/** On a touch screen the box is focused, which opens the keyboard, only when asked for. */
function rest(typing: boolean): void {
  if (typing || !matchMedia("(pointer: coarse)").matches) box().focus();
  else byId("say").querySelector<HTMLElement>("[type=submit]")!.focus();
}

/** Writes a chosen command and shows what it can still be given. */
function writeChosen(chosen: Bound): void {
  const more = further(chosen);
  play.beside = more ? { text: chosen.text, ...more } : play.beside;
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

/** The command as the box would write it with these values; undefined when a press runs it at once. */
function toWrite(action: Action, params: Record<string, unknown>): { offer: Offer; given: Record<string, unknown> } | undefined {
  if (atOnce(action)) return undefined;
  const given = { ...params, ...action.params_template };
  const offer = play.commandsHere.find((o) => same(sources.get(o)!, action) && o.slots && Object.entries(o.fixed).every(([name, value]) => given[name] === value));
  return offer && { offer, given };
}

/** A listed thing or a command without inputs was pressed. */
export function pressRow(action: Action, params: Record<string, unknown>, shown: string): void {
  const writing = toWrite(action, params);
  if (!writing) return void execute(action.action, paramsOf(action, params));
  writeChosen(written(writing.offer, writing.given, shown));
  rest(false);
}

/** The command that a press of such a row sends by itself. */
export const sentByRow = (action: Action, params: Record<string, unknown>) => () => (toWrite(action, params) ? undefined : action.action);

/** The button of a listed thing or of a command without inputs. */
export const rowButton = (action: Action, params: Record<string, unknown>, text: string, shown = text): HTMLButtonElement =>
  sending(button(text, () => pressRow(action, params, shown)), sentByRow(action, params));

/** What can be done with someone or something, the likeliest first. */
function dealings({ name, value }: { name: string; value?: string }, kind: string): Bound[] {
  const foe = kind === "foe" || kind === "box";
  const listing = foe ? play.commandsHere.filter((o) => o.slots?.({}).some((slot) => slot.rows.some((row) => row.value === value))) : [];
  const first = listing.find((o) => (kind === "box" ? o.action === "run_chest" : o.fixed.operation === "attack")) ?? listing[0];
  const own = name === play.context!.character.name;
  const by = (...actions: string[]) => actions.flatMap((action) => play.commandsHere.find((o) => o.action === action) ?? []);
  const offers = foe ? (first ? [first] : []) : kind === "npc" ? by("npc_talk", "npc_inspect") : own ? by("player_inspect") : by("place_whisper", "player_inspect", "scene_home", "casino_room_kick");
  return offers.map((offer) => toward(offer, { name, value }));
}

/** Words, a command inside them and one that is not known here are the player's own and stay; what was sent last can be recalled again. */
export function replaceable(): boolean {
  const text = box().value;
  const read = readText(text, play.commandsHere);
  return !text.trim() || text === play.pressed || text === play.lastSent || !(["speech", "held"].includes(read.kind) || (read.kind === "pick" && !read.picks.length && read.of === undefined));
}

export function pressWho({ name = "", value, kind = "" }: DOMStringMap): void {
  // The log writes foes as speakers with a mark before their name.
  const listed = kind === "npc" && !value ? [...document.querySelectorAll<HTMLElement>("#foes .who")].find((node) => `@${node.dataset.name}` === name.replace("＠", "@")) : undefined;
  if (listed) return pressWho(listed.dataset);
  const target = { name, value: value || undefined };
  const text = box().value;
  const aimed = aim(text, play.commandsHere, target, play.bound);
  if (aimed) return choose({ text: "", name, bound: aimed });
  const options = dealings(target, kind);
  const read = readText(text, play.commandsHere);
  const whisper = options.find(({ offer }) => offer.action === "place_whisper");
  if (read.kind === "speech" && whisper) {
    // Words already written become a whisper, in the original's order.
    const verb = whisper.offer.names[0];
    const chosen = aim(`${text}＠${verb}>`, play.commandsHere, target);
    write(chosen?.text ?? text, chosen);
    return rest(false);
  }
  if (!replaceable()) return rest(false);
  const chosen = options[0];
  play.beside = chosen && { text: chosen.text, picks: options.map((option) => ({ text: `＠${option.offer.names[0]}`, name, bound: option })) };
  if (chosen) {
    play.pressed = chosen.text;
    write(play.pressed, chosen);
  }
  rest(false);
}

/** Shows what the box's text means: choices or the command's form in place of the other commands, and a line about it. */
export function renderBox(): void {
  const read = reading();
  const none = read.kind === "pick" && read.picks.length === 0;
  const spoken = offerOf("place_say");
  const say = (key: string, vars?: Record<string, string | number>) => t(play.language, `play.${key}` as MessageKey, vars);
  const grave = read.kind === "ready" && isGrave(sources.get(read.offer));
  const waits = read.kind === "ready" && !leaving(read) && resting(read.offer.action);
  // A command that only sleep brings back is known here, though it is not offered.
  const blocked = none && play.context!.scene.support.actions.find((a) => a.blocked_by && [a.verb!, translate(play.language, `action.${a.action}`, "")].some((name) => name && commands(box().value, name)));
  const hints: Record<Reading["kind"], () => string> = {
    empty: () => "",
    speech: () => (spoken ? "" : say("hint.unknown")),
    held: () => say("hint.held"),
    ready: () => (waits ? say("hint.wait") : play.beside?.of !== undefined && play.beside.text === box().value ? say("hint.further", { of: play.beside.of }) : say(grave ? "hint.grave" : "hint.ready")),
    extra: () => say("hint.extra"),
    form: () => say("hint.form"),
    missing: () => say("hint.missing", { of: (read as Extract<Reading, { kind: "missing" }>).of }),
    pick: () => {
      const { of, picks } = read as Extract<Reading, { kind: "pick" }>;
      if (of !== undefined) return say((none ? "hint.none" : "hint.rows"), { of, count: picks.length });
      if (!none) return say("hint.commands", { count: picks.length });
      return say(blocked ? `rest.${blocked.blocked_by}` : "hint.unknown");
    },
  };
  const hint = hints[read.kind]();
  if (byId("say-hint").textContent !== hint) byId("say-hint").textContent = hint;

  if (play.beside && box().value !== play.beside.text) play.beside = undefined;
  // A pressed name shows its command's own list, which typing on then narrows.
  const listed = read.kind === "pick" && play.opening !== undefined && play.opening.key === play.open && box().value === play.opening.text && play.tabs.some((tab) => tab.key === play.open);
  const picks = listed ? [] : play.beside && read.kind !== "pick" ? play.beside.picks : read.kind === "pick" ? read.picks : [];
  const aloud = spoken && (read.kind === "held" || (none && read.of === undefined));
  // The opposing sides stand apart, as no command tells whether it is meant for friend or foe.
  const of = play.beside && read.kind !== "pick" ? play.beside.of : read.kind === "pick" ? read.of : undefined;
  const sides = (of === undefined ? [] : viewOf(play.context!.scene).sides?.(play.context!.scene) ?? [])
    .map(([label, ids]) => ({ label: t(play.language, label), picks: picks.filter(({ bound }) => ids.includes(String(Object.values(bound.params).at(-1)))) }))
    .filter((side) => side.picks.length);
  const apart = sides.flatMap((side) => side.picks).length === picks.length;
  const shown = JSON.stringify([play.language, sides.map((side) => side.picks.length), picks.map((pick) => [pick.text, pick.bound.text, pick.bound.params, play.beside && pick.bound === play.bound]), aloud]);
  const candidates = byId("candidates");
  if (candidates.dataset.shown !== shown) {
    candidates.dataset.shown = shown;
    const choice = (pick: Pick) => {
      const node = button(pick.text, () => choose(pick));
      if (play.beside) node.setAttribute("aria-pressed", String(pick.bound === play.bound));
      return node;
    };
    candidates.replaceChildren(
      ...(apart ? sides.map((side) => {
        const node = element("div");
        node.className = "side";
        node.setAttribute("role", "group");
        node.setAttribute("aria-label", side.label);
        const label = element("span", side.label);
        label.setAttribute("aria-hidden", "true");
        const row = element("div");
        row.append(...side.picks.map(choice));
        node.append(label, row);
        return node;
      }) : picks.map(choice)),
      ...(aloud ? [button(say("sayAnyway"), () => void deliver(spoken, { text: box().value }))] : []),
    );
  }
  // Whom the command is aimed at is marked where they stand.
  const aimed = read.kind === "ready" ? Object.values(read.params) : [];
  for (const node of document.querySelectorAll<HTMLElement>(".place .fighter.who")) node.setAttribute("aria-pressed", String(aimed.includes(node.dataset.value)));
  const before = play.asked?.action;
  play.asked = read.kind === "form" ? sources.get(read.offer) : undefined;
  const form = play.asked && play.tabs.find((tab) => tab.actions.includes(play.asked!));
  if (form && form.key !== play.open) show(form.key);
  const fold = play.asked && play.asked.action !== before && forms.get(foldOf(play.asked))?.node;
  if (fold instanceof HTMLDetailsElement) fold.open = true;
  // The choices take the list's place; it comes back where the player left it, for the next turn too.
  const panel = byId("commands");
  const picking = candidates.childElementCount > 0;
  if (picking && !panel.classList.contains("picking")) {
    play.leftAt = { key: play.open, top: panel.scrollTop };
    panel.scrollTop = 0;
  }
  panel.classList.toggle("picking", picking);
  if (!picking && play.leftAt) {
    if (play.leftAt.key === play.open) panel.scrollTop = play.leftAt.top;
    play.leftAt = undefined;
  }
  byId("playing").classList.toggle("choosing", read.kind !== "empty" && read.kind !== "speech");

  const runs = read.kind !== "empty" && read.kind !== "speech";
  const enter = byId("say").querySelector<HTMLButtonElement>("[type=submit]")!;
  enter.textContent = runs || !spoken ? say("run") : translate(play.language, "action.place_say", spoken.label);
  enter.classList.toggle("ready", read.kind === "ready" && !waits);
  // It fills until it can be pressed; it stays focusable, so that a player who waits for it keeps their place.
  enter.setAttribute("aria-disabled", String(waits));
  const since = String(play.receivedAt);
  if (waits && !(enter.classList.contains("filling") && enter.dataset.since === since)) {
    // Each observation counts its own wait, so the filling starts over from where that one stands.
    enter.classList.remove("filling");
    void enter.offsetWidth;
    enter.dataset.since = since;
    enter.style.setProperty("--wait", `${play.waitFull}s`);
    enter.style.setProperty("--waited", `${waitOf(play.context!) - play.waitFull - (Date.now() - play.receivedAt) / 1000}s`);
  }
  enter.classList.toggle("filling", waits);
  enter.classList.toggle("grave", grave);
  if (enter !== document.activeElement) enter.disabled = !mayEnter(); // renderPlay keeps the focus of one that has it
  const again = byId("say-again");
  again.hidden = box().value === "" && play.lastSent === "";
  again.textContent = box().value ? "×" : "↑";
  again.setAttribute("aria-label", say((box().value ? "clear" : "recall")));
}
