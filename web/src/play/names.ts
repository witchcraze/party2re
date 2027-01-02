import { byId, element, fill, markCut } from "../dom";
import { t } from "../i18n";
import type { SceneView } from "../scenes";
import { box, isGrave, pressRow, replaceable, rowButton, sentByRow, unpressable, write } from "./box";
import { basis, choices, control, destinations, drawnControl, eachValue, folded, goodsTable, keep, previousPage, underLabel } from "./controls";
import { button } from "./fields";
import { actionLabel, inputsOf, unlisted } from "./inputs";
import { type Action, type Context, play, sending, sources, type Tab } from "./state";

/** Opens a command by its name, which is also written where one choice from the list completes it. */
function pressTab(tab: Tab): void {
  if (tab.act) return tab.act();
  show(tab.key);
  if (!replaceable()) return;
  const action = tab.key === "more" || tab.key.startsWith("＠") ? undefined : tab.actions[0]; // these are no one command
  const offer = action && play.commandsHere.find((o) => sources.get(o) === action && !Object.keys(o.fixed).length && o.slots?.({}).length === 1);
  const text = offer ? `＠${offer.names[0]}>` : "";
  play.pressed = text;
  play.opening = offer ? { key: tab.key, text } : undefined;
  write(text, offer && { text, offer, params: {} });
  if (offer && !matchMedia("(pointer: coarse)").matches) box().focus();
}

/** Shows one command's controls, or the place's facts alone. */
export function show(key: string | undefined): void {
  const moved = play.open !== key;
  play.open = key;
  if (play.opening?.key !== key) play.opening = undefined;
  const tab = play.tabs.find((t) => t.key === key);
  const aside = key === "move" || key === "more"; // not what the place itself is about
  const panel = byId("actions");
  fill(panel, [...(aside ? [] : play.facts), ...(tab?.nodes ?? []), ...(aside ? [] : play.pager)]);
  for (const name of byId("names").querySelectorAll<HTMLElement>("[aria-pressed]")) {
    name.setAttribute("aria-pressed", String(name.dataset.tab === key));
    if (moved && name.dataset.tab === key) name.scrollIntoView({ block: "nearest", inline: "nearest" });
  }
  byId("scene-details").hidden = aside;
  byId("commands").classList.toggle("more", key === "more");
  for (const node of panel.querySelectorAll("button")) node.disabled = unpressable(node);
  if (moved) byId("commands").scrollTop = 0;
}

/** The menu takes the commands' place, and on a phone the whole middle of the screen. */
export function openMenu(open: boolean): void {
  byId("play-menu").hidden = !open;
  byId("playing").classList.toggle("menu-open", open);
  byId("menu-toggle").setAttribute("aria-expanded", String(open));
}

// What can be done anywhere. Everything not named here or in moves is the place's own; choosing one product is not, as it shows nothing its list lacks.
const asides = ["npc_talk", "npc_inspect", "place_whisper", "player_inspect", "place_screenshot", "rescue_request"];
const isAside = (a: Action) => asides.includes(a.action) || (a.action === "scene_select" && a.params_template?.target_kind === "item");
const moves = ["scene_back", "scene_enter", "scene_home"];

/** Battle and Casino rooms replace the original's basic commands, for a spectator too; a sleeper keeps the logout button. */
export const mayLeave = ({ kind, location_id }: Context["scene"]) => location_id !== "spectate" && (kind !== "activity" || location_id === "sleep");

