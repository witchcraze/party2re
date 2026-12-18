import { api, call, outcomeUnknown, sceneAt, type Failure, type Scene } from "./api/client";
import type { components } from "./api/schema.gen";
import { t, translate, type Language, type MessageKey } from "./i18n";
import { characterItem, logLine, playerText } from "./presence";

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
type Choice = { value: unknown; text: string };
/** One input of a command's form. Typed inputs may still list samples; the others take one of their choices. */
type Input = { name: string; property: Property; required: boolean; choices?: Choice[]; typed: boolean };
/** A drawn input and how to read it; a value read as undefined is omitted. */
type Field = { node: HTMLElement; read: () => unknown };
type Notice = { key: string; fallback?: string };
type Receipt = Schemas["RunReceipt"];

// Every command input and word-valued choice has a dictionary label (en is held to ja's keys), so the
// type check fails before a raw schema name reaches a form. command_id is minted; run_id and version are templated.
type InputNames<P> = P extends unknown ? (string extends keyof P ? never : Exclude<keyof P, "command_id" | "run_id" | "version"> & string) : never;
type ChoiceKeys<P> = P extends unknown
  ? { [K in InputNames<P>]: NonNullable<P[K]> extends infer V ? (V extends string ? (string extends V ? never : `${K}.${V}`) : never) : never }[InputNames<P>]
  : never;
type ActionInputs = NonNullable<Schemas["GatewayActionParams"][keyof Schemas["GatewayActionParams"]]>;
type Labelled<K extends MessageKey> = K;
export type InputLabels = Labelled<`param.${InputNames<ActionInputs>}` | ChoiceKeys<ActionInputs>>;

// GET-only retries for work past its deadline; afterwards the manual Reload remains.
// The original's 更新 choices in seconds; 0 is なし, its default.
const refreshChoices = [0, 10, 15, 20, 30, 60, 90];
const overdueDelays = [5, 10, 30, 60];
// The original forms' order (＠パーティー, then ＠operation>target); other inputs follow in schema order.
const fieldOrder = ["name", "stage_id", "stage", "speed", "operation", "target_id", "input"];
// One command identity per submission; the browser never resends one.
const mint = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");

let characterId: string | undefined;
let context: Context | undefined;
let receivedAt = 0; // when context arrived; countdowns run from here
let epoch = 0; // bumped on close, so a response for a left view changes nothing
let busy = false;
let held = false; // the account is signing out; background reads wait
let missed = false; // a deadline read came due while held
let ended = false; // a read found the session ended while held; the logout's own result decides whether that is reported
let notice: Notice[] = [];
let overdueAttempt = 0;
let refreshEvery = 0; // the chosen 更新 interval in seconds
let refreshAt = 0; // when the next automatic GET is due; each new context restarts it, as a page load did
let poll: ReturnType<typeof setTimeout> | undefined;
let tick: ReturnType<typeof setInterval> | undefined;
let drawn: { context: Context; language: Language } | undefined;
let offered: string | undefined; // what the drawn controls were built from; unset to rebuild them
let receipt: Receipt | undefined; // the last run command's own result
let invited: Extract<Schemas["InviteResult"], { candidates: unknown }> | undefined; // an invitation without a recipient lists who is present
let language: Language = "en";
let render = (): void => {};
let sessionEnded = (): void => {};

const byId = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;
const element = <K extends keyof HTMLElementTagNameMap>(tag: K, text?: string) => {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  return node;
};

function accept(next: Context): void {
  context = next;
  receivedAt = Date.now();
  refreshAt = receivedAt + refreshEvery * 1000;
  schedule();
}

/** Reads by GET at the next deadline or the action wait's end, then retries overdue work a bounded number of times. Sleep waits for an explicit Wake. */
function schedule(): void {
  clearTimeout(poll);
  const work = context!.ongoing_actions;
  const delays = work.filter((a) => !a.is_ready).map((a) => a.remaining_seconds + 1);
  // The action wait hides gated commands; its end is read like any deadline.
  if (context!.character.action_wait_ms > 0) delays.push(context!.character.action_wait_ms / 1000 + 0.1);
  if (!work.some((a) => a.is_ready && a.id !== "sleep")) overdueAttempt = 0;
  else if (overdueAttempt < overdueDelays.length) delays.push(overdueDelays[overdueAttempt++]!);
  if (delays.length) poll = setTimeout(due, Math.min(...delays) * 1000);
}

