import en from "./locales/en.json";
import ja from "./locales/ja.json";

export type MessageKey = keyof typeof ja;
export type EnglishKey = keyof typeof en;
const dictionaries: Record<"ja" | "en", Record<MessageKey, string>> = { ja, en };
export type Language = keyof typeof dictionaries;

const storageKey = "party2.language";

function isLanguage(value: unknown): value is Language {
  return value === "ja" || value === "en";
}

/** The saved choice, else the first supported browser language, else English. */
export function initialLanguage(): Language {
  let saved: string | null = null;
  try {
    saved = localStorage.getItem(storageKey);
  } catch {
    // Storage can be unavailable (private mode, blocked cookies); detection still works.
  }
  if (isLanguage(saved)) return saved;
  for (const tag of navigator.languages) {
    const base = tag.toLowerCase().split("-")[0];
    if (isLanguage(base)) return base;
  }
  return "en";
}

export function saveLanguage(language: Language): void {
  try {
    localStorage.setItem(storageKey, language);
  } catch {
    // The switch still applies to this page view.
  }
}

export function t(language: Language, key: MessageKey, vars: Record<string, string | number> = {}): string {
  return dictionaries[language][key].replace(/\{(\w+)\}/g, (match, name: string) => String(vars[name] ?? match));
}

/** Translates a server-provided code or ID, keeping the source label when the dictionary has no entry. */
export function translate(language: Language, key: string, fallback: string): string {
  const dictionary: Record<string, string> = dictionaries[language];
  return Object.hasOwn(dictionary, key) ? dictionary[key]! : fallback;
}