/** Draws the command names, the place's own first, with what each one opens. A command this client does not know is the place's own. */
export function drawNames(scene: Context["scene"], view: SceneView, actions: Action[], extra: Action | undefined): void {
  const bound = new Map<string, HTMLElement>(); // the lists that the scene draws itself
  const way = (destination: string, text: string) => {
    const enter = actions.find((a) => a.action === "scene_enter");
    if (!enter || !inputsOf(enter, {}).some((input) => input.choices?.some(({ value }) => value === destination))) return undefined;
    const told = Object.assign(element("p"), { className: "notice" });
    told.append(rowButton(enter, { destination }, text));
    return told;
  };
  const rows = view.controls?.(scene, { language: play.language, choices: (id, entries) => choices(bound, id, entries), way }) ?? [];
  const tired = scene.support.actions.find((a) => a.blocked_by)?.blocked_by;
  play.facts = tired ? [element("p", t(play.language, `play.rest.${tired}`))] : [];
  play.facts.push(...rows.filter((node) => node !== undefined && ![...bound.values()].includes(node)) as HTMLElement[]);
  const find = (id: string) => actions.find((a) => a !== extra && a.action === id);
  const goods = view.goods && find(view.goods.one) ? view.goods : undefined;
  const plain = (action: Action) => !bound.has(action.action) && !view.bound?.includes(action.action) && inputsOf(action, {}).every((i) => !i.required && unlisted(i));
  const act = (action: Action) => () => pressRow(action, {}, actionLabel(action));
  const nodesOf = (action: Action) => {
    if (goods?.one === action.action) {
      const many = find(goods.many);
      return [keep(`${many?.action ?? action.action} goods`, [basis(action), many && basis(many)], () => goodsTable(action, many, goods.columns))];
    }
    const leading = view.each?.[action.action];
    if (leading) return eachValue(action, leading, view.idle?.(scene) ?? [], view.abreast ?? []);
    return [bound.get(action.action), view.bound?.includes(action.action) ? undefined : drawnControl(action, action === extra)];
  };
  const drawn = (nodes: (HTMLElement | undefined)[]) => nodes.filter((node) => node !== undefined);

  const hidden = ["place_say", "presence_enter", "presence_refresh", "scene_page", ...(goods ? [goods.many] : [])];
  const isMove = ({ action }: Action) => moves.includes(action) && !bound.has(action); // a district's houses are its own
  const now = view.now?.(scene);
  const first = (action: Action) => (action.action === now ? -1 : view.first?.includes(action.action) ? view.first.indexOf(action.action) : (view.first?.length ?? 0));
  const own = actions
    .filter((a) => a === extra || !(hidden.includes(a.action) || isMove(a) || isAside(a)))
    .sort((a, b) => first(a) - first(b))
    .flatMap((action): Tab[] => {
      const key = action === extra ? `${action.action}+` : action.action;
      const several = goods?.one === action.action ? find(goods.many) : undefined;
      if (plain(action)) return [{ key, text: "", actions: [action], nodes: [], act: act(action) }];
      const nodes = drawn(nodesOf(action));
      return nodes.length ? [{ key, text: "", actions: several ? [action, several] : [action], nodes }] : [];
    });
  // The Japanese names are the ＠ names; commands that share one stand under it together, each by its label.
  const verbOf = ({ actions: [action] }: Tab) => (play.language === "ja" && action !== extra && !action!.verb.includes("{") ? action!.verb : "");
  const named = own.flatMap((tab): Tab[] => {
    const verb = verbOf(tab);
    const alike = verb ? own.filter((other) => verbOf(other) === verb) : [tab];
    if (alike.length === 1) return [{ ...tab, text: verb || actionLabel(tab.actions[0]!) }];
    if (tab !== alike[0]) return [];
    const [main = [], ...others] = alike.map(underLabel);
    // An opened form comes after the other labels, which would be out of sight below it.
    const nodes = (main[0] instanceof HTMLDetailsElement ? [...others, main] : [main, ...others]).flat();
    return [{ key: `＠${verb}`, text: verb, actions: alike.flatMap(({ actions }) => actions), nodes }];
  });

  const going = moves.flatMap((id) => find(id) ?? []).filter(isMove);
  const here = scene.subject ? "" : scene.location_id;
  const [back, enter, visit] = moves.map((id) => going.find((a) => a.action === id));
  const places = enter && keep("scene_enter move", [...going.map(basis), here], (old) => destinations(enter, back, visit, here, old));
  const move = places ? [places] : drawn(going.map((action) => drawnControl(action)));
  const aside = asides.flatMap((id) => find(id) ?? []);
  const picking = actions.filter((a) => a !== extra && isAside(a) && !asides.includes(a.action)).flatMap((action) => {
    const fold = () => {
      const node = control(action);
      return node && folded(actionLabel(action), node);
    };
    return keep(`${action.action} fold`, basis(action), fold) ?? [];
  });
  play.tabs = [
    ...named,
    ...(going.length === 1 && going[0]!.action === "scene_back" ? [{ key: "move", text: actionLabel(going[0]!), actions: going, nodes: [], act: act(going[0]!) }] : move.length ? [{ key: "move", text: (play.language === "ja" && find("scene_enter")?.verb) || actionLabel(find("scene_enter") ?? going[0]!), actions: going.filter((a) => a.action === "scene_enter"), nodes: move }] : []),
  ];
  const rest = [...drawn(aside.map((action) => drawnControl(action))), ...picking];
  if (rest.length || mayLeave(scene)) play.tabs.push({ key: "more", text: t(play.language, "play.more"), actions: aside, nodes: rest });
  const next = view.bound?.includes("scene_page") ? undefined : find("scene_page");
  play.pager = drawn([previousPage(scene), next && rowButton(next, {}, actionLabel(next))]);

  const names = byId("names");
  const focused = names.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.tab : undefined;
  const strip = (some: Tab[]) => {
    const node = element("div");
    node.append(
      ...some.map((tab) => {
        const name = button(tab.text, () => pressTab(tab));
        if (tab.act) sending(name, sentByRow(tab.actions[0]!, {}));
        name.dataset.tab = tab.key;
        name.classList.toggle("grave", tab.key !== "more" && tab.actions.length > 0 && tab.actions.every(isGrave));
        if (!tab.act) {
          name.setAttribute("aria-pressed", "false");
          name.disabled = false; // opening sends nothing, so it never waits for a reply
        }
        return name;
      }),
    );
    return node;
  };
  names.replaceChildren(markCut(strip(named)), strip(play.tabs.slice(named.length)));
  if (focused) names.querySelector<HTMLElement>(`[data-tab="${CSS.escape(focused)}"]`)?.focus();
}
