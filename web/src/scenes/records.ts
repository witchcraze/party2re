import type { SceneAt } from "../api/client";
import type { components } from "../api/schema.gen";
import { element, markCut } from "../dom";
import { t, translate, type Language, type MessageKey } from "../i18n";
import { pictured } from "../images";
import { phraseWith, playerText } from "../presence";
import { deadline, facts, orNone } from "./facilities";
import type { Entry, SceneView } from "./index";

type Schemas = components["schemas"];
type Home<L extends string> = SceneAt<"facility" | "subject", L>;
/** Numbers and amounts (a price, a date, a count with its unit) are never broken and line up at their end. */
type Cell = string | number | HTMLElement | { amount: string } | undefined;
type MonsterEntry = Schemas["CollectionMonsterBookEntry"];
type MonsterBookState = { column: number; descending: boolean; size: number; page: number };

const profileUrl = /https?:\/\/[A-Za-z0-9_.~/?&=@;#:%+-]+/gi;
const trailingPunctuation = /[.,;:!?]+$/;
const bookPageSizes = [30, 50, 100];

const monsterNumber = (e: MonsterEntry) => Number(/^monster-(\d+)/.exec(e.monster_id)?.[1] ?? 0);
const monsterDate = (e: MonsterEntry) => Date.parse(e.first_defeated_at) || 0;
const defaultBookState = (): MonsterBookState => ({ column: 0, descending: false, size: 50, page: 0 });
const bookStates = new WeakMap<object, MonsterBookState>();

function bookStateFor(entries: object): MonsterBookState {
  const existing = bookStates.get(entries);
  if (existing) return existing;
  const created = defaultBookState();
  bookStates.set(entries, created);
  return created;
}

const monsterColumns: [
  label: MessageKey,
  value: (e: MonsterEntry, language: Language) => Cell,
  compare: (a: MonsterEntry, b: MonsterEntry, language: Language) => number,
][] = [
  ["record.number", (e) => monsterNumber(e) || undefined, (a, b) => monsterNumber(a) - monsterNumber(b)],
  ["record.name", (e) => pictured({ icon: e.icon }, playerText(e.monster_name)), (a, b, language) => a.monster_name.localeCompare(b.monster_name, language)],
  ["record.habitat", (e) => e.habitat, (a, b, language) => a.habitat.localeCompare(b.habitat, language)],
  ["record.power", (e) => e.strong, (a, b) => a.strong - b.strong],
  ["stat.hp", (e) => e.hp, (a, b) => a.hp - b.hp],
  ["stat.mp", (e) => e.mp, (a, b) => a.mp - b.mp],
  ["stat.attack", (e) => e.attack, (a, b) => a.attack - b.attack],
  ["stat.defense", (e) => e.defense, (a, b) => a.defense - b.defense],
  ["stat.agility", (e) => e.agility, (a, b) => a.agility - b.agility],
  ["record.exp", (e) => e.exp_reward, (a, b) => a.exp_reward - b.exp_reward],
  ["record.gold", (e) => e.gold_reward, (a, b) => a.gold_reward - b.gold_reward],
  ["record.date", (e, language) => amount(new Date(e.first_defeated_at).toLocaleDateString(language)), (a, b) => monsterDate(a) - monsterDate(b)],
];

export function parseHttpUrl(raw: string): URL | undefined {
  try {
    const url = new URL(raw);
    if (url.protocol !== "http:" && url.protocol !== "https:") return undefined;
    if (url.username !== "" || url.password !== "") return undefined;
    return url;
  } catch {
    return undefined;
  }
}

export function externalLink(label: string | HTMLElement, url?: URL): HTMLAnchorElement {
  const link = element("a");
  if (url) link.href = url.href;
  link.target = "_blank";
  link.rel = "noopener noreferrer";
  link.referrerPolicy = "no-referrer";
  link.append(label);
  return link;
}

function linkConfirmation(language: Language): { dialog: HTMLDialogElement; open(url: URL): void } {
  const dialog = element("dialog");
  const warning = element("p", t(language, "record.externalLinkWarning"));
  warning.id = "profile-link-warning";
  const destination = element("p");
  destination.id = "profile-link-destination";
  dialog.setAttribute("aria-labelledby", warning.id);
  dialog.setAttribute("aria-describedby", destination.id);
  const go = externalLink(t(language, "record.externalLinkOpen"));
  go.addEventListener("click", () => dialog.close());
  const cancel = element("button", t(language, "record.externalLinkCancel"));
  cancel.type = "button";
  cancel.addEventListener("click", () => dialog.close());
  const actions = element("div");
  actions.className = "links row";
  actions.append(go, cancel);
  dialog.append(warning, destination, actions);
  return {
    dialog,
    open(url: URL) {
      destination.replaceChildren(playerText(url.href));
      go.href = url.href;
      dialog.showModal();
    },
  };
}

function profileValue(text: string, onOpen: (url: URL) => void): { nodes: HTMLElement[]; linked: boolean } {
  const nodes: HTMLElement[] = [];
  let cursor = 0;
  let linked = false;
  for (const match of text.matchAll(profileUrl)) {
    const raw = match[0].replace(trailingPunctuation, "");
    const parsed = parseHttpUrl(raw);
    if (!parsed) continue;
    const start = match.index ?? 0;
    if (start > cursor) nodes.push(playerText(text.slice(cursor, start)));
    const link = externalLink(playerText(raw), parsed);
    link.addEventListener("click", (event) => {
      event.preventDefault();
      onOpen(parsed);
    });
    link.addEventListener("auxclick", (event) => {
      if (event.button !== 1) return;
      event.preventDefault();
      onOpen(parsed);
    });
    nodes.push(link);
    cursor = start + raw.length;
    linked = true;
  }
  if (!linked) return { nodes: [playerText(text)], linked: false };
  if (cursor < text.length) nodes.push(playerText(text.slice(cursor)));
  return { nodes, linked: true };
}

/** Whose record it is, as the original names its pages. */
export const recordOf = (name: string, page: MessageKey, language: Language) => phraseWith(t(language, "record.of", { title: t(language, page) }), name);

function heading(name: string, page: MessageKey, language: Language): HTMLElement {
  const node = element("h4");
  node.append(...recordOf(name, page, language));
  return node;
}

export const amount = (text: string): Cell => ({ amount: text });

function tableRow(cells: Cell[]): HTMLTableRowElement {
  const line = element("tr");
  line.append(
    ...cells.map((value) => {
      const cell = element("td");
      const counted = typeof value === "object" && "amount" in value;
      if (counted || typeof value === "number") cell.className = "number";
      cell.append(counted ? value.amount : typeof value === "string" ? playerText(value) : typeof value === "object" ? value : String(value ?? ""));
      return cell;
    }),
  );
  return line;
}

function emptyRow(columns: number, language: Language): HTMLTableRowElement {
  const line = element("tr");
  line.append(Object.assign(element("td", t(language, "fact.none")), { colSpan: columns }));
  return line;
}

/** A captioned table; an empty one says so. */
export function table(caption: string, head: MessageKey[], rows: Cell[][], language: Language): HTMLElement {
  const node = element("table");
  const headRow = element("tr");
  headRow.append(...head.map((key) => Object.assign(element("th", t(language, key)), { scope: "col" })));
  const lines = rows.map(tableRow);
  [...headRow.cells].forEach((cell, i) => (cell.className = lines.some((line) => line.cells[i]?.className) ? "number" : "")); // a heading stands over its numbers
  const top = element("thead");
  top.append(headRow);
  const body = element("tbody");
  body.append(...(lines.length ? lines : [emptyRow(head.length, language)]));
  node.append(element("caption", caption), top, body);
  const scroller = element("div");
  scroller.className = "scroll";
  scroller.append(node);
  return scroller;
}

/** States the roles that some browsers drop where a narrow width changes how a table is displayed. */
function keepRoles(node: HTMLTableElement): void {
  const role = (selector: string, name: string) => node.querySelectorAll(selector).forEach((part) => part.setAttribute("role", name));
  node.setAttribute("role", "table");
  role("thead, tbody", "rowgroup");
  role("tr", "row");
  role("th", "columnheader");
  role("tbody th", "rowheader");
  role("td", "cell");
}

/** A table whose names stand over their values where its columns do not fit. */
export function nameOver<T extends HTMLElement>(parent: T): T {
  const node = parent.querySelector("table")!;
  keepRoles(node);
  parent.classList.add("over");
  parent.style.setProperty("--values", String(node.tHead!.rows[0]!.cells.length - 1));
  return parent;
}

/** A table whose rows become short blocks where its columns do not fit; each value then shows its heading. */
export function stacked(scroller: HTMLElement): HTMLElement {
  scroller.classList.add("stack");
  const node = scroller.firstElementChild as HTMLTableElement;
  keepRoles(node);
  const [top, ...lines] = node.rows;
  const heads = [...top!.cells];
  for (const { cells } of lines) {
    if (cells.length === heads.length) [...cells].forEach((cell, i) => (cell.dataset.label = heads[i]!.textContent!));
  }
  return scroller;
}

// The original truncates every completion rate.
const complete = (progress: Schemas["CollectionCompletionProgress"], language: Language) => t(language, "record.complete", { percent: Math.floor(progress.completion_percentage) });

/** The written profile lines; the original leaves out the empty ones and links http(s) URLs through confirmation. */
export function profileLines(fields: Schemas["ProfileField"][], language: Language): HTMLElement[] {
  const written = fields.filter((f) => f.value !== "");
  let confirm: ReturnType<typeof linkConfirmation> | undefined;
  const list = element("dl");
  let hasLinks = false;
  list.append(
    ...written.flatMap((f) => {
      const value = element("dd");
      const { nodes, linked } = profileValue(f.value, (url) => confirm?.open(url));
      if (linked) hasLinks = true;
      value.append(...nodes);
      return [element("dt", translate(language, `bio_data.${f.key}`, f.label)), value];
    }),
  );
  if (hasLinks) confirm = linkConfirmation(language);
  return [written.length ? list : element("p", t(language, "fact.none")), ...(confirm ? [confirm.dialog] : [])];
}

export const profile: SceneView<Home<"home_profile">> = {
  first: [], // it is opened to be read; its long form waits behind its name
  details: ({ data }, language) => [heading(data.owner_name, "destination.home_profile", language), ...profileLines(data.fields, language)],
};

export const collection: SceneView<Home<"home_collection">> = {
  details({ data }, language) {
    const cost = (price?: number) => (price === undefined ? undefined : amount(t(language, "unit.gold", { price })));
    const gear = ({ entries }: Schemas["CollectionSection"]) => entries.map((e) => [e.item_name, e.power, e.weight, cost(e.price)]);
    const section = (title: MessageKey, { progress }: Schemas["CollectionSection"], head: MessageKey[], rows: Cell[][]) => table(`${t(language, title)} ${complete(progress, language)}`, head, rows, language);
    const columns: MessageKey[] = ["record.name", "record.power", "record.weight", "record.price"];
    return [
      heading(data.owner_name, "destination.home_collection", language),
      nameOver(section("record.weapons", data.weapons, columns, gear(data.weapons))),
      nameOver(section("record.armors", data.armors, columns, gear(data.armors))),
      section("record.items", data.items, ["record.name", "record.price"], data.items.entries.map((e) => [e.item_name, cost(e.price)])),
    ];
  },
};

/** The book's number is its species' (legacy: its icon's), sorted and paged client-side (_add_monster_book.cgi:81-139). */
export function monsterTable(
  { entries, progress }: Pick<Schemas["HomeMonsterBookSceneData"], "entries" | "progress">,
  language: Language,
  state: MonsterBookState = bookStateFor(entries),
): HTMLElement {
  const wrap = element("div");
  const size = element("select");
  size.append(...bookPageSizes.map((n) => new Option(`${n}`, `${n}`, false, n === state.size)));
  const sizeLabel = element("label");
  sizeLabel.append(element("span", t(language, "page.size")), size);

  const node = element("table");
  const thead = element("thead");
  const headRow = element("tr");
  const headings = monsterColumns.map(([label], i) => {
    const th = Object.assign(element("th"), { scope: "col" });
    const button = element("button", t(language, label));
    button.type = "button";
    button.addEventListener("click", () => {
      if (state.column === i) state.descending = !state.descending;
      else {
        state.column = i;
        state.descending = false;
      }
      state.page = 0;
      draw();
    });
    th.append(button);
    return th;
  });
  headRow.append(...headings);
  thead.append(headRow);

  const tbody = element("tbody");
  node.append(element("caption", complete(progress, language)), thead, tbody);
  const scroller = element("div");
  scroller.className = "scroll wide";
  scroller.append(node);
  markCut(scroller);

  const previous = element("button", t(language, "page.previous"));
  previous.type = "button";
  previous.addEventListener("click", () => {
    if (state.page > 0) {
      state.page--;
      draw();
    }
  });
  const next = element("button", t(language, "page.next"));
  next.type = "button";
  next.addEventListener("click", () => {
    if ((state.page + 1) * state.size < entries.length) {
      state.page++;
      draw();
    }
  });
  const pager = element("div");
  pager.className = "row";
  pager.append(previous, next);

  size.addEventListener("change", () => {
    const chosen = Number(size.value);
    if (bookPageSizes.includes(chosen)) state.size = chosen;
    state.page = 0;
    draw();
  });

  const draw = () => {
    const pages = Math.max(1, Math.ceil(entries.length / state.size));
    state.page = Math.min(state.page, pages - 1);
    const [, , compare] = monsterColumns[state.column]!;
    const direction = state.descending ? -1 : 1;
    const sorted = [...entries].sort((a, b) => compare(a, b, language) * direction || monsterNumber(a) - monsterNumber(b));
    const start = state.page * state.size;
    const slice = sorted.slice(start, start + state.size);

    headings.forEach((th, i) => {
      if (i === state.column) th.ariaSort = state.descending ? "descending" : "ascending";
      else th.removeAttribute("aria-sort");
    });

    if (slice.length) {
      tbody.replaceChildren(...slice.map((e) => tableRow(monsterColumns.map(([, value]) => value(e, language)))));
    } else {
      tbody.replaceChildren(emptyRow(monsterColumns.length, language));
    }
    previous.hidden = state.page === 0;
    next.hidden = start + state.size >= entries.length;
    pager.hidden = previous.hidden && next.hidden;
  };

  draw();
  wrap.append(sizeLabel, scroller, pager);
  return wrap;
}

let keptBook: { key: string; state: MonsterBookState; node: HTMLElement } | undefined;

export const monsterBook: SceneView<Home<"home_monster_book">> = {
  details(scene, language) {
    const { data } = scene;
    const key = `${scene.kind}/${data.owner_id}`;
    const state = keptBook?.key === key && keptBook.node.isConnected ? keptBook.state : defaultBookState();
    const node = monsterTable(data, language, state);
    keptBook = { key, state, node };
    return [heading(data.owner_name, "destination.home_monster_book", language), node];
  },
};

/** Only a mastered job shows its SP, as in the original. */
export const jobMaster: SceneView<Home<"home_job_master">> = {
  details({ data: { owner_name, mastery } }, language) {
    const rows = mastery.jobs.map((j) => [pictured(j, j.job_name), t(language, `job_status.${j.status}`, { sp: j.current_sp })]);
    return [
      heading(owner_name, "destination.home_job_master", language),
      table(t(language, "record.mastery", { percent: mastery.mastery_percentage }), ["field.job", "record.status"], rows, language),
    ];
  },
};

export const adventureRecord: SceneView<Home<"home_adventure_record">> = {
  details({ data }, language) {
    const times = (count: number) => amount(t(language, "record.times", { count }));
    const stage = (s: (typeof data.stages)[number]) => [s.stage_name, s.season && translate(language, `season.${s.season}`, s.season)].filter(Boolean).join(" ");
    const rows = data.stages.map((s) => [stage(s), times(s.clear_count)]);
    if (rows.length) rows.push([t(language, "record.total"), times(data.total_clears)]);
    return [heading(data.owner_name, "destination.home_adventure_record", language), table(t(language, "record.clears"), ["record.stage", "record.clears"], rows, language)];
  },
};

/** The letters of one box, each with whom it is from or to, its words and when it was sent. */
const mailbox = <L extends "home_inbox" | "home_outbox">(who: "sender_name" | "recipient_name"): SceneView<SceneAt<"facility", L>> => ({
  bound: ["home_letter_read", "home_letter_delete"],
  controls(scene, { language, choices }) {
    const { letters, total } = scene.data as Schemas["HomeMailboxSceneData"];
    const rows = letters.map((l): Entry => [[`${l[who]}${t(language, "mark.colon")}${l.content}`, deadline(l.created_at, language), who === "sender_name" && !l.is_read && t(language, "fact.unread")].filter(Boolean).join(" "), { letter_id: l.id }]);
    return [...(letters.length && total !== undefined ? facts(t(language, "fact.letters", { count: total })) : orNone(letters, language)), choices("home_letter_read", rows), choices("home_letter_delete", rows)];
  },
});
export const inbox = mailbox<"home_inbox">("sender_name");
export const outbox = mailbox<"home_outbox">("recipient_name");
export const notices: SceneView<SceneAt<"facility", "home_notices">> = { controls: ({ data }, { language }) => orNone(data.notices, language) };
