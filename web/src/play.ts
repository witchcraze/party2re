import { further } from "./command";
import { byId, element } from "./dom";
import { type EnglishKey, type Language, type MessageKey, t, translate } from "./i18n";
import { look, setBackdrop, wear } from "./images";
import { initLog, renderLog, resetLog } from "./log";
import { box, firstChoice, leaving, mayEnter, pressWho, reading, renderBox, submitBox, unpressable, write } from "./play/box";
import { readPage } from "./play/controls";
import type { Property } from "./play/inputs";
import { arrive, fighters, showChanges } from "./play/motion";
import { drawNames, mayLeave, openMenu, show } from "./play/names";
import { readCommands, rebind } from "./play/offers";
import { accept, execute, readEvery, refresh, watch } from "./play/requests";
import { initSpeech, renderSpeech } from "./play/speech";
import { type Action, type Context, forms, left, offerOf, play, resting, type Schemas, waitOf } from "./play/state";
import { figure, playerText } from "./presence";
import { viewOf } from "./scenes";
import { offeredActionOf, type Outcome, resultLines } from "./scenes/results";

export { openMenu } from "./play/names";

let tick: ReturnType<typeof setInterval> | undefined;
let unfocused: HTMLElement | undefined; // the button that lost the focus to a running request or to its own redrawing
let drawn: { context: Context; language: Language; offer: Action | undefined; look: string } | undefined;
let shownPlace: string | undefined; // the place whose commands are drawn; another one starts over
let fought: { battle: string | undefined; most: number; broad: boolean } | undefined; // the most seen on one side in the battle last drawn, and whether a large foe was among them
let told: { outcome: Outcome | undefined; language: Language } | undefined; // the result last drawn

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

export function openPlay(id: string, initial: Context): void {
  if (play.characterId === id && play.context) return;
  play.characterId = id;
  accept(initial);
  tick = setInterval(() => {
    const every = readEvery();
    if (every > 0 && !play.busy && !play.held && Date.now() >= play.refreshAt && (play.refreshEvery || !document.hidden)) {
      play.refreshAt = Date.now() + every * 1000; // a failed read also waits a full interval
      void (play.refreshEvery ? refresh() : watch());
    }
    renderTimers();
  }, 1000);
}

/** Holds background reads while a logout is pending; a failed logout resumes them, or signs out if a read found the session ended. */
export function holdPlay(hold: boolean): void {
  play.held = hold;
  play.awaiting = undefined; // whoever leaves sends nothing more
  if (!hold && play.ended) {
    play.ended = false;
    return play.sessionEnded();
  }
  // A failed logout returns to the same play view, which does not reschedule, so a read missed meanwhile runs now.
  if (!hold && play.missed && !play.busy && play.context) {
    play.missed = false;
    void refresh();
  }
}

export function closePlay(): void {
  play.epoch++;
  clearTimeout(play.poll);
  clearTimeout(play.lift);
  clearTimeout(play.settling);
  play.settling = undefined;
  clearInterval(tick);
  wear(undefined); // the top page is drawn by the hour again
  play.characterId = play.context = drawn = play.offered = play.outcome = undefined;
  play.busy = play.refreshing = play.held = play.missed = play.ended = false;
  play.awaiting = undefined;
  play.notice = [];
  play.refreshEvery = 0;
  byId<HTMLSelectElement>("play-refresh").value = "0";
  told = shownPlace = fought = undefined;
  resetLog(); // a left view keeps no whispers
  openMenu(false);
  play.tabs = play.facts = play.pager = [];
  show(undefined);
  byId("names").replaceChildren();
  forms.clear(); // a left view keeps no typed password
  play.opening = play.leftAt = undefined;
  unfocused = undefined;
  play.lastSent = "";
  play.commandsHere = [];
  box().value = "";
  play.bound = play.beside = undefined;
  play.pressed = "";
}

