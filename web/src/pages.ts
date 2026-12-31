import { isPlaying, isSignedIn } from "./account";
import type { Failure } from "./api/client";
import { byId, element } from "./dom";
import { t, translate, type Language } from "./i18n";
import { openMenu } from "./play";
import { pages, type Opened, type Page } from "./public-pages";

// The original's public side-menu pages (_side_menu.cgi), addressed by the URL fragment so that
// following a link keeps the in-memory session and the browser's Back button works.

type Route = { name: string; page: Page; tab: string };
type State = { kind: "loading" } | Opened | Failure;

let route: Route | undefined;
let offset = 0;
let state: State = { kind: "loading" };
let generation = 0; // a newer read or another page discards the ones before it
let drawn: { state: State; language: Language } | undefined;
let focused = ""; // the control whose use is redrawing the content it sits in
let render = (): void => {};

/** The page the fragment names; anything unknown is the top page. */
function parse(): Route | undefined {
  const [name = "", tab = ""] = location.hash.slice(1).split("/");
  if (!Object.hasOwn(pages, name)) return undefined;
  const page = pages[name]!;
  return { name, page, tab: page.tabs && !Object.hasOwn(page.tabs, tab) ? Object.keys(page.tabs)[0]! : tab };
}

async function open(at: number): Promise<void> {
  const current = ++generation;
  const { page, tab } = route!;
  offset = at;
  state = { kind: "loading" };
  render();
  const result = await page.open(tab, at);
  if (current !== generation) return;
  state = result;
  render();
}

/** The fragment selects the page; leaving the pages signed out rereads the top page, as returning to it did. */
export function initPages(onRender: () => void, refreshTop: () => Promise<void>): void {
  render = onRender;
  const navigate = () => {
    generation++;
    const left = route?.name;
    route = parse();
    if (route?.name !== left) scrollTo(0, 0);
    if (route) void open(0);
    else render();
  };
  addEventListener("hashchange", () => {
    navigate();
    if (!route && !isSignedIn()) void refreshTop();
  });
  byId("page-retry").addEventListener("click", () => void open(offset));
  for (const [id, way] of [["page-next", "next"], ["page-previous", "previous"]] as const) {
    byId(id).addEventListener("click", () => {
      if ("draw" in state) void open(state[way] ?? 0);
    });
  }
  navigate();
}

export function renderPages(language: Language): void {
  const inPlay = !route && isPlaying();
  document.body.classList.toggle("in-play", inPlay);
  // The language and the public pages are in the play screen's menu while it fills the window; the pages around play introduce them below what they are about.
  const tools = inPlay ? "play-tools" : "site-tools";
  for (const [id, parent] of [["language", tools], ["menu", !route && !inPlay ? "directory" : tools]] as const) {
    const node = byId(id);
    if (node.parentElement === byId(parent)) continue;
    const active = document.activeElement as HTMLElement | null;
    byId(parent).append(node);
    if (node.contains(active)) active!.focus();
    openMenu(false);
  }
  byId("game").hidden = route !== undefined;
  byId("page").hidden = route === undefined;
  byId("menu-top").textContent = t(language, isPlaying() ? "menu.play" : isSignedIn() ? "menu.registered" : "menu.top");
  for (const link of document.querySelectorAll("#menu a")) {
    if (link.getAttribute("href") === `#${route?.name ?? ""}`) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  }
  document.title = [route && t(language, route.page.title), t(language, "title")].filter(Boolean).join(" - ");
  if (!route) {
    drawn = undefined;
    return byId("page-content").replaceChildren();
  }
  // Other views render often; redrawing only what changed keeps the focus on a tab.
  if (drawn?.state === state && drawn.language === language) return;
  drawn = { state, language };
  const { name, page, tab } = route;
  byId("page-heading").textContent = t(language, page.title);
  byId("page-tabs").replaceChildren(
    ...Object.entries(page.tabs ?? {}).map(([key, label]) => {
      const link = element("a", t(language, label));
      link.href = `#${name}/${key}`;
      if (key === tab) link.setAttribute("aria-current", "page");
      return link;
    }),
  );
  const failure = "key" in state ? state : undefined;
  const status = byId("page-status");
  status.classList.toggle("error", failure !== undefined);
  status.textContent =
    failure ? `${t(language, "page.failed")} ${translate(language, failure.key, t(language, "error.unknown"))}`
    : "kind" in state ? t(language, "online.loading")
    : "";
  const shown = "draw" in state ? state : undefined;
  const content = byId("page-content");
  if (content.contains(document.activeElement)) focused = document.activeElement!.id;
  content.replaceChildren(...(shown?.draw(language) ?? []));
  if (shown) {
    if (focused && document.activeElement === document.body) document.getElementById(focused)?.focus();
    focused = "";
  }
  byId("page-retry").hidden = !failure;
  byId("page-next").hidden = shown?.next === undefined;
  byId("page-previous").hidden = shown?.previous === undefined;
}
