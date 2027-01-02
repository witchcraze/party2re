import type { SceneAt } from "../api/client";
import type { components } from "../api/schema.gen";
import { element } from "../dom";
import { t, type Language } from "../i18n";
import { facing, setBackdrop, sizeOf } from "../images";
import { logLine, playerText } from "../presence";
import type { SceneView } from "./index";
import { memberItem } from "./run";

/** How long playback shows each scene (act_time in the original's replay.js). */
const sceneSeconds = 3;

type Player = { controls: HTMLElement[]; copy: string; number: number; playing: boolean };
let player: Player | undefined; // the one last drawn
let target: number | undefined; // the scene whose page is being read
let timer: ReturnType<typeof setInterval> | undefined;

type Scene = components["schemas"]["ReplayScene"];
const sideOf = (scene: Scene, foes: boolean) => scene.members.filter((m) => (m.team === "enemies") === foes);

/** One scene; alike are those of the same floor, so that nobody changes their size while it is fought. */
function sceneNodes(scene: Scene, alike: Scene[], language: Language): HTMLElement[] {
  const title = element("h4");
  title.append(playerText(scene.title));
  const side = (foes: boolean) => {
    const list = Object.assign(element("ul"), { className: "plain fighters" });
    // The party shares one colour; the others keep the default.
    list.append(...sideOf(scene, foes).map((m) => memberItem(m, m.npc ? "" : (scene.color ?? ""), language, undefined, facing(m, foes))));
    if (foes) list.setAttribute("aria-label", t(language, "play.foes"));
    list.hidden = !list.childElementCount;
    return list;
  };
  const log = Object.assign(element("ul"), { className: "screenshot-log lines" });
  log.append(...scene.comments.map((entry) => logLine(entry, language)));
  // The sides stand as in the battle itself.
  const stage = Object.assign(element("div"), { className: "stage" });
  stage.append(side(true), side(false));
  stage.dataset.abreast = String(Math.max(...alike.flatMap((one) => [sideOf(one, true).length, sideOf(one, false).length])));
  stage.classList.toggle("broad", alike.some(({ members }) => members.some((m) => ["medium", "large"].includes(sizeOf(m)))));
  setBackdrop(stage, scene.background ?? "");
  return [title, stage, log];
}

/** The latest personal Replay, one scene at a time. */
export const replay: SceneView<SceneAt<"facility", "replay">> = {
  // The scene number and playback choose the page.
  bound: ["scene_page"],
  details({ data }, language, readPage) {
    clearInterval(timer);
    const { scenes, total, page, copy_id: copy } = data;
    const pending = data.pending ? [element("p", t(language, "replay.pending"))] : [];
    if (total === 0) return [...pending, element("p", t(language, "replay.empty"))];
    const first = page.offset + 1;
    const last = page.offset + scenes.length;

    const shown = Object.assign(element("div"), { className: "shown" });
    const input = Object.assign(element("input"), { type: "number", min: "1", max: String(total), step: "1", required: true });
    const gauge = Object.assign(element("progress"), { max: sceneSeconds, value: 0 });
    gauge.setAttribute("aria-label", t(language, "replay.gauge"));
    const button = (key: "replay.start" | "replay.stop" | "replay.restart", onClick: () => void) => {
      const node = Object.assign(element("button", t(language, key)), { type: "button" });
      node.addEventListener("click", onClick);
      return node;
    };

    // A redraw of the same Replay keeps its scene and focus; only the page its own player asked for continues playback.
    const before = player?.controls[0]!.isConnected && player.copy === copy ? player : undefined;
    const arrived = before && target !== undefined && target >= first && target <= last;
    const number =
      scenes.length === 0
        ? Math.max(1, Math.min(before?.number ?? first, total))
        : arrived
          ? target!
          : Math.max(first, Math.min(before?.number ?? first, last));
    const own: Player = { controls: [], copy, number, playing: Boolean(arrived && before.playing) };
    if (arrived) target = undefined;

    const draw = (n: number) => {
      own.number = n;
      input.value = String(n);
      const scene = scenes[n - first];
      shown.replaceChildren(...(scene ? sceneNodes(scene, scenes.filter(({ title }) => title === scene.title), language) : []));
    };
    const stop = () => {
      clearInterval(timer);
      own.playing = input.disabled = false;
    };
    const show = async (n: number) => {
      if (target !== undefined) return;
      if (scenes[n - first]) return draw(n);
      target = n;
      await readPage({ destination: "replay", offset: Math.floor((n - 1) / page.limit) * page.limit, limit: page.limit });
      target = undefined;
      if (player !== own) return; // the read page drew its own player
      draw(own.number);
      stop();
    };
    const run = () => {
      clearInterval(timer);
      if (target === undefined && own.number >= total) return stop();
      own.playing = input.disabled = true;
      if (target !== undefined) return; // the read page continues
      gauge.value = 0;
      timer = setInterval(() => {
        if (!input.checkVisibility()) return stop(); // the scene was left
        if (++gauge.value < sceneSeconds) return;
        void show(own.number + 1);
        run();
      }, 1000);
    };
    const restart = () => {
      void show(1);
      run();
    };

    input.addEventListener("change", () => input.checkValidity() && void show(input.valueAsNumber));
    own.controls = [input, button("replay.start", () => (scenes.length > 0 && input.checkValidity() ? run() : restart())), button("replay.stop", stop), button("replay.restart", restart)];
    const focused = before?.controls.indexOf(document.activeElement as HTMLElement) ?? -1;
    if (focused >= 0) queueMicrotask(() => own.controls[focused]!.focus());
    player = own;
    draw(number);
    if (own.playing) run();

    const label = element("label");
    label.className = "row";
    label.append(t(language, "replay.number"), input, t(language, "replay.total", { total }));
    const bar = Object.assign(element("div"), { className: "row" });
    bar.append(label, gauge, ...own.controls.slice(1));
    return [...pending, bar, shown]; // the controls keep their place whatever a scene holds
  },
};
