export const byId = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;

export const element = <K extends keyof HTMLElementTagNameMap>(tag: K, text?: string) => {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  return node;
};

/** A held or sold thing as the original prints it: its name, and how many when more than one. */
export const named = (name: string, quantity: number) => (quantity > 1 ? `${name} ×${quantity}` : name);
