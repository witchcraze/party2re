import { element } from "../dom";
import { t, translate } from "../i18n";
import { art, sample } from "../images";
import { at, type Choice, type Input, inputLabel, keyOf, type List, type Property, rowText, startOf } from "./inputs";
import { play } from "./state";

/** A drawn input and how to read it; a value read as undefined is omitted. */
export type Field = { node: HTMLElement; read: () => unknown };

export function button(text: string, onClick?: () => void): HTMLButtonElement {
  const node = element("button", text);
  node.type = onClick ? "button" : "submit";
  node.disabled = play.busy;
  if (onClick) node.addEventListener("click", onClick);
  return node;
}

/** Checked rows sent together, as the original's まとめて lists collect names; a batch of objects also takes each row's quantity. */
export function checklist(legend: string, line: Property, choices: Choice[]): Field {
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
    quantity.setAttribute("aria-label", t(play.language, "play.quantityOf", { item: text }));
    box.addEventListener("change", () => (quantity.disabled = !box.checked)); // an unchecked line is neither sent nor validated
    node.append(quantity);
    return { node, box, read: () => ({ [key]: value, [name]: Number(quantity.value) }) };
  });
  return { node: group(legend, lines.map((l) => l.node)), read: () => lines.filter((l) => l.box.checked).map((l) => l.read()) };
}

/** A select of listed values; an optional one without a default can stay unset. */
function select({ property, required }: Input, choices: Choice[]): [HTMLSelectElement, Field["read"]] {
  const field = element("select");
  field.required = required;
  const blank = !required && property.default === undefined;
  if (blank) field.append(element("option", property["x-current"] && t(play.language, "held.none"))); // なし empties a set value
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
  const lines = at(play.context, list.list).map((row) => {
    const key = String(at(row, list.value!)[0]);
    const [field, read] = typed({ name: key, property: { ...entry, default: at(row, list.current!)[0] }, required: false, typed: true })!;
    field.name = key;
    return { key, read, node: labelled(translate(play.language, `${name}.${key}`, rowText(row, list, key)), field) };
  });
  return {
    node: group(legend, lines.map((l) => l.node)),
    read: () => Object.fromEntries(lines.map((l) => [l.key, l.read()]).filter(([, value]) => value !== undefined)),
  };
}

export function draw(action: string, input: Input): Field | undefined {
  const { name, property, choices } = input;
  const text = inputLabel(action, name);
  if (property.items) return choices && checklist(text, property.items, choices);
  if (property.additionalProperties) return entries(text, name, property.additionalProperties, property["x-source"]![0] as List);
  const drawn = input.typed ? typed(input) : select(input, choices!);
  if (!drawn) return undefined;
  const [field, read] = drawn;
  field.name = property.format === "passphrase" ? "passphrase" : name; // password managers also answer a field named password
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
export function group(label: string, nodes: HTMLElement[]): HTMLElement {
  const node = element("fieldset");
  node.append(element("legend", label), ...nodes);
  return node;
}

/** A button whose value is known by its looks, as the original lists guild marks, houses and interiors. A theme shows itself, and which one is worn. */
export function showing(node: HTMLButtonElement, name: string, value: unknown): HTMLButtonElement {
  if (name === "theme") {
    node.className = "theme";
    node.setAttribute("aria-pressed", String(value === (play.context!.theme ?? "@default")));
    node.prepend(sample(String(value)));
    return node;
  }
  const prefix = { mark: "", house_style: "house_", furniture_id: "item_" }[name];
  const picture = prefix === undefined ? undefined : art({ icon: `${prefix}${String(value)}` }, true);
  if (picture) node.prepend(picture);
  return node;
}
