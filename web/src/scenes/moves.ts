import type { components } from "../api/schema.gen";

type Destination = components["schemas"]["SceneDestination"]["enter_params"]["destination"];
export const kinds = ["shop", "money", "quest", "grow", "play", "town", "home", "other"] as const;
type Kind = (typeof kinds)[number];

/** What each place is for, in the order the list shows them; a newly published one fails the type check until it is placed. */
const kindOf: Record<Destination, Kind> = {
  town: "town", town1: "town", town2: "town", town3: "town", town4: "town", guild: "town", join_guild: "town", naming_hall: "town", exile: "town",
  shop_weapon: "shop", shop_armor: "shop", shop_item: "shop", shop_accessory: "shop", gemstore: "shop", oracle: "shop", eventplaza: "shop", fleamarket: "shop", secretshop: "shop", blackmarket: "shop",
  bank: "money", depot: "money", auction: "money", medal: "money",
  quest: "quest", helper: "quest", tavern: "quest", replay: "quest",
  job: "grow", blacksmith: "grow", alchemy: "grow", chapel: "grow", wishingwell: "grow", altar: "grow", plantation: "grow", farm: "grow", god: "grow", u_god: "grow",
  casino: "play", lottery: "play", takarakuji: "play", contest: "play",
  home: "home", home_profile: "home", home_image: "home", home_inbox: "home", home_outbox: "home", home_notices: "home", home_custom_skill: "home",
  home_collection: "home", home_monster_book: "home", home_job_master: "home", home_adventure_record: "home",
};
const order = Object.keys(kindOf);
/** Where a place stands in every list; one this client does not know yet is last. */
const rank = ({ value }: { value: unknown }) => (order.includes(String(value)) ? order.indexOf(String(value)) : order.length);

/** What the first equipment, a quest and a rest need; each counts as visited twice, so that one stray visit replaces none of them. */
const firstUsual: Destination[] = ["shop_weapon", "shop_armor", "shop_item", "depot", "quest", "home"];
/** Places offered only where they are reached from, which a player would not look for under a kind. */
const near: Destination[] = ["secretshop", "blackmarket", "home_inbox", "home_outbox", "home_notices", "home_custom_skill", "home_image"];

const storageKey = "party2.places";
const remembered = 30; // moves; older habits give way

function visits(): string[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(storageKey) ?? "[]");
    return Array.isArray(saved) ? saved.map(String) : [];
  } catch {
    return []; // Storage can be unavailable or hold something else.
  }
}

/** Remembers in this browser alone where the player chose to go; what stands beside the usual places anyway is no habit. */
export function visited(place: string): void {
  if ((near as string[]).includes(place)) return;
  try {
    localStorage.setItem(storageKey, JSON.stringify([...visits(), place].slice(-remembered)));
  } catch {
    // The first places stay.
  }
}

/** The offered destinations: those visited most, those reached only from here, and all of them by kind. Each list keeps one order, so that a place stays where the player learned it; one this client does not know yet is still listed. */
export function sortPlaces<T extends { value: unknown }>(places: T[]): { usual: T[]; near: T[]; kinds: [Kind, T[]][] } {
  const known = kindOf as Partial<Record<string, Kind>>;
  const sorted = [...places].sort((a, b) => rank(a) - rank(b));
  const isNear = ({ value }: T) => (near as unknown[]).includes(value);
  const seen: unknown[] = [...firstUsual, ...firstUsual, ...visits()];
  const times = ({ value }: T) => seen.filter((place) => place === value).length;
  const most = sorted.filter((place) => !isNear(place)).sort((a, b) => times(b) - times(a) || seen.lastIndexOf(b.value) - seen.lastIndexOf(a.value)).slice(0, firstUsual.length);
  return {
    usual: sorted.filter((place) => most.includes(place)),
    near: sorted.filter(isNear),
    kinds: kinds.map((kind): [Kind, T[]] => [kind, sorted.filter(({ value }) => (known[String(value)] ?? "other") === kind)]).filter(([, rows]) => rows.length > 0),
  };
}
