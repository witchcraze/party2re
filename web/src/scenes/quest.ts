import type { SceneAt } from "../api/client";
import { element } from "../dom";
import { t, translate, type Language, type MessageKey } from "../i18n";
import { marks, pace } from "../images";
import type { Entry, SceneView } from "./index";

type Row = { name: string; speed: number; mode?: string; need_join?: string; member_names: string[]; max_members: number; has_password: boolean };

type State = "waiting" | "full" | "playing" | "vs_king";
type Kind = "normal" | "dungeon" | "challenge" | "arena" | "guild";
type Shown = { text: string; marks: string[] };

/** A quest-list row as the original prints it: its state, name, pace, mode, kind and place, members/capacity, join condition and the members. The marks stand before the words that say the same. */
function roomText(language: Language, row: Row, state: State, kind: Kind, place: string, members = row.member_names.length): Shown {
  const word = (name: string) => t(language, `room.${name}` as MessageKey);
  const text = [word(state), row.name, t(language, `speed.${row.speed}` as MessageKey), row.mode && translate(language, `mode.${row.mode}`, row.mode), kind !== "normal" && word(kind), place, t(language, "play.roomMembers", { members, max: row.max_members }), row.need_join && translate(language, `need_join.${row.need_join}`, row.need_join), row.member_names.join(" / ")].filter(Boolean).join(" ");
  return { text, marks: [state, pace(row.speed), ...(row.mode ? [`mode_${row.mode}`] : []), ...(kind === "normal" ? [] : [kind])] };
}
const roomEntry = (row: Row, { text, marks }: Shown, params: Record<string, unknown>): Entry => [text, params, row.has_password ? row.name : undefined, marks];

type Data = SceneAt<"facility", "quest">["data"];
/** How each kind of row is printed. */
function texts(language: Language) {
  const bet = (amount?: number) => (amount === undefined ? "" : t(language, "play.bet", { bet: amount }));
  const waiting = (r: { current_members: number; max_members: number }): State => (r.current_members < r.max_members ? "waiting" : "full");
  const kinds: Record<string, Kind> = { dungeon: "dungeon", challenge: "challenge", pvp: "arena", gvg: "guild" };
  const party = (p: Data["parties"][number]) => roomText(language, p, waiting(p), kinds[p.kind ?? ""] ?? "normal", p.stage_name, p.current_members);
  const arena = (r: Data["arenas"][number]) => roomText(language, r, waiting(r), "arena", bet(r.bet), r.current_members);
  const guild = (r: Data["guild_battles"][number]) => roomText(language, r, waiting(r), "guild", "", r.current_members);
  const started = (r: Data["runs"][number]) => roomText(language, r, "playing", kinds[r.kind] ?? "normal", bet(r.bet) || r.stage_name);
  const sealed = (r: Data["sealing_rooms"][number]) => roomText(language, r, "vs_king", "normal", "");
  return { party, arena, guild, started, sealed };
}

export const questBoard: SceneView<SceneAt<"facility", "quest">> = {
  bound: ["scene_select", "pvp_join", "gvg_join", "sealing_join", "run_spectate"],
  controls({ data }, { language, choices }) {
    const { party, arena, guild, started, sealed } = texts(language);
    const watched = [
      ...data.parties.flatMap((p) => (p.spectate_params ? [roomEntry(p, party(p), p.spectate_params)] : [])),
      ...data.arenas.flatMap((r) => (r.spectate_params ? [roomEntry(r, arena(r), r.spectate_params)] : [])),
      ...data.guild_battles.flatMap((r) => (r.spectate_params ? [roomEntry(r, guild(r), r.spectate_params)] : [])),
      ...data.runs.flatMap((r) => (r.spectate_params ? [roomEntry(r, started(r), r.spectate_params)] : [])),
      ...data.sealing_rooms.flatMap((r) => (r.spectate_params ? [roomEntry(r, sealed(r), r.spectate_params)] : [])),
    ];
    // Each waiting lobby is selected by its row, as the original's list offers ＠さんか per party; joining follows on the selected lobby.
    return [
      choices("scene_select", data.parties.flatMap((p) => (p.select_params ? [[party(p).text, p.select_params, undefined, party(p).marks] satisfies Entry] : []))),
      choices("pvp_join", data.arenas.flatMap((r) => (r.join_params ? [roomEntry(r, arena(r), r.join_params)] : []))),
      choices("gvg_join", data.guild_battles.flatMap((r) => (r.join_params ? [roomEntry(r, guild(r), r.join_params)] : []))),
      choices("sealing_join", data.sealing_rooms.flatMap((r) => (r.join_params ? [[sealed(r).text, r.join_params, undefined, sealed(r).marks] satisfies Entry] : []))),
      choices("run_spectate", watched),
    ];
  },
  details({ data }, language) {
    const { party, arena, guild, started, sealed } = texts(language);
    // The original still lists a room closed to visitors, marked 見学×.
    const closed = [
      ...data.parties.filter((p) => !p.select_params && !p.spectate_params).map(party),
      ...data.arenas.filter((r) => !r.join_params && !r.spectate_params).map(arena),
      ...data.guild_battles.filter((r) => !r.join_params && !r.spectate_params).map(guild),
      ...data.runs.filter((r) => !r.spectate_params).map(started),
      ...data.sealing_rooms.filter((r) => !r.join_params && !r.spectate_params).map(sealed),
    ];
    const closedList = element("ul");
    closedList.append(...closed.map(({ text, marks: names }) => {
      const item = element("li");
      item.append(...marks(names), `${text} ${t(language, "play.closed")}`);
      return item;
    }));
    return closed.length ? [closedList] : [];
  },
};
