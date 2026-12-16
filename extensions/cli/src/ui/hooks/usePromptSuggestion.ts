import {
  getPromptSuggestion,
  subscribePromptSuggestion,
  type PromptSuggestion,
} from "@tnt/engine/session/promptSuggestion.js";
import { useSyncExternalStore } from "react";

export type { PromptSuggestion };

export function usePromptSuggestion(): PromptSuggestion | null {
  return useSyncExternalStore(
    subscribePromptSuggestion,
    getPromptSuggestion,
    getPromptSuggestion,
  );
}
