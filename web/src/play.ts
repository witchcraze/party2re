import { api, call, outcomeUnknown, sceneAt, type Failure, type Scene } from "./api/client";
import type { components } from "./api/schema.gen";
import { t, translate, type Language, type MessageKey } from "./i18n";
import { characterItem, logLine, playerText } from "./presence";

type Schemas = components["schemas"];
type Context = Schemas["PlayerContextResponse"];
type Action = Schemas["ContextAction"];
type Branch = { required?: string[]; not?: { required?: string[] } };
type Property = { type?: string; enum?: unknown[]; const?: unknown; default?: unknown; minimum?: number; maximum?: number; maxLength?: number; labels?: Options };
type Options = Map<string, string>; // a listed value → its display name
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
let notice: Notice[] = [];
let overdueAttempt = 0;
let refreshEvery = 0; // the chosen 更新 interval in seconds
let refreshAt = 0; // when the next automatic GET is due; each new context restarts it, as a page load did
let poll: ReturnType<typeof setTimeout> | undefined;
let tick: ReturnType<typeof setInterval> | undefined;
let drawn: { context: Context; language: Language } | undefined;
let receipt: Receipt | undefined; // the last run command's own result
let invited: Extract<Schemas["InviteResult"], { candidates: unknown }> | undefined; // an invitation without a recipient lists who is present
let names: Options = new Map(); // a run's operation, actor and box IDs → display names
let listed: Record<string, Record<string, Options>> = {}; // action → input → the scene's values that replace a typed input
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
  if (delays.length)
    poll = setTimeout(() => {
      if (held) missed = true;
      else if (!busy) void reload();
    }, Math.min(...delays) * 1000);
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
    sessionEnded();
    return undefined;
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

/** Holds background reads while a logout is pending; a failed logout resumes them. */
export function holdPlay(hold: boolean): void {
  held = hold;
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
  characterId = context = drawn = receipt = invited = undefined;
  busy = held = missed = false;
  notice = [];
  overdueAttempt = 0;
  refreshEvery = 0;
  byId<HTMLSelectElement>("play-refresh").value = "0";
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

function valueLabel(name: string, property: Property, value: unknown): string {
  return property.labels?.get(String(value)) ?? names.get(String(value)) ?? translate(language, `${name}.${String(value)}`, String(value));
}

function button(text: string, onClick?: () => void): HTMLButtonElement {
  const node = element("button", text);
  node.type = onClick ? "button" : "submit";
  node.disabled = busy;
  if (onClick) node.addEventListener("click", onClick);
  return node;
}

function input(action: string, name: string, property: Property, required: boolean): HTMLElement | undefined {
  let field: HTMLInputElement | HTMLSelectElement;
  if (property.enum) {
    field = element("select");
    if (!required) field.append(element("option", "")); // an optional choice can stay unset
    field.append(...property.enum.map((value) => Object.assign(element("option", valueLabel(name, property, value)), { value: String(value) })));
  } else if (property.type === "string" || property.type === "integer" || property.type === "number") {
    field = element("input");
    if (property.type === "string") {
      if (property.maxLength) field.maxLength = property.maxLength;
    } else {
      field.type = "number";
      if (property.type === "integer") field.step = "1";
      if (property.minimum !== undefined) field.min = String(property.minimum);
      if (property.maximum !== undefined) field.max = String(property.maximum);
    }
    if (property.default !== undefined) field.value = String(property.default);
    field.autocomplete = "off";
  } else if (property.type === "boolean") {
    field = Object.assign(element("input"), { type: "checkbox", checked: property.default === true });
  } else {
    return undefined;
  }
  field.name = name;
  field.required = required && property.type !== "boolean";
  const label = element("label");
  // A form may name a shared input its own way, as the original's ＠チャレンジ and ＠闘技場 forms do.
  label.append(element("span", translate(language, `param.${action}.${name}`, translate(language, `param.${name}`, name))), field);
  return label;
}

function readParams(form: HTMLFormElement, properties: Record<string, Property>): Record<string, unknown> {
  const params: Record<string, unknown> = {};
  for (const field of form.querySelectorAll<HTMLInputElement | HTMLSelectElement>("[name]")) {
    const type = properties[field.name]?.type;
    if (field instanceof HTMLInputElement && field.type === "checkbox") params[field.name] = field.checked;
    else if (field.value === "") continue; // an empty optional field is omitted
    else params[field.name] = type === "integer" || type === "number" ? Number(field.value) : field.value;
  }
  return params;
}

/** One offered command, built from its params schema; selected constants come from params_template. */
function control(action: Action): HTMLElement | undefined {
  const label = translate(language, `action.${action.action}`, action.label);
  const properties = { ...(action.params_schema.properties as Record<string, Property>) };
  const bindings = listed[action.action] ?? {};
  // A listed input keeps its schema type and, as the original's selects do, offers no blank.
  for (const [name, labels] of Object.entries(bindings)) properties[name] = { ...properties[name], enum: [...labels.keys()], labels };
  const template = action.params_template ?? {};
  // A schema constant is sent even when the template omits it; the template still wins.
  const consts = Object.fromEntries(Object.entries(properties).flatMap(([name, p]) => ("const" in p ? [[name, p.const]] : [])));
  const submit = (params: Record<string, unknown>) =>
    void execute(action.action, { ...consts, ...params, ...template, ...("command_id" in properties && { command_id: mint() }) });
  const required = new Set([...action.params_schema.required, ...Object.keys(bindings)]);
  // A oneOf branch the template satisfies rules out the inputs it forbids, such as scene_page's cursor beside a templated offset.
  const branches = (action.params_schema.oneOf ?? []) as Branch[];
  const excluded = new Set(branches.filter((b) => b.required?.length && b.required.every((name) => name in template)).flatMap((b) => b.not?.required ?? []));
  const rank = (name: string) => (fieldOrder.includes(name) ? fieldOrder.indexOf(name) : fieldOrder.length);
  const free = Object.keys(properties)
    .filter((name) => name !== "command_id" && !(name in template) && !("const" in properties[name]!) && !excluded.has(name))
    .sort((a, b) => rank(a) - rank(b));
  // Nothing to choose from: the command has no valid input now.
  if (free.some((name) => required.has(name) && properties[name]!.enum?.length === 0)) return undefined;
  const only = free.length === 1 ? properties[free[0]!]! : undefined;

  if (free.length === 0) return button(label, () => submit({}));
  if (only?.enum && required.has(free[0]!)) {
    // One button per value, as the original lists each destination.
    const group = element("div");
    group.role = "group";
    group.setAttribute("aria-label", label);
    group.append(...only.enum.map((value) => button(valueLabel(free[0]!, only, value), () => submit({ [free[0]!]: value }))));
    return group;
  }
  const fields = free.map((name) => input(action.action, name, properties[name]!, required.has(name)));
  // A required input the browser cannot render is left to the feature's own view.
  if (fields.some((field, i) => !field && required.has(free[i]!))) return undefined;
  const form = element("form");
  form.className = "action";
  form.append(...fields.filter((field) => field !== undefined), button(label));
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    submit(readParams(form, properties));
  });
  return form;
}

