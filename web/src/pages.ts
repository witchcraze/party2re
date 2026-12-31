import { isPlaying, isSignedIn } from "./account";
import { api, call, type Failure } from "./api/client";
import type { components, operations } from "./api/schema.gen";
import { byId, element, markCut } from "./dom";
import { t, translate, type Language, type MessageKey } from "./i18n";
import { pictured } from "./images";
import { openMenu } from "./play";
import { coloredName, phraseWith, playerText, screenshot } from "./presence";
import { day, deadline, facts } from "./scenes/facilities";
import { amount, externalLink, monsterTable, parseHttpUrl, profileLines, recordOf, stacked, table } from "./scenes/records";

// The original's public side-menu pages (_side_menu.cgi), addressed by the URL fragment so that
// following a link keeps the in-memory session and the browser's Back button works.

type Schemas = components["schemas"];
type Reply<T> = { data?: T; error?: unknown; response: Response };
/** What one read shows; a paged route also says where its page lies. */
type Opened = { ok: true; draw: (language: Language) => HTMLElement[]; next?: number; previous?: number };
type Open = (tab: string, offset: number) => Promise<Opened | Failure>;
type Page = { title: MessageKey; tabs?: Record<string, MessageKey>; open: Open };

const pageSize = 20;

function reads<T>(read: (tab: string, offset: number) => Promise<Reply<T>>, draw: (data: T, language: Language, tab: string) => HTMLElement[]): Open {
  return async (tab, offset) => {
    const result = await call(() => read(tab, offset));
    if (!result.ok) return result;
    const { limit = 0, total = 0 } = result.data as { limit?: number; total?: number };
    return {
      ok: true,
      draw: (language) => draw(result.data, language, tab),
      next: limit > 0 && offset + limit < total ? offset + limit : undefined,
      previous: offset > 0 ? Math.max(0, offset - limit) : undefined,
    };
  };
}

const line = (...parts: (string | HTMLElement)[]) => {
  const node = element("p");
  node.append(...parts);
  return node;
};
/** A link with a line of its own, which is pressed like a button. */
const lone = (link: HTMLElement) => Object.assign(line(link), { className: "links" });
const title = (...parts: (string | HTMLElement)[]) => {
  const node = element("h3");
  node.append(...parts);
  return node;
};
const list = (items: (string | HTMLElement)[][], language: Language) => {
  const node = element("ul");
  node.className = "lines";
  node.append(
    ...items.map((parts) => {
      const item = element("li");
      item.append(...parts);
      return item;
    }),
  );
  return items.length ? node : element("p", t(language, "fact.none"));
};
const moment = (at: string, language: Language) => Object.assign(element("time", new Date(at).toLocaleString(language)), { dateTime: at });

/** A name with the words that belong to it on a line below, so that a list stays as narrow as a phone. */
function under(name: HTMLElement, words = ""): HTMLElement {
  const node = element("div");
  const line = Object.assign(element("small"), { className: "words" });
  line.append(playerText(words));
  node.append(name, ...(words ? [line] : []));
  return node;
}

/** A character as the original prints it, with the guild after the name. */
function who(name: string, guild = "", shade = ""): HTMLElement {
  const node = element("span");
  node.append(coloredName(name, shade), ...(guild ? ["＠", coloredName(guild, shade)] : []));
  return node;
}

const news = reads(
  (_, offset) => api.GET("/news", { params: { query: { limit: pageSize, offset } } }),
  ({ items }, language) => [
    list(items.map((n) => [playerText(n.title), " ", moment(n.published_at, language), ...(n.content === n.title ? [] : [line(playerText(n.content))])]), language),
  ],
);

