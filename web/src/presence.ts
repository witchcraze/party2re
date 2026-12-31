import type { components } from "./api/schema.gen";
import { element } from "./dom";
import { t, translate, type Language } from "./i18n";
import { art, type Looks } from "./images";

type Observation = components["schemas"]["PresenceObservation"];
type Character = components["schemas"]["PresenceCharacter"];

export type PresenceState =
  | { kind: "loading" }
  | { kind: "loaded"; observation: Observation }
  | { kind: "failed"; errorKey: string };

const color = /^#[0-9A-Fa-f]{6}$/;

/** Player text goes through textContent inside <bdi> so markup is inert and bidi input stays isolated. */
export function playerText(text: string): HTMLElement {
  const element = document.createElement("bdi");
  element.textContent = text;
  return element;
}

/** A phrase's parts with player text in place of its {name}. */
export function phraseWith(phrase: string, text: string): (string | HTMLElement)[] {
  const [before = "", after = ""] = phrase.split("{name}");
  return [before, playerText(text), after];
}

/** A name in its colour when that matches the contract. */
export function coloredName(name: string, shade: string): HTMLElement {
  const element = playerText(name);
  if (color.test(shade)) element.style.color = shade;
  return element;
}

/** A name that is pressed to aim a command at its owner; value is what a battle's lists know them by. */
export function whoButton(name: string, shade: string, kind: "player" | "npc" | "foe" | "box", value = ""): HTMLElement {
  const node = document.createElement("button");
  node.type = "button";
  node.className = "who";
  Object.assign(node.dataset, { name, kind, value });
  node.append(coloredName(name, shade));
  return node;
}

/** A list item in the character's colour, when that matches the contract, with how they look. */
export function characterItem(character: Looks & { color: string }): HTMLLIElement {
  const item = document.createElement("li");
  item.className = "person";
  if (color.test(character.color)) item.style.color = character.color;
  item.append(...[art(character, true)].filter((node) => node !== undefined));
  return item;
}

/** Someone standing in the place: the name on a dark ground over their picture, pressed as one. */
export function figure(member: components["schemas"]["PlaceMember"]): HTMLLIElement {
  const item = document.createElement("li");
  item.className = "figure";
  if (color.test(member.color)) item.style.color = member.color;
  const cell = whoButton(member.name, "", member.kind === "npc" ? "npc" : "player");
  const picture = art(member);
  if (picture) cell.append(picture);
  item.append(cell);
  return item;
}

/** A log line: the speaker in their colour when valid, the text, and the local time, with its date unless it is today's. Log text is data even when it looks like markup; only published parts mark what happened. */
export function logLine(entry: { name: string; color: string; text: string; occurred_at: string; parts?: components["schemas"]["PlaceLogEntry"]["parts"] }, language: Language, speaker: HTMLElement = coloredName(entry.name, entry.color)): HTMLLIElement {
  const item = document.createElement("li");
  const time = document.createElement("time");
  time.dateTime = entry.occurred_at;
  const at = new Date(entry.occurred_at);
  time.textContent = at.toDateString() === new Date().toDateString() ? at.toLocaleTimeString(language, { timeStyle: "short" }) : at.toLocaleString(language);
  const text = playerText(entry.parts?.length ? "" : entry.text);
  for (const { kind, text: words } of entry.parts ?? []) text.append(kind === "plain" ? words : Object.assign(element("span", words), { className: kind }));
  item.append(speaker, t(language, "mark.colon"), text, " ", time);
  return item;
}

/** A screenshot as it was taken: its title, who was there and the last log lines, in one frame. */
export function screenshot(capture: components["schemas"]["ScreenshotCapture"], language: Language): HTMLElement {
  const title = document.createElement("p");
  title.append(...phraseWith(t(language, "screenshots.title"), capture.title));
  const members = document.createElement("ul");
  members.className = "plain row";
  members.append(...capture.members.map((member) => {
    const item = characterItem(member);
    item.append(playerText(member.name));
    return item;
  }));
  const logs = document.createElement("ul");
  logs.className = "screenshot-log lines";
  logs.append(...capture.logs.map((log) => logLine(log, language)));
  const frame = document.createElement("div");
  frame.className = "shot";
  frame.append(title, members, logs);
  return frame;
}

function entry(character: Character): HTMLLIElement {
  const item = characterItem(character);
  const name = playerText(character.name);
  name.className = "name";
  const link = document.createElement("a"); // the list links each name to its trajectory (system.cgi:1404)
  link.href = `#player/${character.id}`;
  link.append(name);
  item.append(link);
  if (character.guild_name) item.append("＠", playerText(character.guild_name));
  if (character.login_message) item.append("＠", playerText(character.login_message));
  return item;
}

export function renderPresence(state: PresenceState, language: Language): void {
  const status = document.getElementById("online-status")!;
  const list = document.getElementById("online-list")!;
  const count = document.getElementById("online-count")!;
  list.replaceChildren();
  count.textContent = "";
  status.classList.toggle("error", state.kind === "failed");
  switch (state.kind) {
    case "loading":
      status.textContent = t(language, "online.loading");
      return;
    case "failed":
      status.textContent = `${t(language, "error.load")} ${translate(language, state.errorKey, t(language, "error.unknown"))}`;
      return;
    case "loaded": {
      const { characters, online_count } = state.observation;
      status.textContent = characters.length === 0 ? t(language, "online.empty") : "";
      list.append(...characters.map(entry));
      count.textContent = t(language, "online.count", { count: online_count });
    }
  }
}
