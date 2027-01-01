import { api, call } from "./api/client";
import type { components } from "./api/schema.gen";
import { element } from "./dom";

type Listed = components["schemas"]["AssetImages"]["images"];

let images: Listed | undefined;
let hours: NonNullable<components["schemas"]["AssetImages"]["hours"]> = [];
let reading = false;

/** Every image's version and size, once they are read; another object once they are. */
export const listedImages = (): Listed | undefined => images;

/** Reads the list unless it is here or under way. Without it images still show, only checked each time and in the common size. */
export async function readImages(done: () => void): Promise<void> {
  if (images || reading) return;
  reading = true;
  const result = await call(() => api.GET("/api/v1/asset-images"));
  reading = false;
  if (!result.ok || !result.data) return;
  images = result.data.images;
  hours = result.data.hours ?? [];
  done();
}

/** The pack of this hour on the player's own clock, or none when one order serves all day. The last one of a day stays until the first of the next. */
export function packNow(): string {
  const hour = new Date().getHours();
  return (hours.filter(({ from }) => from <= hour).at(-1) ?? hours.at(-1))?.pack ?? "";
}

/** An image's address, which its version lets the browser keep without asking again. The list holds no versions for a named pack, so the browser checks those each time. */
export function address(id: string, pack = ""): string {
  const version = images?.[id]?.version;
  return `/assets/images/${encodeURIComponent(id)}${pack ? `?pack=${encodeURIComponent(pack)}` : version ? `?v=${version}` : ""}`;
}

/** An image without words, as its name or place stands beside it; one that cannot be read shows nothing. In a long list it is read as it comes into sight. */
const picture = (src: string, lazy = false): HTMLImageElement => Object.assign(element("img"), { alt: "", loading: lazy ? "lazy" : "eager", src });

// The profile avatar contract; anything else is not loaded even if the server sends it.
const avatarURL = /^https:\/\/i\.imgur\.com\/[A-Za-z0-9]{5,10}\.gif$/;

/** What stands without the list for a kind whose space is not a person's. */
const usual: Record<string, string> = { item: "item", house: "item", mark: "mark", state: "mark", medal: "mark" };

export type Looks = { icon?: string; icon_url?: string; boss?: boolean; pack?: string; aura_effect?: number; curse?: number };

/** How someone or something looks: a player's avatar, or else the image, in the space of its size class. An aura or a curse changes nothing of that space. */
export function art({ icon = "", icon_url = "", boss = false, pack = "", aura_effect: aura = 0, curse = 0 }: Looks, lazy = false): HTMLElement | undefined {
  const avatar = avatarURL.test(icon_url);
  if (!avatar && !icon) return undefined;
  const listed = avatar ? undefined : images?.[icon];
  const frame = element("span");
  frame.className = `art ${(boss && listed?.boss_display) || listed?.display || (!avatar && usual[icon.split("_")[0]!]) || "person"}`;
  const image = picture(avatar ? icon_url : address(icon, pack), lazy);
  if (avatar) image.referrerPolicy = "no-referrer";
  const layer = (id: string, name: string) => Object.assign(picture(address(id), lazy), { className: name });
  // A curse stands in the aura's place: both layers at first, then the rear one alone, then the front one.
  if (curse >= 2) frame.append(layer("effect_902", "curse"));
  else if (!curse && aura) frame.append(layer(`effect_${String(aura).padStart(2, "0")}`, "aura"));
  frame.append(image);
  if (curse === 1 || curse === 3) frame.append(layer("effect_901", "curse"));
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
export function setBackdrop(stage: HTMLElement, id: string, pack = ""): void {
  const src = id && address(id, pack);
  const shown = stage.querySelector<HTMLImageElement>(":scope > .backdrop");
  if (shown?.getAttribute("src") === src) return;
  shown?.remove();
  if (!src) return;
  const image = picture(src);
  image.className = "backdrop";
  stage.prepend(image);
}
