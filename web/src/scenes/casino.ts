import type { SceneAt } from "../api/client";
import type { components } from "../api/schema.gen";
import { element } from "../dom";
import { t, translate, type Language } from "../i18n";
import { art, marks, pace, pictured } from "../images";
import { playerText, whoButton } from "../presence";
import { facts } from "./facilities";
import type { Entry, SceneView } from "./index";
import { plate } from "./run";

type Schemas = components["schemas"];
type Room = Schemas["CasinoLobbyRoom"];

const coins = (amount: number, language: Language) => t(language, "unit.coin", { price: amount });
const wallet = ({ menu }: { menu: Schemas["CasinoMenu"] }, language: Language) =>
  facts(t(language, "fact.coins", { coins: menu.coins }), t(language, "fact.coinRate", { gold: menu.gold_per_coin }));

const state = (room: Room) => (room.status === "in_progress" ? "playing" : room.participant_count < room.max_players ? "waiting" : "full");
const signs = (room: Room) => [state(room), pace(room.speed)];

/** A room as the original's list prints it: name, game, speed, stake, seats and participants (casino.cgi casino_html). */
function terms(room: Room, language: Language): string {
  return [
    room.name,
    t(language, `game_type.${room.game_type}`),
    t(language, `speed.${room.speed}`),
    t(language, room.game_type === "doppel" ? "fact.wager" : "fact.rate", { coins: room.rate }),
    t(language, "play.roomMembers", { members: room.participant_count, max: room.max_players }),
    state(room) === "playing" ? t(language, "fact.inProgress") : t(language, `room.${state(room) as "waiting" | "full"}`),
    !room.allow_spectators && t(language, "play.closed"),
    room.member_names.join(" / "),
  ]
    .filter(Boolean)
    .join(" ");
}

export const lobby: SceneView<SceneAt<"facility", "casino">> = {
  first: ["casino_slot", "casino_room_join", "casino_room_spectate"],
  bound: ["casino_room_join", "casino_room_spectate", "casino_slot"],
  controls({ data }, { language, choices }) {
    const rooms = (params: "join_params" | "spectate_params") =>
      data.rooms.flatMap((room) => (room[params] ? [[terms(room, language), room[params], room.has_password ? room.name : undefined, signs(room)] satisfies Entry] : []));
    return [
      ...wallet(data, language),
      choices("casino_slot", data.menu.slot_bet_rates.map((bet) => [coins(bet, language), { bet }])),
      choices("casino_room_join", rooms("join_params")),
      choices("casino_room_spectate", rooms("spectate_params")),
    ];
  },
  details({ data }, language) {
    // The original still lists a room that takes nobody, marked 見学×.
    const closed = data.rooms.filter((room) => !room.join_params && !room.spectate_params);
    const list = element("ul");
    list.append(...closed.map((room) => {
      const item = element("li");
      item.append(...marks(signs(room)), terms(room, language));
      return item;
    }));
    return closed.length ? [list] : [];
  },
};

type Table = SceneAt<"activity", "casino">;
type Member = Schemas["CasinoMemberObservation"];

/** One at the table: name, card and declared move. A card the server withholds lies face down. */
function seat(m: Member, { data: { casino } }: Table, own: boolean, language: Language): HTMLElement {
  const { view: { room }, controls } = casino!;
  const name = m.character_name ?? "";
  const cell = controls.kick_targets.some((target) => target.character_id === m.character_id) ? whoButton(name, "", "player", m.character_id) : element("div");
  if (!cell.childElementCount) cell.append(playerText(name));
  cell.classList.add("fighter");
  cell.classList.toggle("own", own);
  cell.classList.toggle("fallen", room.round > 0 && ["fold", "waiting"].includes(m.action));
  if (m.character_id === room.leader_character_id) cell.append(" ", pictured({ icon: "state_leader" }, t(language, "record.leader")));
  if (m.card_display) {
    const card = Object.assign(element("b", m.card_display), { className: "card" });
    if (m.card < 0) {
      card.classList.add("back");
      card.setAttribute("role", "img");
      card.setAttribute("aria-label", t(language, "fact.faceDown"));
    }
    cell.append(" ", card);
  }
  // A mark chosen in Doppel is both the card and the move.
  const declared = m.is_spectator ? t(language, "fact.spectating") : m.action ? m.action !== m.card_display && translate(language, `action.${m.action}`, m.action) : room.round > 0 && t(language, "fact.undecided");
  if (declared) cell.append(" ", element("span", declared));
  const item = element("li");
  item.append(plate(cell, art(m)));
  return item;
}

const awaited = (m: Member, language: Language) => t(language, m.action === "waiting" ? "fact.nextGame" : "fact.othersMove");

/** What a game asks of the viewer now; everyone at the table moves at once. */
function turn(m: Member | undefined, language: Language): HTMLElement[] {
  if (!m || m.is_spectator) return [];
  if (m.action === "") return [Object.assign(element("p", t(language, "fact.yourMove")), { className: "notice" })];
  return [element("p", awaited(m, language))];
}

export const casinoRoom: SceneView<Table> = {
  first: ["casino_room_action", "casino_room_start", "casino_room_invite"],
  waits({ data: { casino } }, language, { id }) {
    const own = casino?.view.members.find((m) => m.character_id === id);
    return casino?.view.room.round && own && !own.is_spectator && own.action !== "" ? awaited(own, language) : undefined;
  },
  shared: () => true,
  roster(scene, language, { id }) {
    if (!scene.data.casino) return undefined;
    const { members } = scene.data.casino.view;
    const seats = (watching: boolean) => members.filter((m) => m.is_spectator === watching).map((m) => seat(m, scene, m.character_id === id, language));
    return { foes: [], members: [...seats(false), ...seats(true)] };
  },
  standing({ data }, language, { id }) {
    if (!data.casino) return [];
    const { coins: held, view: { room, members } } = data.casino;
    const doppel = room.game_type === "doppel";
    const winners = members.filter((m) => room.winner_character_ids?.includes(m.character_id)).map((m) => m.character_name ?? "");
    const result = element("p");
    if (winners.length) result.append(t(language, "fact.casinoWinners"), t(language, "mark.colon"), ...winners.flatMap((winner, i) => [i ? " / " : "", playerText(winner)]));
    return [
      ...facts(
        room.round > 0 ? t(language, "fact.round", { round: room.round }) : t(language, "fact.beforeGame"),
        room.round > 0 && t(language, "fact.pot", { coins: room.pot }),
        t(language, "fact.held", { coins: held }),
        doppel ? t(language, "fact.wager", { coins: room.rate }) : t(language, "fact.currentRate", { coins: room.current_bet, max: room.max_bet }),
        t(language, `game_type.${room.game_type}`),
        t(language, `speed.${room.speed}`),
      ),
      ...(room.round > 0 ? turn(members.find((m) => m.character_id === id), language) : []),
      ...(winners.length ? [result] : []),
    ];
  },
};