function due(): void {
  if (held) missed = true;
  else if (!busy) void reload();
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
async function reload(...keep: Notice[]): Promise<void> {
  const id = characterId!;
  const result = await run(() => api.GET("/api/v1/characters/{id}/context", { params: { path: { id } } }));
  if (!result) return;
  if (result.ok) accept(result.data);
  notice = result.ok ? keep : [...keep, { key: "account.contextFailed" }, { key: result.key }];
  render();
}

async function execute(action: string, params: Record<string, unknown>): Promise<void> {
  const id = characterId!;
  const result = await run(() =>
    api.POST("/api/v1/characters/{id}/actions", {
      params: { path: { id } },
      body: { action: action as Schemas["CharacterActionRequest"]["action"], params: params as Schemas["CharacterActionRequest"]["params"] },
    }),
  );
  if (!result) return;
  const data = result.ok ? (result.data.result as Partial<Receipt & Schemas["InviteResult"]> | undefined) : undefined;
  receipt = data?.run_id ? (data as Receipt) : undefined;
  invited = data && "candidates" in data ? (data as typeof invited) : undefined;
  if (result.ok) {
    offered = undefined; // the command took effect, so its form starts over
    if (result.data.context) {
      accept(result.data.context);
      notice = [];
      return render();
    }
    return reload(); // the command succeeded; only the refresh is repeated
  }
  // An unknown outcome is never resent: GET shows whether the command took effect.
  if (outcomeUnknown(result)) return reload({ key: "play.unknown" }, { key: result.key });
  const body = (result.body ?? {}) as { error?: { message?: unknown }; context?: Context | null };
  const rejection = { key: result.key, fallback: typeof body.error?.message === "string" ? body.error.message : undefined };
  if (!body.context) return reload(rejection);
  accept(body.context);
  notice = [rejection];
  render();
}

export function openPlay(id: string, initial: Context): void {
  if (characterId === id && context) return;
  characterId = id;
  accept(initial);
  tick = setInterval(() => {
    if (refreshEvery > 0 && !busy && !held && Date.now() >= refreshAt) {
      refreshAt = Date.now() + refreshEvery * 1000; // a failed read also waits a full interval
      void reload();
    }
    renderTimers();
  }, 1000);
}

/** Holds background reads while a logout is pending; a failed logout resumes them, or signs out if a read found the session ended. */
export function holdPlay(hold: boolean): void {
  held = hold;
  if (!hold && ended) {
    ended = false;
    return sessionEnded();
  }
  // A failed logout returns to the same play view, which does not reschedule, so a read missed meanwhile runs now.
  if (!hold && missed && !busy && context) {
    missed = false;
    void reload();
  }
}

export function closePlay(): void {
  epoch++;
  clearTimeout(poll);
  clearInterval(tick);
  characterId = context = drawn = offered = receipt = invited = undefined;
  busy = held = missed = ended = false;
  notice = [];
  overdueAttempt = 0;
  refreshEvery = 0;
  byId<HTMLSelectElement>("play-refresh").value = "0";
  byId("actions").replaceChildren(); // a left view keeps no typed password
}

export function initPlay(onRender: () => void, onSessionEnded: () => void): void {
  render = onRender;
  sessionEnded = onSessionEnded;
  byId("play-reload").addEventListener("click", () => void reload());
  const refresh = byId<HTMLSelectElement>("play-refresh");
  refresh.append(...refreshChoices.map((seconds) => Object.assign(element("option"), { value: String(seconds) })));
  refresh.addEventListener("change", () => {
    refreshEvery = Number(refresh.value);
    refreshAt = Date.now() + refreshEvery * 1000;
    renderTimers();
  });
}

/** The owned run observation, when the scene is one. */
const runOf = (scene: Scene) => (sceneAt(scene, "activity", ["adventure"]) ? scene.data.run : undefined);

/** Seconds left on a countdown observed at receivedAt. */
const left = (seconds: number) => Math.max(0, Math.ceil(seconds - (Date.now() - receivedAt) / 1000));

function renderTimers(): void {
  if (!context) return;
  const run = runOf(context.scene);
  // A run paces its members by its own interval, measured on the server clock.
  const pacing = run ? (Date.parse(run.ready_at) - Date.parse(run.server_time)) / 1000 : 0;
  const wait = left(Math.max(context.character.action_wait_ms / 1000, pacing));
  const rows = [element("li", wait > 0 ? t(language, "play.waitFor", { seconds: wait }) : t(language, "play.ready"))];
  for (const work of context.ongoing_actions) {
    const label = translate(language, `ongoing.${work.action_type}`, work.label);
    const seconds = work.is_ready ? 0 : left(work.remaining_seconds);
    rows.push(element("li", seconds > 0 ? t(language, "play.timer", { label, seconds }) : t(language, "play.due", { label })));
  }
  if (refreshEvery > 0) rows.push(element("li", t(language, "play.refreshIn", { seconds: Math.max(0, Math.ceil((refreshAt - Date.now()) / 1000)) })));
  byId("timers").replaceChildren(...rows);
}

function meter(value: number, max: number): HTMLElement {
  const bar = element("meter");
  bar.min = 0;
  bar.max = Math.max(max, 1);
  bar.value = value;
  bar.setAttribute("aria-hidden", "true"); // the adjacent text states the same numbers
  const cell = element("dd", `${value} / ${max} `);
  cell.append(bar);
  return cell;
}

function renderStatus(c: Context["character"]): void {
  const rows: [string, HTMLElement][] = [
    [t(language, "field.job"), element("dd", `${translate(language, `job.${c.job_id}`, c.job_name)} Lv${c.level}`)],
    [t(language, "stat.hp"), meter(c.hp, c.max_hp)],
    [t(language, "stat.mp"), meter(c.mp, c.max_mp)],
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
  byId("status-list").replaceChildren(...rows.flatMap(([term, value]) => [element("dt", term), value]));
}

function memberItem(member: Context["scene"]["members"][number]): HTMLLIElement {
  const item = characterItem(member);
  item.append(playerText(member.name));
  return item;
}

function logEntry(entry: Context["scene"]["place_log"][number]): HTMLLIElement {
  const item = logLine(entry, language);
  if (entry.private) item.className = "whisper";
  return item;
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

/** A listed row as the original prints it: its names (a nameless one its value), how many, its price and a weapon or armor shop's 強さ and 重さ. */
function rowText(row: unknown, { label = [], price }: List, value: string): string {
  const { custom_name, quantity, power, weight } = row as { custom_name?: string; quantity?: number; power?: number; weight?: number };
  const amount = price && (at(row, price.field)[0] as number | undefined);
  const names = label.flatMap((field) => (field === "name" && custom_name ? [custom_name] : at(row, field))).filter((name) => name !== "");
  return [
    named(names.join(" ") || value, quantity ?? 1),
    price && amount !== undefined && t(language, `unit.${price.unit}`, { price: amount }),
    // The weapon and armor shops' tables add 強さ and 重さ (weapon.cgi:81, armor.cgi:79); an omitted value is 0.
    price?.field === "retail_price" && ["shop_weapon", "shop_armor"].includes(context!.scene.location_id) && t(language, "play.gear", { power: power ?? 0, weight: weight ?? 0 }),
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
  if (!Array.isArray(source)) return property.enum?.map((value) => ({ value, text: word(value) }));
  const rows = new Map<unknown, string>();
  for (const list of source) {
    if (list === "player") continue;
    for (const row of at(context, list.list)) {
      const value = list.value ? at(row, list.value)[0] : row;
      if (value === undefined || rows.has(value) || (property.enum && !property.enum.includes(value))) continue;
      rows.set(value, rowText(row, list, word(value)));
    }
  }
  return [...rows].map(([value, text]) => ({ value, text }));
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
  // A form may name a shared input its own way, as the original's ＠チャレンジ and ＠闘技場 forms do.
  const text = translate(language, `param.${action}.${name}`, translate(language, `param.${name}`, name));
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

/** One offered command, built from its params schema; selected constants come from params_template. */
function control(action: Action): HTMLElement | undefined {
  const label = translate(language, `action.${action.action}`, action.label);
  const properties = action.params_schema.properties as Record<string, Property>;
  const template = action.params_template ?? {};
  // A schema constant is sent even when the template omits it; the template still wins.
  const consts = Object.fromEntries(Object.entries(properties).flatMap(([name, p]) => ("const" in p ? [[name, p.const]] : [])));
  const submit = (params: Record<string, unknown>) =>
    void execute(action.action, { ...consts, ...params, ...template, ...("command_id" in properties && { command_id: mint() }) });
  const rank = (name: string) => (fieldOrder.includes(name) ? fieldOrder.indexOf(name) : fieldOrder.length);
  const inputs = Object.entries(properties)
    .filter(([name, p]) => name !== "command_id" && !(name in template) && !("const" in p) && p["x-source"] !== "template")
    .map(([name, property]): Input => {
      const choices = choicesOf(name, property);
      return { name, property, required: action.params_schema.required.includes(name), choices, typed: !choices || Boolean(property["x-source"]?.includes("player")) };
    })
    .sort((a, b) => rank(a.name) - rank(b.name));
  const unlisted = (i: Input) => !i.typed && i.choices!.length === 0;
  // Nothing to choose from: the command has no valid input now, and an optional choice is not asked.
  if (inputs.some((i) => i.required && unlisted(i))) return undefined;
  const asked = inputs.filter((i) => !unlisted(i));
  if (asked.length === 0) return button(label, () => submit({}));

  const only = asked.length === 1 ? asked[0]! : undefined;
  if (only?.required && !only.typed && !only.property.items && !only.property.additionalProperties) {
    // One button per value, as the original lists each destination.
    return group(label, only.choices!.map(({ value, text }) => button(text, () => submit({ [only.name]: value }))));
  }
  const fields = asked.map((i) => (i === only && i.property.items && i.choices ? checklist(label, i.property.items, i.choices) : draw(action.action, i)));
  // A required input the browser cannot render is left to the feature's own view.
  if (fields.some((field, i) => !field && asked[i]!.required)) return undefined;
  const form = element("form");
  form.className = "action";
  form.append(...fields.flatMap((field) => field?.node ?? []), button(label));
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    const values = asked.map((i, n) => [i.name, fields[n]?.read()] as const);
    // Nothing checked in a batch: the original only lists again.
    if (values.some(([, value], n) => asked[n]!.required && Array.isArray(value) && value.length === 0)) return;
    submit(Object.fromEntries(values.filter(([, value]) => value !== undefined)));
  });
  return form;
}

const named = (name: string, quantity: number) => (quantity > 1 ? `${name} ×${quantity}` : name);

type Entry = [text: string, params: Record<string, unknown>, locked?: string];

/** One button per observed entry, as the original lists each item by name; a locked room's entry also asks its password. The offered template still wins. */
function choices(id: string, entries: Entry[]): HTMLElement | undefined {
  const action = context!.available_actions.find((a) => a.action === id);
  if (!action || entries.length === 0) return undefined;
  const send = (params: Record<string, unknown>) => void execute(id, { ...params, ...action.params_template, ...("command_id" in action.params_schema.properties && { command_id: mint() }) });
  return group(
    translate(language, `action.${id}`, action.label),
    entries.map(([text, params, locked]) => {
      if (locked === undefined) return button(text, () => send(params));
      // The original prefills ＠あいことば> after a locked room's name.
      const password = Object.assign(element("input"), { type: "password", required: true, autocomplete: "off" });
      password.setAttribute("aria-label", t(language, "play.passwordOf", { room: locked }));
      const form = element("form");
      form.className = "action";
      form.append(button(text), password);
      form.addEventListener("submit", (event) => {
        event.preventDefault();
        send({ ...params, password: password.value });
      });
      return form;
    }),
  );
}

type Row = { name: string; need_join?: string; member_names: string[]; max_members: number; has_password: boolean };

/** A quest-list row as the original prints it: name, place, 【members/capacity】, join condition and the members. */
function roomText(row: Row, place: string, members = row.member_names.length): string {
  return [row.name, place, `【${members}/${row.max_members}】`, row.need_join && translate(language, `need_join.${row.need_join}`, row.need_join), row.member_names.join(" / ")].filter(Boolean).join(" ");
}
const roomEntry = (row: Row, text: string, params: Record<string, unknown>): Entry => (row.has_password ? [text, params, row.name] : [text, params]);

/** Commands whose rows say more than one listed value: the quest board's rooms and the Depot's held gold. */
function boundControls(scene: Scene): { nodes: (HTMLElement | undefined)[]; bound: string[] } {
  if (sceneAt(scene, "facility", ["quest"])) {
    const { data } = scene;
    const full = (room: { current_members: number; max_members: number }) => room.current_members >= room.max_members;
    const bet = (amount?: number) => (amount === undefined ? "" : t(language, "play.bet", { bet: amount }));
    const party = (p: (typeof data.parties)[number]) => roomText(p, p.stage_name, p.current_members);
    const arena = (r: (typeof data.arenas)[number]) => roomText(r, bet(r.bet), r.current_members);
    const guild = (r: (typeof data.guild_battles)[number]) => roomText(r, "", r.current_members);
    const started = (r: (typeof data.runs)[number]) => roomText(r, bet(r.bet) || r.stage_name);
    const sealed = (r: (typeof data.sealing_rooms)[number]) => roomText(r, "");
    // A full waiting room allowing visitors, and a started one, offer ＠けんがく; only a waiting room with space offers ＠さんか.
    const watched = [
      ...data.parties.filter((p) => full(p) && p.allow_spectators).map((p) => roomEntry(p, party(p), { room_id: p.id })),
      ...data.arenas.filter((r) => full(r) && r.allow_spectators).map((r) => roomEntry(r, arena(r), { room_id: r.id })),
      ...data.guild_battles.filter((r) => full(r) && r.allow_spectators).map((r) => roomEntry(r, guild(r), { room_id: r.id })),
      ...data.runs.filter((r) => r.allow_spectators).map((r) => roomEntry(r, started(r), { room_id: r.room_id })),
      ...data.sealing_rooms.flatMap((r) => (r.spectate_params ? [roomEntry(r, sealed(r), r.spectate_params)] : [])),
    ];
    // The original still lists a room closed to visitors, marked 見学×.
    const closed = [
      ...data.parties.filter((p) => full(p) && !p.allow_spectators).map(party),
      ...data.arenas.filter((r) => full(r) && !r.allow_spectators).map(arena),
      ...data.guild_battles.filter((r) => full(r) && !r.allow_spectators).map(guild),
      ...data.runs.filter((r) => !r.allow_spectators).map(started),
      ...data.sealing_rooms.filter((r) => !r.join_params && !r.spectate_params).map(sealed),
    ];
    const closedList = element("ul");
    closedList.append(...closed.map((text) => element("li", `${text} ${t(language, "play.closed")}`)));
    // Each waiting lobby is selected by its row, as the original's list offers ＠さんか per party; joining follows on the selected lobby.
    return {
      nodes: [
        choices("scene_select", data.parties.filter((p) => !full(p)).map((p) => [party(p), p.select_params])),
        choices("pvp_join", data.arenas.filter((r) => !full(r)).map((r) => roomEntry(r, arena(r), { room_id: r.id }))),
        choices("gvg_join", data.guild_battles.filter((r) => !full(r)).map((r) => roomEntry(r, guild(r), { room_id: r.id }))),
        choices("sealing_join", data.sealing_rooms.flatMap((r) => (r.join_params ? [[sealed(r), r.join_params] satisfies Entry] : []))),
        choices("run_spectate", watched),
        closed.length ? closedList : undefined,
      ],
      bound: ["scene_select", "pvp_join", "gvg_join", "sealing_join", "run_spectate"],
    };
  }
  if (sceneAt(scene, "facility", ["depot"])) {
    const { data } = scene;
    const stored: Entry[] = data.items.map((item) => [named(item.name, item.quantity), { item_id: item.id }]);
    // Held gold is collected before any item, as the original's ＠ひきだす does.
    if (data.pending_remittances.length) stored.unshift([t(language, "play.collect"), {}]);
    let count = t(language, "play.depotCount", { count: data.item_count, capacity: data.capacity });
    if (data.ex_depot > 0) count += ` / ${t(language, "play.depotExpanded", { count: data.ex_depot })}`;
    return { nodes: [element("p", count), choices("depot_withdraw", stored)], bound: ["depot_withdraw"] };
  }
  return { nodes: [], bound: [] };
}

type Room = { actors: Schemas["RunActorView"][]; boxes?: Schemas["RunBoxView"][] };

/** The encounter or lobby roster: foes and boxes apart from the party, each actor with its shown HP. */
function renderRoster(room: Room | undefined): void {
  const actor = (a: Schemas["RunActorView"]) => {
    const item = element("li");
    item.append(playerText(a.name), ` ${t(language, "play.hp", { hp: a.hp ?? "???", max: a.max_hp ?? "???" })}`);
    return item;
  };
  const box = (b: Schemas["RunBoxView"]) => {
    const item = element("li");
    item.append(playerText(b.name));
    if (b.item_name) item.append("：", playerText(b.item_name));
    return item;
  };
  const foes = byId("foes");
  foes.setAttribute("aria-label", t(language, "play.foes"));
  foes.replaceChildren(...(room ? [...room.actors.filter((a) => a.enemy).map(actor), ...(room.boxes ?? []).map(box)] : []));
  foes.hidden = foes.childElementCount === 0;
  if (room) byId("members").replaceChildren(...room.actors.filter((a) => !a.enemy).map(actor));
}

/** The last run command's own result; the room log narrates the encounter itself. */
function renderReceipt(): void {
  const lines: (string | HTMLElement)[] = [];
  const r = receipt;
  if (r?.blocked_by_status) lines.push(t(language, "play.blocked", { status: translate(language, `status.${r.blocked_by_status}`, r.blocked_by_status) }));
  if (r?.box) lines.push(t(language, `play.box.${r.box.delivered_to ?? "seen"}` as MessageKey, { box: r.box.name, item: r.box.item_name ?? "" }));
  for (const tame of r?.monster_tames ?? []) lines.push(tame.message);
  if (r?.disposition === "exit") {
    const { experience, gold, crystals } = r.recipient.applied;
    lines.push(t(language, "play.escaped"), t(language, "play.earned", { experience, gold, crystals }));
  }
  if (r?.delivery_notice) lines.push(r.delivery_notice);
  if (r?.replay) lines.push(t(language, `play.replay.${r.replay}`));
  if (invited) lines.push(invited.message, ...invited.candidates.map((c) => playerText(c.name)));
  byId("play-result").replaceChildren(
    ...lines.map((line) => {
      const item = element("li");
      item.append(line);
      return item;
    }),
  );
}

function renderScene(scene: Context["scene"]): void {
  // Only a facility's default title is translated; a selected Home, room or store keeps its own.
  const key = scene.kind === "selection_unavailable" ? "play.unavailable" : `destination.${scene.location_id}`;
  const generic = scene.kind === "selection_unavailable" || scene.title === translate("ja", key, "");
  byId("scene-title").replaceChildren(generic ? translate(language, key, scene.title) : playerText(scene.title));
  const dialogue = byId("scene-dialogue");
  dialogue.replaceChildren();
  if (scene.dialogue) {
    if (scene.speaker) dialogue.append(playerText(scene.speaker.name), "：");
    dialogue.append(playerText(scene.dialogue));
  }
  // The same offers keep their controls, so a rejection or a refresh loses nothing the player typed.
  const offers = JSON.stringify([language, scene.kind, scene.location_id, scene.data, context!.character.held, context!.available_actions]);
  if (offers !== offered) {
    offered = offers;
    const { nodes, bound } = boundControls(scene);
    const controls = context!.available_actions.filter((a) => !bound.includes(a.action)).map(control);
    byId("actions").replaceChildren(...[...nodes, ...controls].filter((node) => node !== undefined));
  }
  byId("members").replaceChildren(...scene.members.map(memberItem));
  const lobby = sceneAt(scene, "activity", ["party", "pvp", "gvg"]) ? (scene.data.party ?? scene.data.pvp ?? scene.data.gvg) : undefined;
  renderRoster(runOf(scene) ?? lobby);
  byId("place-log").replaceChildren(...scene.place_log.map(logEntry));
  byId("place-log-section").hidden = scene.place_log.length === 0;
}

export function renderPlay(current: Language): void {
  language = current;
  const status = byId("play-status");
  status.textContent = notice.map(({ key, fallback }) => translate(language, key, fallback ?? t(language, "error.unknown"))).join(" ");
  status.classList.toggle("error", notice.length > 0);
  byId<HTMLButtonElement>("play-reload").disabled = busy;
  for (const option of byId<HTMLSelectElement>("play-refresh").options) option.text = option.value === "0" ? t(language, "play.refreshOff") : t(language, "play.seconds", { seconds: option.value });
  if (!context) return;
  // Rebuilding only for a new observation keeps typed input across unrelated renders.
  if (drawn?.context !== context || drawn.language !== language) {
    drawn = { context, language };
    // In a run the header shows the run's own vitality; the character's is written back on exit.
    renderStatus({ ...context.character, ...runOf(context.scene)?.self_vitality });
    renderScene(context.scene);
  }
  renderReceipt();
  for (const node of byId("actions").querySelectorAll("button")) node.disabled = busy;
  renderTimers();
}
