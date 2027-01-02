import type { SceneAt } from "../api/client";
import type { components } from "../api/schema.gen";
import { element } from "../dom";
import { t, translate, type Language, type MessageKey } from "../i18n";
import { art, facing } from "../images";
import { coloredName, phraseWith, playerText, whoButton } from "../presence";
import type { SceneView } from "./index";

type Schemas = components["schemas"];
type Character = Schemas["CharacterSnapshot"];
type Vitality = Schemas["RunVitalityView"];
type Facts = Pick<Schemas["SpectatedRunView"], "mode" | "field" | "pvp" | "gvg" | "dungeon">;
type Member = Pick<Schemas["RunActorView"], "name" | "hp" | "max_hp" | "hp_percent" | "face" | "status" | "temporary" | "extended" | "extended_turns" | "tension" | "curse"> & { fallen?: boolean };

/** Moves what a cell says onto a dark ground above the picture. */
export function plate(cell: HTMLElement, picture?: HTMLElement): HTMLElement {
  const words = element("span");
  words.className = "plate";
  words.append(...cell.childNodes);
  cell.append(words, ...(picture ? [picture] : []));
  return cell;
}

/** A member as the battle screen prints it: name, HP with its gauge, the states or tension, and the picture. The whole cell is pressed, except in a Replay. */
export function memberItem(m: Member, shade: string, language: Language, cell?: HTMLElement, picture?: HTMLElement): HTMLElement {
  const item = element("li");
  if (!cell) {
    cell = element("div");
    cell.append(coloredName(m.name, shade));
  }
  cell.classList.add("fighter");
  if (m.hp !== undefined) cell.dataset.hp = String(m.hp); // what the next drawing is compared with
  const fallen = m.fallen || m.hp === 0;
  cell.classList.toggle("fallen", fallen);
  const gauge = Object.assign(element("meter"), { max: 100, value: m.hp_percent });
  gauge.setAttribute("aria-label", t(language, "play.percent", { percent: m.hp_percent })); // the only reading of a hidden HP
  const extended = m.extended && translate(language, `effect.${m.extended}`, m.extended);
  const states = [
    fallen && t(language, "play.fallen"),
    m.face,
    m.status && translate(language, `status.${m.status}`, m.status),
    m.temporary && translate(language, `effect.${m.temporary}`, m.temporary),
    extended && t(language, "play.extended", { effect: extended, turns: m.extended_turns ?? 0 }),
    m.curse && t(language, "play.cursed", { left: m.curse }),
    m.tension && translate(language, `tension.${m.tension}`, ""),
  ].filter(Boolean);
  cell.append(" ", element("span", t(language, "play.hp", { hp: m.hp ?? "???", max: m.max_hp ?? "???" })), " ", gauge, element("span", states.join(" ")));
  item.append(plate(cell, picture));
  return item;
}

function roster(room: { actors: Schemas["RunActorView"][]; boxes?: Schemas["RunBoxView"][]; run_id?: string; round?: number } | undefined, language: Language) {
  if (!room) return undefined;
  const actors = (enemy: boolean) => room.actors.filter((a) => a.enemy === enemy).map((a) => memberItem(a, a.team_id, language, whoButton(a.name, a.team_id, enemy ? "foe" : a.npc ? "npc" : "player", a.id), facing(a, enemy)));
  const boxes = (room.boxes ?? []).map((b) => {
    const item = element("li");
    const cell = whoButton(b.name, "", "box", b.id);
    cell.classList.add("fighter");
    if (b.item_name) cell.append(t(language, "mark.colon"), playerText(b.item_name));
    item.append(plate(cell, art(b)));
    return item;
  });
  return { foes: [...actors(true), ...boxes], members: actors(false), battle: room.run_id && `${room.run_id} ${room.round}` };
}

/** What the viewer of a match has to do next, as the server tells how it stands. */
function guidance({ pvp, gvg }: Facts, language: Language, hp: number | undefined): HTMLElement[] {
  const { state, winner } = pvp ?? gvg ?? {};
  const key = state === "fighting" ? hp === 0 && "play.match.fallen" : state && (`play.match.${state}` as const);
  if (!key) return [];
  const told = Object.assign(element("p"), { className: "notice" });
  told.append(...phraseWith(t(language, key), winner ? translate(language, `team_color.${pvp ? winner.team_id : ""}`, winner.name) : ""));
  return [told];
}

/** The battle header's facts beyond the status every scene shows; a spectator has none of its own. */
function header({ mode }: Facts, language: Language, own?: { character: Character; vitality?: Vitality }): [string, string][] {
  const rows: [string, string | undefined][] = [[t(language, "play.mode"), mode && t(language, `mode.${mode}`)]];
  if (own) {
    const { character: c, vitality: v } = own;
    const sp = (job: string) => t(language, "play.sp", { job });
    rows.push(
      [sp(c.job_name), String(c.sp)],
      [sp(c.old_job_name ?? ""), c.old_job_name && String(c.old_sp ?? 0)],
      [t(language, "stat.cmp"), v && `${v.cmp} / ${v.max_cmp}`],
      [t(language, "play.gems"), v?.gems.join(" / ")],
      [t(language, "play.cmpTurns"), v?.cmp_turns === undefined ? undefined : t(language, "play.turns", { turns: v.cmp_turns })],
      [t(language, "stat.tired"), t(language, "play.percent", { percent: c.tired })],
    );
  }
  return rows.filter((row): row is [string, string] => Boolean(row[1]));
}

