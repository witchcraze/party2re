import { api, call, outcomeUnknown, runAction, setSession, type Failure } from "./api/client";
import type { components } from "./api/schema.gen";
import { byId } from "./dom";
import { t, translate, type Language } from "./i18n";
import { playerText, type PresenceState } from "./presence";
import { closePlay, holdPlay, initPlay, openPlay, renderPlay } from "./play";
import { closeTokens, initTokens, openTokens, renderTokens } from "./tokens";

type Character = components["schemas"]["CharacterResponse"];
type Context = components["schemas"]["PlayerContextResponse"];

// Each step runs once per gesture; "stalled" resumes from the failed step with GET only.
type View =
  | { kind: "login" }
  | { kind: "register" }
  | { kind: "busy" }
  | { kind: "registered"; character: Character }
  | { kind: "stalled"; retry: () => Promise<void> }
  | { kind: "playing"; character: Character; context: Context };

const maxMessageLength = 60; // login.cgi's $max_login_message, counted in code points

let view: View = { kind: "login" };
let notice: string[] = [];
let render = (): void => {};
let refreshTop = async (): Promise<void> => {};

/** The original's game pages replace the top page and its online list. */
export function isSignedIn(): boolean {
  return view.kind === "playing" || view.kind === "registered";
}

function show(next: View, ...keys: string[]): void {
  view = next;
  notice = keys;
  // A form keeps its fields (password included) only while it is the current view.
  if (next.kind !== "busy") {
    if (next.kind !== "login") byId<HTMLFormElement>("login-form").reset();
    if (next.kind !== "register") byId<HTMLFormElement>("register-form").reset();
  }
  if (next.kind !== "playing") closeDeletion();
  if (next.kind === "playing") {
    openTokens();
    openPlay(next.character.id, next.context);
  } else closeTokens(); // leaving play drops any revealed token secret
  // A pending logout keeps the newest observation in case the logout fails.
  if (next.kind !== "playing" && next.kind !== "busy") closePlay();
  render();
}

/** Drops the secret and returns to the top page, whose public reads may have changed meanwhile. */
function signOut(...keys: string[]): void {
  setSession(undefined);
  show({ kind: "login" }, ...keys);
  void refreshTop();
}

/** A 401 after sign-in means the session ended; anything else resumes with a GET-only retry. */
function stall(failure: Failure, retry: () => Promise<void>, ...keys: string[]): void {
  if (failure.status === 401) return signOut("account.sessionEnded");
  show({ kind: "stalled", retry }, ...keys, failure.key);
}

async function signIn(username: string, password: string, next: (character: Character) => Promise<void> | void, ...prefix: string[]): Promise<void> {
  show({ kind: "busy" });
  const session = await call(() => api.POST("/sessions", { body: { username, password } }));
  if (!session.ok) {
    byId<HTMLInputElement>("login-username").value = username;
    return show({ kind: "login" }, ...prefix, session.status === 401 ? "login.failed" : session.key);
  }
  setSession(session.data.id);
  await resolveCharacter(next);
}

async function resolveCharacter(next: (character: Character) => Promise<void> | void): Promise<void> {
  show({ kind: "busy" });
  const result = await call(() => api.GET("/players/me/character"));
  if (result.ok) return next(result.data);
  stall(result, () => resolveCharacter(next), "account.characterFailed");
}

async function enter(character: Character, message: string): Promise<void> {
  show({ kind: "busy" });
  // login.cgi sets the message unconditionally, so an empty field clears it.
  const result = await call(() => runAction(character.id, "presence_enter", { login_message: message }));
  if (result.ok) return result.data.context ? show({ kind: "playing", character, context: result.data.context }) : loadContext(character);
  if (result.status === 401 || outcomeUnknown(result)) return stall(result, () => loadContext(character), "login.unknown");
  // A known rejection entered nothing; end the session so the next submission starts clean.
  // Best effort: the secret is dropped even if revocation fails.
  await call(() => api.DELETE("/sessions"));
  signOut(result.key === "error.INVALID_ACTION_PARAMS" ? "login.messageInvalid" : result.key);
}

async function loadContext(character: Character): Promise<void> {
  show({ kind: "busy" });
  const result = await call(() => api.GET("/api/v1/characters/{id}/context", { params: { path: { id: character.id } } }));
  if (result.ok) return show({ kind: "playing", character, context: result.data });
  stall(result, () => loadContext(character), "account.contextFailed");
}

async function logout(): Promise<void> {
  const previous = view;
  show({ kind: "busy" });
  holdPlay(true);
  const result = await call(() => api.DELETE("/sessions"));
  if (view.kind !== "busy") return; // the session already ended meanwhile, signing out
  if (result.ok || result.status === 401) return signOut();
  holdPlay(false); // first, so a play read that found the session ended signs out instead of returning to play
  if (view.kind === "busy") show(previous, "account.logoutFailed", result.key);
}

function closeDeletion(): void {
  const form = byId<HTMLFormElement>("deletion-form");
  form.reset(); // a closed form keeps no password
  form.hidden = true;
}

