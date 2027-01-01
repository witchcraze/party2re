// Reads the box's text as speech or as one of the offered commands (docs/style.md).
// It knows no scene and sends nothing: the caller offers commands with their inputs and gets back what the text means.

/** A value to choose: how a list prints it, and the name it is typed by. */
export type Row = { value: unknown; text: string; name: string };
/** One input of a command, in the order it is typed. A who is one word; words take the rest of the line. */
export type Slot = { name: string; label: string; kind: "listed" | "number" | "who" | "words"; required: boolean; rows: Row[] };
export type Offer = {
  action: string;
  /** Says what it does, and tells commands of one name apart. */
  label: string;
  /** The first is written when the command is chosen from a list. */
  names: string[];
  fixed: Record<string, unknown>;
  /** The inputs left to give while these values are chosen; undefined when only a form can take them. */
  slots?: (chosen: Record<string, unknown>) => Slot[];
  /** Its form takes a password, so nothing typed after its name is kept. */
  secret?: boolean;
};
/** Text whose meaning was chosen from a list: it holds while the text still starts with it. */
export type Bound = { text: string; offer: Offer; params: Record<string, unknown> };
export type Pick = { text: string; name: string; bound: Bound };
/** Someone or something pressed: the name shown, and the value a list knows it by. */
export type Target = { name: string; value?: unknown };
export type Reading =
  | { kind: "empty" | "speech" }
  /** A command inside a sentence, or something written like one, is not said aloud. */
  | { kind: "held" }
  | { kind: "ready"; offer: Offer; params: Record<string, unknown> }
  /** Choices for the named input, or commands when there is none; an empty list means that nothing fits. */
  | { kind: "pick"; picks: Pick[]; of?: string }
  /** The named input is still to be typed after what is settled. */
  | { kind: "missing"; of: string; slot: Slot; settled: Bound }
  | { kind: "extra" }
  | { kind: "form"; offer: Offer; keep: string };

/** The text with equal spellings made equal, and for each of its positions where it came from. */
function fold(text: string): { text: string; from: number[] } {
  const from: number[] = [];
  let folded = "";
  let at = 0;
  for (const letter of text) {
    const equal = letter.normalize("NFKC").toLowerCase();
    for (let i = 0; i < equal.length; i++) from.push(at);
    folded += equal;
    at += letter.length;
  }
  return { text: folded, from: [...from, at] };
}
const equal = (text: string) => fold(text).text;

/** The raw text left after a name that ends here, at a space or at a >, or anywhere when open; undefined when the text does not start with it. */
function after(text: string, name: string, open = false): string | undefined {
  const { text: folded, from } = fold(text);
  const start = equal(name);
  if (!start || !folded.startsWith(start) || !(open || /^($|[\s>])/.test(folded.slice(start.length)))) return undefined;
  return text.slice(from[start.length]);
}

/** Whether the text is the command of this ＠ name, where {param} stands for any value. */
export function commands(text: string, name: string): boolean {
  const command = after(text.trimStart(), "＠", true);
  if (command === undefined) return false;
  const [head, tail] = name.split(/\{\w+\}/) as [string, string?];
  if (tail === undefined) return after(command, name) !== undefined;
  const rest = after(command, head, true);
  return rest !== undefined && equal(rest).split(/[\s>]/)[0]!.endsWith(equal(tail));
}

/** The offers whose longest name the text starts with, and what follows that name. */
function named(text: string, offers: Offer[]): { offer: Offer; tail: string; name: string }[] {
  const hits = offers.flatMap((offer) => offer.names.flatMap((name) => {
    const tail = after(text, name);
    return tail === undefined ? [] : [{ offer, tail, name }];
  }));
  const longest = Math.max(...hits.map((hit) => text.length - hit.tail.length));
  const seen = new Set<Offer>();
  return hits.filter((hit) => text.length - hit.tail.length === longest && !seen.has(hit.offer) && seen.add(hit.offer));
}