const contest: Record<string, Open> = {
  now: reads(
    () => api.GET("/contest/venue"),
    ({ active_round: round, is_postponed, active_entries }, language) => {
      if (!round) return [element("p", t(language, "fact.none"))];
      return [
        ...facts(t(language, "fact.contest", { round: round.round, at: deadline(round.end_time, language) }), is_postponed && t(language, "fact.postponed")),
        ...(active_entries ?? []).flatMap((e, i) => [title(...phraseWith(t(language, "fact.entry", { number: i + 1 }), e.title)), screenshot(e.capture, language)]),
      ];
    },
  ),
  past: reads(
    () => api.GET("/contest/past"),
    ({ round, entries }, language) => {
      if (!round) return [element("p", t(language, "fact.none"))];
      return [
        element("p", t(language, "page.contest.result", { round: round.round })),
        ...(entries ?? []).flatMap((e) => [
          title(...phraseWith(t(language, "page.contest.placed", { rank: e.ranking, votes: e.votes }), e.title), who(e.character_name, e.guild_name)),
          screenshot(e.capture, language),
          ...(e.comments ?? []).map((comment) => line(playerText(comment))),
        ]),
      ];
    },
  ),
  legends: reads(
    (_, offset) => api.GET("/contest/legends", { params: { query: { limit: pageSize, offset } } }),
    ({ items }, language) =>
      items.length
        ? items.flatMap((e) => [
            title(...phraseWith(t(language, "page.contest.won", { round: e.round, votes: e.votes }), e.title), who(e.character_name, e.guild_name), ` (${day(e.settled_at, language)})`),
            screenshot(e.capture, language),
          ])
        : [element("p", t(language, "fact.none"))],
  ),
};

const guilds = reads(
  () => api.GET("/guilds"),
  ({ generated_at, guilds }, language) => [
    ...(generated_at ? [line(t(language, "page.updated"), " ", moment(generated_at, language))] : []),
    ...(guilds.length ? [] : [element("p", t(language, "fact.none"))]),
    ...guilds.flatMap((g, i) => [
      title(`${t(language, "page.place", { rank: i + 1 })} `, pictured({ icon: g.mark }, coloredName(g.name, g.color))),
      line(t(language, "page.guild", { count: g.members.length, points: g.points }), " ", playerText(g.message)),
      line(...g.members.flatMap((m, j) => [j ? t(language, "mark.comma") : "", who(m.name, m.title, g.color)])),
    ]),
  ],
);

/** Every stage with its record holders; the stage names come from their own route. */
const challenge = reads(
  async (): Promise<Reply<{ tiers: Schemas["ChallengeTier"][]; records: Schemas["ChallengeHallOfFameEntry"][] }>> => {
    const [tiers, records] = await Promise.all([api.GET("/challenges/tiers"), api.GET("/challenges/hall-of-fame")]);
    if (!tiers.response.ok) return { error: tiers.error, response: tiers.response };
    return { error: records.error, response: records.response, data: { tiers: tiers.data ?? [], records: records.data ?? [] } };
  },
  ({ tiers, records }, language) =>
    tiers.flatMap((tier) => {
      const record = records.find((r) => r.tier_id === tier.id);
      const stage = `【${tier.name}】`;
      if (!record) return [title(stage), element("p", t(language, "fact.none"))];
      const rows = (record.members ?? []).map((m) => [
        pictured(m, under(who(m.character_name, "", record.party_color), [m.job_name, m.old_job_name].filter(Boolean).join(" / "))),
        m.hp,
        m.mp,
        m.attack,
        m.defense,
        m.agility,
      ]);
      return [
        title(stage, playerText(record.party_name), ` Lv.${record.highest_round} (${day(record.cleared_at, language)})`),
        stacked(table(t(language, "fact.roster"), ["record.name", "stat.hp", "stat.mp", "stat.attack", "stat.defense", "stat.agility"], rows, language)),
      ];
    }),
);

const boards = {
  kill_p: "board.kill_p",
  kill_m: "board.kill_m",
  mao_c: "board.mao_c",
  hero_c: "board.hero_c",
  cas_c: "board.cas_c",
  help_c: "board.help_c",
  alc_c: "board.alc_c",
} satisfies Record<string, MessageKey>;

const rankings = reads(
  // The route answers job popularity too, so its published type is a union; these boards all list characters.
  (type, offset) => api.GET("/rankings/{type}", { params: { path: { type }, query: { limit: pageSize, offset } } }) as Promise<Reply<Schemas["RankingPageRankingCharacterRankingEntry"]>>,
  ({ entries }, language, tab) => [
    table(
      t(language, boards[tab as keyof typeof boards]),
      ["record.position", "record.name", "record.points"],
      (entries ?? []).map((e) => [e.rank, pictured(e, under(who(e.character_name, e.guild_name, e.color), e.message)), e.score]),
      language,
    ),
  ],
);

