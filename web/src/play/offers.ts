import type { Bound, Offer, Slot } from "../command";
import { type Language, t } from "../i18n";
import { actionLabel, choicesOf, type Input, inputLabel, inputsOf, type Property, startOf, unlisted } from "./inputs";
import { mayLeave } from "./names";
import { type Action, play, sources } from "./state";

/** An account's password or a room's 合言葉, which only a form asks for. */
const isSecret = ({ format }: Property) => format === "password" || format === "passphrase";
const slotKinds = ["listed", "number", "who", "words"] as const; // the order they are typed in

/** The offered command as the box reads it: under its ＠ name and its labels, or once per value where the name is a value's. */
function typedOffers(action: Action, special: boolean): Offer[] {
  if (inputsOf(action, {}).some((i) => i.required && unlisted(i))) return [];
  const label = actionLabel(action);
  const labels = [label, action.label, ...(["ja", "en"] as const).map((l) => actionLabel(action, l))];
  const secret = Object.entries(action.params_schema.properties as Record<string, Property>).some(([name, p]) => isSecret(p) && action.params_schema.required.includes(name));
  // A thing the server already settled, as the one item in hand, is still named: ＠うる>品物.
  const only = special ? [] : Object.entries(action.params_template ?? {}).flatMap(([name, value]): Input[] => {
    const property = (action.params_schema.properties as Record<string, Property>)[name];
    const choices = Array.isArray(property?.["x-source"]) ? choicesOf(name, { ...property, enum: undefined })?.filter((choice) => choice.value === value) : undefined;
    return choices?.length ? [{ name, property: property!, required: true, choices, typed: false }] : [];
  });
  const offer = (names: string[], fixed: Record<string, unknown>, title: string): Offer => {
    // What only a combined or stored operation adds is left to the form, and so is a room's optional password.
    const left = (chosen: Record<string, unknown>) => inputsOf(action, { ...fixed, ...chosen }).filter((i) => !(i.name in fixed) && !unlisted(i) && !isSecret(i.property) && !/^(second|follow_up)_/.test(i.name));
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
export function readCommands(actions: Action[], extra: Action | undefined): Offer[] {
  const home = actions.find((a) => a.action === "scene_enter");
  const own = home && inputsOf(home, {}).some((i) => i.choices?.some(({ value }) => value === "home"));
  const alone: Offer | undefined = !own ? undefined : { action: "scene_enter", label: t(play.language, "destination.home"), names: ["ほーむ"], fixed: { destination: "home" }, slots: () => [] };
  if (alone) sources.set(alone, home!);
  const label = (l: Language) => t(l, "playing.logout");
  const leave: Offer = { action: "logout", label: label(play.language), names: [label("ja"), label("en")], fixed: {}, slots: () => [] };
  return [
    ...actions.filter((a) => a.action !== "place_say" && a.action !== "presence_enter").flatMap((a) => typedOffers(a, false)),
    ...(extra ? typedOffers(extra, actions.some((a) => a.action === extra.action)) : []),
    ...(alone ? [alone] : []),
    ...(mayLeave(play.context!.scene) ? [leave] : []),
  ];
}

/** Finds a chosen command and its chosen rows again after a refresh; what is gone is read from the text alone. */
export function rebind({ text, offer, params }: Bound): Bound | undefined {
  const same = play.commandsHere.find((o) => o.action === offer.action && o.names[0] === offer.names[0] && JSON.stringify(o.fixed) === JSON.stringify(offer.fixed));
  let given: Record<string, unknown> = {};
  for (const [name, value] of Object.entries(params)) {
    const slot = same?.slots?.(given).find((s) => s.name === name);
    if (!slot || (slot.kind === "listed" && !slot.rows.some((row) => row.value === value))) return undefined;
    given = { ...given, [name]: value };
  }
  return same && { text, offer: same, params };
}
