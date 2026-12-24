import React from "react";

import { NavigationProvider } from "./context/NavigationContext.js";
import { KeypressProvider } from "./contexts/KeypressContext.js";
import { KeyMatchersProvider } from "./hooks/useKeyMatchers.js";
import type { KeyBindingConfig } from "./key/keyBindings.js";
import type { KeyMatchers } from "./key/keyMatchers.js";
import { TUIChat } from "./TUIChat.js";

interface AppRootProps {
  remoteUrl?: string;
  remoteToken?: string;
  configPath?: string;
  initialPrompt?: string;
  resume?: boolean;
  /** Specific session a resume should open; omitted means the newest root. */
  sessionId?: string;
  fork?: string;
  /** Model rounds allowed per turn before the turn is cut short. */
  maxSteps?: number;
  additionalRules?: string[];
  additionalPrompts?: string[];
  keyMatchers?: KeyMatchers;
  keyBindingConfig?: KeyBindingConfig;
}

/**
 * Root component that wraps TUIChat with all necessary providers
 * This is the main entry point for the UI application
 */
export const AppRoot: React.FC<AppRootProps> = (props) => {
  const { keyMatchers, keyBindingConfig, ...chatProps } = props;
  return (
    <KeypressProvider>
      <NavigationProvider>
        {keyMatchers ? (
          <KeyMatchersProvider value={keyMatchers} config={keyBindingConfig}>
            <TUIChat {...chatProps} />
          </KeyMatchersProvider>
        ) : (
          <TUIChat {...chatProps} />
        )}
      </NavigationProvider>
    </KeypressProvider>
  );
};
