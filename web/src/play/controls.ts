import { byId, element, fill, named } from "../dom";
import { type MessageKey, t } from "../i18n";
import { look, marks } from "../images";
import { type Entry, type SceneView, viewOf } from "../scenes";
import { sortPlaces } from "../scenes/moves";
import { nameOver } from "../scenes/records";
import { isGrave, rowButton } from "./box";
import { button, checklist, draw, type Field, group, showing } from "./fields";
import { actionLabel, at, type Choice, choicesOf, type Condition, type Input, inputsOf, keyOf, type List, mint, paramsOf, type Property, startOf, unlisted } from "./inputs";
import { execute } from "./requests";
import { type Action, type Context, forms, play, type Schemas, sending, type Tab } from "./state";

/** One offered command, built from its params schema; selected constants come from params_template. */
export function control(action: Action): HTMLElement | undefined {
  const label = actionLabel(action);
  const submit = (params: Record<string, unknown>) => void execute(action.action, paramsOf(action, params));
  const inputs = (chosen: Record<string, unknown>) => inputsOf(action, chosen);
  const offered = inputs({});
  // Nothing to choose from: the command has no valid input now, and an optional choice is not asked.
  if (offered.some((i) => i.required && unlisted(i))) return undefined;
  const asked = offered.filter((i) => !unlisted(i));
  if (asked.length === 0) return rowButton(action, {}, label);

  const only = asked.length === 1 ? asked[0]! : undefined;
  if (only?.required && !only.typed && !only.property.items && !only.property.additionalProperties) {
    // One button per value, as the original lists each destination.
    return group(label, only.choices!.map(({ value, text }) => showing(rowButton(action, { [only.name]: value }, text), only.name, value)));
  }
  const form = element("form");
  form.className = "action";
  const send = sending(button(label), () => action.action);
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
export function choices(bound: Map<string, HTMLElement>, id: string, entries: Entry[]): HTMLElement | undefined {
  const action = play.context!.available_actions.find((a) => a.action === id);
  if (!action || entries.length === 0) return undefined;
  const send = (params: Record<string, unknown>) => void execute(id, { ...params, ...action.params_template, ...("command_id" in action.params_schema.properties && { command_id: mint() }) });
  const node = keep(`${id} rows`, [action, entries], () => group(
    actionLabel(action),
    entries.map(([text, params, locked, signs = []]) => {
      const row = locked === undefined ? rowButton(action, params, text) : sending(button(text), () => action.action);
      row.prepend(...marks(signs));
      if (locked === undefined) return row;
      // The original prefills ＠あいことば> after a locked room's name.
      const password = Object.assign(element("input"), { type: "text", name: "passphrase", required: true, autocomplete: "off" });
      password.setAttribute("aria-label", t(play.language, "play.passwordOf", { room: locked }));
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
export async function readPage(page: Schemas["GatewayActionParams"]["scene_page"]): Promise<void> {
  if (!play.busy && !play.held) await execute("scene_page", page);
}

/** Leads back from a later page, which a command may have emptied; a view that chooses its page itself needs none. */
export function previousPage(scene: Context["scene"]): HTMLElement | undefined {
  const page = "page" in scene.data ? scene.data.page : undefined;
  // scene_page is offered only for a next page; scene_enter passes the same gates, so without it the server refuses both.
  if (!play.context!.available_actions.some((a) => a.action === "scene_enter")) return undefined;
  if (page?.mode !== "offset" || page.offset === 0 || viewOf(scene).bound?.includes("scene_page")) return undefined;
  const destination = scene.location_id as Schemas["ScenePageInput"]["destination"];
  return sending(button(t(play.language, "page.previous"), () => void readPage({ destination, offset: Math.max(0, page.offset - page.limit), limit: page.limit })), () => "scene_enter");
}

/** The control drawn earlier, with what the player filled in, unless what it is drawn from changed. */
export function keep(key: string, from: unknown, build: (old?: HTMLElement) => HTMLElement | undefined): HTMLElement | undefined {
  const text = JSON.stringify([play.language, look(), from]);
  const old = forms.get(key);
  if (old?.from === text) return old.node;
  const node = build(old?.node);
  forms.set(key, { from: text, node });
  return node;
}

/** Everything a command's control is drawn from: its schema, the rows it lists and the values it starts from. */
export function basis(action: Action): unknown {
  const branches = ((action.params_schema.allOf ?? []) as Condition[]).flatMap(({ then, else: otherwise }) => [then, otherwise].flatMap((branch) => Object.entries(branch?.properties ?? {})));
  const inputs = [...Object.entries(action.params_schema.properties as Record<string, Property>), ...branches].filter((input): input is [string, Property] => Boolean(input[1]));
  return [action, inputs.map(([name, property]) => [choicesOf(name, property), startOf(property)])];
}

export const drawnControl = (action: Action, special = false) => keep(`${action.action} ${special ? "special" : ""}`, basis(action), () => {
  const node = control(action);
  node?.classList.toggle("grave", isGrave(action));
  return node;
});

/** A command's whole form behind its name. */
export function folded(text: string, node: HTMLElement): HTMLDetailsElement {
  const details = element("details");
  details.append(element("summary", text), node);
  return details;
}

/** What one of several commands under a shared name shows: a form, which does not say what it is for, goes behind its label, the first one opened. */
export function underLabel({ actions: [action], nodes }: Tab, index: number): HTMLElement[] {
  const [node = drawnControl(action!)!, ...rest] = nodes;
  if (!(node instanceof HTMLFormElement)) return [node, ...rest];
  const fold = keep(foldOf(action!), basis(action!), (old) => Object.assign(folded(actionLabel(action!), node), { open: old instanceof HTMLDetailsElement ? old.open : index === 0 }))!;
  if (!fold.contains(node)) fold.append(node); // it stood alone meanwhile
  return [fold, ...rest];
}

export const foldOf = (action: Action) => `${action.action} labelled`;

/** Gives a redrawn form what was chosen in the old one, as far as it is still offered. */
function refill(form: HTMLElement, old: HTMLElement): void {
  for (const { name, value } of old.querySelectorAll<HTMLInputElement | HTMLSelectElement>("[name]")) {
    const field = form.querySelector<HTMLInputElement | HTMLSelectElement>(`[name="${name}"]`);
    if (!field || (field instanceof HTMLSelectElement && ![...field.options].some((option) => option.value === value))) continue;
    field.value = value;
    field.dispatchEvent(new Event("change", { bubbles: true })); // which draws the inputs that this value takes
  }
}

/** A button for each value of the input that names the command, the leading ones first, and the whole form for what a press cannot give. */
export function eachValue(action: Action, leading: string[], idle: string[], abreast: string[]): (HTMLElement | undefined)[] {
  const inputs = inputsOf(action, {}).filter((i) => !unlisted(i));
  const input = inputs.find((i) => action.verb === `{${i.name}}`);
  if (!input || inputs.length < 2) return [drawnControl(action)];
  return [
    keep(`${action.action} each`, [basis(action), idle], () => {
      const place = ({ value }: Choice) => (leading.includes(String(value)) ? leading.indexOf(String(value)) : leading.length);
      const offered = input.choices!.filter(({ value }) => !idle.includes(String(value)));
      if (!offered.length) return undefined;
      const rows = new Map(offered.sort((a, b) => place(a) - place(b)).map(({ value, text, name }) => {
        const row = rowButton(action, { [input.name]: value }, text);
        if (text.startsWith(`${name} `)) row.replaceChildren(name, " ", element("small", text.slice(name.length + 1)));
        return [String(value), row];
      }));
      const line = Object.assign(element("div"), { className: "abreast" });
      line.append(...abreast.flatMap((value) => rows.get(value) ?? []));
      const node = group(actionLabel(action), [...(line.childElementCount ? [line] : []), ...[...rows].filter(([value]) => !abreast.includes(value)).map(([, row]) => row)]);
      node.className = "moves";
      node.firstElementChild!.className = "visually-hidden"; // the opened name right above says the same
      return node;
    }),
    keep(`${action.action} form`, basis(action), (old) => {
      const form = control(action);
      if (!form) return undefined;
      const details = folded(t(play.language, "play.inDetail"), form);
      // Two moves at once are given only here.
      details.open = old instanceof HTMLDetailsElement ? old.open : "second_operation" in action.params_schema.properties;
      if (old) refill(form, old);
      return details;
    }),
  ];
}

/** The place's goods as one table to compare: a name takes one of them, the last column several at once. */
export function goodsTable(one: Action, many: Action | undefined, columns: NonNullable<SceneView["goods"]>["columns"]): HTMLElement | undefined {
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
    Object.assign(field, { type: "number", step: "1", min: String(minimum), max: String(maximum ?? ""), autocomplete: "off" }).setAttribute("aria-label", t(play.language, "play.quantityOf", { item: choice.name }));
    lines.push(() => (field.value === "" ? undefined : { [key!]: choice.value, [name]: Number(field.value) }));
    return cell(field);
  };
  const table = element("table");
  const heads: MessageKey[] = ["record.item", ...(priced ? ["record.price" as const] : []), ...(columns?.(rows[0]!.row).map(([term]) => term) ?? []), ...(batch ? ["play.several" as const] : [])];
  const head = element("tr");
  const end = heads.length - Number(Boolean(batch)); // between the name and the inputs stand numbers
  head.append(...heads.map((term, i) => Object.assign(element("th", t(play.language, term)), { scope: "col", className: i > 0 && i < end ? "number" : "" })));
  const top = element("thead");
  top.append(head);
  const body = element("tbody");
  body.append(
    ...rows.map((choice) => {
      const node = element("tr");
      const name = Object.assign(element("th"), { scope: "row" });
      const shown = named(choice.name, (choice.row as { quantity?: number }).quantity ?? 1);
      name.append(input?.choices!.some(({ value }) => value === choice.value) ? rowButton(one, { [input.name]: choice.value }, shown, choice.name) : shown);
      const price = priced && (at(choice.row, priced.field)[0] as number | undefined);
      node.append(name, ...(priced ? [cell(price === undefined ? "" : t(play.language, `unit.${priced.unit}`, { price }), true)] : []), ...(columns?.(choice.row).map(([, value]) => cell(String(value), true)) ?? []), ...(batch ? [several(choice)] : []));
      return node;
    }),
  );
  table.append(element("caption", actionLabel(input ? one : many!)), top, body);
  if (!batch) return table;
  const form = element("form");
  form.className = "action goods";
  form.append(table);
  nameOver(form).append(sending(button(actionLabel(many!)), () => many!.action));
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    const chosen = lines.map((read) => read()).filter((value) => value !== undefined);
    if (chosen.length) void execute(many!.action, paramsOf(many!, { [batch.name]: chosen }));
  });
  return form;
}

/** Where to go: the usual places first, and every other one behind its kind. What a kind opens stands above the kinds, so that it is in sight on the lowest screen. */
export function destinations(enter: Action, back: Action | undefined, visit: Action | undefined, here: string, old?: HTMLElement): HTMLElement | undefined {
  const input = inputsOf(enter, {}).find((i) => i.choices?.length);
  if (!input) return undefined;
  const row = ({ value, text }: Choice) => {
    const node = rowButton(enter, { [input.name]: value }, text);
    if (value === here) node.setAttribute("aria-current", "location");
    return node;
  };
  const { usual, near, kinds } = sortPlaces(input.choices!);
  const lists = new Map<string, HTMLElement[]>([["usual", [...usual.map(row), ...(back ? [rowButton(back, {}, actionLabel(back))] : []), ...near.map(row)]], ...kinds.map(([kind, places]): [string, HTMLElement[]] => [kind, places.map(row)])]);
  const form = visit && drawnControl(visit); // someone else's home
  if (form) (lists.get("home") ?? lists.get("usual")!).push(form);
  const heads = element("div");
  heads.className = "kinds";
  const groups = [...lists].map(([kind, nodes]) => {
    const title = t(play.language, `play.move.${kind}` as MessageKey);
    const places = group(title, nodes);
    places.firstElementChild!.className = "visually-hidden"; // the pressed kind says the same
    places.classList.add("places");
    places.dataset.kind = kind;
    const head = button(title, () => {
      open(kind);
      byId("commands").scrollTop = 0;
    });
    head.dataset.kind = kind;
    heads.append(head);
    return places;
  });
  const node = group(actionLabel(enter), [...groups, heads]);
  node.firstElementChild!.className = "visually-hidden"; // as does the opened name above
  const open = (kind: string) => {
    node.dataset.open = kind;
    for (const head of heads.children as HTMLCollectionOf<HTMLElement>) head.setAttribute("aria-pressed", String(head.dataset.kind === kind));
    for (const places of groups) places.hidden = places.dataset.kind !== kind;
  };
  open(lists.has(old?.dataset.open ?? "") ? old!.dataset.open! : "usual");
  return node;
}