const weekly = reads(
  (_, offset) => api.GET("/rankings/weekly-job-change", { params: { query: { limit: pageSize, offset } } }),
  ({ entries }, language) => [
    table(
      t(language, "menu.weekly"),
      ["record.position", "record.name", "record.count"],
      (entries ?? []).map((e) => [e.rank, pictured(e, who(e.character_name, e.guild_name, e.color)), e.score]),
      language,
    ),
  ],
);

type PlayerColumn = NonNullable<NonNullable<operations["getPlayerList"]["parameters"]["query"]>["sort"]>;
const playerColumns: [PlayerColumn, MessageKey][] = [
  ["character_name", "record.name"], ["gender", "field.gender"], ["guild_name", "record.guild"], ["level", "record.level"],
  ["job_changes", "record.jobChanges"], ["job_name", "field.job"], ["old_job_name", "record.oldJob"],
  ["max_hp", "stat.mhp"], ["max_mp", "stat.mmp"], ["attack", "stat.at"], ["defense", "stat.df"], ["agility", "stat.ag"],
  ["gold", "record.gold"], ["coins", "param.coins"], ["small_medals", "record.medals"],
  ["weapon_name", "held.weapon"], ["armor_name", "held.armor"], ["item_name", "held.item"],
  ["monster_kills", "record.monsterKills"], ["player_kills", "record.playerKills"],
  ["seal_count", "record.seals"], ["release_count", "record.releases"], ["casino_wins", "record.casinoWins"], ["last_saved_at", "record.lastSaved"],
];
const playerPageSizes = [30, 50, 100];

/** The player list's tab is "column.order.rows"; the original opens by job changes, 50 to a page. */
function playerView(tab: string) {
  const [sort = "", order = "", rows = ""] = tab.split(".");
  return { sort: sort as PlayerColumn | "", order: order === "desc" ? ("desc" as const) : ("asc" as const), rows: playerPageSizes.includes(Number(rows)) ? Number(rows) : 50 };
}

/** Every character as of the last publication (login.cgi write_player_list_html). */
const players = reads(
  (tab, offset) => {
    const { sort, order, rows } = playerView(tab);
    return api.GET("/rankings/player-list", { params: { query: { limit: rows, offset, ...(sort && { sort, order }) } } });
  },
  ({ entries, calculated_at, is_snapshot }, language, tab) => {
    const view = playerView(tab);
    const sorted = view.sort || "job_changes";
    const descending = view.sort ? view.order === "desc" : true;
    const job = (name: string, sp: number) => name && `${name}(${sp})`;
    const list = table(
      t(language, "menu.players"),
      playerColumns.map(([, label]) => label),
      entries.map((e) => {
        const link = element("a");
        link.href = `#player/${e.character_id}`;
        link.append(coloredName(e.character_name, e.color));
        return [
          pictured(e, link), translate(language, `gender.${e.gender}`, e.gender), e.guild_name, e.level, e.job_changes,
          job(e.job_name, e.sp), job(e.old_job_name, e.old_sp),
          e.max_hp, e.max_mp, e.attack, e.defense, e.agility, e.gold, e.coins, e.small_medals,
          e.weapon_name, e.armor_name, e.item_name, e.monster_kills, e.player_kills,
          e.seal_count, e.release_count, e.casino_wins, e.last_saved_at && moment(e.last_saved_at, language),
        ];
      }),
      language,
    );
    list.classList.add("wide", "named");
    markCut(list);
    list.querySelectorAll("th").forEach((heading, i) => {
      const [column] = playerColumns[i]!;
      const link = element("a", heading.textContent);
      link.id = `sort-${column}`;
      link.href = `#players/${column}.${column === sorted && !descending ? "desc" : "asc"}.${view.rows}`;
      if (column === sorted) heading.ariaSort = descending ? "descending" : "ascending";
      heading.replaceChildren(link);
    });
    const rows = element("select");
    rows.id = "player-rows";
    rows.append(...playerPageSizes.map((size) => new Option(`${size}`, `${size}`, false, size === view.rows)));
    rows.addEventListener("change", () => (location.hash = `players/${view.sort}.${view.order}.${rows.value}`));
    const label = element("label");
    label.append(element("span", t(language, "page.size")), rows);
    return [...(is_snapshot ? [line(t(language, "page.updated"), " ", moment(calculated_at, language))] : []), label, list];
  },
);

