import type { components } from "./api/schema.gen";
import { byId, element } from "./dom";
import { t, type Language } from "./i18n";
import { logLine, whoButton } from "./presence";

type Entry = components["schemas"]["PlaceLogEntry"];

let keys: string[] = []; // what the drawn lines say, oldest first
let atEnd = true; // the reader follows the newest line
let top = 0; // the last seen scroll position
let size = ""; // and the heights it was seen at

function note(view: HTMLElement): void {
  top = view.scrollTop;
  size = `${view.clientHeight}/${view.scrollHeight}`;
}

const toEnd = (): void => {
  const view = byId("log-view");
  view.scrollTop = view.scrollHeight;
  note(view);
};

/** Notes whether the reader still follows the newest line. */
function readPosition(): void {
  const view = byId("log-view");
  if (view.clientHeight === 0) return; // a hidden log has no position to keep
  // Only the reader's scrolling back leaves the end; the browser also moves the position when a height changes.
  atEnd = view.scrollHeight - view.scrollTop - view.clientHeight < 8 || (atEnd && (view.scrollTop >= top || size !== `${view.clientHeight}/${view.scrollHeight}`));
  note(view);
  if (atEnd) byId("log-new").hidden = true;
}

export function initLog(): void {
  const view = byId("log-view");
  view.addEventListener("scroll", readPosition);
  byId("log-new").addEventListener("click", () => {
    toEnd();
    view.focus(); // the button hides itself
  });
  // A keyboard, a longer result or lines that wrap anew change the heights; the newest line stays in sight.
  const resized = new ResizeObserver(() => atEnd && toEnd());
  resized.observe(view);
  resized.observe(byId("place-log"));
}

/** Forgets the drawn log, so the next one starts at its newest line. */
export function resetLog(): void {
  keys = [];
  atEnd = true;
  top = 0;
  byId("place-log").replaceChildren();
  byId("log-new").hidden = true;
}

function line(entry: Entry, own: string, language: Language): HTMLLIElement {
  const mine = entry.speaker_kind === "character" && entry.name === own;
  const speaker = mine || !entry.name.replace(/^[@＠]/, "") ? undefined : whoButton(entry.name, entry.color, entry.speaker_kind === "character" ? "player" : "npc");
  if (speaker) speaker.tabIndex = -1; // the keyboard finds everyone present above the log, not once per line
  const item = logLine(entry, language, speaker);
  if (entry.private) {
    item.className = "whisper";
    item.prepend(element("small", t(language, "play.whispered")), " ");
  } else if (mine) item.className = "own";
  else if (entry.speaker_kind === "npc") item.className = "npc";
  return item;
}

/** Draws the published newest-first log oldest first. Lines already drawn stay, so only new ones are announced and the reader keeps their place. */
export function renderLog(entries: Entry[], own: string, language: Language, moved: boolean): void {
  if (moved) resetLog();
  else readPosition(); // a scroll is reported a frame late
  const view = byId("log-view");
  const list = byId("place-log");
  const next = [...entries].reverse();
  const nextKeys = next.map((entry) => JSON.stringify([language, own, entry.occurred_at, entry.speaker_kind, entry.name, entry.color, entry.text, entry.private]));
  let gone = 0;
  while (gone < keys.length && !keys.slice(gone).every((key, i) => key === nextKeys[i])) gone++;
  const kept = keys.length - gone;
  // New lines are read out, the first in a silent place too; a log that is new as a whole, as in another home or language, is not.
  view.setAttribute("aria-live", !moved && (kept || keys.length === 0) ? "polite" : "off");
  keys = nextKeys;
  if (!kept) atEnd = true;
  const before = list.offsetHeight;
  for (const old of [...list.children].slice(0, gone)) old.remove();
  if (!atEnd) view.scrollTop -= before - list.offsetHeight;
  const added = next.slice(kept).map((entry) => line(entry, own, language));
  if (added.length) for (const old of list.querySelectorAll(".fresh")) old.classList.remove("fresh");
  for (const item of kept ? added : added.slice(-1)) item.classList.add("fresh"); // of a log that is new as a whole, its newest
  list.append(...added);
  if (atEnd) toEnd();
  byId("log-new").hidden = atEnd || (kept === next.length && byId("log-new").hidden);
}

/** Follows the newest line again, as after the reader's own words. */
export function followLog(): void {
  atEnd = true;
}
