import type { Scene, SceneAt } from "../api/client";
import type { components } from "../api/schema.gen";
import { t, type Language, type MessageKey } from "../i18n";
import { element } from "../dom";
import { art } from "../images";
import { casinoRoom, lobby } from "./casino";
import { depot } from "./depot";
import * as facilities from "./facilities";
import * as places from "./places";
import { questBoard } from "./quest";
import { adventureRecord, collection, inbox, jobMaster, monsterBook, notices, outbox, profile } from "./records";
import { replay } from "./replay";
import { gvg, party, pvp, run, spectate } from "./run";
import { gearShop, shop } from "./shop";

/** One observed row as a button: its text and params, a locked room's name to ask its password for, and the marks before the text. */
export type Entry = [text: string, params: Record<string, unknown>, locked?: string, marks?: string[]];

type Character = components["schemas"]["CharacterSnapshot"];
type PageParams = components["schemas"]["GatewayActionParams"]["scene_page"];

/** What a scene shows beyond the generic log, members and command controls. */
export type SceneView<S = Scene> = {
  /** Commands whose rows say more than one listed value: controls draws them instead of the generic ones. */
  bound?: string[];
  controls?(scene: S, ui: { language: Language; choices: (action: string, entries: Entry[]) => HTMLElement | undefined; /** Something new, told by a button that leads to where it is. */ way: (destination: string, text: string) => HTMLElement | undefined }): (HTMLElement | undefined)[];
  /** Commands named before the others, in this order; the place opens on the first that lists something, and on none where this is empty. */
  first?: string[];
  /** The command that something here waits for now: it is named first, and opens by itself when that comes up. */
  now?(scene: S): string | undefined;
  /** Two commands over one list, drawn as one table: a name buys or sells one, its last column several. */
  goods?: { one: string; many: string; columns?(row: unknown): [term: MessageKey, value: number][] };
  /** Commands shown as a button for each value, with the values that come first. */
  each?: Record<string, string[]>;
  /** Values of those commands that share one line, in this order, above the others. */
  abreast?: string[];
  /** Values of those commands that do nothing now, and get no button; typing them still works. */
  idle?(scene: S): string[];
  /** Who stands on which side, by ID, where a command chooses among them. */
  sides?(scene: S): [label: MessageKey, ids: string[]][];
  /** What the place shows above everyone present. */
  standing?(scene: S, language: Language, character: Character): HTMLElement[];
  /** The scene's own facts, below its commands; readPage is for a view that chooses its page itself. */
  details?(scene: S, language: Language, readPage: (page: PageParams) => Promise<void>): HTMLElement[];
  /** What follows a listed row's name and price; priceField is the row field its list is priced by. */
  rowDetail?(row: unknown, priceField: string | undefined, language: Language, scene: S): string | undefined;
  /** Who is here with their HP or cards, in place of the scene's members; battle names the fight they are in, which a waiting room is not. */
  roster?(scene: S, language: Language, character: Character): { foes: HTMLElement[]; members: HTMLElement[]; battle?: string } | undefined;
  /** Whether others can change the scene while its viewer does nothing, so that it is read again by itself. */
  shared?(scene: S, character: Character): boolean;
  /** What the viewer waits for when there is nothing for them to do, although no wait holds them back. */
  waits?(scene: S, language: Language, character: Character): string | undefined;
  /** Seconds the scene itself makes its viewer wait, from the observation. */
  wait?(scene: S): number;
  /** The vitality and battle stats the header shows instead of the character's. */
  vitality?(scene: S): components["schemas"]["RunVitalityView"] | undefined;
  /** Header rows only this scene shows. */
  status?(scene: S, language: Language, character: Character): [term: string, value: string][];
};

type SceneKey<S> = S extends { kind: infer K extends string; location_id: infer L extends string } ? `${K}/${string extends L ? "*" : L}` : never;
/** A view for every published scene; `*` is a kind's locations that OpenAPI does not name. */
export type SceneViews = { [S in Scene as SceneKey<S>]: SceneView<S> };

const controlsOnly = {};
const home: SceneView<SceneAt<"facility" | "subject", "home">> = {
  first: ["home_letter_send", "home_item_use"],
  // The original tells of letters that have arrived as well (home.cgi:49-53).
  controls({ data }, { language, way }) {
    const unread = data.view?.private?.unread_letter_count ?? 0;
    return [unread > 0 ? way("home_inbox", t(language, "fact.unreadLetters", { count: unread })) : undefined];
  },
};

