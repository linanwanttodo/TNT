/**
 * @license
 * Copyright 2025 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

import { useEffect, useRef } from "react";

import {
  useKeypressContext,
  type KeypressHandler,
  type Key,
  type KeypressPriority,
} from "../contexts/KeypressContext.js";

export type { Key };

/**
 * A hook that listens for keypress events from stdin.
 *
 * @param onKeypress - The callback function to execute on each keypress.
 * @param options - Options to control the hook's behavior.
 * @param options.isActive - Whether the hook should be actively listening for input.
 * @param options.priority - Priority level (integer or KeypressPriority enum) or boolean for backward compatibility.
 */
export function useKeypress(
  onKeypress: KeypressHandler,
  {
    isActive,
    priority,
  }: { isActive: boolean; priority?: KeypressPriority | boolean },
) {
  const { subscribe, unsubscribe } = useKeypressContext();
  // Dispatch through the latest callback instead of re-subscribing on every
  // render. Callers pass an inline handler closing over state, so the effect
  // rebuilt the subscription after each commit; a key written between the
  // commit and that passive effect was handled by the previous render's
  // closure - a transition-prefixed Ctrl+U cleared the old step, and text
  // typed just after Enter was appended to the field the wizard had left.
  const handlerRef = useRef(onKeypress);
  handlerRef.current = onKeypress;

  useEffect(() => {
    if (!isActive) {
      return;
    }

    const handler: KeypressHandler = (key) => handlerRef.current(key);
    subscribe(handler, priority);
    return () => {
      unsubscribe(handler);
    };
  }, [isActive, subscribe, unsubscribe, priority]);
}
