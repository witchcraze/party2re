import { byId, element } from "../dom";
import { t, type Language } from "../i18n";
import { playerText } from "../presence";
import { type Context, offerOf } from "./state";

let since = 0; // when the newest line was written as the player came in; the replies until then were for others
let speaker: HTMLElement | undefined;

const bare = (name: string): string => name.replace(/^[@＠]/, "");

/** Sets the bubble over whoever speaks, as far as the place's edges let it. */
function point(): void {
  const bubble = byId("scene-dialogue").querySelector<HTMLElement>(".bubble");
  if (!bubble || !speaker) return;
  const { left, width } = byId("scene-dialogue").getBoundingClientRect();
  const over = speaker.getBoundingClientRect();
  const at = over.left + over.width / 2 - left;
  const shift = Math.max(0, Math.min(at - bubble.offsetWidth / 2, width - bubble.offsetWidth));
  bubble.style.translate = `${shift}px`;
  bubble.style.setProperty("--at", `${at - shift}px`);
}

export function initSpeech(): void {
  new ResizeObserver(point).observe(byId("stage"));
}

/** Shows the latest words of whoever belongs to the place: in a bubble over them, or below the place while they do not stand in it. Call it once everyone is drawn. */
export function renderSpeech(scene: Context["scene"], language: Language, moved: boolean): void {
  if (moved) since = Math.max(0, ...scene.place_log.map((entry) => Date.parse(entry.occurred_at)));
  const hosts = [...byId("members").querySelectorAll<HTMLElement>('.figure > [data-kind="npc"]')];
  const standing = (name = "") => hosts.find((host) => bare(host.dataset.name!) === bare(name));
  const reply = scene.place_log.find((entry) => entry.speaker_kind === "npc" && Date.parse(entry.occurred_at) > since && standing(entry.name));
  const name = reply?.name ?? scene.speaker?.name;
  const text = reply?.text ?? scene.dialogue;
  speaker = text ? standing(name) : undefined;

  const words = byId("scene-dialogue");
  // Whoever can be talked to keeps the room for an answer, so that nothing moves when it comes.
  const over = Boolean(speaker || (!text && hosts.length && offerOf("npc_talk")));
  const parent = over ? byId("stage") : byId("stage").closest(".place")!;
  if (words.parentElement !== parent) parent.append(words);
  words.classList.toggle("speech", over);
  words.ariaHidden = reply ? "true" : null; // the log reads it out
  words.replaceChildren();
  if (!text) return;
  const who = element("span");
  if (name) who.append(playerText(name), t(language, "mark.colon"));
  if (!speaker) return words.append(who, playerText(text));
  who.className = "visually-hidden"; // the bubble points at them
  const bubble = element("span");
  bubble.className = "bubble";
  bubble.append(who, playerText(text));
  words.append(bubble);
  point();
}
