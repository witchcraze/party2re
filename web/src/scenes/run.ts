import type { ActionResults, SceneAt } from "../api/client";
import type { components } from "../api/schema.gen";
import { element } from "../dom";
import { t, translate, type Language, type MessageKey } from "../i18n";
import { playerText } from "../presence";
import type { SceneView } from "./index";

type Schemas = components["schemas"];
type Activity = SceneAt<"activity", "adventure">;
type Room = { actors: Schemas["RunActorView"][]; boxes?: Schemas["RunBoxView"][] };
type Line = string | HTMLElement;

/** One command's result, tagged by the action that produced it. */
export type Outcome = { [A in keyof ActionResults]: { action: A; result: ActionResults[A] } }[keyof ActionResults];
/** Every published command explicitly chooses what its result shows beyond the place log. */
export type ResultViews = { [A in keyof ActionResults]: (result: ActionResults[A], language: Language) => Line[] };

// A sleep scene can carry the same facts, so the location decides what is shown.
const runOf = ({ location_id, data }: Activity) => (location_id === "adventure" ? data.run : undefined);
const lobbyOf = ({ location_id, data }: Activity) => (["party", "pvp", "gvg"].includes(location_id) ? (data.party ?? data.pvp ?? data.gvg) : undefined);

/** The owned run, or the waiting room before it. */
export const run: SceneView<Activity> = {
  roster(scene, language) {
    const room: Room | undefined = runOf(scene) ?? lobbyOf(scene);
    if (!room) return undefined;
    const actor = (a: Schemas["RunActorView"]) => {
      const item = element("li");
      item.append(playerText(a.name), ` ${t(language, "play.hp", { hp: a.hp ?? "???", max: a.max_hp ?? "???" })}`);
      return item;
    };
    const box = (b: Schemas["RunBoxView"]) => {
      const item = element("li");
      item.append(playerText(b.name));
      if (b.item_name) item.append(t(language, "mark.colon"), playerText(b.item_name));
      return item;
    };
    return {
      foes: [...room.actors.filter((a) => a.enemy).map(actor), ...(room.boxes ?? []).map(box)],
      members: room.actors.filter((a) => !a.enemy).map(actor),
    };
  },
  // A run paces its members by its own interval, measured on the server clock.
  wait(scene) {
    const owned = runOf(scene);
    return owned ? (Date.parse(owned.ready_at) - Date.parse(owned.server_time)) / 1000 : 0;
  },
  // The character's own vitality is written back on exit.
  vitality: (scene) => runOf(scene)?.self_vitality,
};

function interpolatePlayers(template: string, values: Record<string, string>): HTMLElement {
  const node = element("span");
  for (const part of template.split(/(\{[a-z]+\})/)) {
    const key = part.startsWith("{") && part.endsWith("}") ? part.slice(1, -1) : undefined;
    if (key && key in values) node.append(playerText(values[key]!));
    else if (part) node.append(part);
  }
  return node;
}

function runReceipt(r: Schemas["RunReceipt"] | null, language: Language): Line[] {
  if (!r) return [];
  const lines: Line[] = [];
  if (r.blocked_by_status) lines.push(t(language, "play.blocked", { status: translate(language, `status.${r.blocked_by_status}`, r.blocked_by_status) }));
  if (r.box) lines.push(t(language, `play.box.${r.box.delivered_to ?? "seen"}` as MessageKey, { box: r.box.name, item: r.box.item_name ?? "" }));
  for (const tame of r.monster_tames ?? []) lines.push(tame.message);
  if (r.disposition === "exit") {
    lines.push(t(language, "play.escaped"));
    if (r.battle_summary) {
      const s = r.battle_summary;
      const duration = s.duration_seconds > 60
        ? t(language, "play.summary.duration_min", { min: Math.floor(s.duration_seconds / 60), sec: s.duration_seconds % 60 })
        : t(language, "play.summary.duration_sec", { sec: s.duration_seconds });
      lines.push(
        t(language, "play.summary.title"),
        t(language, "play.summary.damage", { total: s.total_damage, max: s.max_damage }),
        s.defeated_monsters.length > 0
          ? t(language, "play.summary.ko_list", { count: s.ko_count, monsters: s.defeated_monsters.join(", ") })
          : t(language, "play.summary.ko", { count: s.ko_count }),
        t(language, "play.earned", { experience: s.experience, gold: s.gold, crystals: s.crystals }),
        t(language, "play.summary.duration", { duration }),
      );
    }
  }
  if (r.delivery_notice) lines.push(r.delivery_notice);
  if (r.replay) lines.push(t(language, `play.replay.${r.replay}`));
  return lines;
}