/** One input's value at the start of the text and what is left, or the rows that could still be meant. */
function take(slot: Slot, text: string): { value: unknown; rest: string } | { rows: Row[] } | undefined {
  if (slot.kind === "words") return { value: text.trimEnd(), rest: "" };
  if (slot.kind !== "listed") {
    const word = text.match(/^\S+/)![0];
    if (slot.kind === "who") return { value: word, rest: text.slice(word.length) };
    return /^\d{1,15}$/.test(equal(word)) ? { value: Number(equal(word)), rest: text.slice(word.length) } : undefined;
  }
  const hits = slot.rows.flatMap((row) => [row.name, row.text].flatMap((name) => {
    const rest = after(text, name);
    return rest === undefined || equal(rest).startsWith(">") ? [] : [{ row, rest }];
  }));
  const shortest = Math.min(...hits.map((hit) => hit.rest.length));
  const best = [...new Map(hits.filter((hit) => hit.rest.length === shortest).map((hit) => [hit.row.value, hit])).values()];
  if (best.length === 1) return { value: best[0]!.row.value, rest: best[0]!.rest };
  if (best.length > 1) return { rows: best.map((hit) => hit.row) };
  return { rows: slot.rows.filter((row) => equal(row.name).includes(equal(text).trim())) };
}

/** Reads a command's inputs from the text after what is already settled. */
function inputs({ text: head, offer, params }: Bound, tail: string): Reading {
  if (!offer.slots) return { kind: "form", offer, keep: head + tail };
  let given = params;
  let rest = tail.trimStart();
  let done = head;
  const skipped = new Set<string>();
  for (;;) {
    const open = offer.slots(given).filter((slot) => !(slot.name in given) && !skipped.has(slot.name));
    const slot = open[0];
    // A > after a command that takes nothing is as much too much as a word is.
    if (!slot) return rest || (done === head && head.endsWith(">")) ? { kind: "extra" } : { kind: "ready", offer, params: given };
    if (!rest) {
      // A written > asks for a choice even where the command can do without one.
      const asked = slot.required || (done === head && />\s*$/.test(equal(head)));
      if (!asked) { skipped.add(slot.name); continue; }
      return slot.kind === "listed" ? choose(slot, slot.rows) : missing(slot);
    }
    const taken = take(slot, rest);
    if (!taken) return missing(slot);
    if ("rows" in taken) return choose(slot, taken.rows);
    done += (done === head ? "" : " ") + rest.slice(0, rest.length - taken.rest.length);
    given = { ...given, [slot.name]: taken.value };
    rest = taken.rest.trimStart();
  }
  function missing(slot: Slot): Reading {
    return { kind: "missing", of: slot.label, slot, settled: { text: before(), offer, params: given } };
  }
  function choose(slot: Slot, rows: Row[]): Reading {
    const settled = { text: before(), offer, params: given };
    return { kind: "pick", of: slot.label, picks: rows.map(({ text, name, value }) => ({ text, name, bound: settle(settled, slot, name, value) })) };
  }
  function before(): string {
    return done === head ? head : `${done} `;
  }
}

/** Adds one input's value to what is settled, with a space where another must follow. */
function settle({ text, offer, params }: Bound, slot: Slot, name: string, value: unknown): Bound {
  const chosen = { ...params, [slot.name]: value };
  const more = offer.slots!(chosen).some((next) => !(next.name in chosen) && next.required);
  return { text: `${text}${name}${more ? " " : ""}`, offer, params: chosen };
}

/** What the command so written can still be given from a list: an optional input is offered, not asked for. */
export function further({ text, offer, params }: Bound): { of: string; picks: Pick[] } | undefined {
  const slot = offer.slots?.(params).find((s) => !(s.name in params));
  if (slot?.kind !== "listed" || !slot.rows.length) return undefined;
  const settled = { text: Object.keys(params).length ? `${text.trimEnd()} ` : `＠${offer.names[0]}>`, offer, params };
  return { of: slot.label, picks: slot.rows.map(({ text, name, value }) => ({ text, name, bound: settle(settled, slot, name, value) })) };
}

const start = (offer: Offer): Bound => ({ text: `＠${offer.names[0]}${offer.secret || offer.slots?.({}).length === 0 ? "" : ">"}`, offer, params: {} });
const list = (offers: Offer[]): Reading => ({ kind: "pick", picks: offers.map((offer) => ({ text: `＠${offer.names[0]}${offer.label === offer.names[0] ? "" : ` ${offer.label}`}`, name: offer.names[0]!, bound: start(offer) })) });

