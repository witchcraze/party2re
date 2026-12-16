import { api, call, outcomeUnknown, sceneAt, type Failure, type Scene } from "./api/client";
import type { components } from "./api/schema.gen";
import { t, translate, type Language } from "./i18n";
import { characterItem, playerText } from "./presence";

type Schemas = components["schemas"];
type Context = Schemas["PlayerContextResponse"];
type Action = Schemas["ContextAction"];
type Branch = { required?: string[]; not?: { required?: string[] } };
type Property = { type?: string; enum?: unknown[]; const?: unknown; minimum?: number; maximum?: number; maxLength?: number };
type Notice = { key: string; fallback?: string };

// GET-only retries for work past its deadline; afterwards the manual Reload remains.
const overdueDelays = [5, 10, 30, 60];
const color = /^#[0-9A-Fa-f]{6}$/;

let characterId: string | undefined;
let context: Context | undefined;
let receivedAt = 0; // when context arrived; countdowns run from here
let epoch = 0; // bumped on close, so a response for a left view changes nothing
let busy = false;
let notice: Notice[] = [];
let overdueAttempt = 0;
let poll: ReturnType<typeof setTimeout> | undefined;
let tick: ReturnType<typeof setInterval> | undefined;
let drawn: { context: Context; language: Language } | undefined;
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
  if (delays.length) poll = setTimeout(() => void (busy || reload()), Math.min(...delays) * 1000);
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
  tick = setInterval(renderTimers, 1000);
}

export function closePlay(): void {
  epoch++;
  clearTimeout(poll);
  clearInterval(tick);
  characterId = context = drawn = undefined;
  busy = false;
  notice = [];
  overdueAttempt = 0;
}

export function initPlay(onRender: () => void, onSessionEnded: () => void): void {
  render = onRender;
  sessionEnded = onSessionEnded;
  byId("play-reload").addEventListener("click", () => void reload());
}

/** Seconds left on a countdown observed at receivedAt. */
const left = (seconds: number) => Math.max(0, Math.ceil(seconds - (Date.now() - receivedAt) / 1000));

function renderTimers(): void {
  if (!context) return;
  const wait = left(context.character.action_wait_ms / 1000);
  const rows = [element("li", wait > 0 ? t(language, "play.waitFor", { seconds: wait }) : t(language, "play.ready"))];
  for (const work of context.ongoing_actions) {
    const label = translate(language, `ongoing.${work.action_type}`, work.label);
    const seconds = work.is_ready ? 0 : left(work.remaining_seconds);
    rows.push(element("li", seconds > 0 ? t(language, "play.timer", { label, seconds }) : t(language, "play.due", { label })));
  }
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
  const item = element("li");
  if (entry.private) item.className = "whisper";
  const name = playerText(entry.name);
  if (color.test(entry.color)) name.style.color = entry.color;
  const time = element("time", new Date(entry.occurred_at).toLocaleString(language));
  time.dateTime = entry.occurred_at;
  // Log text is data even when it looks like markup.
  item.append(name, "：", playerText(entry.text), " ", time);
  return item;
}

function valueLabel(name: string, value: unknown): string {
  return translate(language, `${name}.${String(value)}`, String(value));
}

function button(text: string, onClick?: () => void): HTMLButtonElement {
  const node = element("button", text);
  node.type = onClick ? "button" : "submit";
  node.disabled = busy;
  if (onClick) node.addEventListener("click", onClick);
  return node;
}

function input(name: string, property: Property, required: boolean): HTMLElement | undefined {
  let field: HTMLInputElement | HTMLSelectElement;
  if (property.enum) {
    field = element("select");
    if (!required) field.append(element("option", "")); // an optional choice can stay unset
    field.append(...property.enum.map((value) => Object.assign(element("option", valueLabel(name, value)), { value: String(value) })));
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
    field.autocomplete = "off";
  } else if (property.type === "boolean") {
    field = Object.assign(element("input"), { type: "checkbox" });
  } else {
    return undefined;
  }
  field.name = name;
  field.required = required && property.type !== "boolean";
  const label = element("label");
  label.append(element("span", translate(language, `param.${name}`, name)), field);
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
  const properties = action.params_schema.properties as Record<string, Property>;
  const template = action.params_template ?? {};
  const required = new Set(action.params_schema.required);
  // A oneOf branch the template satisfies rules out the inputs it forbids, such as scene_page's cursor beside a templated offset.
  const branches = (action.params_schema.oneOf ?? []) as Branch[];
  const excluded = new Set(branches.filter((b) => b.required?.length && b.required.every((name) => name in template)).flatMap((b) => b.not?.required ?? []));
  const free = Object.keys(properties).filter((name) => !(name in template) && !("const" in properties[name]!) && !excluded.has(name));
  const only = free.length === 1 ? properties[free[0]!]! : undefined;

  if (free.length === 0) return button(label, () => void execute(action.action, { ...template }));
  if (only?.enum && required.has(free[0]!)) {
    if (only.enum.length === 0) return undefined;
    // One button per value, as the original lists each destination.
    const group = element("div");
    group.role = "group";
    group.setAttribute("aria-label", label);
    group.append(...only.enum.map((value) => button(valueLabel(free[0]!, value), () => void execute(action.action, { ...template, [free[0]!]: value }))));
    return group;
  }
  const fields = free.map((name) => input(name, properties[name]!, required.has(name)));
  // A required input the browser cannot render is left to the feature's own view.
  if (fields.some((field, i) => !field && required.has(free[i]!))) return undefined;
  const form = element("form");
  form.className = "action";
  form.append(...fields.filter((field) => field !== undefined), button(label));
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    void execute(action.action, { ...readParams(form, properties), ...template });
  });
  return form;
}

