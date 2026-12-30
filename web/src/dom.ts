export const byId = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;

export const element = <K extends keyof HTMLElementTagNameMap>(tag: K, text?: string) => {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  return node;
};

/** A held or sold thing as the original prints it: its name, and how many when more than one. */
export const named = (name: string, quantity: number) => (quantity > 1 ? `${name} ×${quantity}` : name);

/** Marks what moves sideways while some of it is hidden past its right edge, which the style sheet shades. */
export function markCut<T extends HTMLElement>(node: T): T {
  const mark = () => node.classList.toggle("cut", node.scrollWidth - node.clientWidth - node.scrollLeft >= 1);
  node.addEventListener("scroll", mark, { passive: true });
  const resized = new ResizeObserver(mark);
  for (const part of [node, ...node.children]) resized.observe(part);
  return node;
}

/** Gives a node these children; one that stays is not moved, and so keeps its focus. */
export function fill(parent: HTMLElement, nodes: HTMLElement[]): void {
  for (const node of [...parent.children]) if (!nodes.includes(node as HTMLElement)) node.remove();
  nodes.forEach((node, n) => node !== parent.children[n] && parent.insertBefore(node, parent.children[n] ?? null));
}