function invite(r: Schemas["InviteResult"]): Line[] {
  // An invitation without a recipient lists who is present.
  return "candidates" in r ? [r.message, ...r.candidates.map((c) => playerText(c.name))] : [];
}

function npc(r: Schemas["NPCResult"]): Line[] {
  return r.private && r.dialogue ? [r.dialogue] : [];
}

function message(r: { message?: string }): Line[] {
  return r.message ? [r.message] : [];
}

function godWish(r: Schemas["GodWishResult"]): Line[] {
  return r.refused && r.npc_speech ? [r.npc_speech] : [];
}

function lotteryRaffle(r: Schemas["LotteryRaffleResult"]): Line[] {
  return r.prize.tier === "miss" && r.message ? [r.message] : [];
}

// Mirrors homeItemEcho (internal/api/http/home_presentation.go): inspections, rollbacks and these no-effect outcomes write no log row.
const unloggedHomeEffects = new Set(["no_effect", "orb_already_offered", "future_memory_full", "no_sealed_box"]);
function homeItemUse(r: Schemas["HomeItemUseResult"]): Line[] {
  return r.action !== "consumed" || !r.outcome || unloggedHomeEffects.has(r.outcome.effect) ? message(r) : [];
}

function roomLeave(r: Schemas["RoomLeaveResult"]): Line[] {
  return [r.message, r.delivery_notice].filter((s): s is string => Boolean(s));
}

const remittanceSourceKey: Record<Schemas["DepotRemittance"]["source"], MessageKey> = {
  depot_transfer: "play.remittance.depot_transfer",
  store_payment: "play.remittance.store_payment",
  fleamarket_payment: "play.remittance.fleamarket_payment",
  pvp_prize: "play.remittance.pvp_prize",
  contest_prize: "play.remittance.contest_prize",
};

// Collecting held gold on depot_withdraw is a private $mes (depot.cgi:211-215, 290-307) with no place log row.
function depotWithdraw(r: Schemas["DepotWithdrawResult"], language: Language): Line[] {
  if (!r.collected_remittances?.length) return [];
  return r.collected_remittances.map((item) => {
    const reason = interpolatePlayers(t(language, remittanceSourceKey[item.source]), { sender: item.sender_name });
    const key: MessageKey = item.amount >= 0 ? "play.remittance.received" : "play.remittance.paid";
    const gold = String(Math.abs(item.amount));
    const line = element("span");
    for (const part of t(language, key).split(/(\{reason\}|\{gold\})/)) {
      if (part === "{reason}") line.append(reason);
      else if (part === "{gold}") line.append(gold);
      else if (part) line.append(part);
    }
    return line;
  });
}