/** What the text after one name means, among the commands that share it. */
function decide(hits: { offer: Offer; tail: string; name: string }[]): Reading {
  const read = hits.map(({ offer, tail, name }) => {
    const wrote = equal(tail).startsWith(">");
    // A command written with a space instead of the > takes the same inputs.
    const settled = { text: `＠${name}${wrote || tail.trim() || offer.slots?.({}).some((slot) => slot.required) ? ">" : ""}`, offer, params: {} };
    return { offer, reading: inputs(settled, wrote ? tail.slice(1) : tail) };
  });
  const fitting = read.filter(({ reading }) => reading.kind !== "extra");
  if (fitting.length < 2) return (fitting[0] ?? read[0]!).reading;
  const ready = read.filter(({ reading }) => reading.kind === "ready");
  const bare = ready.filter(({ offer }) => offer.slots!({}).length === 0);
  if (bare.length === 1) return bare[0]!.reading;
  if (ready.length === 1) return ready[0]!.reading;
  if (ready.length > 1) return list(ready.map(({ offer }) => offer));
  // The one command that already took a value goes on: ＠おくる>やくそう asks whom to send it to.
  const further = fitting.filter(({ reading }) => reading.kind === "missing" && Object.keys(reading.settled.params).length > 0);
  if (further.length === 1) return further[0]!.reading;
  // Lists of one name, such as every kind of room to join, are one list; a command to type or fill in stands beside others by its label.
  const picks = read.flatMap(({ reading }) => (reading.kind === "pick" ? [reading] : []));
  const rows = picks.flatMap((reading) => reading.picks);
  const blank = hits.every(({ tail }) => !tail.replace(/[>＞\s]/g, ""));
  if (picks.length && (!blank || picks.length === fitting.length)) return { kind: "pick", picks: rows, of: (picks.find((reading) => reading.picks.length) ?? picks[0]!).of };
  return list(fitting.map(({ offer }) => offer));
}

/** The original's order, 本文＠ささやき>名前, for a command that takes someone and then words. */
function wordsFirst(line: string, at: number, hits: { offer: Offer; tail: string; name: string }[]) {
  for (const { offer, tail, name } of hits) {
    const [to, words, ...others] = offer.slots?.({}) ?? [];
    if (!to || words?.kind !== "words" || others.length || !equal(tail).startsWith(">")) continue;
    return { offer, name, to, words, said: line.slice(0, at).trim(), target: tail.slice(1).trim() };
  }
  return undefined;
}

export function readText(text: string, offers: Offer[], bound?: Bound): Reading {
  if (!text.trim()) return { kind: "empty" };
  // Typed letter by letter, a password would otherwise become part of the name or of what was chosen.
  const command = after(text.trimStart(), "＠", true);
  const secret = offers.flatMap((offer) => (offer.secret ? offer.names.map((name) => ({ offer, name })) : [])).find(({ name }) => command !== undefined && equal(command).startsWith(equal(name)));
  if (secret) return { kind: "form", offer: secret.offer, keep: `＠${secret.name}` };
  if (bound && text.startsWith(bound.text)) {
    const chosen = inputs(bound, text.slice(bound.text.length));
    if (!text.slice(bound.text.length).trim() || (chosen.kind !== "extra" && chosen.kind !== "missing")) return chosen;
    // Added text can also turn the chosen name into a longer one.
    const typed = readText(text, offers);
    return chosen.kind === "extra" || typed.kind === "ready" ? typed : chosen;
  }
  const line = text.trimStart();
  const folded = fold(line);
  if (folded.text.startsWith("@")) {
    const command = line.slice(folded.from[1]);
    const hits = named(command, offers);
    if (hits.length) return decide(hits);
    const word = equal(command).split(">")[0]!.trim();
    return list(offers.filter((offer) => offer.names.some((name) => equal(name).includes(word))));
  }
  for (let i = folded.text.indexOf("@"); i > 0; i = folded.text.indexOf("@", i + 1)) {
    const command = line.slice(folded.from[i + 1]);
    const hits = named(command, offers);
    const whispered = wordsFirst(line, folded.from[i]!, hits);
    if (whispered?.target) {
      const taken = take(whispered.to, whispered.target);
      if (taken && "value" in taken && !taken.rest.trim()) return { kind: "ready", offer: whispered.offer, params: { [whispered.to.name]: taken.value, [whispered.words.name]: whispered.said } };
    }
    if (hits.length || /^@[^\s@>]+>/.test(folded.text.slice(i))) return { kind: "held" };
  }
  return { kind: "speech" };
}