/** Asleep: how long still, and the way up once it is over. What is only for trouble stays behind its name. */
const sleep: SceneView<SceneAt<"activity", "sleep">> = {
  bound: ["home_wake"],
  now: () => "home_wake",
  controls(_, { language, choices }) {
    const wake = choices("home_wake", [[t(language, "play.sleep.wake"), {}]]);
    return [element("p", t(language, wake ? "play.sleep.rested" : "play.sleep.asleep")), wake];
  },
  standing(_, language, character) {
    const resting = Object.assign(element("div"), { className: "resting" });
    const left = Object.assign(element("p"), { className: "left" }); // the clock writes it
    left.setAttribute("role", "timer");
    left.setAttribute("aria-label", t(language, "ongoing.home_sleep"));
    resting.append(left, art(character) ?? "");
    return [resting];
  },
};

const views: SceneViews = {
  "activity/*": controlsOnly,
  "activity/adventure": run,
  "activity/casino": casinoRoom,
  "activity/gvg": gvg,
  "activity/party": party,
  "activity/pvp": pvp,
  "activity/sleep": sleep,
  "activity_conflict/*": controlsOnly,
  "facility/*": controlsOnly,
  "facility/alchemy": facilities.alchemy,
  "facility/altar": facilities.altar,
  "facility/bank": facilities.bank,
  "facility/blackmarket": facilities.blackMarket,
  "facility/blacksmith": facilities.blacksmith,
  "facility/casino": lobby,
  "facility/chapel": facilities.chapel,
  "facility/contest": places.contest,
  "facility/depot": depot,
  "facility/eventplaza": controlsOnly,
  "facility/exile": facilities.exile,
  "facility/farm": facilities.farm,
  "facility/fleamarket": facilities.fleaMarket,
  "facility/gemstore": facilities.gemStore,
  "facility/god": facilities.god,
  "facility/guild": places.guildRoom,
  "facility/helper": facilities.helper,
  "facility/home": home,
  "facility/home_adventure_record": adventureRecord,
  "facility/home_collection": collection,
  "facility/home_custom_skill": controlsOnly,
  "facility/home_image": controlsOnly,
  "facility/home_inbox": inbox,
  "facility/home_job_master": jobMaster,
  "facility/home_monster_book": monsterBook,
  "facility/home_notices": notices,
  "facility/home_outbox": outbox,
  "facility/home_profile": profile,
  "facility/job": facilities.jobTemple,
  "facility/join_guild": places.guildAssociation,
  "facility/lottery": facilities.lottery,
  "facility/medal": facilities.medal,
  "facility/naming_hall": facilities.namingHall,
  "facility/oracle": controlsOnly,
  "facility/plantation": facilities.plantation,
  "facility/quest": questBoard,
  "facility/replay": replay,
  "facility/secretshop": controlsOnly,
  "facility/shop_accessory": shop,
  "facility/shop_armor": gearShop,
  "facility/shop_item": shop,
  "facility/shop_weapon": gearShop,
  "facility/takarakuji": facilities.takarakuji,
  "facility/tavern": facilities.tavern,
  "facility/town1": places.town,
  "facility/town2": places.town,
  "facility/town3": places.town,
  "facility/town4": places.town,
  "facility/u_god": facilities.god,
  "facility/wishingwell": facilities.wishingWell,
  "selection_unavailable/*": controlsOnly,
  "subject/*": controlsOnly,
  "subject/home": home,
  "subject/home_adventure_record": adventureRecord,
  "subject/home_collection": collection,
  "subject/home_job_master": jobMaster,
  "subject/home_monster_book": monsterBook,
  "subject/home_profile": profile,
  "subject/join_guild": places.guildAssociation,
  "subject/secretshop": controlsOnly,
  "subject/shop_accessory": controlsOnly,
  "subject/shop_armor": controlsOnly,
  "subject/shop_item": controlsOnly,
  "subject/shop_weapon": controlsOnly,
  "subject/spectate": spectate,
  "subject/town1": places.store,
  "subject/town2": places.store,
  "subject/town3": places.store,
  "subject/town4": places.store,
  // Its pages turn a list that ＠いどう already gives whole.
  "town/town": { first: ["scene_enter"], bound: ["scene_page"] },
};

export function viewOf(scene: Scene): SceneView {
  const lookup = views as Partial<Record<string, SceneView>>;
  return lookup[`${scene.kind}/${scene.location_id}`] ?? lookup[`${scene.kind}/*`] ?? controlsOnly;
}