function playerInspection(r: Schemas["PlayerInspection"], language: Language): Line[] {
  const lines: Line[] = [];
  if (!r.self) {
    if (!r.online || !r.location) {
      lines.push(interpolatePlayers(t(language, "play.inspect.offline"), { name: r.name }));
    } else if (r.location.kind === "quest") {
      lines.push(interpolatePlayers(t(language, "play.inspect.quest"), { name: r.name }));
    } else {
      lines.push(interpolatePlayers(t(language, "play.inspect.at"), { name: r.name, place: r.location.title }));
    }
  }
  const job = (id: string, sp: number) => `${translate(language, `job.${id}`, id)}(SP ${sp})`;
  const head = element("span");
  if (r.guild_name) head.append(playerText(r.guild_name), " ");
  head.append(
    playerText(r.name),
    ` ${translate(language, `gender.${r.gender}`, r.gender)} Lv${r.level} ${job(r.job_id, r.sp)}`,
    r.old_job_id ? ` / ${job(r.old_job_id, r.old_sp)}` : "",
  );
  lines.push(head);
  lines.push(t(language, "play.inspect.stats", { tired: r.tired, hp: r.max_hp, mp: r.max_mp, at: r.attack, df: r.defense, ag: r.agility }));
  const gear: [MessageKey, Schemas["InspectedEquipment"] | null | undefined][] = [
    ["held.weapon", r.weapon],
    ["held.armor", r.armor],
    ["held.item", r.accessory],
  ];
  const equipped = gear.filter((entry): entry is [MessageKey, Schemas["InspectedEquipment"]] => Boolean(entry[1]));
  if (equipped.length > 0) {
    const line = element("span");
    equipped.forEach(([key, item], i) => {
      if (i > 0) line.append("  ");
      line.append(t(language, key), t(language, "mark.colon"), playerText(item.custom_name || item.name));
    });
    lines.push(line);
  }
  if (r.gem_names.length > 0) lines.push(t(language, "play.inspect.gems", { gems: r.gem_names.join(" / ") }));
  if (!r.self && r.login_message) {
    const quote = element("span");
    quote.append("「", playerText(r.login_message), "」");
    lines.push(quote);
  }
  return lines;
}

function alchemyRecipes(r: Schemas["AlchemyRecipeListResult"], language: Language): Line[] {
  const c = r.compendium;
  const lines: Line[] = [t(language, "play.recipes", { percent: c.completion_percentage, crafted: c.crafted_count, total: c.total_recipes })];
  if (r.comp_alc_awarded) lines.push(t(language, "play.recipesComplete"));
  for (const entry of c.entries ?? []) {
    const product = entry.is_crafted ? (entry.result_item_name ?? entry.name ?? "？？？") : "？？？";
    lines.push(`${entry.ingredient_names.join(" × ")} ＝ ${product}`);
  }
  return lines;
}

// Logged in the place log, or immediately visible in the refreshed scene with no private $mes.
const logged = (): Line[] => [];
const fixed = (key: MessageKey) => (_: unknown, language: Language): Line[] => [t(language, key)];

