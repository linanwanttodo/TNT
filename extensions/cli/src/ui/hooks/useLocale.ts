import { getLocale, subscribeLocale, type Locale } from "core/i18n/index.js";
import { useSyncExternalStore } from "react";

export function useLocale(): Locale {
  return useSyncExternalStore(subscribeLocale, getLocale, getLocale);
}
