import { isSignedIn } from "./account";
import { api, call, type Failure } from "./api/client";
import type { components } from "./api/schema.gen";
import { byId, element } from "./dom";
import { t, translate, type Language, type MessageKey } from "./i18n";
import { coloredName, phraseWith, playerText, screenshot } from "./presence";
import { day, deadline, facts } from "./scenes/facilities";
import { table } from "./scenes/records";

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
const title = (...parts: (string | HTMLElement)[]) => {
  const node = element("h3");
  node.append(...parts);
  return node;
};
const list = (items: (string | HTMLElement)[][], language: Language) => {
  const node = element("ul");
  node.className = "entries";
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
        ...(active_entries ?? []).flatMap((e, i) => [title(...phraseWith(t(language, "fact.entry", { number: i + 1 }), e.title)), ...screenshot(e.capture, language)]),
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
          ...screenshot(e.capture, language),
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
            ...screenshot(e.capture, language),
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
      title(`${t(language, "page.place", { rank: i + 1 })} `, coloredName(g.name, g.color)),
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
      if (!record) return [title(stage), element("p", t(language, "record.empty"))];
      const rows = (record.members ?? []).map((m) => [
        who(m.character_name, "", record.party_color),
        [translate(language, `job.${m.job_id}`, m.job_name ?? ""), m.old_job_id && translate(language, `job.${m.old_job_id}`, m.old_job_name ?? "")].filter(Boolean).join(" / "),
        m.hp,
        m.mp,
        m.attack,
        m.defense,
        m.agility,
      ]);
      return [
        title(stage, playerText(record.party_name), ` Lv.${record.highest_round} (${day(record.cleared_at, language)})`),
        table(t(language, "fact.roster"), ["record.name", "field.job", "stat.hp", "stat.mp", "stat.attack", "stat.defense", "stat.agility"], rows, language),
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
      ["record.position", "record.points", "record.name", "record.message"],
      (entries ?? []).map((e) => [e.rank, e.score, who(e.character_name, e.guild_name, e.color), e.message]),
      language,
    ),
  ],
);

const weekly = reads(
  (_, offset) => api.GET("/rankings/weekly-job-change", { params: { query: { limit: pageSize, offset } } }),
  ({ entries }, language) => [
    table(
      t(language, "menu.weekly"),
      ["record.position", "record.count", "record.name"],
      (entries ?? []).map((e) => [e.rank, e.score, who(e.character_name, e.guild_name, e.color)]),
      language,
    ),
  ],
);

/** Every character as of the last publication (login.cgi write_player_list_html), 50 to a page as in the original. */
const players = reads(
  (_, offset) => api.GET("/rankings/player-list", { params: { query: { limit: 50, offset } } }),
  ({ entries, calculated_at, is_snapshot }, language) => {
    const job = (id: string, name: string, sp: number) => id && `${translate(language, `job.${id}`, name)}(${sp})`;
    const list = table(
      t(language, "menu.players"),
      [
        "record.name", "field.gender", "record.guild", "record.level", "record.jobChanges", "field.job", "record.oldJob",
        "stat.mhp", "stat.mmp", "stat.at", "stat.df", "stat.ag", "record.gold", "param.coins", "record.medals",
        "held.weapon", "held.armor", "held.item", "record.monsterKills", "record.playerKills",
        "record.seals", "record.releases", "record.casinoWins", "record.lastSaved",
      ],
      entries.map((e) => {
        const link = element("a");
        link.href = `#player/${e.character_id}`;
        link.append(coloredName(e.character_name, e.color));
        return [
          link, translate(language, `gender.${e.gender}`, e.gender), e.guild_name, e.level, e.job_changes,
          job(e.job_id, e.job_name, e.sp), job(e.old_job_id, e.old_job_name, e.old_sp),
          e.max_hp, e.max_mp, e.attack, e.defense, e.agility, e.gold, e.coins, e.small_medals,
          e.weapon_name, e.armor_name, e.item_name, e.monster_kills, e.player_kills,
          e.seal_count, e.release_count, e.casino_wins, e.last_saved_at && moment(e.last_saved_at, language),
        ];
      }),
      language,
    );
    list.classList.add("wide");
    return [...(is_snapshot ? [line(t(language, "page.updated"), " ", moment(calculated_at, language))] : []), list];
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
          translate(language, `job.${e.job_id}`, e.job_name),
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
      ["record.inducted", "record.name", "record.message"],
      (entries ?? []).map((e) => [day(e.inducted_at, language), who(e.character_name, e.guild_name, e.color), e.message]),
      language,
    ),
  ],
);

/** A character's milestones (player.cgi), opened from the online and player lists; the tab is the character. */
const trajectory = reads(
  (id) => api.GET("/characters/{id}/trajectory", { params: { path: { id } } }),
  ({ name, completion_rates: rates, memories }, language) => [
    title(...phraseWith(t(language, "record.of", { title: t(language, "page.trajectory") }), name)),
    ...(["weapon", "armor", "item", "alchemy"] as const).map((kind) => element("p", `${t(language, `rate.${kind}`)} ${t(language, "record.complete", { percent: rates[kind] })}`)),
    list(
      memories.map((m) => [
        who(m.name, m.guild_name, m.color),
        `${t(language, "mark.colon")}Lv${m.level} ${translate(language, `job.${m.job_id}`, m.job_name)}(${m.sp}) `,
        playerText(m.content),
        " ",
        moment(m.created_at, language),
      ]),
      language,
    ),
  ],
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
  player: { title: "page.trajectory", open: trajectory },
};

type Route = { name: string; page: Page; tab: string };
type State = { kind: "loading" } | Opened | Failure;

let route: Route | undefined;
let offset = 0;
let state: State = { kind: "loading" };
let generation = 0; // a newer read or another page discards the ones before it
let drawn: { state: State; language: Language } | undefined;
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
    route = parse();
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
  byId("game").hidden = route !== undefined;
  byId("page").hidden = route === undefined;
  byId("menu-top").textContent = t(language, isSignedIn() ? "menu.play" : "menu.top");
  for (const link of document.querySelectorAll("#menu a")) {
    if (link.getAttribute("href") === `#${route?.name ?? ""}`) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  }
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
  byId("page-content").replaceChildren(...(shown?.draw(language) ?? []));
  byId("page-retry").hidden = !failure;
  byId("page-next").hidden = shown?.next === undefined;
  byId("page-previous").hidden = shown?.previous === undefined;
}