const results: ResultViews = {
  adventure_start: runReceipt,
  alchemy_recipes: alchemyRecipes,
  alchemy_synthesize: logged,
  altar_pray: logged,
  altar_wish: logged,
  bank_deposit: logged,
  bank_withdraw: logged,
  blackmarket_sacrifice: logged,
  blackmarket_trade: logged,
  blacksmith_deposit: logged,
  blacksmith_name: logged,
  blacksmith_seal: logged,
  blacksmith_withdraw: logged,
  casino_exchange: logged,
  casino_prize_exchange: logged,
  casino_room_action: logged,
  casino_room_create: logged,
  casino_room_invite: invite,
  casino_room_join: logged,
  casino_room_kick: logged,
  casino_room_leave: logged,
  casino_room_spectate: message,
  casino_room_start: logged,
  casino_slot: message,
  challenge_create: logged,
  challenge_party_start: runReceipt,
  challenge_start: runReceipt,
  chapel_pray: logged,
  contest_enter: logged,
  contest_photo_delete: message,
  contest_vote: message,
  custom_skill_set: fixed("play.customSkillUpdated"),
  depot_deposit: logged,
  depot_expand: logged,
  depot_sell: logged,
  depot_sell_batch: logged,
  depot_send_item: logged,
  depot_send_money: logged,
  depot_sort: logged,
  depot_withdraw: depotWithdraw,
  dungeon_create: logged,
  dungeon_party_start: runReceipt,
  dungeon_start: runReceipt,
  eventplaza_buy: logged,
  exile_approve: logged,
  exile_oppose: logged,
  exile_petition: logged,
  farm_bring_home: logged,
  farm_deposit: logged,
  farm_release: logged,
  farm_rename: logged,
  farm_send: logged,
  fleamarket_cancel: logged,
  fleamarket_list: logged,
  fleamarket_purchase: logged,
  gemstore_appraise: logged,
  gemstore_buy: logged,
  gemstore_sell: logged,
  gemstore_send: logged,
  gemstore_sort: logged,
  gemstore_synthesize: logged,
  gender_change: logged,
  god_wish: godWish,
  guild_apply: logged,
  guild_assign: logged,
  guild_callout: logged,
  guild_color: logged,
  guild_create: logged,
  guild_disband: logged,
  guild_leave: logged,
  guild_mark: logged,
  guild_message: logged,
  guild_wallpaper: logged,
  gvg_create: logged,
  gvg_invite: invite,
  gvg_join: logged,
  gvg_kick: logged,
  gvg_leave: roomLeave,
  gvg_start: runReceipt,
  helper_complete: logged,
  home_color: logged,
  home_image_update: fixed("play.imageUpdated"),
  home_item_use: homeItemUse,
  home_letter_delete: logged,
  home_letter_read: logged,
  home_letter_send: (r, language) => [interpolatePlayers(t(language, "play.letterSent"), { name: r.recipient_name })],
  home_notice_ack: logged,
  home_phrase_forget: logged,
  home_phrase_teach: logged,
  home_profile_update: fixed("play.profileUpdated"),
  home_sleep: logged,
  home_wake: message,
  house_build: logged,
  job_change: logged,
  job_future_recall: logged,
  job_recall: logged,
  job_restore: logged,
  lottery_raffle: lotteryRaffle,
  medal_claim: logged,
  name_change: logged,
  npc_inspect: npc,
  npc_talk: npc,
  oracle_blackmarket: message,
  oracle_buy: logged,
  oracle_wallpaper: logged,
  park_divinate: logged,
  party_create: logged,
  party_invite: invite,
  party_join: logged,
  party_kick: logged,
  party_leave: roomLeave,
  party_start: runReceipt,
  password_change: logged,
  place_say: logged,
  place_screenshot: message,
  place_whisper: logged,
  plantation_fertilize: logged,
  plantation_harvest: logged,
  plantation_sow: logged,
  player_inspect: playerInspection,
  presence_enter: logged,
  presence_refresh: logged,
  pvp_create: logged,
  pvp_invite: invite,
  pvp_join: logged,
  pvp_kick: logged,
  pvp_leave: roomLeave,
  pvp_start: runReceipt,
  pvp_team: logged,
  rescue_request: fixed("play.rescued"),
  run_chest: runReceipt,
  run_exit: runReceipt,
  run_invite: invite,
  run_operation: runReceipt,
  run_recover: runReceipt,
  run_spectate: message,
  scene_back: logged,
  scene_enter: logged,
  scene_home: logged,
  scene_page: logged,
  scene_select: logged,
  sealing_join: logged,
  secretshop_puffpuff: logged,
  secretshop_purchase: logged,
  shop_batch_purchase: logged,
  shop_purchase: logged,
  shop_secretshop: message,
  shop_sell: logged,
  shop_synthesize: logged,
  store_build: logged,
  store_buy: logged,
  store_interior_add: logged,
  store_interior_clean: logged,
  store_interior_rename: logged,
  store_list_barter: logged,
  store_list_gold: logged,
  store_rename: logged,
  store_trade: logged,
  store_wallpaper: logged,
  store_withdraw: logged,
  takarakuji_buy: logged,
  tavern_delivery_cancel: logged,
  tavern_delivery_reserve: logged,
  tavern_order: logged,
  wishingwell_exchange: logged,
};

/** The last command's own unlogged reply lines for the live status region. */
export function resultLines(outcome: Outcome | undefined, language: Language): Line[] {
  if (!outcome) return [];
  const handler = results[outcome.action] as ((result: unknown, language: Language) => Line[]) | undefined;
  return handler ? handler(outcome.result, language) : [];
}

/** A hidden command offered by an NPC inspection, valid until the next context. */
export function offeredActionOf(outcome: Outcome | undefined): Schemas["ContextAction"] | undefined {
  return outcome && (outcome.action === "npc_inspect" || outcome.action === "npc_talk") ? outcome.result.offered_action : undefined;
}
