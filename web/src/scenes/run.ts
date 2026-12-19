import type { SceneAt } from "../api/client";
import type { components } from "../api/schema.gen";
import { element } from "../dom";
import { t, translate, type Language, type MessageKey } from "../i18n";
import { coloredName, logLine, playerText } from "../presence";
import type { SceneView } from "./index";

type Schemas = components["schemas"];
type Character = Schemas["CharacterSnapshot"];
type Vitality = Schemas["RunVitalityView"];
type Facts = Pick<Schemas["SpectatedRunView"], "mode" | "field" | "pvp" | "gvg" | "dungeon">;
type Member = Pick<Schemas["RunActorView"], "name" | "hp" | "max_hp" | "hp_percent" | "face" | "status" | "temporary" | "extended" | "extended_turns" | "tension">;

/** A member as the battle screen prints it: name, HP with its gauge, and the states or tension above them. */
function memberItem(m: Member, shade: string, language: Language): HTMLElement {
  const item = element("li");
  const gauge = Object.assign(element("meter"), { max: 100, value: m.hp_percent });
  gauge.setAttribute("aria-label", t(language, "play.percent", { percent: m.hp_percent })); // the only reading of a hidden HP
  const extended = m.extended && translate(language, `effect.${m.extended}`, m.extended);
  const states = [
    m.face,
    m.status && translate(language, `status.${m.status}`, m.status),
    m.temporary && translate(language, `effect.${m.temporary}`, m.temporary),
    extended && t(language, "play.extended", { effect: extended, turns: m.extended_turns ?? 0 }),
    m.tension && translate(language, `tension.${m.tension}`, ""),
  ].filter(Boolean);
  item.append(coloredName(m.name, shade), ` ${[t(language, "play.hp", { hp: m.hp ?? "???", max: m.max_hp ?? "???" }), ...states].join(" ")} `, gauge);
  return item;
}

function roster(room: { actors: Schemas["RunActorView"][]; boxes?: Schemas["RunBoxView"][] } | undefined, language: Language) {
  if (!room) return undefined;
  const actors = (enemy: boolean) => room.actors.filter((a) => a.enemy === enemy).map((a) => memberItem(a, a.team_id, language));
  const boxes = (room.boxes ?? []).map((b) => {
    const item = element("li");
    item.append(playerText(b.name));
    if (b.item_name) item.append(t(language, "mark.colon"), playerText(b.item_name));
    return item;
  });
  return { foes: [...actors(true), ...boxes], members: actors(false) };
}

/** The battle header's facts beyond the status every scene shows; a spectator has none of its own. */
function header({ mode, field }: Facts, language: Language, own?: { character: Character; vitality?: Vitality }): [string, string][] {
  const turns = (text: string, count?: number) => (count ? t(language, "play.fieldTurns", { field: text, turns: count }) : text);
  const rows: [string, string | undefined][] = [[t(language, "play.mode"), mode && t(language, `mode.${mode}`)]];
  if (own) {
    const { character: c, vitality: v } = own;
    const sp = (id: string, name: string) => t(language, "play.sp", { job: translate(language, `job.${id}`, name) });
    rows.push(
      [sp(c.job_id, c.job_name), String(c.sp)],
      [c.old_job_id ? sp(c.old_job_id, c.old_job_name ?? c.old_job_id) : "", c.old_job_id && String(c.old_sp ?? 0)],
      [t(language, "stat.cmp"), v?.max_cmp === undefined ? undefined : `${v.cmp ?? 0} / ${v.max_cmp}`],
      [t(language, "play.gems"), v?.gems?.join(" / ")],
      [t(language, "play.cmpTurns"), v?.cmp_turns === undefined ? undefined : t(language, "play.turns", { turns: v.cmp_turns })],
      [t(language, "stat.tired"), t(language, "play.percent", { percent: c.tired })],
    );
  }
  rows.push(
    [t(language, "play.battleField"), field?.id && turns(translate(language, `battle_field.${field.id}`, field.id), field.turns)],
    [t(language, "play.antiField"), field?.anti_turns ? t(language, "play.turns", { turns: field.anti_turns }) : undefined],
  );
  return rows.filter((row): row is [string, string] => Boolean(row[1]));
}

/** The viewer's ちず and the match's standing. */
function facts({ dungeon, pvp, gvg }: Facts, language: Language): HTMLElement[] {
  const nodes: HTMLElement[] = [];
  if (dungeon?.map) nodes.push(element("h4", t(language, "play.map")), Object.assign(element("pre", dungeon.map.formatted), { className: "map" }));
  const match = pvp ?? gvg;
  if (match?.wins.length) {
    const list = element("ul");
    list.append(
      ...match.wins.map(({ team_id, name, wins }) => {
        const item = element("li");
        item.append(coloredName(translate(language, `team_color.${pvp ? team_id : ""}`, name), team_id), t(language, "mark.colon"), t(language, "play.wins", { wins }));
        return item;
      }),
    );
    nodes.push(element("h4", t(language, "play.tally")), list);
  }
  return nodes;
}

