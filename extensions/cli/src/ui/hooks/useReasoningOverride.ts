import {
  getReasoningOverride,
  subscribeReasoningOverride,
  type ReasoningDepth,
} from "core/session/reasoningOverride.js";
import { useSyncExternalStore } from "react";

export function useReasoningOverride(): ReasoningDepth | null {
  return useSyncExternalStore(
    subscribeReasoningOverride,
    getReasoningOverride,
    getReasoningOverride,
  );
}