const jobs = reads(
  () => api.GET("/rankings/job-popularity"),
  ({ entries }, language) => {
    const percent = (part: number, whole: number) => (whole ? Math.round((part / whole) * 100) : 0);
    return [
      table(
        t(language, "menu.jobs"),
        ["record.position", "field.job", "record.points", "record.ratio"],
        (entries ?? []).map((e) => [
          e.rank,
          pictured(e.icons.map((icon) => ({ icon })), e.job_name),
          e.total_count,
          t(language, "page.ratio", { male: percent(e.male_count, e.total_count), female: percent(e.female_count, e.total_count) }),
        ]),
        language,
      ),
    ];
  },
);

const halls = {
  comp_job: "hall.comp_job",
  comp_mon: "hall.comp_mon",
  comp_wea: "hall.comp_wea",
  comp_arm: "hall.comp_arm",
  comp_ite: "hall.comp_ite",
  comp_alc: "hall.comp_alc",
} satisfies Record<string, MessageKey>;

const legends = reads(
  (category) => api.GET("/legends/{category}", { params: { path: { category } } }),
  ({ entries }, language, tab) => [
    table(
      t(language, halls[tab as keyof typeof halls]),
      ["record.inducted", "record.name"],
      (entries ?? []).map((e) => [amount(day(e.inducted_at, language)), pictured(e, under(who(e.character_name, e.guild_name, e.color), e.message))]),
      language,
    ),
  ],
);

/** A link to another page of the same character, whose ID is the tab. */
function recordLink(page: string, id: string, name: string, label: MessageKey, language: Language): HTMLElement {
  const link = element("a");
  link.href = `#${page}/${id}`;
  link.append(...recordOf(name, label, language));
  return lone(link);
}

/** The address that names a character as the referrer of whoever registers from it. */
function referral(id: string, language: Language): HTMLElement {
  const address = element("input");
  address.readOnly = true;
  address.value = new URL(`/?${new URLSearchParams({ referrer: id })}`, location.origin).href;
  const label = element("label");
  label.append(element("span", t(language, "page.referral")), address);
  return label;
}

/** A character's milestones (player.cgi), opened from the online and player lists; the tab is the character. */
const trajectory = reads(
  (id) => api.GET("/characters/{id}/trajectory", { params: { path: { id } } }),
  ({ name, completion_rates: rates, memories }, language, id) => [
    title(...recordOf(name, "page.trajectory", language)),
    recordLink("profile", id, name, "destination.home_profile", language),
    recordLink("monster-book", id, name, "destination.home_monster_book", language),
    ...(["weapon", "armor", "item", "alchemy"] as const).map((kind) => element("p", `${t(language, `rate.${kind}`)} ${t(language, "record.complete", { percent: rates[kind] })}`)),
    list(
      memories.map((m) => [
        who(m.name, m.guild_name, m.color),
        `${t(language, "mark.colon")}Lv${m.level} ${m.job_name}(${m.sp}) `,
        playerText(m.content),
        " ",
        moment(m.created_at, language),
      ]),
      language,
    ),
    // A card is another document, so it opens beside the page and the in-memory session.
    ...(["characters", "homes"] as const).map((card) => lone(externalLink(t(language, `page.card.${card}`), new URL(`/share/${card}/${encodeURIComponent(id)}`, location.origin)))),
    referral(id, language),
  ],
);

const profile = reads(
  (id) => api.GET("/characters/{id}/profile", { params: { path: { id } } }),
  ({ character: { name }, profile: { fields } }, language, id) => [
    title(...recordOf(name, "destination.home_profile", language)),
    recordLink("player", id, name, "page.trajectory", language),
    ...profileLines(fields, language),
  ],
);

