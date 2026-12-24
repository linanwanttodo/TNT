import { useSyncExternalStore } from "react";

import {
  getReasoningOverride,
  subscribeReasoningOverride,
  type ReasoningDepth,
} from "core/session/reasoningOverride.js";

export function useReasoningOverride(): ReasoningDepth | null {
  return useSyncExternalStore(
    subscribeReasoningOverride,
    getReasoningOverride,
    getReasoningOverride,
  );
}
