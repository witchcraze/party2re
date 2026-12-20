import { api, call, type Failure } from "./api/client";
import type { paths } from "./api/schema.gen";
import { byId } from "./dom";
import { t, translate, type Language } from "./i18n";

type Token = paths["/player/token"]["get"]["responses"][200]["content"]["application/json"]["token"];

let open = false;
let epoch = 0; // bumped by every request and on close, so only the newest response changes the view
let busy = false;
let token: Token | undefined; // null while the player holds none, undefined until it is known
let stale = false; // the last read failed, so what is held now is uncertain
// The issued secret lives only here and in the read-only field, and is dropped when the view closes.
let secret: string | undefined;
let notice: string[] = [];
let render = (): void => {};
let sessionEnded = (): void => {};

/** Runs one request for the open view; undefined means the view closed, a newer request started or the session ended. */
async function run<T>(request: () => Promise<{ data?: T; error?: unknown; response: Response }>): Promise<{ ok: true; data: T } | Failure | undefined> {
  const current = ++epoch;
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

/** Reads by GET only, keeping the given notice while a token is held: the recovery for every unknown outcome. */
async function reload(...keys: string[]): Promise<void> {
  const result = await run(() => api.GET("/player/token"));
  if (!result) return;
  stale = !result.ok;
  if (result.ok) token = result.data.token;
  notice = !result.ok ? [...keys, "tokens.loadFailed", result.key] : token ? keys : [];
  render();
}

/** Reveals what the Home command issued, or drops a revealed secret that a lost response may have replaced. */
export function tokenIssued(issued?: string): void {
  secret = issued;
  void reload();
}

async function revoke(): Promise<void> {
  secret = undefined;
  const result = await run(() => api.DELETE("/player/token"));
  if (!result) return;
  if (!result.ok) return reload("tokens.revokeFailed", result.key);
  token = null;
  stale = false;
  notice = [];
  render();
}

async function copy(): Promise<void> {
  const target = secret;
  if (!target) return;
  let copied = true;
  try {
    await navigator.clipboard.writeText(target);
  } catch {
    copied = false;
  }
  if (secret !== target) return; // the view closed or the reveal was dismissed meanwhile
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
  token = undefined;
  stale = false;
  secret = undefined;
  notice = [];
  byId<HTMLInputElement>("token-secret").value = "";
}

export function initTokens(onRender: () => void, onSessionEnded: () => void): void {
  render = onRender;
  sessionEnded = onSessionEnded;
  byId("token-copy").addEventListener("click", () => void copy());
  byId("token-done").addEventListener("click", () => {
    secret = undefined;
    notice = [];
    render();
  });
  byId("token-revoke").addEventListener("click", () => void revoke());
  byId("token-refresh").addEventListener("click", () => void reload());
}

function facts(language: Language, held: NonNullable<Token>): string {
  const date = (value: string) => new Date(value).toLocaleString(language);
  const used = held.last_used_at ? date(held.last_used_at) : t(language, "tokens.never");
  const meta = t(language, "tokens.meta", { created: date(held.created_at), used });
  return held.expires_at ? `${meta} ${t(language, "tokens.expires", { at: date(held.expires_at) })}` : meta;
}

export function renderTokens(language: Language): void {
  byId("tokens").hidden = !token && secret === undefined && !stale && notice.length === 0;
  const status = byId("token-status");
  status.textContent = notice.map((key) => translate(language, key, t(language, "error.unknown"))).join(" ");
  status.classList.toggle("error", notice.length > 0 && notice[0] !== "tokens.copied");
  byId("token-created").hidden = secret === undefined;
  byId<HTMLInputElement>("token-secret").value = secret ?? "";
  byId("token-held").hidden = !token;
  byId("token-meta").textContent = token ? facts(language, token) : "";
  byId("token-refresh").hidden = !stale;
  for (const id of ["token-revoke", "token-refresh"]) byId<HTMLButtonElement>(id).disabled = busy;
}
