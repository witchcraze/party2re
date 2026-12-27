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

/** The offered destinations by kind; one this client does not know yet is still listed. */
export function byKind<T extends { value: unknown }>(places: T[]): [Kind, T[]][] {
  const known = kindOf as Partial<Record<string, Kind>>;
  const sorted = [...places].sort((a, b) => order.indexOf(String(a.value)) - order.indexOf(String(b.value)));
  return kinds.map((kind): [Kind, T[]] => [kind, sorted.filter(({ value }) => (known[String(value)] ?? "other") === kind)]).filter(([, rows]) => rows.length > 0);
}