const monsterBook = reads(
  (id) => api.GET("/characters/{id}/monster-book", { params: { path: { id } } }),
  (book, language, id) => [
    title(...recordOf(book.name, "destination.home_monster_book", language)),
    recordLink("player", id, book.name, "page.trajectory", language),
    monsterTable(book, language),
  ],
);

const methods = { draw: "credit.method.draw", ai: "credit.method.ai", adapt: "credit.method.adapt" } satisfies Record<string, MessageKey>;

/** What stays closed until asked for, drawn then. */
function closed(label: string, draw: () => HTMLElement[]): HTMLElement {
  const node = element("details");
  node.append(element("summary", label));
  node.addEventListener("toggle", () => node.append(...draw()), { once: true });
  return node;
}

/** One image beside its ID, which its address ends with. */
function shown(id: string): HTMLElement {
  const picture = Object.assign(element("img"), { loading: "lazy", alt: "", src: `/assets/images/${id}` });
  const node = element("li");
  node.append(picture, " ", id);
  return node;
}

function credit(unit: Schemas["AssetCredit"], language: Language): HTMLElement {
  const node = element("dl");
  const row = (label: MessageKey, ...parts: (string | HTMLElement)[]) => {
    const words = element("dd");
    words.append(...parts);
    if (parts.length) node.append(element("dt", t(language, label)), words);
  };
  const lines = (texts: string[]) => texts.map((text) => line(playerText(text)));
  row("credit.method", playerText([unit.methods.map((method) => t(language, methods[method])).join(" + "), [...unit.models, ...unit.tools].join(", ")].join(" / ")));
  row("credit.creator", playerText(`${unit.creator} (${unit.date})`));
  const terms = unit.license_text;
  row("credit.license", playerText(unit.license), ...(terms ? [closed(t(language, "credit.terms"), () => lines([terms]))] : []));
  row("credit.credits", ...lines(unit.credits));
  row("credit.sources", ...lines(unit.sources.map(({ ref, terms }) => `${ref} (${terms})`)));
  const record = parseHttpUrl(unit.record);
  row("credit.record", record ? externalLink(playerText(unit.record), record) : playerText(unit.record));
  const images = () => {
    const list = element("ul");
    list.className = "plain gallery";
    list.append(...unit.images.map(shown));
    return [list];
  };
  const section = element("section");
  section.className = "credit";
  section.append(node, closed(t(language, "credit.images", { count: unit.images.length }), images));
  return section;
}

/** Where every image in use comes from. */
const images = reads(
  () => api.GET("/api/v1/asset-packs"),
  ({ packs }, language) => packs.filter(({ units }) => units.length).flatMap(({ name, version, units }) => [title(playerText(`${name} ${version}`)), ...units.map((unit) => credit(unit, language))]),
);

const pages: Record<string, Page> = {
  news: { title: "menu.news", open: news },
  contest: {
    title: "menu.contest",
    tabs: { now: "page.contest.now", past: "page.contest.past", legends: "page.contest.legends" },
    open: (tab, offset) => contest[tab]!(tab, offset),
  },
  players: { title: "menu.players", open: players },
  guilds: { title: "menu.guilds", open: guilds },
  challenge: { title: "menu.challenge", open: challenge },
  rankings: { title: "menu.rankings", tabs: boards, open: rankings },
  legends: { title: "menu.legends", tabs: halls, open: legends },
  jobs: { title: "menu.jobs", open: jobs },
  weekly: { title: "menu.weekly", open: weekly },
  images: { title: "menu.images", open: images },
  player: { title: "page.trajectory", open: trajectory },
  profile: { title: "destination.home_profile", open: profile },
  "monster-book": { title: "destination.home_monster_book", open: monsterBook },
};

type Route = { name: string; page: Page; tab: string };
type State = { kind: "loading" } | Opened | Failure;

let route: Route | undefined;
let offset = 0;
let state: State = { kind: "loading" };
let generation = 0; // a newer read or another page discards the ones before it
let drawn: { state: State; language: Language } | undefined;
let focused = ""; // the control whose use is redrawing the content it sits in
let render = (): void => {};

