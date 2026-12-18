import { api, call } from "./api/client";
import type { components } from "./api/schema.gen";
import { t, translate, type Language, type MessageKey } from "./i18n";
import { characterItem, logLine, phraseWith, playerText } from "./presence";

type Registration = components["schemas"]["RegistrationStatus"];
type Screenshot = components["schemas"]["ScreenshotFeedEntry"];

// The entry page's capacity, retention and screenshot lines (legacy index.cgi:24-26,47-60).
let registration: { kind: "loading" } | { kind: "loaded"; data: Registration } | { kind: "failed"; errorKey: string } = { kind: "loading" };
let screenshots: Screenshot[] = [];
let total = 0;
let next = 0; // feed position of the next page; new screenshots shift it, so it can differ from the count shown
let feed: { kind: "loading" } | { kind: "idle" } | { kind: "failed"; errorKey: string } = { kind: "loading" };
let onChange = (): void => {};

const failure = (language: Language, key: MessageKey, errorKey: string) =>
  `${t(language, key)} ${translate(language, errorKey, t(language, "error.unknown"))}`;

let generation = 0; // a refresh discards reads started before it

async function loadScreenshots(limit: number): Promise<void> {
  const current = generation;
  feed = { kind: "loading" };
  onChange();
  const result = await call(() => api.GET("/screenshots", { params: { query: { limit, offset: next } } }));
  if (current !== generation) return;
  if (result.ok) {
    // Screenshots taken since the last page shift the feed, so an entry can arrive twice.
    const seen = new Set(screenshots.map((shot) => shot.id));
    screenshots = [...screenshots, ...result.data.items.filter((shot) => !seen.has(shot.id))];
    total = result.data.total;
    next = result.data.offset + result.data.items.length;
    feed = { kind: "idle" };
  } else {
    feed = { kind: "failed", errorKey: result.key };
  }
  onChange();
}

export function initNotice(render: () => void): void {
  onChange = render;
  document.getElementById("screenshots-more")!.addEventListener("click", () => void loadScreenshots(20));
}

/** Rereads the notice and the latest screenshot; the list button loads the rest a page at a time. */
export async function refreshNotice(): Promise<void> {
  const current = ++generation;
  registration = { kind: "loading" };
  screenshots = [];
  total = 0;
  next = 0;
  await Promise.all([
    call(() => api.GET("/api/v1/registration")).then((result) => {
      if (current !== generation) return;
      registration = result.ok ? { kind: "loaded", data: result.data } : { kind: "failed", errorKey: result.key };
      onChange();
    }),
    loadScreenshots(1),
  ]);
}

function screenshotItem(shot: Screenshot, language: Language): HTMLLIElement {
  const item = document.createElement("li");
  const title = document.createElement("p");
  title.append(...phraseWith(t(language, "screenshots.title"), shot.capture.title));
  const members = document.createElement("ul");
  members.className = "screenshot-members";
  members.append(...shot.capture.members.map((member) => {
    const entry = characterItem(member);
    entry.append(playerText(member.name));
    return entry;
  }));
  const logs = document.createElement("ul");
  logs.className = "screenshot-log";
  logs.append(...shot.capture.logs.map((log) => logLine(log, language)));
  item.append(title, members, logs);
  return item;
}

export function renderNotice(language: Language): void {
  const retention = document.getElementById("retention")!;
  const population = document.getElementById("population")!;
  population.classList.toggle("error", registration.kind === "failed");
  retention.hidden = true;
  population.textContent = "";
  if (registration.kind === "failed") {
    population.textContent = failure(language, "error.registration", registration.errorKey);
  } else if (registration.kind === "loaded") {
    const { registered_count: count, registration_limit: limit, inactivity_retention: kept } = registration.data;
    population.textContent = limit === null ? t(language, "registration.count", { count }) : t(language, "registration.capacity", { count, limit });
    if (kept) {
      retention.hidden = false;
      retention.textContent = t(language, "registration.retention", { days: kept.days, beginnerDays: kept.beginner_days });
    }
  }

  const status = document.getElementById("screenshots-status")!;
  status.classList.toggle("error", feed.kind === "failed");
  status.textContent =
    feed.kind === "loading" ? t(language, "online.loading")
    : feed.kind === "failed" ? failure(language, "error.screenshots", feed.errorKey)
    : screenshots.length === 0 ? t(language, "screenshots.empty")
    : "";
  document.getElementById("screenshot-feed")!.replaceChildren(...screenshots.map((shot) => screenshotItem(shot, language)));
  const more = document.getElementById("screenshots-more") as HTMLButtonElement;
  more.hidden = feed.kind === "idle" && next >= total;
  more.disabled = feed.kind === "loading";
}