export function initPlay(onRender: () => void, onSessionEnded: () => void): void {
  play.render = onRender;
  play.sessionEnded = onSessionEnded;
  initLog();
  initSpeech();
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
    if (who && !play.busy) pressWho(who.dataset);
  });
  byId("say").addEventListener("submit", (event) => {
    event.preventDefault();
    const read = reading();
    if (read.kind === "ready" && !leaving(read) && resting(read.offer.action)) return; // too early, and never sent by itself later
    if (play.busy && !leaving(read)) play.awaiting = box().value;
    else submitBox();
  });
  byId("say-again").addEventListener("click", () => {
    write(box().value ? "" : play.lastSent);
    box().focus();
  });
  box().addEventListener("input", () => {
    if (play.bound && !box().value.startsWith(play.bound.text)) play.bound = undefined;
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
    else if (event.key === "ArrowUp" && !box().value && play.lastSent) write(play.lastSent);
    else if (event.key === "ArrowDown" && firstChoice()) firstChoice()!.focus();
    else return;
    event.preventDefault();
  });
  byId("candidates").addEventListener("keydown", (event) => {
    const step = { ArrowDown: 1, ArrowRight: 1, ArrowUp: -1, ArrowLeft: -1 }[event.key];
    if (event.key !== "Escape" && !step) return;
    event.preventDefault();
    const all = [...byId("candidates").querySelectorAll<HTMLElement>("button")];
    (step ? all[all.indexOf(document.activeElement as HTMLElement) + step] ?? (step < 0 ? box() : undefined) : box())?.focus();
  });
  // The browser would word a refused field in its own language, also in a message that stays open while typing.
  const word = ({ target }: Event): void => {
    const field = target as HTMLInputElement;
    field.setCustomValidity(""); // its own fault remains, if any
    field.setCustomValidity(faultOf(field));
  };
  for (const type of ["invalid", "input"]) byId("actions").addEventListener(type, word, true);
  // Safari ignores the scroll margins that keep a field's name in sight when the focus moves. A press, or a button given its focus back, moves nothing.
  byId("actions").addEventListener("focusin", ({ target }) => {
    if (target !== unfocused && !(target as HTMLElement).matches(":active")) (target as HTMLElement).scrollIntoView({ block: "nearest" });
  });
  // A list's headings stay in sight right below the names, which take one line or more.
  new ResizeObserver(() => byId("commands").style.setProperty("--names", `${byId("names").offsetHeight}px`)).observe(byId("names"));
  // Phones that lay the keyboard over the page report it only here.
  visualViewport?.addEventListener("resize", () => document.documentElement.style.setProperty("--view", `${visualViewport!.height}px`));
  const interval = byId<HTMLSelectElement>("play-refresh");
  interval.append(...refreshChoices.map((seconds) => Object.assign(element("option"), { value: String(seconds) })));
  interval.addEventListener("change", () => {
    play.refreshEvery = Number(interval.value);
    play.refreshAt = Date.now() + readEvery() * 1000;
    renderTimers();
  });
}

/** Whether one control stands for the other after a redraw: a person by who it is, since the HP beside the name changes, a field by its name, a button by its words. */
const sameControl = (a: HTMLElement, b: HTMLElement): boolean =>
  b.dataset.name !== undefined ? a.dataset.name === b.dataset.name && a.dataset.value === b.dataset.value : a.getAttribute("name") === b.getAttribute("name") && (b.localName !== "button" || a.textContent === b.textContent);

/** What to correct in a field that the browser refuses, or nothing. */
function faultOf({ validity, min, max }: HTMLInputElement): string {
  if (validity.valid) return "";
  if (validity.rangeUnderflow) return t(play.language, "play.fieldLeast", { min });
  if (validity.rangeOverflow) return t(play.language, "play.fieldMost", { max });
  return t(play.language, validity.stepMismatch || validity.badInput ? "play.fieldWhole" : "play.fieldEmpty");
}