/** What a list's row or button writes: the command with these values, whatever the name shown for them contains. */
export function written(offer: Offer, params: Record<string, unknown>, shown: string): Bound {
  const slot = offer.slots?.({}).find((s) => s.name in params);
  if (!slot) return { text: `＠${offer.names[0]}`, offer, params: {} };
  const value = params[slot.name];
  const name = slot.kind === "number" ? String(value) : (slot.rows.find((row) => row.value === value)?.name ?? shown);
  return { text: `＠${offer.names[0]}>${name}`, offer, params: { [slot.name]: value } };
}

const takes = (slot: Slot, target: Target): Row | undefined =>
  slot.kind === "who" ? { value: target.name, name: target.name, text: "" } : slot.rows.find((row) => (target.value === undefined ? equal(row.name) === equal(target.name) : row.value === target.value));

/** One command aimed at what was pressed: with its name where it takes one, else alone. What was already given for its other inputs stays. */
export function toward(offer: Offer, target: Target, given: Record<string, unknown> = {}): Bound {
  let settled: Bound = { text: `＠${offer.names[0]}>`, offer, params: {} };
  let aimed = false;
  for (;;) {
    const slot: Slot | undefined = offer.slots?.(settled.params).find((s) => !(s.name in settled.params));
    const row: Row | undefined = slot && !aimed ? takes(slot, target) : undefined;
    const old = slot && slot.name in given ? given[slot.name] : undefined;
    if (!slot || (!row && old === undefined)) break;
    aimed ||= row !== undefined;
    const { value, name } = row ?? { value: old, name: slot.rows.find((r) => r.value === old)?.name ?? String(old) };
    const gap = Object.keys(settled.params).length && !settled.text.endsWith(" ") ? " " : "";
    settled = settle({ ...settled, text: settled.text + gap }, slot, name, value);
  }
  return aimed ? settled : { text: `＠${offer.names[0]}`, offer, params: {} };
}

/** The text's command aimed at what was pressed, in place of any target it has; words already written stay. Undefined when it takes no such target. */
export function aim(text: string, offers: Offer[], target: Target, bound?: Bound): Bound | undefined {
  const reading = readText(text, offers, bound);
  if (reading.kind === "pick") {
    const pick = reading.picks.find(({ name, bound: { params } }) => (target.value === undefined ? equal(name) === equal(target.name) : Object.values(params).includes(target.value)));
    if (reading.of !== undefined && pick) return pick.bound;
  }
  if (reading.kind === "missing" && reading.slot.kind === "who") return settle(reading.settled, reading.slot, target.name, target.name);
  const line = text.trimStart();
  const { text: folded, from } = fold(line);
  if (!folded.startsWith("@")) {
    for (let i = folded.indexOf("@"); i > 0; i = folded.indexOf("@", i + 1)) {
      const whispered = wordsFirst(line, from[i]!, named(line.slice(from[i + 1]), offers));
      const row = whispered && takes(whispered.to, target);
      if (whispered && row) return { text: `${line.slice(0, from[i])}＠${whispered.name}>${row.name}`, offer: whispered.offer, params: { [whispered.to.name]: row.value, [whispered.words.name]: whispered.said } };
    }
    return undefined;
  }
  const given = reading.kind === "ready" ? reading.params : {};
  const own = reading.kind === "ready" ? [reading.offer] : [];
  return [...own, ...named(line.slice(from[1]), offers).map((hit) => hit.offer)].map((offer) => toward(offer, target, given)).find(({ params }) => Object.keys(params).length > 0);
}
