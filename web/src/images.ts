import { api, call } from "./api/client";
import type { components } from "./api/schema.gen";
import { element } from "./dom";

type Listed = components["schemas"]["AssetImages"]["images"];

let images: Listed | undefined;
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
  done();
}

/** An image's address, which its version lets the browser keep without asking again. */
function address(id: string): string {
  const version = images?.[id]?.version;
  return `/assets/images/${encodeURIComponent(id)}${version ? `?v=${version}` : ""}`;
}

/** An image without words, as its name or place stands beside it; one that cannot be read shows nothing. */
const picture = (src: string): HTMLImageElement => Object.assign(element("img"), { alt: "", src });

// The profile avatar contract; anything else is not loaded even if the server sends it.
const avatarURL = /^https:\/\/i\.imgur\.com\/[A-Za-z0-9]{5,10}\.gif$/;

/** How someone or something looks: a player's avatar, or else the image, in the space of its size class. */
export function art({ icon = "", icon_url = "", boss = false }: { icon?: string; icon_url?: string; boss?: boolean }): HTMLElement | undefined {
  const avatar = avatarURL.test(icon_url);
  if (!avatar && !icon) return undefined;
  const listed = avatar ? undefined : images?.[icon];
  const frame = element("span");
  frame.className = `art ${(boss && listed?.boss_display) || listed?.display || "person"}`;
  const image = picture(avatar ? icon_url : address(icon));
  if (avatar) image.referrerPolicy = "no-referrer";
  frame.append(image);
  return frame;
}

/** Puts the place's background behind what stands in it; the same one stays as it is. */
export function setBackdrop(stage: HTMLElement, id: string): void {
  const src = id && address(id);
  const shown = stage.querySelector<HTMLImageElement>(":scope > .backdrop");
  if (shown?.getAttribute("src") === src) return;
  shown?.remove();
  if (!src) return;
  const image = picture(src);
  image.className = "backdrop";
  stage.prepend(image);
}
