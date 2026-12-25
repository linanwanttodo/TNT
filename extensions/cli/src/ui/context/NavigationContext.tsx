import React, {
  createContext,
  ReactNode,
  useCallback,
  useContext,
  useReducer,
} from "react";

/**
 * Navigation screens for the UI
 * Only one screen can be active at a time
 */
export type NavigationScreen =
  | "chat" // Normal chat interface
  | "model" // Model selector
  | "addModel" // Add-model form
  | "mcp" // MCP selector
  | "mcpMarket" // MCP marketplace
  | "plugins" // Plugin browser
  | "skills" // Skills browser
  | "session" // Session selector
  | "subagents" // Delegated transcripts of the current session
  | "tree" // Entries of the current session, for switching or branching
  | "diff" // Full-screen diff overlay
  | "update" // Update selector
  | "edit" // Edit message selector
  | "jobs" // Background Jobs selector
  | "taskBoard" // Unified todo, job and team task board
  | "teamTasks" // Shared task list for the active team run
  | "export" // Export session selector
  | "theme" // Theme picker with live preview
  | "config" // Settings browser/editor
  | "palette" // Ctrl+P command palette
  | "usage"; // Usage, spend and context panel

interface NavigationState {
  currentScreen: NavigationScreen;
  // Screen-specific data passed to the active screen
  screenData?: any;
}

/**
 * Navigation actions
 */
type NavigationAction =
  | { type: "NAVIGATE_TO"; screen: NavigationScreen; data?: any }
  | { type: "CLOSE_SCREEN" };

/**
 * Navigation reducer - handles all state transitions deterministically
 */
function navigationReducer(
  state: NavigationState,
  action: NavigationAction,
): NavigationState {
  switch (action.type) {
    case "NAVIGATE_TO":
      return {
        currentScreen: action.screen,
        screenData: action.data ?? null,
      };

    case "CLOSE_SCREEN":
      return {
        currentScreen: "chat",
        screenData: null,
      };

    default:
      return state;
  }
}

interface NavigationContextValue {
  // Current navigation state
  state: NavigationState;

  // Navigation methods
  navigateTo: (screen: NavigationScreen, data?: any) => void;
  closeCurrentScreen: () => void;

  // Check if a specific screen is active
  isScreenActive: (screen: NavigationScreen) => boolean;
}

const NavigationContext = createContext<NavigationContextValue | undefined>(
  undefined,
);

export function useNavigation() {
  const context = useContext(NavigationContext);
  if (!context) {
    throw new Error("useNavigation must be used within NavigationProvider");
  }
  return context;
}

interface NavigationProviderProps {
  children: ReactNode;
}

export function NavigationProvider({ children }: NavigationProviderProps) {
  const [state, dispatch] = useReducer(navigationReducer, {
    currentScreen: "chat",
    screenData: null,
  });

  const navigateTo = useCallback((screen: NavigationScreen, data?: any) => {
    dispatch({ type: "NAVIGATE_TO", screen, data });
  }, []);

  const closeCurrentScreen = useCallback(() => {
    dispatch({ type: "CLOSE_SCREEN" });
  }, []);

  const isScreenActive = useCallback(
    (screen: NavigationScreen): boolean => {
      return state.currentScreen === screen;
    },
    [state.currentScreen],
  );

  const value: NavigationContextValue = {
    state,
    navigateTo,
    closeCurrentScreen,
    isScreenActive,
  };

  return (
    <NavigationContext.Provider value={value}>
      {children}
    </NavigationContext.Provider>
  );
}