function renderTimers(): void {
  if (!play.context) return;
  const wait = left(waitOf(play.context));
  const gauge = byId<HTMLProgressElement>("wait-gauge");
  gauge.max = Math.max(play.waitFull, 1);
  gauge.value = gauge.max - Math.min(wait, gauge.max);
  const { scene, character, ongoing_actions } = play.context;
  const asleep = ongoing_actions.find((work) => work.action_type === "home_sleep" && !work.is_ready);
  const rows: HTMLElement[] = [];
  // A sleeper can do nothing before they wake, which the next row tells.
  if (!asleep) rows.push(element("li", wait > 0 ? t(play.language, "play.waitFor", { seconds: wait }) : viewOf(scene).waits?.(scene, play.language, character) ?? t(play.language, "play.ready")));
  if (wait > 0 && rows[0]) rows[0].className = "waiting";
  const resting = byId("scene-standing").querySelector(".left");
  const still = asleep ? left(asleep.remaining_seconds) : 0;
  if (resting) resting.textContent = still > 0 ? t(play.language, "play.sleep.left", { time: `${Math.floor(still / 60)}:${String(still % 60).padStart(2, "0")}` }) : t(play.language, "play.sleep.over");
  for (const work of play.context.ongoing_actions) {
    const label = translate(play.language, `ongoing.${work.action_type}`, work.label);
    const seconds = work.is_ready ? 0 : left(work.remaining_seconds);
    rows.push(element("li", seconds > 0 ? t(play.language, "play.timer", { label, seconds }) : t(play.language, "play.due", { label })));
  }
  if (play.refreshEvery > 0) rows.push(element("li", t(play.language, "play.refreshIn", { seconds: Math.max(0, Math.ceil((play.refreshAt - Date.now()) / 1000)) })));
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
    [t(play.language, "field.job"), element("dd", `${c.job_name} Lv${c.level}`)],
    [t(play.language, "stat.hp"), meter("hp", c.hp, c.max_hp)],
    [t(play.language, "stat.mp"), meter("mp", c.mp, c.max_mp)],
    [t(play.language, "stat.gold"), element("dd", `${c.gold}G`)],
    [t(play.language, "stat.attack"), element("dd", String(c.attack))],
    [t(play.language, "stat.defense"), element("dd", String(c.defense))],
    [t(play.language, "stat.agility"), element("dd", String(c.agility))],
  ];
  for (const hand of ["weapon", "armor", "item"] as const) {
    const held = c.held[hand];
    const cell = element("dd");
    cell.append(held ? playerText(held.custom_name || held.name) : t(play.language, "held.none"));
    rows.push([t(play.language, `held.${hand}`), cell]);
  }
  for (const [term, value] of viewOf(scene).status?.(scene, play.language, c) ?? []) {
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

function renderScene(scene: Context["scene"]): void {
  const view = viewOf(scene);
  const place = JSON.stringify([scene.kind, scene.location_id, scene.subject]);
  const moved = place !== shownPlace;
  // Only a facility's default title is translated; a selected Home, room or store keeps its own.
  const key = scene.kind === "selection_unavailable" ? "play.unavailable" : `destination.${scene.location_id}`;
  const generic = scene.kind === "selection_unavailable" || scene.title === translate("ja", key, "");
  byId("scene-title").replaceChildren(generic ? translate(play.language, key, scene.title) : playerText(scene.title));
  const roster = view.roster?.(scene, play.language, play.context!.character);
  const extra = offeredActionOf(play.outcome);
  // The same offers keep their controls, so a rejection or a refresh loses nothing the player typed.
  const offers = JSON.stringify([play.language, look(), place, scene.data, scene.support, play.context!.character.held, play.context!.available_actions, extra]);
  if (offers !== play.offered) {
    play.offered = offers;
    const next = extra ? [...play.context!.available_actions, extra] : play.context!.available_actions;
    if (moved) {
      forms.clear();
      play.open = undefined;
      play.opening = undefined;
    }
    drawNames(scene, view, next, extra);
    play.commandsHere = readCommands(play.context!.available_actions, extra);
    let kept = play.bound && rebind(play.bound);
    if (play.bound && !kept && Object.keys(play.bound.params).length && box().value === play.bound.text) {
      // Who or what was chosen is gone; its command asks again instead of going without.
      kept = rebind({ text: `＠${play.bound.offer.names[0]}>`, offer: play.bound.offer, params: {} });
      if (kept) box().value = kept.text;
    }
    if (play.beside?.of !== undefined) {
      const more = kept?.text === play.beside.text ? further(kept) : undefined;
      play.beside = more && { text: play.beside.text, ...more };
    } else if (play.beside) {
      const picks = play.beside.picks.flatMap((pick) => {
        const again = pick.bound === play.bound ? kept : rebind(pick.bound);
        return again ? [{ ...pick, bound: again }] : [];
      });
      play.beside = { ...play.beside, picks };
    }
    play.bound = kept;
  }
  shownPlace = place;
  const details = view.details?.(scene, play.language, readPage) ?? [];
  byId("scene-details").replaceChildren(...details);
  const wanted = view.now?.(scene);
  const tab = wanted && play.tabs.find((tab) => tab.nodes.length && tab.actions.some(({ action }) => action === wanted));
  const now = tab ? wanted : undefined; // what is not offered yet comes up when it is
  if (moved || now !== play.now) {
    if (tab && !document.activeElement?.matches("#actions :is(input, select)")) play.open = tab.key; // not while a form is filled in
    play.now = now;
  }
  if (!play.tabs.some((tab) => tab.key === play.open)) {
    // The place opens on what it is for; with nothing of its own, on where to go next.
    const own = play.tabs.filter((tab) => tab.key !== "move" && tab.key !== "more");
    const move = play.tabs.find((tab) => tab.key === "move" && tab.nodes.length);
    const idle = !own.length && !details.length && !play.pager.length && !play.facts.length;
    const start = view.first?.length === 0 ? undefined : view.first?.[0] === "scene_enter" && move ? move : own.find((tab) => tab.nodes.length);
    play.open = (start ?? (idle ? move ?? play.tabs.find((tab) => tab.nodes.length) : undefined))?.key;
  }
  show(play.open);
  if (moved) {
    byId("commands").scrollTop = 0;
    play.leftAt = undefined;
  }
  byId("playing").classList.toggle("detailed", details.length > 0); // more to read than to say
  byId("playing").classList.toggle("stocked", Boolean(view.goods));
  byId("scene-standing").replaceChildren(...(view.standing?.(scene, play.language, play.context!.character) ?? []));
  const stage = byId("stage");
  // The server drops a fallen foe; those left keep their size until the next battle.
  const before = fought?.battle && fought.battle === roster?.battle ? fought : undefined;
  const last = before && fighters(stage);
  byId("members").replaceChildren(...(roster?.members ?? scene.members.map(figure)));
  const foes = byId("foes");
  foes.className = byId("members").className = roster ? "plain fighters" : "plain row";
  foes.setAttribute("aria-label", t(play.language, "play.foes"));
  foes.replaceChildren(...(roster?.foes ?? []));
  foes.hidden = foes.childElementCount === 0;
  const abreast = Math.max(foes.childElementCount, byId("members").childElementCount);
  const most = Math.max(abreast, before?.most ?? 0);
  const broad = Boolean(before?.broad || stage.querySelector(".fighter :is(.medium, .large)"));
  fought = roster && { battle: roster.battle, most, broad };
  stage.dataset.abreast = String(most);
  stage.classList.toggle("broad", broad);
  if (last) showChanges(stage, foes, last);
  renderSpeech(scene, play.language, moved);
  setBackdrop(stage, scene.bgimg);
  if (moved) arrive(stage);
  renderLog(scene.place_log, play.context!.character.name, play.language, moved);
  const say = offerOf("place_say");
  byId("say").hidden = !say && play.commandsHere.length === 0;
  const { maxLength } = (say?.params_schema.properties as Record<string, Property> | undefined)?.text ?? {};
  if (maxLength) box().maxLength = maxLength;
  else box().removeAttribute("maxlength");
}

export function renderPlay(current: Language): void {
  play.language = current;
  const status = byId("play-status");
  status.textContent = play.notice.map(({ key, fallback }) => translate(play.language, key, fallback ?? t(play.language, "error.unknown"))).join(" ");
  status.classList.toggle("error", play.notice.length > 0);
  byId<HTMLButtonElement>("play-reload").disabled = play.busy;
  for (const option of byId<HTMLSelectElement>("play-refresh").options) option.text = option.value === "0" ? t(play.language, "play.refreshOff") : t(play.language, "play.seconds", { seconds: option.value });
  if (!play.context) return;
  byId("logout").hidden = !mayLeave(play.context.scene);
  const offer = offeredActionOf(play.outcome);
  // Rebuilding only for a new observation keeps typed input across unrelated renders.
  if (drawn?.context !== play.context || drawn.language !== play.language || drawn.offer !== offer || drawn.look !== look()) {
    drawn = { context: play.context, language: play.language, offer, look: look() };
    const held = document.activeElement as HTMLElement | null;
    const region = held?.closest("#actions, #foes, #members")?.id;
    renderStatus(play.context.character, play.context.scene);
    renderScene(play.context.scene);
    // What is drawn anew, as in a battle whenever somebody acts, takes the focus of what it replaces.
    if (region && !held!.isConnected) unfocused = [...byId(region).querySelectorAll<HTMLElement>(held!.localName)].find((node) => sameControl(node, held!));
  }
  if (told?.outcome !== play.outcome || told?.language !== play.language) {
    told = { outcome: play.outcome, language: play.language };
    byId("play-result").replaceChildren(
      ...resultLines(play.outcome, play.language).map((line) => {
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
    const off = node.type === "submit" && node.form?.id === "say" ? !mayEnter() : unpressable(node);
    if (off && node === active) unfocused = node;
    node.disabled = off;
  }
  if (!play.busy) {
    if (document.activeElement === document.body) unfocused?.focus({ preventScroll: true });
    unfocused = undefined;
  }
  renderTimers();
}
