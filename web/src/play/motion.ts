type Fighter = { item: HTMLElement; cell: HTMLElement; place: number; hp: number | undefined; percent: number };

const still = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
const shown = 900; // the longest of the marks' animations in style.css, in milliseconds

/** Everyone in the battle as they are drawn now, by ID; nobody while the place is out of sight. */
export function fighters(stage: HTMLElement): Map<string, Fighter> {
  if (still() || !stage.checkVisibility()) return new Map();
  return new Map(
    [...stage.querySelectorAll<HTMLElement>(".fighter[data-value]:has(meter)")].map((cell) => {
      const item = cell.parentElement!;
      const { value, hp } = cell.dataset;
      return [value!, { item, cell, place: [...item.parentElement!.children].filter((one) => !one.matches("[inert]")).indexOf(item), hp: hp === undefined ? undefined : Number(hp), percent: cell.querySelector("meter")!.value }];
    }),
  );
}

/** Shows once what changed since the battle was last drawn. A hidden HP moves its gauge and gives no number. */
export function showChanges(stage: HTMLElement, foes: HTMLElement, before: Map<string, Fighter>): void {
  const now = fighters(stage);
  const marked: (() => void)[] = [];
  for (const [id, { cell, hp, percent }] of now) {
    const old = before.get(id);
    if (!old) continue;
    const gauge = cell.querySelector("meter")!;
    const art = cell.querySelector<HTMLElement>(".art");
    if (percent !== old.percent) {
      gauge.style.setProperty("--from", `${old.percent}%`);
      gauge.classList.add("moving");
      marked.push(() => gauge.classList.remove("moving"));
    }
    const known = hp !== undefined && old.hp !== undefined;
    const change = known ? hp - old.hp! : percent - old.percent;
    if (!art || !change) continue;
    if (known) art.dataset.change = change > 0 ? `+${change}` : `−${-change}`;
    art.classList.toggle("hurt", change < 0);
    marked.push(() => {
      delete art.dataset.change;
      art.classList.remove("hurt");
    });
  }
  // A mark left behind would play again whenever the place comes back into sight.
  if (marked.length) setTimeout(() => marked.forEach((clear) => clear()), shown);

  for (const [id, { item, cell, place }] of before) {
    if (now.has(id) || cell.dataset.kind !== "foe") continue;
    // Its place stays until it has faded, so that nobody moves over it; it is no longer a foe to press or to read out.
    const faded = document.createElement("div");
    faded.className = "fighter";
    faded.append(...cell.childNodes);
    item.replaceChildren(faded);
    item.inert = true;
    foes.insertBefore(item, foes.children[place] ?? null);
    foes.hidden = false;
    void item.animate({ opacity: [1, 0] }, { duration: 350, fill: "forwards" }).finished.then(() => {
      item.remove();
      foes.hidden = foes.childElementCount === 0;
    });
  }
}

/** Lets another place's background come up instead of jumping in. */
export function arrive(stage: HTMLElement): void {
  if (!still()) stage.querySelector(":scope > .backdrop")?.animate({ opacity: [0.4, 1] }, 200);
}
