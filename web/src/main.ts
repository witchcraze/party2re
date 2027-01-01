import "./style.css";
import { initAccount, isAtDoor, isPlaying, renderAccount } from "./account";
import { api, call } from "./api/client";
import { initialLanguage, saveLanguage, t, type Language, type MessageKey } from "./i18n";
import { readImages } from "./images";
import { initNotice, refreshNotice, renderNotice } from "./notice";
import { initPages, renderPages } from "./pages";
import { renderPresence, type PresenceState } from "./presence";

let language = initialLanguage();
let presence: PresenceState = { kind: "loading" };

function render(): void {
  document.documentElement.lang = language;
  for (const element of document.querySelectorAll<HTMLElement>("[data-i18n]")) {
    element.textContent = t(language, element.dataset.i18n as MessageKey);
  }
  for (const button of document.querySelectorAll<HTMLButtonElement>("[data-language]")) {
    button.setAttribute("aria-pressed", String(button.dataset.language === language));
  }
  document.getElementById("game")!.classList.toggle("door", isAtDoor());
  for (const id of ["online", "screenshots"]) document.getElementById(id)!.hidden = !isAtDoor();
  document.getElementById("directory")!.hidden = isPlaying();
  renderPresence(presence, language);
  renderNotice(language);
  renderAccount(language, presence);
  renderPages(language);
}

async function refreshPresence(): Promise<void> {
  presence = { kind: "loading" };
  render();
  const result = await call(() => api.GET("/api/v1/presence"));
  presence = result.ok ? { kind: "loaded", observation: result.data } : { kind: "failed", errorKey: result.key };
  render();
}

for (const button of document.querySelectorAll<HTMLButtonElement>("[data-language]")) {
  button.addEventListener("click", () => {
    language = button.dataset.language as Language;
    saveLanguage(language);
    render();
  });
}

/** The top page's public reads, again on each return to it. */
async function refreshTop(): Promise<void> {
  void readImages(render); // again after a failure at the start
  await Promise.all([refreshPresence(), refreshNotice()]);
}

initNotice(render);
initAccount(render, refreshTop);
initPages(render, refreshTop);
await refreshTop();