const shops = ["shop_weapon", "shop_armor", "shop_item", "shop_accessory"] as const;

/** One button per observed entry, as the original lists each item by name; the offered template still wins. */
function choices(id: string, entries: [text: string, params: Record<string, unknown>][]): HTMLElement | undefined {
  const action = context!.available_actions.find((a) => a.action === id);
  if (!action || entries.length === 0) return undefined;
  const group = element("fieldset");
  group.append(element("legend", translate(language, `action.${id}`, action.label)));
  group.append(...entries.map(([text, params]) => button(text, () => void execute(id, { ...params, ...action.params_template }))));
  return group;
}

/** Shop and Depot commands bound to the scene's offers and stored items; their typed-input forms are replaced. */
function boundControls(scene: Scene, held: Context["character"]["held"]): { nodes: (HTMLElement | undefined)[]; bound: string[] } {
  const named = (name: string, quantity: number) => (quantity > 1 ? `${name} ×${quantity}` : name);
  if (sceneAt(scene, "facility", shops) || sceneAt(scene, "subject", shops)) {
    const offer = scene.data.sale_offer;
    const sale = choices("shop_sell", offer ? [[`${offer.name} ${offer.payout}G`, { item_instance_id: offer.item_instance_id }]] : []);
    if (!("items" in scene.data)) return { nodes: [sale], bound: ["shop_sell"] }; // a selected product's purchase is templated
    const products = scene.data.items.filter((p) => p.purchasable);
    return { nodes: [choices("shop_purchase", products.map((p) => [`${p.name} ${p.retail_price}G`, p.purchase_params])), sale], bound: ["shop_purchase", "shop_sell"] };
  }
  if (sceneAt(scene, "facility", ["depot"])) {
    const { data } = scene;
    const hands = (["weapon", "armor", "item"] as const).flatMap((hand) => held[hand] ?? []);
    const stored: [string, Record<string, unknown>][] = data.items.map((item) => [named(item.name, item.quantity), { item_id: item.id }]);
    // Held gold is collected before any item, as the original's ＠ひきだす does.
    if (data.pending_remittances.length) stored.unshift([t(language, "play.collect"), {}]);
    return {
      nodes: [
        element("p", t(language, "play.depotCount", { count: data.item_count, capacity: data.capacity })),
        choices("depot_deposit", hands.map((h) => [named(h.custom_name || h.name, h.quantity), { item_id: h.instance_id }])),
        choices("depot_withdraw", stored),
      ],
      bound: ["depot_deposit", "depot_withdraw"],
    };
  }
  return { nodes: [], bound: [] };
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
  const { nodes, bound } = boundControls(scene, context!.character.held);
  const controls = context!.available_actions.filter((a) => !bound.includes(a.action)).map(control);
  byId("actions").replaceChildren(...[...nodes, ...controls].filter((node) => node !== undefined));
  byId("members").replaceChildren(...scene.members.map(memberItem));
  byId("place-log").replaceChildren(...scene.place_log.map(logEntry));
  byId("place-log-section").hidden = scene.place_log.length === 0;
}

export function renderPlay(current: Language): void {
  language = current;
  const status = byId("play-status");
  status.textContent = notice.map(({ key, fallback }) => translate(language, key, fallback ?? t(language, "error.unknown"))).join(" ");
  status.classList.toggle("error", notice.length > 0);
  byId<HTMLButtonElement>("play-reload").disabled = busy;
  if (!context) return;
  // Rebuilding only for a new observation keeps typed input across unrelated renders.
  if (drawn?.context !== context || drawn.language !== language) {
    drawn = { context, language };
    renderStatus(context.character);
    renderScene(context.scene);
  }
  for (const node of byId("actions").querySelectorAll("button")) node.disabled = busy;
  renderTimers();
}
