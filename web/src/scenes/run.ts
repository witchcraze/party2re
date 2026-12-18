import type { SceneAt } from "../api/client";
import type { components } from "../api/schema.gen";
import { element } from "../dom";
import { t, translate, type Language, type MessageKey } from "../i18n";
import { playerText } from "../presence";
import type { SceneView } from "./index";

type Schemas = components["schemas"];
type Activity = SceneAt<"activity", "adventure">;
type Room = { actors: Schemas["RunActorView"][]; boxes?: Schemas["RunBoxView"][] };

// A sleep scene can carry the same facts, so the location decides what is shown.
const runOf = ({ location_id, data }: Activity) => (location_id === "adventure" ? data.run : undefined);
const lobbyOf = ({ location_id, data }: Activity) => (["party", "pvp", "gvg"].includes(location_id) ? (data.party ?? data.pvp ?? data.gvg) : undefined);

/** The owned run, or the waiting room before it. */
export const run: SceneView<Activity> = {
  roster(scene, language) {
    const room: Room | undefined = runOf(scene) ?? lobbyOf(scene);
    if (!room) return undefined;
    const actor = (a: Schemas["RunActorView"]) => {
      const item = element("li");
      item.append(playerText(a.name), ` ${t(language, "play.hp", { hp: a.hp ?? "???", max: a.max_hp ?? "???" })}`);
      return item;
    };
    const box = (b: Schemas["RunBoxView"]) => {
      const item = element("li");
      item.append(playerText(b.name));
      if (b.item_name) item.append(t(language, "mark.colon"), playerText(b.item_name));
      return item;
    };
    return {
      foes: [...room.actors.filter((a) => a.enemy).map(actor), ...(room.boxes ?? []).map(box)],
      members: room.actors.filter((a) => !a.enemy).map(actor),
    };
  },
  // A run paces its members by its own interval, measured on the server clock.
  wait(scene) {
    const owned = runOf(scene);
    return owned ? (Date.parse(owned.ready_at) - Date.parse(owned.server_time)) / 1000 : 0;
  },
  // The character's own vitality is written back on exit.
  vitality: (scene) => runOf(scene)?.self_vitality,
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
