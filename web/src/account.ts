import { api, call, outcomeUnknown, runAction, setSession, type Failure } from "./api/client";
import type { components } from "./api/schema.gen";
import { byId } from "./dom";
import { t, translate, type Language, type MessageKey } from "./i18n";
import { art, listedImages, packNow, setBackdrop } from "./images";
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

const maxNameLength = 8; // new_entry.cgi:114
const maxMessageLength = 60; // login.cgi's $max_login_message, counted in code points

/** The messages that are about one field, which stand beside it instead of above the form. */
const faultField: Record<string, string> = {
  "field.nameMissing": "username",
  "field.passwordMissing": "password",
  "login.messageTooLong": "login_message",
  "login.messageInvalid": "login_message",
  "error.NAME_TAKEN": "username",
  "error.INVALID_NAME": "username",
  "error.INVALID_PASSWORD": "password",
  "error.PASSWORD_TOO_LONG": "password",
  "error.INVALID_GENDER": "gender",
  "error.INVALID_STARTER_JOB": "job_id",
};

let view: View = { kind: "login" };
let door: "login" | "register" | undefined = "login"; // the top page's form, which stays in sight while its request runs
let notice: string[] = [];
let faults: Record<string, string> = {}; // by the field's name, until it is changed
let cast = ""; // who stands on the top page
let castPack = ""; // and how they are drawn at this hour
let render = (): void => {};
let refreshTop = async (): Promise<void> => {};

/** The play screen fills the window, unless a public page is open over it. */
export const isPlaying = (): boolean => view.kind === "playing";

/** The original's game pages replace the top page and its online list. */
export function isSignedIn(): boolean {
  return view.kind === "playing" || view.kind === "registered";
}

/** The top page: a form to log in or register with, and what is public around it. */
export const isAtDoor = (): boolean => door !== undefined;