const shops = ["shop_weapon", "shop_armor", "shop_item", "shop_accessory"] as const;
const towns = ["town1", "town2", "town3", "town4"] as const;
const named = (name: string, quantity: number) => (quantity > 1 ? `${name} ×${quantity}` : name);
const carried = (held: Context["character"]["held"]) => (["weapon", "armor", "item"] as const).flatMap((hand) => held[hand] ?? []);

type Entry = [text: string, params: Record<string, unknown>, locked?: string];

/** One button per observed entry, as the original lists each item by name; a locked room's entry also asks its password. The offered template still wins. */
function choices(id: string, entries: Entry[]): HTMLElement | undefined {
  const action = context!.available_actions.find((a) => a.action === id);
  if (!action || entries.length === 0) return undefined;
  const group = element("fieldset");
  group.append(element("legend", translate(language, `action.${id}`, action.label)));
  const send = (params: Record<string, unknown>) => void execute(id, { ...params, ...action.params_template, ...("command_id" in action.params_schema.properties && { command_id: mint() }) });
  group.append(
    ...entries.map(([text, params, locked]) => {
      if (locked === undefined) return button(text, () => send(params));
      // The original prefills ＠あいことば> after a locked room's name.
      const password = Object.assign(element("input"), { required: true, autocomplete: "off" });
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
  return group;
}

type Row = { name: string; need_join?: string; member_names: string[]; max_members: number; has_password: boolean };

/** A quest-list row as the original prints it: name, place, 【members/capacity】, join condition and the members. */
function roomText(row: Row, place: string, members = row.member_names.length): string {
  return [row.name, place, `【${members}/${row.max_members}】`, row.need_join && translate(language, `need_join.${row.need_join}`, row.need_join), row.member_names.join(" / ")].filter(Boolean).join(" ");
}
const roomEntry = (row: Row, text: string, params: Record<string, unknown>): Entry => (row.has_password ? [text, params, row.name] : [text, params]);

/** Checked entries sent at once, as the original's まとめて lists collect names; bounds add a quantity per line. */
function checklist(
  id: string,
  entries: [text: string, value: string][],
  params: (lines: { value: string; quantity: number }[]) => Record<string, unknown>,
  bounds?: { minimum: number; maximum: number },
): HTMLElement | undefined {
  const action = context!.available_actions.find((a) => a.action === id);
  if (!action || entries.length === 0) return undefined;
  const label = translate(language, `action.${id}`, action.label);
  const group = element("fieldset");
  group.append(element("legend", label));
  const lines = entries.map(([text, value]) => {
    const box = Object.assign(element("input"), { type: "checkbox" });
    const name = element("label");
    name.append(box, text);
    const row = element("div");
    row.append(name);
    group.append(row);
    if (!bounds) return { value, box };
    const count = Object.assign(element("input"), { type: "number", step: "1", min: String(bounds.minimum), max: String(bounds.maximum), value: String(bounds.minimum), required: true, disabled: true });
    count.setAttribute("aria-label", t(language, "play.quantityOf", { item: text }));
    box.addEventListener("change", () => (count.disabled = !box.checked)); // an unchecked line is neither sent nor validated
    row.append(count);
    return { value, box, count };
  });
  const form = element("form");
  form.className = "action";
  form.append(group, button(label));
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    const chosen = lines.filter((line) => line.box.checked).map((line) => ({ value: line.value, quantity: Number(line.count?.value ?? 1) }));
    if (chosen.length) void execute(id, { ...params(chosen), ...action.params_template }); // nothing checked: the original only lists again
  });
  return form;
}

/** Shop and Depot commands bound to the scene's offers and stored items; their typed-input forms are replaced. */
function boundControls(scene: Scene, held: Context["character"]["held"]): { nodes: (HTMLElement | undefined)[]; bound: string[] } {
  if (sceneAt(scene, "facility", shops) || sceneAt(scene, "subject", shops)) {
    const offer = scene.data.sale_offer;
    const sale = choices("shop_sell", offer ? [[`${offer.name} ${offer.payout}G`, { item_instance_id: offer.item_instance_id }]] : []);
    if (!("items" in scene.data)) return { nodes: [sale], bound: ["shop_sell"] }; // a selected product's purchase is templated
    // The weapon and armor shops' tables add 強さ and 重さ (weapon.cgi:81, armor.cgi:79); an omitted value is 0.
    const gear = scene.data.shop_type === "weapon" || scene.data.shop_type === "armor";
    const listing = (p: Schemas["ShopProduct"]) => `${p.name} ${p.retail_price}G` + (gear ? ` ${t(language, "play.gear", { power: p.power ?? 0, weight: p.weight ?? 0 })}` : "");
    const products = scene.data.items.filter((p) => p.purchasable);
    const batch = scene.data.items.filter((p) => p.batch_purchasable).map((p): [string, string] => [listing(p), p.purchase_params.item_definition_id]);
    return {
      nodes: [
        choices("shop_purchase", products.map((p) => [listing(p), p.purchase_params])),
        checklist("shop_batch_purchase", batch, (lines) => ({ items: lines.map(({ value, quantity }) => ({ item_definition_id: value, quantity })) }), scene.data.quantity),
        sale,
      ],
      bound: ["shop_purchase", "shop_batch_purchase", "shop_sell"],
    };
  }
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
    const stored: [string, Record<string, unknown>][] = data.items.map((item) => [named(item.name, item.quantity), { item_id: item.id }]);
    // Held gold is collected before any item, as the original's ＠ひきだす does.
    if (data.pending_remittances.length) stored.unshift([t(language, "play.collect"), {}]);
    // ＠うる and ＠まとめてうる list each row with its price.
    const priced = data.items.map((item): [string, string] => [`${named(item.name, item.quantity)}${item.payout === null ? "" : ` ${item.payout}G`}`, item.id]);
    let count = t(language, "play.depotCount", { count: data.item_count, capacity: data.capacity });
    if (data.ex_depot > 0) count += ` / ${t(language, "play.depotExpanded", { count: data.ex_depot })}`;
    return {
      nodes: [
        element("p", count),
        choices("depot_deposit", carried(held).map((h) => [named(h.custom_name || h.name, h.quantity), { item_id: h.instance_id }])),
        choices("depot_withdraw", stored),
        choices("depot_sell", priced.map(([text, item_id]) => [text, { item_id }])),
        checklist("depot_sell_batch", priced, (lines) => ({ item_ids: lines.map((line) => line.value) })),
      ],
      bound: ["depot_deposit", "depot_withdraw", "depot_sell", "depot_sell_batch"],
    };
  }
  return { nodes: [], bound: [] };
}

