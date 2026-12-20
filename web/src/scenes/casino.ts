import type { SceneAt } from "../api/client";
import type { components } from "../api/schema.gen";
import { element } from "../dom";
import { t, translate, type Language } from "../i18n";
import { playerText } from "../presence";
import { facts } from "./facilities";
import type { Entry, SceneView } from "./index";
import { table } from "./records";

type Schemas = components["schemas"];
type Room = Schemas["CasinoRoomSummary"];

const coins = (amount: number, language: Language) => t(language, "unit.coin", { price: amount });
const wallet = ({ menu }: { menu: Schemas["CasinoMenu"] }, language: Language) =>
  facts(t(language, "fact.coins", { coins: menu.coins }), t(language, "fact.coinRate", { gold: menu.gold_per_coin }));

/** A room as the original's list prints it: name, game, speed, stake, seats and participants (casino.cgi casino_html). */
function terms(room: Room, language: Language): string {
  return [
    room.name,
    t(language, `game_type.${room.game_type}`),
    t(language, `speed.${room.speed}`),
    t(language, room.game_type === "doppel" ? "fact.wager" : "fact.rate", { coins: room.rate }),
    t(language, "play.roomMembers", { members: room.participant_count, max: room.max_players }),
    room.status === "in_progress" && t(language, "fact.inProgress"),
    !room.allow_spectators && t(language, "play.closed"),
    room.member_names.join(" / "),
  ]
    .filter(Boolean)
    .join(" ");
}

export const lobby: SceneView<SceneAt<"facility", "casino">> = {
  bound: ["scene_select", "casino_slot"],
  controls: ({ data }, { language, choices }) => [
    ...wallet(data, language),
    choices("casino_slot", data.menu.slot_bet_rates.map((bet) => [coins(bet, language), { bet }])),
    choices("scene_select", data.rooms.map((room) => [terms(room, language), room.select_params])),
  ],
};

/** A chosen room: ＠さんか while a seat is free, ＠けんがく where visitors are allowed. */
export const selected: SceneView<SceneAt<"subject", "casino">> = {
  bound: ["casino_room_join", "casino_room_spectate"],
  controls({ data }, { language, choices }) {
    const { room } = data;
    const entry: Entry = room.has_password ? [terms(room, language), {}, room.name] : [terms(room, language), {}];
    return [
      ...wallet(data, language),
      room.participant_count < room.max_players ? choices("casino_room_join", [entry]) : undefined,
      data.spectate_params ? choices("casino_room_spectate", [entry]) : undefined,
    ];
  },
};

/** The table itself. The server hides what the viewer may not see. */
export const casinoRoom: SceneView<SceneAt<"activity", "casino">> = {
  status: ({ data }, language) => (data.casino ? [[t(language, "param.coins"), String(data.casino.coins)]] : []),
  details({ data }, language) {
    if (!data.casino) return [];
    const { room, members } = data.casino.view;
    const doppel = room.game_type === "doppel";
    const name = (id: string) => members.find((m) => m.character_id === id)?.character_name;
    const declared = (m: (typeof members)[number]) => {
      if (m.is_spectator) return t(language, "fact.spectating");
      if (m.action) return translate(language, `action.${m.action}`, m.action);
      return room.round > 0 ? t(language, "fact.undecided") : "";
    };
    const rows = members.map((m) => [m.character_name ?? "", m.character_id === room.leader_character_id ? "★" : "", declared(m), m.card_display]);
    const winners = (room.winner_character_ids ?? []).map(name).filter((winner) => winner !== undefined);
    const result = element("p");
    if (winners.length) result.append(t(language, "fact.casinoWinners"), t(language, "mark.colon"), ...winners.flatMap((winner, i) => [i ? " / " : "", playerText(winner)]));
    return [
      ...facts(
        t(language, `game_type.${room.game_type}`),
        t(language, `speed.${room.speed}`),
        t(language, doppel ? "fact.wager" : "fact.rate", { coins: room.rate }),
        !doppel && t(language, "fact.currentRate", { coins: room.current_bet, max: room.max_bet }),
        room.round > 0 && t(language, "fact.pot", { coins: room.pot }),
      ),
      table(room.round > 0 ? t(language, "fact.round", { round: room.round }) : t(language, "fact.beforeGame"), ["record.name", "record.leader", "record.declared", "record.card"], rows, language),
      ...(winners.length ? [result] : []),
    ];
  },
};