/** The page the fragment names; anything unknown is the top page. */
function parse(): Route | undefined {
  const [name = "", tab = ""] = location.hash.slice(1).split("/");
  if (!Object.hasOwn(pages, name)) return undefined;
  const page = pages[name]!;
  return { name, page, tab: page.tabs && !Object.hasOwn(page.tabs, tab) ? Object.keys(page.tabs)[0]! : tab };
}

async function open(at: number): Promise<void> {
  const current = ++generation;
  const { page, tab } = route!;
  offset = at;
  state = { kind: "loading" };
  render();
  const result = await page.open(tab, at);
  if (current !== generation) return;
  state = result;
  render();
}

/** The fragment selects the page; leaving the pages signed out rereads the top page, as returning to it did. */
export function initPages(onRender: () => void, refreshTop: () => Promise<void>): void {
  render = onRender;
  const navigate = () => {
    generation++;
    const left = route?.name;
    route = parse();
    if (route?.name !== left) scrollTo(0, 0);
    if (route) void open(0);
    else render();
  };
  addEventListener("hashchange", () => {
    navigate();
    if (!route && !isSignedIn()) void refreshTop();
  });
  byId("page-retry").addEventListener("click", () => void open(offset));
  for (const [id, way] of [["page-next", "next"], ["page-previous", "previous"]] as const) {
    byId(id).addEventListener("click", () => {
      if ("draw" in state) void open(state[way] ?? 0);
    });
  }
  navigate();
}

export function renderPages(language: Language): void {
  const inPlay = !route && isPlaying();
  document.body.classList.toggle("in-play", inPlay);
  // The language and the public pages are in the play screen's menu while it fills the window; the pages around play introduce them below what they are about.
  const tools = inPlay ? "play-tools" : "site-tools";
  for (const [id, parent] of [["language", tools], ["menu", !route && !inPlay ? "directory" : tools]] as const) {
    const node = byId(id);
    if (node.parentElement === byId(parent)) continue;
    const active = document.activeElement as HTMLElement | null;
    byId(parent).append(node);
    if (node.contains(active)) active!.focus();
    openMenu(false);
  }
  byId("game").hidden = route !== undefined;
  byId("page").hidden = route === undefined;
  byId("menu-top").textContent = t(language, isPlaying() ? "menu.play" : isSignedIn() ? "menu.registered" : "menu.top");
  for (const link of document.querySelectorAll("#menu a")) {
    if (link.getAttribute("href") === `#${route?.name ?? ""}`) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  }
  document.title = [route && t(language, route.page.title), t(language, "title")].filter(Boolean).join(" - ");
  if (!route) {
    drawn = undefined;
    return byId("page-content").replaceChildren();
  }
  // Other views render often; redrawing only what changed keeps the focus on a tab.
  if (drawn?.state === state && drawn.language === language) return;
  drawn = { state, language };
  const { name, page, tab } = route;
  byId("page-heading").textContent = t(language, page.title);
  byId("page-tabs").replaceChildren(
    ...Object.entries(page.tabs ?? {}).map(([key, label]) => {
      const link = element("a", t(language, label));
      link.href = `#${name}/${key}`;
      if (key === tab) link.setAttribute("aria-current", "page");
      return link;
    }),
  );
  const failure = "key" in state ? state : undefined;
  const status = byId("page-status");
  status.classList.toggle("error", failure !== undefined);
  status.textContent =
    failure ? `${t(language, "page.failed")} ${translate(language, failure.key, t(language, "error.unknown"))}`
    : "kind" in state ? t(language, "online.loading")
    : "";
  const shown = "draw" in state ? state : undefined;
  const content = byId("page-content");
  if (content.contains(document.activeElement)) focused = document.activeElement!.id;
  content.replaceChildren(...(shown?.draw(language) ?? []));
  if (shown) {
    if (focused && document.activeElement === document.body) document.getElementById(focused)?.focus();
    focused = "";
  }
  byId("page-retry").hidden = !failure;
  byId("page-next").hidden = shown?.next === undefined;
  byId("page-previous").hidden = shown?.previous === undefined;
}