/** The owned run. */
export const run: SceneView<SceneAt<"activity", "adventure">> = {
  roster: ({ data }, language) => roster(data.run, language),
  status: ({ data }, language, character) => (data.run ? header(data.run, language, { character, vitality: data.run.self_vitality }) : []),
  details: ({ data }, language) => (data.run ? facts(data.run, language) : []),
  // What an operation costs follows its name.
  rowDetail(row, _price, language) {
    const { mp_cost } = row as Partial<Schemas["RunOperationView"]>;
    return mp_cost ? t(language, "play.mp", { mp: mp_cost }) : undefined;
  },
  // A run paces its members by its own interval, measured on the server clock.
  wait: ({ data }) => (data.run ? (Date.parse(data.run.ready_at) - Date.parse(data.run.server_time)) / 1000 : 0),
  // The character's own vitality is written back on exit.
  vitality: ({ data }) => data.run?.self_vitality,
};

/** The waiting room before a run. */
const waiting = <L extends "party" | "pvp" | "gvg">(location: L): SceneView<SceneAt<"activity", L>> => {
  const room = ({ data }: SceneAt<"activity", L>) => (data as Schemas["ActivitySceneData"])[location];
  return {
    roster: (scene, language) => roster(room(scene), language),
    status(scene, language, character) {
      const own = room(scene);
      return own ? header(own, language, { character, vitality: own.self_vitality }) : [];
    },
    vitality: (scene) => room(scene)?.self_vitality,
  };
};
export const party = waiting("party");
export const pvp = waiting("pvp");
export const gvg = waiting("gvg");

/** A room watched through ＠けんがく, started or waiting. */
export const spectate: SceneView<SceneAt<"subject", "spectate">> = {
  roster: ({ data }, language) => roster(data.run ?? data.lobby, language),
  status: ({ data }, language) => header(data.run ?? data.lobby ?? {}, language),
  details: ({ data }, language) => facts(data.run ?? {}, language),
};

/** A page of the latest personal Replay, oldest scene first. */
export const replay: SceneView<SceneAt<"facility", "replay">> = {
  details({ data }, language) {
    const { scenes, total, page } = data;
    const nodes: HTMLElement[] = data.pending ? [element("p", t(language, "replay.pending"))] : [];
    if (scenes.length === 0) return [...nodes, element("p", t(language, "replay.empty"))];
    const first = (page.offset ?? 0) + 1;
    const list = Object.assign(element("ol"), { start: first, className: "replay" });
    list.append(
      ...scenes.map((scene) => {
        const title = element("h4");
        title.append(playerText(scene.title));
        const members = element("ul");
        // The party shares one colour; the others keep the default.
        members.append(...scene.members.map((m) => memberItem(m, m.npc ? "" : (scene.color ?? ""), language)));
        const log = Object.assign(element("ul"), { className: "screenshot-log" });
        log.append(...scene.comments.map((entry) => logLine(entry, language)));
        const item = element("li");
        item.append(title, members, log);
        return item;
      }),
    );
    return [...nodes, element("p", t(language, "replay.scenes", { from: first, to: first + scenes.length - 1, total })), list];
  },
};

/** The last run command's or invitation's own result; the room log narrates the encounter itself. */
export function resultLines(result: unknown, language: Language): (string | HTMLElement)[] {
  const lines: (string | HTMLElement)[] = [];
  const data = result as Partial<Schemas["RunReceipt"] & Extract<Schemas["InviteResult"], { candidates: unknown }>> | undefined;
  const r = data?.run_id ? (data as Schemas["RunReceipt"]) : undefined;
  if (r?.blocked_by_status) lines.push(t(language, "play.blocked", { status: translate(language, `status.${r.blocked_by_status}`, r.blocked_by_status) }));
  if (r?.box) lines.push(t(language, `play.box.${r.box.delivered_to ?? "seen"}` as MessageKey, { box: r.box.name, item: r.box.item_name ?? "" }));
  for (const tame of r?.monster_tames ?? []) lines.push(tame.message);
  if (r?.disposition === "exit") {
    lines.push(t(language, "play.escaped"));
    if (r.battle_summary) {
      const s = r.battle_summary;
      const duration = s.duration_seconds > 60
        ? t(language, "play.summary.duration_min", { min: Math.floor(s.duration_seconds / 60), sec: s.duration_seconds % 60 })
        : t(language, "play.summary.duration_sec", { sec: s.duration_seconds });
      lines.push(
        t(language, "play.summary.title"),
        t(language, "play.summary.damage", { total: s.total_damage, max: s.max_damage }),
        s.defeated_monsters.length > 0
          ? t(language, "play.summary.ko_list", { count: s.ko_count, monsters: s.defeated_monsters.join(", ") })
          : t(language, "play.summary.ko", { count: s.ko_count }),
        t(language, "play.earned", { experience: s.experience, gold: s.gold, crystals: s.crystals }),
        t(language, "play.summary.duration", { duration }),
      );
    }
  }
  if (r?.delivery_notice) lines.push(r.delivery_notice);
  if (r?.replay) lines.push(t(language, `play.replay.${r.replay}`));
  // An invitation without a recipient lists who is present.
  if (data?.candidates) lines.push(data.message!, ...data.candidates.map((c) => playerText(c.name)));
  return lines;
}
