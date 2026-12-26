import type { SceneAt } from "../api/client";
import type { components } from "../api/schema.gen";
import { element } from "../dom";
import { t, translate, type Language, type MessageKey } from "../i18n";
import { phraseWith, playerText } from "../presence";
import type { SceneView } from "./index";

type Schemas = components["schemas"];
type Home<L extends string> = SceneAt<"facility" | "subject", L>;
type Cell = string | number | HTMLElement | undefined;

const profileUrl = /https?:\/\/[A-Za-z0-9_.~/?&=@;#:%+-]+/gi;
const trailingPunctuation = /[.,;:!?]+$/;

function parseHttpUrl(raw: string): URL | undefined {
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
  actions.className = "dialog-actions";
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

/** A captioned table; numbers align right and an empty one says so. */
export function table(caption: string, head: MessageKey[], rows: Cell[][], language: Language, none: MessageKey = "record.empty"): HTMLElement {
  const node = element("table");
  const row = (cells: HTMLElement[]) => {
    const line = element("tr");
    line.append(...cells);
    return line;
  };
  const titles = head.map((key) => Object.assign(element("th", t(language, key)), { scope: "col" }));
  const empty = Object.assign(element("td", t(language, none)), { colSpan: head.length });
  const lines = rows.map((cells) =>
    row(
      cells.map((value) => {
        const cell = element("td");
        if (typeof value === "number") cell.className = "number";
        cell.append(typeof value === "string" ? playerText(value) : typeof value === "object" ? value : String(value ?? ""));
        return cell;
      }),
    ),
  );
  node.append(element("caption", caption), row(titles), ...(lines.length ? lines : [row([empty])]));
  const scroller = element("div");
  scroller.className = "scroll";
  scroller.append(node);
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
  return [written.length ? list : element("p", t(language, "record.empty")), ...(confirm ? [confirm.dialog] : [])];
}

export const profile: SceneView<Home<"home_profile">> = {
  details: ({ data }, language) => [heading(data.owner_name, "destination.home_profile", language), ...profileLines(data.fields, language)],
};

export const collection: SceneView<Home<"home_collection">> = {
  details({ data }, language) {
    const price = (amount?: number) => (amount === undefined ? undefined : t(language, "unit.gold", { price: amount }));
    const gear = ({ entries }: Schemas["CollectionSection"]) => entries.map((e) => [e.item_name, e.power, e.weight, price(e.price)]);
    const section = (title: MessageKey, { progress }: Schemas["CollectionSection"], head: MessageKey[], rows: Cell[][]) => table(`${t(language, title)} ${complete(progress, language)}`, head, rows, language);
    const columns: MessageKey[] = ["record.name", "record.power", "record.weight", "record.price"];
    return [
      heading(data.owner_name, "destination.home_collection", language),
      section("record.weapons", data.weapons, columns, gear(data.weapons)),
      section("record.armors", data.armors, columns, gear(data.armors)),
      section("record.items", data.items, ["record.name", "record.price"], data.items.entries.map((e) => [e.item_name, price(e.price)])),
    ];
  },
};

/** The book's number is its species' (legacy: its icon's), and the page lists by it (_add_monster_book.cgi). */
export function monsterTable({ entries, progress }: Pick<Schemas["HomeMonsterBookSceneData"], "entries" | "progress">, language: Language): HTMLElement {
  const number = (e: Schemas["CollectionMonsterBookEntry"]) => Number(/^monster-(\d+)/.exec(e.monster_id)?.[1] ?? 0);
  const rows = [...entries]
    .sort((a, b) => number(a) - number(b))
    .map((e) => [number(e) || undefined, e.monster_name, e.habitat, e.strong, e.hp, e.mp, e.attack, e.defense, e.agility, e.exp_reward, e.gold_reward, new Date(e.first_defeated_at).toLocaleDateString(language)]);
  const head: MessageKey[] = ["record.number", "record.name", "record.habitat", "record.power", "stat.hp", "stat.mp", "stat.attack", "stat.defense", "stat.agility", "record.exp", "record.gold", "record.date"];
  return table(complete(progress, language), head, rows, language);
}

export const monsterBook: SceneView<Home<"home_monster_book">> = {
  details: ({ data }, language) => [heading(data.owner_name, "destination.home_monster_book", language), monsterTable(data, language)],
};

/** Only a mastered job shows its SP, as in the original. */
export const jobMaster: SceneView<Home<"home_job_master">> = {
  details({ data: { owner_name, mastery } }, language) {
    const rows = mastery.jobs.map((j) => [j.job_name, t(language, `job_status.${j.status}`, { sp: j.current_sp })]);
    return [
      heading(owner_name, "destination.home_job_master", language),
      table(t(language, "record.mastery", { percent: mastery.mastery_percentage }), ["field.job", "record.status"], rows, language),
    ];
  },
};

export const adventureRecord: SceneView<Home<"home_adventure_record">> = {
  details({ data }, language) {
    const times = (count: number) => t(language, "record.times", { count });
    const stage = (s: (typeof data.stages)[number]) => [s.stage_name, s.season && translate(language, `season.${s.season}`, s.season)].filter(Boolean).join(" ");
    const rows = data.stages.map((s) => [stage(s), times(s.clear_count)]);
    if (rows.length) rows.push([t(language, "record.total"), times(data.total_clears)]);
    return [heading(data.owner_name, "destination.home_adventure_record", language), table(t(language, "record.clears"), ["record.stage", "record.clears"], rows, language)];
  },
};
