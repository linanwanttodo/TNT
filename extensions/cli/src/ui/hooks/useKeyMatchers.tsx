/**
 * @license
 * Copyright 2026 Google LLC
 * SPDX-License-Identifier: Apache-2.0
 */

import React from "react";
import { createContext, useContext } from "react";

import {
  type KeyBindingConfig,
  defaultKeyBindingConfig,
} from "../key/keyBindings.js";
import { defaultKeyMatchers, type KeyMatchers } from "../key/keyMatchers.js";

export const KeyMatchersContext =
  createContext<KeyMatchers>(defaultKeyMatchers);

export const KeyBindingConfigContext = createContext<KeyBindingConfig>(
  defaultKeyBindingConfig,
);

export const KeyMatchersProvider = ({
  children,
  value,
  config,
}: {
  children: React.ReactNode;
  value: KeyMatchers;
  config?: KeyBindingConfig;
}): React.JSX.Element => (
  <KeyMatchersContext.Provider value={value}>
    <KeyBindingConfigContext.Provider value={config ?? defaultKeyBindingConfig}>
      {children}
    </KeyBindingConfigContext.Provider>
  </KeyMatchersContext.Provider>
);

/**
 * Hook to retrieve the currently active key matchers.
 * Defaults to defaultKeyMatchers if no provider is present, allowing tests to run without explicit wrappers.
 */
export function useKeyMatchers(): KeyMatchers {
  return useContext(KeyMatchersContext);
}

/**
 * Hook to retrieve the key binding configuration behind the active matchers.
 * Defaults to the built-in bindings when no provider is present.
 */
export function useKeyBindingConfig(): KeyBindingConfig {
  return useContext(KeyBindingConfigContext);
}