/** Deletes once per confirmation. A wrong password and an ended session share 401, and a lost reply may have deleted, so a read of the session decides both. */
async function deleteAccount(password: string): Promise<void> {
  const previous = view;
  show({ kind: "busy" });
  holdPlay(true);
  const result = await call(() => api.DELETE("/players/me", { body: { password } }));
  if (view.kind !== "busy") return;
  if (result.ok) return signOut("account.deleted");
  const lost = outcomeUnknown(result);
  let reason = result.key;
  if (lost || result.status === 401) {
    const session = await call(() => api.GET("/players/me/character"));
    if (view.kind !== "busy") return;
    if (!session.ok && session.status === 401) return signOut(lost ? "account.deleteUnknown" : "account.sessionEnded");
    if (!lost) reason = "account.wrongPassword";
    else if (!session.ok) reason = "account.deleteUnknown";
  }
  holdPlay(false); // first, as in logout
  if (view.kind === "busy") show(previous, "account.deleteFailed", reason);
}

async function register(form: HTMLFormElement): Promise<void> {
  const data = new FormData(form);
  const username = String(data.get("username"));
  const password = String(data.get("password"));
  show({ kind: "busy" });
  const result = await call(() =>
    api.POST("/players", { body: { username, password, job_id: String(data.get("job_id")), gender: data.get("gender") === "f" ? "f" : "m" } }),
  );
  if (result.ok) return signIn(username, password, (character) => show({ kind: "registered", character }), "register.done");
  if (outcomeUnknown(result)) {
    byId<HTMLInputElement>("login-username").value = username;
    return show({ kind: "login" }, "register.unknown", result.key);
  }
  show({ kind: "register" }, result.key);
}

export function initAccount(onRender: () => void, onSignedOut: () => Promise<void>): void {
  render = onRender;
  refreshTop = onSignedOut;
  initTokens(() => render(), () => signOut("account.sessionEnded"));
  initPlay(() => render(), () => signOut("account.sessionEnded"));
  byId<HTMLFormElement>("login-form").addEventListener("submit", (event) => {
    event.preventDefault();
    const data = new FormData(event.currentTarget as HTMLFormElement);
    const message = String(data.get("login_message"));
    if ([...message].length > maxMessageLength) return show({ kind: "login" }, "login.messageTooLong");
    void signIn(String(data.get("username")), String(data.get("password")), (character) => enter(character, message));
  });
  byId<HTMLFormElement>("register-form").addEventListener("submit", (event) => {
    event.preventDefault();
    void register(event.currentTarget as HTMLFormElement);
  });
  byId("show-register").addEventListener("click", () => {
    show({ kind: "register" });
    byId("register-username").focus();
  });
  byId("show-login").addEventListener("click", () => {
    show({ kind: "login" });
    byId("login-username").focus();
  });
  byId("play").addEventListener("click", () => {
    if (view.kind === "registered") void enter(view.character, "");
  });
  byId("retry").addEventListener("click", () => {
    if (view.kind === "stalled") void view.retry();
  });
  byId("logout").addEventListener("click", () => void logout());
  byId("deletion-open").addEventListener("click", () => {
    byId("deletion-form").hidden = false;
    byId("deletion-password").focus();
  });
  byId("deletion-cancel").addEventListener("click", () => {
    closeDeletion();
    byId("deletion-open").focus();
  });
  byId<HTMLFormElement>("deletion-form").addEventListener("submit", (event) => {
    event.preventDefault();
    void deleteAccount(byId<HTMLInputElement>("deletion-password").value);
  });
}

export function renderAccount(language: Language, presence: PresenceState): void {
  const status = byId("account-status");
  status.textContent = notice.map((key) => translate(language, key, t(language, "error.unknown"))).join(" ");
  status.classList.toggle("error", notice.length > 0 && notice[0] !== "register.done" && notice[0] !== "account.deleted");
  if (view.kind === "busy") status.textContent = t(language, "account.busy");

  // The server publishes the threshold but never gates login, so an unknown count keeps the form.
  const restricted = presence.kind === "loaded" && presence.observation.online_count >= presence.observation.login_limit;
  byId("login-form").hidden = view.kind !== "login" || presence.kind === "loading" || restricted;
  if (view.kind === "login" && restricted) byId<HTMLFormElement>("login-form").reset(); // a hidden form keeps no password
  const restriction = byId("login-restricted");
  restriction.hidden = view.kind !== "login" || !restricted;
  if (presence.kind === "loaded") restriction.textContent = t(language, "login.restricted", { limit: presence.observation.login_limit });
  byId("show-register").hidden = view.kind !== "login";
  byId("register-form").hidden = view.kind !== "register";
  byId("retry").hidden = view.kind !== "stalled";
  byId("registered").hidden = view.kind !== "registered";
  byId("playing").hidden = view.kind !== "playing";

  if (view.kind === "registered") {
    const { name, gender, job_id, stats } = view.character;
    byId("registered-name").replaceChildren(playerText(name));
    byId("registered-gender").textContent = translate(language, `gender.${gender}`, gender);
    byId("registered-job").textContent = translate(language, `job.${job_id}`, job_id);
    for (const stat of ["hp", "mp", "attack", "defense", "agility"] as const) {
      byId(`registered-${stat}`).textContent = String(stats[stat]);
    }
  }
  if (view.kind === "playing") {
    byId("playing-name").replaceChildren(playerText(view.character.name));
    renderPlay(language);
    renderTokens(language);
  }
}
