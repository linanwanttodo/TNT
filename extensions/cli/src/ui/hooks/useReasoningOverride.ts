import { useSyncExternalStore } from "react";

import {
  getReasoningOverride,
  subscribeReasoningOverride,
  type ReasoningDepth,
} from "../../session/reasoningOverride.js";

export function useReasoningOverride(): ReasoningDepth | null {
  return useSyncExternalStore(
    subscribeReasoningOverride,
    getReasoningOverride,
    getReasoningOverride,
  );
}
