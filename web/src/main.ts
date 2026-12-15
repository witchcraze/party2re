import "./style.css";
import { api } from "./api/client";
import { initialLanguage, saveLanguage, t, type Language, type MessageKey } from "./i18n";
import { renderPresence, type PresenceState } from "./presence";

let language = initialLanguage();
let presence: PresenceState = { kind: "loading" };

function render(): void {
  document.documentElement.lang = language;
  document.title = t(language, "title");
  for (const element of document.querySelectorAll<HTMLElement>("[data-i18n]")) {
    element.textContent = t(language, element.dataset.i18n as MessageKey);
  }
  for (const button of document.querySelectorAll<HTMLButtonElement>("[data-language]")) {
    button.setAttribute("aria-pressed", String(button.dataset.language === language));
  }
  renderPresence(presence, language);
}

async function loadPresence(): Promise<PresenceState> {
  try {
    const { data, error, response } = await api.GET("/api/v1/presence");
    if (data) return { kind: "loaded", observation: data };
    // A non-JSON error body (such as a proxy's HTML 502) arrives as a string.
    const code =
      typeof error === "object" && error !== null && "code" in error && typeof error.code === "string" ? error.code : undefined;
    return { kind: "failed", errorKey: code ? `error.${code}` : `error.http.${response.status}` };
  } catch (err) {
    return { kind: "failed", errorKey: err instanceof TypeError ? "error.network" : "error.unknown" };
  }
}

for (const button of document.querySelectorAll<HTMLButtonElement>("[data-language]")) {
  button.addEventListener("click", () => {
    language = button.dataset.language as Language;
    saveLanguage(language);
    render();
  });
}

render();
presence = await loadPresence();
render();
