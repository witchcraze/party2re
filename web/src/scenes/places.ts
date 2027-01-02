import type { SceneAt } from "../api/client";
import type { components } from "../api/schema.gen";
import { element } from "../dom";
import { t, type Language, type MessageKey } from "../i18n";
import { pictured } from "../images";
import { coloredName, phraseWith, playerText, screenshot } from "../presence";
import { day, deadline, facts } from "./facilities";
import type { SceneView } from "./index";
import { amount, stacked, table } from "./records";

type Schemas = components["schemas"];
type Town = "town1" | "town2" | "town3" | "town4";

const line = (...parts: (string | HTMLElement)[]) => {
  const node = element("p");
  node.append(...parts);
  return node;
};

/** A guild's points, message and roster, pending applicants included (guild.cgi menba). */
function guild({ guild, members }: Schemas["GuildView"], language: Language): HTMLElement[] {
  const rows = members.map((m) => [m.name, m.pending ? t(language, "fact.pending") : m.title]);
  return [
    line(pictured({ icon: guild.mark }, t(language, "fact.points", { points: guild.points }))),
    ...(guild.notice ? [line(playerText(guild.notice))] : []),
    table(t(language, "fact.roster"), ["record.name", "record.title"], rows, language),
  ];
}

export const guildAssociation: SceneView<SceneAt<"facility" | "subject", "join_guild">> = {
  first: ["guild_apply"],
  // The chosen guild opens on applying to it, not on founding another.
  bound: ["guild_apply"],
  controls: ({ data: { affiliation, creation_fee, selected } }, { language, choices }) => [
    ...(affiliation ? [line(...phraseWith(t(language, "fact.guild"), affiliation.guild.name))] : facts(t(language, "fact.guildFee", { price: creation_fee }))),
    choices("guild_apply", selected ? [[selected.guild.name, {}]] : []),
  ],
  details({ data: { guilds, selected } }, language) {
    if (!selected) return [stacked(table(t(language, "fact.guilds"), ["record.name", "record.points", "record.message"], guilds.map((g) => [pictured({ icon: g.mark }, playerText(g.name)), g.points, g.notice]), language))];
    const name = element("h4");
    name.append(coloredName(selected.guild.name, selected.guild.color));
    return [name, ...guild(selected, language)];
  },
};

export const guildRoom: SceneView<SceneAt<"facility", "guild">> = {
  now: ({ data }) => (data.assignable.some((m) => m.pending) ? "guild_assign" : undefined),
  // The original explains above its list that a title admits an applicant and one certain word expels (guild.cgi ataeru).
  controls({ data: { assignable } }, { language }) {
    const pending = assignable.filter((m) => m.pending).map((m) => m.name);
    const told = line(...phraseWith(t(language, "fact.applicants"), pending.join(" / ")));
    told.className = "notice";
    return [...(pending.length ? [told] : []), ...(assignable.length ? facts(t(language, "fact.assign")) : [])];
  },
  details: ({ data }, language) => guild(data.view, language),
};

/** Titled screenshots, or the line that says there are none. */
function gallery(heading: MessageKey, shots: [title: (string | HTMLElement)[], capture: Schemas["ScreenshotCapture"]][], language: Language): HTMLElement[] {
  const list = element("ul");
  list.className = "screenshots plain";
  list.append(
    ...shots.map(([title, capture]) => {
      const item = element("li");
      const name = element("h5");
      name.append(...title);
      item.append(name, screenshot(capture, language));
      return item;
    }),
  );
  return [element("h4", t(language, heading)), shots.length ? list : element("p", t(language, "fact.none"))];
}

export const contest: SceneView<SceneAt<"facility", "contest">> = {
  controls({ data: { active_round: round, is_postponed } }, { language }) {
    return round ? facts(t(language, "fact.contest", { round: round.round, at: deadline(round.end_time, language) }), is_postponed && t(language, "fact.postponed")) : [];
  },
  details({ data }, language) {
    const entries = (data.active_entries ?? []).map((e, i): [(string | HTMLElement)[], Schemas["ScreenshotCapture"]] => [phraseWith(t(language, "fact.entry", { number: i + 1 }), e.title), e.capture]);
    const photos = data.photos.map((p, i): [string[], Schemas["ScreenshotCapture"]] => [[t(language, "fact.photo", { number: i + 1 })], p.capture]);
    return [...gallery("fact.entries", entries, language), ...gallery("fact.photos", photos, language)];
  },
  // Photos taken in one place share a title, so the original picks them by number.
  rowDetail(row, _price, language, { data }) {
    const index = data.photos.indexOf(row as Schemas["ContestPhoto"]);
    return index < 0 ? undefined : t(language, "fact.photo", { number: index + 1 });
  },
};

export const town: SceneView<SceneAt<"facility", Town>> = {
  controls({ data: { town, store_terms: shop, houses } }, { language, choices }) {
    const terms = (key: MessageKey, { price, cycle_days: days }: { price: number; cycle_days: number }, count: number) => facts(t(language, key, { price, count, days }));
    return [
      ...terms("fact.houseTerms", town, town.max_houses),
      ...terms("fact.storeTerms", shop, shop.max_stores),
      choices("scene_home", houses.map((h) => [h.owner_name, { owner_name: h.owner_name }])),
    ];
  },
  details({ data }, language) {
    const houses = data.houses.map((h) => [pictured({ icon: `house_${h.house_style}` }, playerText(h.owner_name)), amount(deadline(h.expires_at, language))]);
    const stores = data.stores.map((s) => [pictured({ icon: `house_${s.house_style}` }, playerText(s.store_name)), s.owner_name, amount(deadline(s.expires_at, language))]);
    return [
      table(t(language, "fact.houses"), ["record.owner", "record.lease"], houses, language),
      stacked(table(t(language, "fact.stores"), ["record.name", "record.owner", "record.lease"], stores, language)),
    ];
  },
};

/** What is placed inside is among the scene's members. */
export const store: SceneView<SceneAt<"subject", Town>> = {
  controls({ data: { details, is_owner } }, { language }) {
    const lease = line(...phraseWith(t(language, "fact.storeLease", { at: deadline(details.store.expires_at, language) }), details.owner_name));
    const listed = details.gold_sales.length + details.barter_sales.length;
    return is_owner ? [lease, ...facts(t(language, "fact.listed", { count: listed, max: details.max_sales }))] : [lease];
  },
  details({ data: { details } }, language) {
    const gold = details.gold_sales.map((s) => [s.slot_number, s.item_name, amount(t(language, "unit.gold", { price: s.price })), amount(day(s.created_at, language))]);
    const barter = details.barter_sales.map((s) => [s.slot_number, s.item_name, s.wish_item_name, amount(day(s.created_at, language))]);
    return [
      stacked(table(t(language, "fact.goldSales"), ["record.number", "record.item", "record.price", "record.listed"], gold, language)),
      stacked(table(t(language, "fact.barterSales"), ["record.number", "record.offered", "record.wished", "record.listed"], barter, language)),
    ];
  },
  rowDetail(row, _price, language) {
    const { slot_number, sale_type, wish_item_name } = row as Partial<Schemas["StoreSale"]>;
    if (slot_number === undefined) return undefined;
    return [sale_type === "barter" && t(language, "fact.wished", { name: wish_item_name! }), `No.${slot_number}`].filter(Boolean).join(" ");
  },
};
