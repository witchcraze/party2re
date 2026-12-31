import { named } from "../dom";
import { t, translate } from "../i18n";
import { viewOf } from "../scenes";
import { type Action, play } from "./state";

/** A published list to choose from: its path in the context, then the value, label, price and current-value fields of a row. */
export type List = { list: string; value?: string; label?: string[]; current?: string; price?: { field: string; unit: "gold" | "coin" | "medal" | "point" | "crystal" } };
export type Property = {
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
export type Condition = { if: Branch; then?: Branch; else?: Branch };
/** A listed value: how it is printed with its facts, and the bare name it is typed by. */
export type Choice = { value: unknown; text: string; name: string; row?: unknown };
/** One input of a command's form. Typed inputs may still list samples; the others take one of their choices. */
export type Input = { name: string; property: Property; required: boolean; choices?: Choice[]; typed: boolean };
// The original forms' order (＠パーティー, then ＠operation>target); other inputs follow in schema order.
const fieldOrder = ["name", "stage_id", "stage", "speed", "operation", "target_id", "input"];
// One command identity per submission; the browser never resends one.
export const mint = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");

/** The values at a slash-separated path; "*" steps into every child, and lists there are flattened. */
export function at(root: unknown, path: string): unknown[] {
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
export function rowText(row: unknown, list: List, value: string): string {
  const { price } = list;
  const { quantity } = row as { quantity?: number };
  const amount = price && (at(row, price.field)[0] as number | undefined);
  return [
    named(rowName(row, list, value), quantity ?? 1),
    price && amount !== undefined && t(play.language, `unit.${price.unit}`, { price: amount }),
    viewOf(play.context!.scene).rowDetail?.(row, price?.field, play.language, play.context!.scene),
  ]
    .filter(Boolean)
    .join(" ");
}

/** What an input is chosen from: the rows of its published lists, its schema's enum, or both where the server narrowed the list; undefined when nothing is listed for it. */
export function choicesOf(name: string, property: Property): Choice[] | undefined {
  const source = property["x-source"];
  if (property.items) {
    const key = keyOf(property.items);
    return key ? choicesOf(...key) : choicesOf(name, { ...property.items, "x-source": source });
  }
  const word = (value: unknown) => translate(play.language, `${name}.${String(value)}`, String(value));
  if (!Array.isArray(source)) return property.enum?.map((value) => ({ value, text: word(value), name: word(value) }));
  const rows = new Map<unknown, Omit<Choice, "value">>();
  for (const list of source) {
    if (list === "player") continue;
    for (const row of at(play.context, list.list)) {
      const value = list.value ? at(row, list.value)[0] : row;
      if (value === undefined || rows.has(value) || (property.enum && !property.enum.includes(value))) continue;
      rows.set(value, { text: rowText(row, list, word(value)), name: rowName(row, list, word(value)), row });
    }
  }
  return [...rows].map(([value, row]) => ({ value, ...row }));
}

/** The listed field of a batch's line, such as the product beside its quantity. */
export const keyOf = (line: Property) => Object.entries(line.properties ?? {}).find(([, p]) => Array.isArray(p["x-source"]));

/** What an input starts from: its current value in the context, else its schema's default. */
export const startOf = (property: Property) => (property["x-current"] ? at(play.context, property["x-current"])[0] : undefined) ?? property.default;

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
export function actionLabel(action: Action, l = play.language): string {
  for (const value of Object.values(action.params_template ?? {})) {
    if (typeof value !== "string") continue;
    const specific = translate(l, `action.${action.action}.${value}`, "");
    if (specific) return specific;
  }
  return translate(l, `action.${action.action}`, action.label);
}

/** What is sent for a command: what was given, what the server fixed, and a new identity where it takes one. */
export function paramsOf(action: Action, params: Record<string, unknown>): Record<string, unknown> {
  const properties = action.params_schema.properties as Record<string, Property>;
  // A schema constant is sent even when the template omits it, and so is what a required input starts from; the template still wins.
  const consts = Object.fromEntries(Object.entries(properties).flatMap(([name, p]) => {
    const value = "const" in p ? p.const : action.params_schema.required.includes(name) ? startOf(p) : undefined;
    return value === undefined ? [] : [[name, value]];
  }));
  return { ...consts, ...params, ...action.params_template, ...("command_id" in properties && { command_id: mint() }) };
}

export const unlisted = (i: Input) => !i.typed && i.choices!.length === 0;

/** The inputs a command asks for while the given values are chosen. */
export function inputsOf(action: Action, chosen: Record<string, unknown>): Input[] {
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
export const inputLabel = (action: string, name: string) => translate(play.language, `param.${action}.${name}`, translate(play.language, `param.${name}`, name));
