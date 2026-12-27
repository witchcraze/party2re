export const byId = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;

export const element = <K extends keyof HTMLElementTagNameMap>(tag: K, text?: string) => {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  return node;
};

/** A held or sold thing as the original prints it: its name, and how many when more than one. */
export const named = (name: string, quantity: number) => (quantity > 1 ? `${name} ×${quantity}` : name);

/** Gives a node these children; one that stays is not moved, and so keeps its focus. */
export function fill(parent: HTMLElement, nodes: HTMLElement[]): void {
  for (const node of [...parent.children]) if (!nodes.includes(node as HTMLElement)) node.remove();
  nodes.forEach((node, n) => node !== parent.children[n] && parent.insertBefore(node, parent.children[n] ?? null));
}