type Room = { actors: Schemas["RunActorView"][]; boxes?: Schemas["RunBoxView"][] };

const options = <T>(rows: T[], value: (row: T) => string | number, label: (row: T) => string): Options => new Map(rows.map((row) => [String(value(row)), label(row)]));
const byName = (stages: { id: string; name: string }[]) => options(stages, (s) => s.id, (s) => s.name);

/** Binds the scene's listed values: each quest form's stages replace its typed stage, the carried hands are ＠おくる's choices, a town's house styles are ＠たてる and ＠みせ's choices, a lobby's other members are きっく's choices, and a run's operations, actors and boxes label its offered choices. */
function bindChoices(scene: Scene): Room | undefined {
  names = new Map();
  listed = {};
  if (sceneAt(scene, "facility", ["quest"])) {
    const { data } = scene;
    const [stage_id, challenge, dungeon] = [byName(data.stages), byName(data.challenge_stages), byName(data.dungeon_stages)];
    const stage = options(data.match_stages, (s) => s.stage, (s) => s.name);
    listed = {
      adventure_start: { stage_id },
      party_create: { stage_id },
      challenge_create: { stage_id: challenge },
      challenge_start: { stage_id: challenge },
      dungeon_create: { stage_id: dungeon },
      dungeon_start: { stage_id: dungeon },
      pvp_create: { stage },
      gvg_create: { stage },
    };
  }
  // ＠おくる lists the carried hands at the Depot and the auction house; the recipient stays typed.
  if (sceneAt(scene, "facility", ["depot", "auction"])) {
    listed = { depot_send_item: { item_id: options(carried(context!.character.held), (h) => h.instance_id, (h) => named(h.custom_name || h.name, h.quantity)) } };
  }
  // ＠たてる and ＠みせ choose among the town's listed house styles (_town.cgi:46–80).
  if (sceneAt(scene, "facility", towns)) {
    const style = (styles: string[]) => ({ house_style: options(styles, (s) => s, (s) => s) });
    listed = { house_build: style(scene.data.town.house_styles), store_build: style(scene.data.store_terms.house_styles) };
  }
  const lobby = sceneAt(scene, "activity", ["party", "pvp", "gvg"]) ? (scene.data.party ?? scene.data.pvp ?? scene.data.gvg) : undefined;
  if (lobby) {
    const target_character_id = options(lobby.actors.filter((a) => a.id !== context!.character.id), (a) => a.id, (a) => a.name);
    listed = { party_kick: { target_character_id }, pvp_kick: { target_character_id }, gvg_kick: { target_character_id } };
  }
  const run = runOf(scene);
  for (const entry of [...(run?.operations ?? []).map((o) => ({ id: o.operation, name: o.name })), ...(run?.actors ?? []), ...(run?.boxes ?? [])]) names.set(entry.id, entry.name);
  return run ?? lobby;
}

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
  const lines: string[] = [];
  const r = receipt;
  if (r?.blocked_by_status) lines.push(t(language, "play.blocked", { status: r.blocked_by_status }));
  if (r?.box) lines.push(t(language, `play.box.${r.box.delivered_to ?? "seen"}` as MessageKey, { box: r.box.name, item: r.box.item_name ?? "" }));
  for (const tame of r?.monster_tames ?? []) lines.push(tame.message);
  if (r?.disposition === "exit") {
    const { experience, gold, crystals } = r.recipient.applied;
    lines.push(t(language, "play.escaped"), t(language, "play.earned", { experience, gold, crystals }));
  }
  if (r?.delivery_notice) lines.push(r.delivery_notice);
  if (r?.replay) lines.push(t(language, `play.replay.${r.replay}`));
  if (invited) lines.push(invited.message, ...invited.candidates.map((c) => c.name));
  byId("play-result").replaceChildren(...lines.map((line) => element("li", line)));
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
  const run = bindChoices(scene);
  const { nodes, bound } = boundControls(scene, context!.character.held);
  const controls = context!.available_actions.filter((a) => !bound.includes(a.action)).map(control);
  byId("actions").replaceChildren(...[...nodes, ...controls].filter((node) => node !== undefined));
  byId("members").replaceChildren(...scene.members.map(memberItem));
  renderRoster(run);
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
