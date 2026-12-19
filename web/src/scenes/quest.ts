import type { SceneAt } from "../api/client";
import { element } from "../dom";
import { t, translate, type Language } from "../i18n";
import type { Entry, SceneView } from "./index";

type Row = { name: string; need_join?: string; member_names: string[]; max_members: number; has_password: boolean };

/** A quest-list row as the original prints it: name, place, members/capacity, join condition and the members. */
function roomText(language: Language, row: Row, place: string, members = row.member_names.length): string {
  return [row.name, place, t(language, "play.roomMembers", { members, max: row.max_members }), row.need_join && translate(language, `need_join.${row.need_join}`, row.need_join), row.member_names.join(" / ")].filter(Boolean).join(" ");
}
const roomEntry = (row: Row, text: string, params: Record<string, unknown>): Entry => (row.has_password ? [text, params, row.name] : [text, params]);

export const questBoard: SceneView<SceneAt<"facility", "quest">> = {
  bound: ["scene_select", "pvp_join", "gvg_join", "sealing_join", "run_spectate"],
  controls({ data }, { language, choices }) {
    const full = (room: { current_members: number; max_members: number }) => room.current_members >= room.max_members;
    const bet = (amount?: number) => (amount === undefined ? "" : t(language, "play.bet", { bet: amount }));
    const party = (p: (typeof data.parties)[number]) => roomText(language, p, p.stage_name, p.current_members);
    const arena = (r: (typeof data.arenas)[number]) => roomText(language, r, bet(r.bet), r.current_members);
    const guild = (r: (typeof data.guild_battles)[number]) => roomText(language, r, "", r.current_members);
    const started = (r: (typeof data.runs)[number]) => roomText(language, r, bet(r.bet) || r.stage_name);
    const sealed = (r: (typeof data.sealing_rooms)[number]) => roomText(language, r, "");
    // A full waiting room allowing visitors, and a started one, offer ＠けんがく; only a waiting room with space offers ＠さんか.
    const watched = [
      ...data.parties.filter((p) => full(p) && p.allow_spectators).map((p) => roomEntry(p, party(p), { room_id: p.id })),
      ...data.arenas.filter((r) => full(r) && r.allow_spectators).map((r) => roomEntry(r, arena(r), { room_id: r.id })),
      ...data.guild_battles.filter((r) => full(r) && r.allow_spectators).map((r) => roomEntry(r, guild(r), { room_id: r.id })),
      ...data.runs.filter((r) => r.allow_spectators).map((r) => roomEntry(r, started(r), { room_id: r.room_id })),
      ...data.sealing_rooms.flatMap((r) => (r.spectate_params ? [roomEntry(r, sealed(r), r.spectate_params)] : [])),
    ];
    // The original still lists a room closed to visitors, marked 見学×.
    const closed = [
      ...data.parties.filter((p) => full(p) && !p.allow_spectators).map(party),
      ...data.arenas.filter((r) => full(r) && !r.allow_spectators).map(arena),
      ...data.guild_battles.filter((r) => full(r) && !r.allow_spectators).map(guild),
      ...data.runs.filter((r) => !r.allow_spectators).map(started),
      ...data.sealing_rooms.filter((r) => !r.join_params && !r.spectate_params).map(sealed),
    ];
    const closedList = element("ul");
    closedList.append(...closed.map((text) => element("li", `${text} ${t(language, "play.closed")}`)));
    // Each waiting lobby is selected by its row, as the original's list offers ＠さんか per party; joining follows on the selected lobby.
    return [
      choices("scene_select", data.parties.filter((p) => !full(p)).map((p) => [party(p), p.select_params])),
      choices("pvp_join", data.arenas.filter((r) => !full(r)).map((r) => roomEntry(r, arena(r), { room_id: r.id }))),
      choices("gvg_join", data.guild_battles.filter((r) => !full(r)).map((r) => roomEntry(r, guild(r), { room_id: r.id }))),
      choices("sealing_join", data.sealing_rooms.flatMap((r) => (r.join_params ? [[sealed(r), r.join_params] satisfies Entry] : []))),
      choices("run_spectate", watched),
      closed.length ? closedList : undefined,
    ];
  },
};
