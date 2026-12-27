import { useSyncExternalStore } from "react";
import { zhCN } from "./locales/zh-CN";

// The dashboard and Dex read these two non-sensitive preferences on separate origins.
export function savePreference(key: "slipway_theme" | "slipway_locale", value: string) {
  const domain = location.hostname.match(/^(?:dex|slipway|api)\.(.+\..+)$/)?.[1];
  const scope = domain ? `; Domain=${domain}` : "";
  const secure = location.protocol === "https:" ? "; Secure" : "";
  document.cookie = `${key}=${value}; Path=/; Max-Age=31536000; SameSite=Lax${scope}${secure}`;
}

function readLanguagePreference() {
  return document.cookie.match(/(?:^|;\s*)slipway_locale=(zh-CN|en|auto)(?:;|$)/)?.[1] ?? "auto";
}

function resolveLanguage(preference: string) {
  const lang = preference === "auto" ? navigator.language : preference;
  return /^zh/i.test(lang) ? "zh-CN" : "en";
}

let preference = readLanguagePreference();
export function languagePreference() {
  return preference;
}

export function locale() {
  return resolveLanguage(preference);
}

export function setLanguage(value: string) {
  preference = value;
  savePreference("slipway_locale", value);
  window.dispatchEvent(new Event("slipway:locale"));
}

function subscribe(refresh: () => void) {
  window.addEventListener("languagechange", refresh);
  window.addEventListener("slipway:locale", refresh);
  return () => {
    window.removeEventListener("languagechange", refresh);
    window.removeEventListener("slipway:locale", refresh);
  };
}

// Subscribe once at the root. Switching language keeps forms and log streams mounted.
export function useLanguage() {
  useSyncExternalStore(subscribe, () => preference + locale());
  return locale();
}

export type Message = keyof typeof zhCN;

export function tr(key: Message, values?: Record<string, string | number>) {
  const text = locale() === "zh-CN" ? zhCN[key] : key;
  return values ? text.replace(/\{(\w+)\}/g, (_, name) => String(values[name])) : text;
}

// Preserve unknown server diagnostics and user-supplied values verbatim.
export function errorText(message: string) {
  return Object.hasOwn(zhCN, message) ? tr(message as Message) : message;
}
