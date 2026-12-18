import { api, call, outcomeUnknown, type Failure } from "./api/client";
import type { paths } from "./api/schema.gen";
import { t, translate, type Language } from "./i18n";
import { playerText } from "./presence";

type Token = paths["/player/tokens"]["get"]["responses"][200]["content"]["application/json"]["tokens"][number];

const maxNameLength = 64; // the server's MaxAPITokenNameLen, counted in code points after its trim and NFC

let open = false;
let epoch = 0; // bumped on close, so a response for a left view changes nothing
let busy = false;
let tokens: Token[] | undefined;
// The created secret lives only here and in the read-only field, and is dropped when the view closes.
let secret: string | undefined;
let notice: string[] = [];
let render = (): void => {};
let sessionEnded = (): void => {};

const byId = <T extends HTMLElement>(id: string) => document.getElementById(id) as T;

/** Runs one request for the open view; undefined means the view closed or the session ended. */
async function run<T>(request: () => Promise<{ data?: T; error?: unknown; response: Response }>): Promise<{ ok: true; data: T } | Failure | undefined> {
  const current = epoch;
  busy = true;
  render();
  const result = await call(request);
  if (current !== epoch) return undefined;
  busy = false;
  if (!result.ok && result.status === 401) {
    sessionEnded();
    return undefined;
  }
  return result;
}

/** Lists by GET only, keeping the given notice: the recovery for every unknown outcome. */
async function reload(...keys: string[]): Promise<void> {
  const result = await run(() => api.GET("/player/tokens"));
  if (!result) return;
  if (result.ok) tokens = result.data.tokens;
  notice = result.ok ? keys : [...keys, "tokens.listFailed", result.key];
  render();
}

async function create(form: HTMLFormElement): Promise<void> {
  const name = String(new FormData(form).get("name"));
  const length = [...name.trim().normalize("NFC")].length;
  if (length === 0 || length > maxNameLength) {
    notice = ["error.invalid_token_name"];
    return render();
  }
  const result = await run(() => api.POST("/player/tokens", { body: { name } }));
  if (!result) return;
  if (result.ok) {
    secret = result.data.token;
    form.reset();
    return reload();
  }
  // Never resend: a lost response may still have created a token, which the list shows.
  if (outcomeUnknown(result)) return reload("tokens.createUnknown", result.key);
  notice = [result.key];
  render();
}

async function revoke(id: string): Promise<void> {
  const result = await run(() => api.DELETE("/player/tokens/{id}", { params: { path: { id } } }));
  if (!result) return;
  // 404 means it is already gone, as after a lost response to an earlier revocation.
  await reload(...(result.ok || result.status === 404 ? [] : ["tokens.revokeFailed", result.key]));
}

async function copy(): Promise<void> {
  const target = secret;
  if (!target) return;
  const current = epoch;
  let copied = true;
  try {
    await navigator.clipboard.writeText(target);
  } catch {
    copied = false;
  }
  if (current !== epoch || secret !== target) return; // the view closed or the reveal was dismissed meanwhile
  notice = [copied ? "tokens.copied" : "tokens.copyFailed"];
  render();
  if (!copied) byId<HTMLInputElement>("token-secret").select(); // ready for a manual copy
}

export function openTokens(): void {
  if (open) return;
  open = true;
  void reload();
}

export function closeTokens(): void {
  open = false;
  epoch++;
  busy = false;
  tokens = undefined;
  secret = undefined;
  notice = [];
  byId<HTMLFormElement>("token-form").reset();
  byId<HTMLInputElement>("token-secret").value = "";
}

export function initTokens(onRender: () => void, onSessionEnded: () => void): void {
  render = onRender;
  sessionEnded = onSessionEnded;
  byId<HTMLFormElement>("token-form").addEventListener("submit", (event) => {
    event.preventDefault();
    void create(event.currentTarget as HTMLFormElement);
  });
  byId("token-copy").addEventListener("click", () => void copy());
  byId("token-done").addEventListener("click", () => {
    secret = undefined;
    notice = [];
    render();
  });
  byId("token-refresh").addEventListener("click", () => void reload());
}

function entry(language: Language, token: Token): HTMLLIElement {
  const item = document.createElement("li");
  const date = (value: string) => new Date(value).toLocaleString(language);
  const details = [t(language, "tokens.meta", { created: date(token.created_at), used: token.last_used_at ? date(token.last_used_at) : t(language, "tokens.never") })];
  if (token.expires_at) details.push(t(language, "tokens.expires", { at: date(token.expires_at) }));
  const revokeButton = document.createElement("button");
  revokeButton.type = "button";
  revokeButton.textContent = t(language, "tokens.revoke");
  revokeButton.setAttribute("aria-label", t(language, "tokens.revokeNamed", { name: token.name }));
  revokeButton.disabled = busy;
  revokeButton.addEventListener("click", () => void revoke(token.id));
  const meta = document.createElement("small");
  meta.textContent = details.join(" ");
  item.append(playerText(token.name), meta, revokeButton);
  return item;
}

export function renderTokens(language: Language): void {
  const status = byId("token-status");
  status.textContent = notice.map((key) => translate(language, key, t(language, "error.unknown"))).join(" ");
  status.classList.toggle("error", notice.length > 0 && notice[0] !== "tokens.copied");
  byId("token-created").hidden = secret === undefined;
  byId<HTMLInputElement>("token-secret").value = secret ?? "";
  for (const id of ["token-create", "token-refresh"]) byId<HTMLButtonElement>(id).disabled = busy;
  byId("token-list").replaceChildren(...(tokens ?? []).map((token) => entry(language, token)));
  byId("token-empty").hidden = tokens?.length !== 0;
}
