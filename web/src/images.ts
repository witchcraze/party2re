import { api, call } from "./api/client";
import type { components } from "./api/schema.gen";
import { element } from "./dom";

type Listed = components["schemas"]["AssetImages"]["images"];

const lists = new Map<string, Listed>(); // by the pack asked for first; the administrator's order has no name
const reading = new Set<string>();
const given = new Map<string, string>(); // addresses under a named pack, which stay as they are so that nothing loads twice
let hours: NonNullable<components["schemas"]["AssetImages"]["hours"]> = [];
let theme: string | undefined; // what the player chose at home, while they play

/** Every image's version and size, once they are read. */
export const listedImages = (): Listed | undefined => lists.get("");

/** Draws everything that names no pack of its own by the player's theme. */
export const wear = (chosen: string | undefined): void => void (theme = chosen);

const packOf = (chosen = "@default"): string => (chosen === "@hours" ? packNow() : chosen === "@default" ? "" : chosen);

/** What decides how the same scene is drawn; another value asks for another drawing. The theme counts beside its pack, as the list of themes marks the one worn. */
export const look = (): string => `${theme} ${packOf(theme)} ${lists.has("")}`;

/** Reads the list, and that of the theme, unless it is here or under way. Without it images still show, only checked each time and in the common size. */
export async function readImages(done: () => void): Promise<void> {
  for (const pack of new Set(["", packOf(theme)])) void readList(pack, done);
}

async function readList(pack: string, done: () => void): Promise<void> {
  if (lists.has(pack) || reading.has(pack)) return;
  reading.add(pack);
  const result = await call(() => api.GET("/api/v1/asset-images", { params: { query: pack ? { pack } : {} } }));
  reading.delete(pack);
  if (!result.ok || !result.data) return;
  lists.set(pack, result.data.images);
  if (pack) return; // the sizes are the same, and what is drawn keeps its address
  hours = result.data.hours ?? [];
  done();
}

/** The pack of this hour on the player's own clock, or none when one order serves all day. The last one of a day stays until the first of the next. */
export function packNow(): string {
  const hour = new Date().getHours();
  return (hours.filter(({ from }) => from <= hour).at(-1) ?? hours.at(-1))?.pack ?? "";
}

/** An image's address by the player's theme, or by the given pack, where an empty one is the administrator's order. Its version lets the browser keep it without asking again. */
export function address(id: string, pack = packOf(theme)): string {
  const version = lists.get(pack)?.[id]?.version;
  const query = [...(pack ? [`pack=${encodeURIComponent(pack)}`] : []), ...(version ? [`v=${version}`] : [])].join("&");
  const src = `/assets/images/${encodeURIComponent(id)}${query && `?${query}`}`;
  if (!pack) return src;
  const key = `${pack} ${id}`;
  if (!given.has(key)) given.set(key, src);
  return given.get(key)!;
}

/** An image without words, as its name or place stands beside it; one that cannot be read shows nothing. In a long list it is read as it comes into sight. */
const picture = (src: string, lazy = false): HTMLImageElement => Object.assign(element("img"), { alt: "", loading: lazy ? "lazy" : "eager", src });

// The profile avatar contract; anything else is not loaded even if the server sends it.
const avatarURL = /^https:\/\/i\.imgur\.com\/[A-Za-z0-9]{5,10}\.gif$/;

/** What stands without the list for a kind whose space is not a person's. */
const usual: Record<string, string> = { item: "item", house: "item", mark: "mark", state: "mark", medal: "mark" };

const grave = "chr_099"; // shown for anyone who has fallen

export type Looks = { icon?: string; icon_url?: string; boss?: boolean; pack?: string; aura_effect?: number; curse?: number };

/** The size class of a picture's space. */
export function sizeOf({ icon = "", icon_url = "", boss = false }: Looks): string {
  const avatar = avatarURL.test(icon_url);
  const listed = avatar ? undefined : listedImages()?.[icon];
  return (boss && listed?.boss_display) || listed?.display || (!avatar && usual[icon.split("_")[0]!]) || "person";
}

/** How someone or something looks: a player's avatar, or else the image, in the space of its size class. An aura or a curse changes nothing of that space. */
export function art(looks: Looks, lazy = false): HTMLElement | undefined {
  const { icon = "", icon_url = "", pack, aura_effect: aura = 0, curse = 0 } = looks;
  const avatar = avatarURL.test(icon_url);
  if (!avatar && !icon) return undefined;
  const frame = element("span");
  frame.className = `art ${sizeOf(looks)}`;
  const image = picture(avatar ? icon_url : address(icon, pack), lazy);
  if (avatar) image.referrerPolicy = "no-referrer";
  const layer = (id: string, name: string) => Object.assign(picture(address(id, pack), lazy), { className: name });
  // A curse stands in the aura's place: both layers at first, then the rear one alone, then the front one.
  if (curse >= 2) frame.append(layer("effect_902", "curse"));
  else if (!curse && aura) frame.append(layer(`effect_${String(aura).padStart(2, "0")}`, "aura"));
  frame.append(image);
  if (curse === 1 || curse === 3) frame.append(layer("effect_901", "curse"));
  return frame;
}

/** How one side of a fight looks at the other: the pictures of monsters face left, all others right, and only a grave faces nowhere. */
export function facing(looks: Looks, left: boolean): HTMLElement | undefined {
  const frame = art(looks);
  const { icon = "", icon_url = "" } = looks;
  const faces = !avatarURL.test(icon_url) && icon.startsWith("mon_");
  frame?.classList.toggle("turned", faces !== left && (icon !== grave || avatarURL.test(icon_url)));
  return frame;
}

/** Something in a list, with how it looks before it. */
export function pictured(looks: Looks | Looks[], ...nodes: (string | HTMLElement)[]): HTMLElement {
  const node = element("span");
  node.className = "pictured";
  node.append(...[looks].flat().flatMap((one) => art(one, true) ?? []), ...nodes);
  return node;
}

/** The marks of a room's state, pace, mode and kind; the words beside them say the same. */
export const marks = (names: string[]): HTMLElement[] => names.flatMap((name) => art({ icon: `state_${name}` }, true) ?? []);

/** The mark of a room's pace, which quests and the casino count differently. */
export const pace = (speed: number): string => `speed_${speed < 18 ? "sakusaku" : speed === 18 ? "mattari" : "jikkuri"}`;

/** Puts the place's background behind what stands in it; the same one stays as it is. */
export function setBackdrop(stage: HTMLElement, id: string, pack?: string): void {
  const src = id && address(id, pack);
  const shown = stage.querySelector<HTMLImageElement>(":scope > .backdrop");
  if (shown?.getAttribute("src") === src) return;
  shown?.remove();
  if (!src) return;
  const image = picture(src);
  image.className = "backdrop";
  stage.prepend(image);
}

/** A theme as it would look: the square where play begins, with someone on it. */
export function sample(chosen: string): HTMLElement {
  const pack = packOf(chosen);
  const node = element("span");
  node.className = "sample";
  node.append(Object.assign(picture(address("bg_park", pack), true), { className: "backdrop" }), ...[art({ icon: "job_1_m", pack }, true)].flatMap((one) => one ?? []));
  return node;
}
