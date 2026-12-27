import type { SceneAt } from "../api/client";
import { element } from "../dom";
import { t, translate, type Language } from "../i18n";
import type { Entry, SceneView } from "./index";

type Row = { name: string; mode?: string; need_join?: string; member_names: string[]; max_members: number; has_password: boolean };

/** A quest-list row as the original prints it: name, mode, place, members/capacity, join condition and the members. */
function roomText(language: Language, row: Row, place: string, members = row.member_names.length): string {
  return [row.name, row.mode && translate(language, `mode.${row.mode}`, row.mode), place, t(language, "play.roomMembers", { members, max: row.max_members }), row.need_join && translate(language, `need_join.${row.need_join}`, row.need_join), row.member_names.join(" / ")].filter(Boolean).join(" ");
}
const roomEntry = (row: Row, text: string, params: Record<string, unknown>): Entry => (row.has_password ? [text, params, row.name] : [text, params]);

type Data = SceneAt<"facility", "quest">["data"];
/** How each kind of row is printed. */
function texts(language: Language) {
  const bet = (amount?: number) => (amount === undefined ? "" : t(language, "play.bet", { bet: amount }));
  const party = (p: Data["parties"][number]) => roomText(language, p, p.stage_name, p.current_members);
  const arena = (r: Data["arenas"][number]) => roomText(language, r, bet(r.bet), r.current_members);
  const guild = (r: Data["guild_battles"][number]) => roomText(language, r, "", r.current_members);
  const started = (r: Data["runs"][number]) => roomText(language, r, bet(r.bet) || r.stage_name);
  const sealed = (r: Data["sealing_rooms"][number]) => roomText(language, r, "");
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
      choices("scene_select", data.parties.flatMap((p) => (p.select_params ? [[party(p), p.select_params] satisfies Entry] : []))),
      choices("pvp_join", data.arenas.flatMap((r) => (r.join_params ? [roomEntry(r, arena(r), r.join_params)] : []))),
      choices("gvg_join", data.guild_battles.flatMap((r) => (r.join_params ? [roomEntry(r, guild(r), r.join_params)] : []))),
      choices("sealing_join", data.sealing_rooms.flatMap((r) => (r.join_params ? [[sealed(r), r.join_params] satisfies Entry] : []))),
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
    closedList.append(...closed.map((text) => element("li", `${text} ${t(language, "play.closed")}`)));
    return closed.length ? [closedList] : [];
  },
};