function show(next: View, ...keys: string[]): void {
  view = next;
  notice = keys.filter((key) => !faultField[key]);
  faults = Object.fromEntries(keys.flatMap((key) => (faultField[key] ? [[faultField[key], key]] : [])));
  if (next.kind === "login" || next.kind === "register") door = next.kind;
  else if (next.kind !== "busy") door = undefined;
  // A form keeps its fields (password included) only while it is the current view.
  if (next.kind !== "busy") {
    if (next.kind !== "login") byId<HTMLFormElement>("login-form").reset();
    if (next.kind !== "register") byId<HTMLFormElement>("register-form").reset();
  }
  if (next.kind === "playing") {
    openTokens();
    openPlay(next.character.id, next.context);
  } else closeTokens(); // leaving play drops any revealed token secret
  // A pending logout keeps the newest observation in case the logout fails.
  if (next.kind !== "playing" && next.kind !== "busy") closePlay();
  render();
  if (Object.keys(faults).length) document.querySelector<HTMLElement>(".entry form:not([hidden]) [aria-invalid]")?.focus();
  else if (next.kind === "registered") scrollTo(0, 0); // the form was sent from further down
  else if (notice.length) byId("account-status").scrollIntoView({ block: "nearest" }); // the button pressed may be a screen below it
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

async function register(form: HTMLFormElement): Promise<void> {
  const data = new FormData(form);
  const username = String(data.get("username"));
  const password = String(data.get("password"));
  const referrer = new URLSearchParams(location.search).get("referrer"); // the link on a trajectory page or share card
  show({ kind: "busy" });
  const result = await call(() =>
    api.POST("/players", {
      body: { username, password, job_id: String(data.get("job_id")), gender: data.get("gender") === "f" ? "f" : "m", ...(referrer && { referrer_character_id: referrer }) },
    }),
  );
  if (result.ok) return signIn(username, password, (character) => show({ kind: "registered", character }), "register.done");
  if (outcomeUnknown(result)) {
    byId<HTMLInputElement>("login-username").value = username;
    return show({ kind: "login" }, "register.unknown", result.key);
  }
  show({ kind: "register" }, result.key);
}

/** What the page can tell is missing before anything is sent; the server judges the rest. */
function missing(form: HTMLFormElement): string[] {
  const data = new FormData(form);
  const username = String(data.get("username")).normalize("NFC"); // as the server counts it
  const { minLength } = form.elements.namedItem("password") as HTMLInputElement;
  const password = String(data.get("password"));
  return [
    ...(username === "" ? ["field.nameMissing"] : form.id === "register-form" && [...username].length > maxNameLength ? ["error.INVALID_NAME"] : []),
    ...(password === "" ? ["field.passwordMissing"] : [...password].length < minLength ? ["error.INVALID_PASSWORD"] : []),
    ...([...String(data.get("login_message") ?? "")].length > maxMessageLength ? ["login.messageTooLong"] : []),
  ];
}

export function initAccount(onRender: () => void, onSignedOut: () => Promise<void>): void {
  render = onRender;
  refreshTop = onSignedOut;
  initTokens(() => render(), () => signOut("account.sessionEnded"));
  initPlay(() => render(), () => signOut("account.sessionEnded"));
  const submits = (kind: "login" | "register", send: (form: HTMLFormElement) => Promise<void>) => {
    const form = byId<HTMLFormElement>(`${kind}-form`);
    form.addEventListener("submit", (event) => {
      event.preventDefault();
      if (view.kind === "busy") return; // the form stays in sight while its request runs
      const keys = missing(form);
      if (keys.length) show({ kind }, ...keys);
      else void send(form);
    });
    form.addEventListener("input", ({ target }) => {
      const { name } = target as HTMLInputElement;
      if (faults[name]) {
        delete faults[name];
        render();
      } else if (name === "job_id" || name === "gender") render();
    });
    for (const box of form.querySelectorAll<HTMLInputElement>("[data-reveals]")) {
      const password = byId<HTMLInputElement>(box.dataset.reveals!);
      box.addEventListener("change", () => (password.type = box.checked ? "text" : "password"));
      form.addEventListener("reset", () => (password.type = "password"));
    }
  };
  submits("login", (form) => {
    const data = new FormData(form);
    const message = String(data.get("login_message"));
    return signIn(String(data.get("username")), String(data.get("password")), (character) => enter(character, message));
  });
  submits("register", register);
  for (const [button, kind] of [["show-register", "register"], ["show-login", "login"]] as const) {
    byId(button).addEventListener("click", () => {
      if (view.kind === "busy") return;
      show({ kind });
      byId(`${kind}-username`).focus();
    });
  }
  byId("play").addEventListener("click", () => {
    if (view.kind === "registered") void enter(view.character, "");
  });
  byId("retry").addEventListener("click", () => {
    if (view.kind === "stalled") void view.retry();
  });
  byId("logout").addEventListener("click", () => void logout());
}

function renderForms(language: Language): void {
  for (const form of document.querySelectorAll<HTMLFormElement>(".entry form")) {
    form.setAttribute("aria-busy", String(view.kind === "busy"));
    for (const control of form.querySelectorAll<HTMLInputElement | HTMLSelectElement>("[name]")) {
      const key = form.hidden ? undefined : faults[control.name];
      const described = (control.closest("fieldset") ?? control).getAttribute("aria-describedby")!.split(" ");
      byId(described.at(-1)!).textContent = key ? translate(language, key, t(language, "error.unknown")) : "";
      if (key) control.setAttribute("aria-invalid", "true");
      else control.removeAttribute("aria-invalid");
    }
  }
  const { fast = "", slow = "" } = byId<HTMLSelectElement>("register-job").selectedOptions[0]!.dataset;
  const grows = (key: MessageKey, stats: string) =>
    stats && t(language, key, { stats: stats.split(" ").map((stat) => t(language, `stat.${stat}` as MessageKey)).join(t(language, "mark.comma")) });
  const growth = [grows("register.fast", fast), grows("register.slow", slow)].filter(Boolean).join(" ");
  const shown = byId("register-job-growth");
  if (shown.textContent !== growth) shown.textContent = growth; // an unchanged line is not announced again
}

/** The square a new player enters, with a party on it, or with how the one being registered looks. It waits for the images' list, so that nothing loads twice. */
function renderFront(): void {
  const front = byId("front");
  front.hidden = view.kind === "playing";
  const look = (job: string, gender: string) => `job_${Number(job.replace("job-", ""))}_${gender}`;
  const chosen = new FormData(byId<HTMLFormElement>("register-form"));
  const next = view.kind === "registered" ? look(view.character.job_id, view.character.gender)
    : door === "register" ? look(String(chosen.get("job_id")), String(chosen.get("gender")))
    : door === "login" ? "job_1_m job_6_f job_4_m job_3_f" : cast;
  const pack = packNow();
  if (front.hidden || !listedImages() || !next || (next === cast && pack === castPack)) return;
  cast = next;
  castPack = pack;
  setBackdrop(front, "bg_park", pack);
  byId("cast").replaceChildren(...cast.split(" ").flatMap((icon) => art({ icon, pack }) ?? []));
}

export function renderAccount(language: Language, presence: PresenceState): void {
  const status = byId("account-status");
  status.textContent = notice.map((key) => translate(language, key, t(language, "error.unknown"))).join(" ");
  status.classList.toggle("error", notice.length > 0 && notice[0] !== "register.done");
  if (view.kind === "busy") status.textContent = t(language, "account.busy");

  // The server publishes the threshold but never gates login, so an unknown count shows the form.
  const restricted = presence.kind === "loaded" && presence.observation.online_count >= presence.observation.login_limit;
  byId("welcome").hidden = door !== "login";
  byId("login-form").hidden = door !== "login" || restricted;
  if (view.kind === "login" && restricted) byId<HTMLFormElement>("login-form").reset(); // a hidden form keeps no password
  const restriction = byId("login-restricted");
  restriction.hidden = door !== "login" || !restricted;
  if (presence.kind === "loaded") restriction.textContent = t(language, "login.restricted", { limit: presence.observation.login_limit });
  byId("register-form").hidden = door !== "register";
  byId("game").classList.toggle("enrolling", door === "register");
  renderForms(language);
  renderFront();
  byId("retry").hidden = view.kind !== "stalled";
  byId("registered").hidden = view.kind !== "registered";
  byId("playing").hidden = view.kind !== "playing";

  if (view.kind === "registered") {
    const { name, gender, job_id, stats } = view.character;
    byId("registered-name").replaceChildren(playerText(name));
    byId("registered-gender").textContent = translate(language, `gender.${gender}`, gender);
    byId("registered-job").textContent = document.querySelector(`#register-form option[value="${job_id}"]`)?.textContent ?? job_id;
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
