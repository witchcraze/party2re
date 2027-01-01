import type { SceneAt } from "../api/client";
import type { components } from "../api/schema.gen";
import { element } from "../dom";
import { t, translate, type Language, type MessageKey } from "../i18n";
import type { SceneView } from "./index";
import { amount, stacked, table } from "./records";

type Schemas = components["schemas"];
type Facility<L extends string> = SceneAt<"facility", L>;

/** The facts the original's header prints, above the commands. */
export const facts = (...lines: (string | false | undefined)[]) => [element("p", lines.filter(Boolean).join(" / "))];
/** Says that a place's list is empty, where its commands would otherwise just be missing. */
export const orNone = (rows: unknown[], language: Language) => (rows.length ? [] : facts(t(language, "fact.none")));
export const day = (at: string, language: Language) => new Date(at).toLocaleDateString(language);
export const deadline = (at: string, language: Language) => new Date(at).toLocaleString(language, { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" });
type Stats = { attack: number; defense: number; agility: number };
const stats = (s: Stats, language: Language) => (["attack", "defense", "agility"] as const).map((k) => `${t(language, `stat.${k}`)} ${s[k]}`).join(" ");
const storedStats = (s: Stats, language: Language) => t(language, "fact.stored", { stats: stats(s, language) });

/** Both forms also list fixed amounts, led by all the gold there is to move (bank.cgi azukeru, hikidasu). Only amounts there are to move are listed. */
export const bank: SceneView<Facility<"bank">> = {
  controls({ data }, { language, choices }) {
    const amounts = (all: number) => [...new Set([all, 1000, 5000, 10000, 50000, 100000, 500000])].filter((amount) => amount > 0 && amount <= all).map((amount): [string, { amount: number }] => [t(language, "unit.gold", { price: amount }), { amount }]);
    return [...facts(t(language, "fact.deposit", { gold: data.deposit })), choices("bank_deposit", amounts(data.money)), choices("bank_withdraw", amounts(data.deposit))];
  },
};

export const blacksmith: SceneView<Facility<"blacksmith">> = {
  controls({ data }, { language }) {
    const seal = data.seals.find((s) => s.id === data.weapon_seal_id);
    return facts(t(language, "unit.crystal", { price: data.crystal }), seal && t(language, "fact.seal", { name: seal.name }));
  },
  rowDetail: (row) => (row as Partial<Schemas["BlacksmithSeal"]>).description,
};

export const altar: SceneView<Facility<"altar">> = {
  controls({ data }, { language }) {
    const orbs = [...data.orbs].map((rune) => translate(language, `orb.${rune}`, rune)).join(" ");
    return facts(t(language, "fact.orbs", { orbs: orbs || t(language, "held.none") }));
  },
};

export const wishingWell: SceneView<Facility<"wishingwell">> = {
  controls: ({ data }, { language }) => facts(t(language, "fact.sp", { sp: data.sp }), storedStats(data, language)),
};

export const god: SceneView<Facility<"god" | "u_god">> = {
  rowDetail: (row) => `(${(row as Schemas["GodWish"]).description})`,
};

export const lottery: SceneView<Facility<"lottery">> = {
  controls: ({ data }, { language }) => facts(t(language, "fact.coupons", { count: data.tickets, cost: data.cost })),
  details: ({ data }, language) => [table(t(language, data.special ? "fact.specialPrizes" : "fact.prizes"), ["record.rank", "record.ball", "record.prize"], data.prizes.map((p) => [p.rank, p.color_name, p.name]), language)],
};

export const takarakuji: SceneView<Facility<"takarakuji">> = {
  controls: ({ data }, { language }) => facts(t(language, "fact.ticketPrice", { gold: data.ticket_price })),
  details({ data }, language) {
    const rows = (data.prizes ?? []).map((p) => [t(language, "fact.rank", { rank: p.rank }), p.item_name, amount(t(language, "fact.winners", { count: p.winners_count }))]);
    return [table(t(language, "fact.draw", { date: data.draw_date_label }), ["record.rank", "record.prize", "record.winners"], rows, language)];
  },
};

export const tavern: SceneView<Facility<"tavern">> = {
  controls({ data }, { language }) {
    const lines = [data.is_full && t(language, "fact.full"), data.delivery && t(language, "fact.delivery", { name: data.delivery.item_name })].filter((line) => typeof line === "string");
    return lines.length ? facts(...lines) : [];
  },
};

export const plantation: SceneView<Facility<"plantation">> = {
  controls: ({ data }, { language }) => facts(translate(language, `plot.${data.status}`, data.status)),
};

export const farm: SceneView<Facility<"farm">> = {
  controls: ({ data }, { language }) => facts(t(language, "fact.monsters", { count: data.box_count, capacity: data.box_capacity })),
};

export const medal: SceneView<Facility<"medal">> = {
  controls: ({ data }, { language }) => facts(t(language, "unit.medal", { price: data.small_medals })),
};

export const helper: SceneView<Facility<"helper">> = {
  controls: ({ data }, { language }) => orNone(data.quests, language),
  rowDetail(row, _price, language) {
    const q = row as Schemas["HelperQuest"];
    return [q.is_guild && t(language, "fact.guildOnly"), t(language, "fact.quest", { target: q.target_name, count: q.required_count, reward: q.reward_name, limit: deadline(q.expires_at, language) })].filter(Boolean).join(" ");
  },
};

/** The board is readable only by those who may vote; the original refuses the others. */
export const exile: SceneView<Facility<"exile">> = {
  details({ data: { board } }, language) {
    if (!board.eligible) return [];
    const votes = (p: Schemas["ExilePetition"], approve: boolean) => {
      const names = p.votes.filter((v) => v.approve === approve).map((v) => v.voter_name);
      return [t(language, "fact.votes", { count: names.length }), ...names].join(" ");
    };
    const rows = board.petitions.map((p) => [p.applicant_name, p.target_name, p.reason, votes(p, true), votes(p, false)]);
    return [stacked(table(t(language, "fact.petitions"), ["record.applicant", "record.accused", "record.reason", "record.approve", "record.oppose"], rows, language))];
  },
};

/** An untried product stays unknown, as in the original's recipe list. */
export const alchemy: SceneView<Facility<"alchemy">> = {
  controls: ({ data }, { language }) => facts(t(language, "record.complete", { percent: data.compendium.completion_percentage }), data.status.state === "ongoing" && t(language, "fact.synthesizing")),
  rowDetail: (row, _price, language) => t(language, "fact.result", { name: (row as Schemas["AlchemyCompendiumEntry"]).result_item_name ?? t(language, "fact.unknown") }),
};

export const blackMarket: SceneView<Facility<"blackmarket">> = {
  controls: ({ data }, { language }) => facts(t(language, "fact.rare", { points: data.rare_points }), data.u_rare_points > 0 && t(language, "fact.uRare", { points: data.u_rare_points })),
  // Both prize lists are priced in Pt; the second spends the other points.
  rowDetail: (row, _price, language) => ((row as Partial<Schemas["BlackMarketPrize"]>).is_u_rare ? t(language, "fact.uRarePrize") : undefined),
};

export const fleaMarket: SceneView<Facility<"fleamarket">> = {
  first: ["fleamarket_purchase"],
  controls: ({ data }, { language }) => orNone(data.listings, language),
  rowDetail(row, _price, language) {
    const { number, seller_name, created_at } = row as Partial<Schemas["FleaMarketListing"]>;
    return created_at && seller_name !== undefined ? `No.${number} ${seller_name} ${day(created_at, language)}` : undefined;
  },
};

export const gemStore: SceneView<Facility<"gemstore">> = {
  first: ["gemstore_buy", "gemstore_sell"],
  controls: ({ data }, { language }) => facts(t(language, "fact.gemBox", { count: data.gem_box.items.length, capacity: data.gem_box.capacity })),
  rowDetail(row, _price, language) {
    const { material_1_name: one, material_2_name: two } = row as Partial<Schemas["GemStoreRecipe"]>;
    return one && t(language, "fact.result", { name: `${one} × ${two}` });
  },
};

export const chapel: SceneView<Facility<"chapel">> = {
  controls({ data }, { language }) {
    const prayed = data.available_blessings.find((b) => b.type === data.blessing.active_blessing);
    return prayed ? facts(t(language, "fact.prayer", { name: prayed.name })) : [];
  },
};

export const namingHall: SceneView<Facility<"naming_hall">> = {
  controls: ({ data }, { language }) => facts(t(language, "fact.nameFee", { price: data.name_change_cost }), t(language, "fact.genderFee", { price: data.gender_change_cost })),
};

export const jobTemple: SceneView<Facility<"job">> = {
  controls({ data }, { language }) {
    const was = data.previous_job;
    return [
      ...facts(
        t(language, "fact.sp", { sp: data.sp }),
        was && `${was.name} ${t(language, "fact.sp", { sp: was.sp })}`,
        storedStats(data, language),
      ),
      ...(data.jobs.length ? facts(t(language, "fact.jobReset")) : []),
    ];
  },
  rowDetail(row, _price, language) {
    const m = row as Schemas["JobFutureMemory"];
    const name = (key: MessageKey, value: number) => `${t(language, key)} ${value}`;
    return "level" in m ? [`Lv${m.level}`, name("stat.hp", m.max_hp), name("stat.mp", m.max_mp), stats(m, language)].join(" ") : undefined;
  },
};
