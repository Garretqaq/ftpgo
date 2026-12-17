import { zhCN } from "./zh-CN";
import { enUS } from "./en-US";
import { useAppStore } from "../stores/useAppStore";

export type LangCode = "zh-CN" | "en-US";

export function getDict(lang: string) {
  return lang === "en-US" ? enUS : zhCN;
}

export function useI18n() {
  const language = useAppStore((s) => s.settings.language);
  return getDict(language);
}

export function formatErrorMessage(err: unknown, lang: string): string {
  const dict = getDict(lang);
  const raw = err instanceof Error ? err.message : String(err ?? "");
  const match = raw.match(/^\[([A-Z0-9_]+)\]\s*(.*)$/);
  if (match && match[1]) {
    const code = match[1] as keyof typeof dict.errors;
    const translated = dict.errors[code];
    if (translated) {
      return match[2] ? `${translated} (${match[2]})` : translated;
    }
  }
  return raw || dict.errors.UNKNOWN;
}