/** The field in effect, the match's standing and the viewer's ちず. */
function standing({ field, dungeon, pvp, gvg }: Facts, language: Language): HTMLElement[] {
  const nodes: HTMLElement[] = [];
  const fact = (term: MessageKey, value: string) => nodes.push(element("p", `${t(language, term)}${t(language, "mark.colon")}${value}`));
  if (field?.id) {
    const name = translate(language, `battle_field.${field.id}`, field.id);
    fact("play.battleField", field.turns ? t(language, "play.fieldTurns", { field: name, turns: field.turns }) : name);
  }
  if (field?.anti_turns) fact("play.antiField", t(language, "play.turns", { turns: field.anti_turns }));
  const match = pvp ?? gvg;
  if (match?.wins.length) {
    const list = Object.assign(element("ul"), { className: "plain row" });
    list.setAttribute("aria-label", t(language, "play.tally"));
    list.append(
      element("li", t(language, "play.tally")),
      ...match.wins.map(({ team_id, name, wins }) => {
        const item = element("li");
        item.append(coloredName(translate(language, `team_color.${pvp ? team_id : ""}`, name), team_id), t(language, "mark.colon"), t(language, "play.wins", { wins }));
        return item;
      }),
    );
    nodes.push(list);
  }
  if (dungeon?.map) {
    const map = Object.assign(element("pre", dungeon.map.formatted), { className: "map" });
    map.style.setProperty("--cells", String(2 * dungeon.map.radius + 1));
    map.setAttribute("aria-label", t(language, "play.map"));
    map.setAttribute("role", "group");
    nodes.push(map);
  }
  return nodes;
}

/** The owned run. */
export const run: SceneView<SceneAt<"activity", "adventure">> = {
  first: ["run_operation", "run_chest"],
  // What everyone can always do keeps its place; the skills after it come and go with the MP.
  each: { run_operation: ["attack", "defend", "tension", "tool"] },
  abreast: ["west", "north", "south", "east"],
  // With chests and no foe there is nothing to fight.
  now: ({ data: { run } }) => (run?.boxes.some((b) => !b.opened_by && !b.defeated) && !run.actors.some((a) => a.enemy) ? "run_chest" : undefined),
  roster: ({ data }, language) => roster(data.run, language),
  sides: ({ data }) => ([["play.foes", true], ["play.allies", false]] as const).map(([label, enemy]) => [label, (data.run?.actors ?? []).filter((a) => a.enemy === enemy).map((a) => a.id)]),
  status: ({ data }, language, character) => (data.run ? header(data.run, language, { character, vitality: data.run.self_vitality }) : []),
  standing: ({ data }, language) => (data.run ? [...guidance(data.run, language, data.run.self_vitality?.hp), ...standing(data.run, language)] : []),
  // The server takes かいし only between the rounds of a match.
  idle: ({ data: { run } }) => (["fighting", "finished", "limit"].includes((run?.pvp ?? run?.gvg)?.state ?? "") ? ["start"] : []),
  // What an operation costs follows its name.
  rowDetail(row, _price, language) {
    const { mp_cost } = row as Partial<Schemas["RunOperationView"]>;
    return mp_cost ? t(language, "play.mp", { mp: mp_cost }) : undefined;
  },
  // A match goes on although the fallen are not among its actors.
  shared: ({ data: { run } }, { id }) => run !== undefined && (run.pvp !== undefined || run.gvg !== undefined || run.actors.some((a) => !a.npc && a.id !== id)),
  // A run paces its members by its own interval, measured on the server clock.
  wait: ({ data }) => (data.run ? (Date.parse(data.run.ready_at) - Date.parse(data.run.server_time)) / 1000 : 0),
  // The character's own vitality is written back on exit.
  vitality: ({ data }) => data.run?.self_vitality,
};

/** The waiting room before a run. */
const waiting = <L extends "party" | "pvp" | "gvg">(location: L): SceneView<SceneAt<"activity", L>> => {
  const room = ({ data }: SceneAt<"activity", L>) => (data as Schemas["ActivitySceneData"])[location];
  return {
    first: [...(location === "party" ? ["party_start", "challenge_party_start", "dungeon_party_start"] : [`${location}_start`, `${location}_team`]), `${location}_invite`],
    roster: (scene, language) => roster(room(scene), language),
    status(scene, language, character) {
      const own = room(scene);
      return own ? header(own, language, { character, vitality: own.self_vitality }) : [];
    },
    shared: () => true,
    vitality: (scene) => room(scene)?.self_vitality,
  };
};
export const party = waiting("party");
export const pvp = waiting("pvp");
export const gvg = waiting("gvg");

/** A room watched through ＠けんがく, started or waiting. */
export const spectate: SceneView<SceneAt<"subject", "spectate">> = {
  shared: () => true,
  roster: ({ data }, language) => roster(data.run ?? data.lobby, language),
  status: ({ data }, language) => header(data.run ?? data.lobby ?? {}, language),
  standing: ({ data }, language) => standing(data.run ?? {}, language),
};
