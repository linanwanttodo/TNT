// Valid config tab names
export type ConfigTab =
  | "models"
  | "permissions"
  | "plugins"
  | "mcp"
  | "appearance"
  | "tools"
  | "rules"
  | "advanced"
  | "help";

// TODO: Move all the routes here
export const ROUTES = {
  HOME: "/",
  HOME_INDEX: "/index.html",
  CONFIG: "/config",
  THEME: "/theme",
  STATS: "/stats",
  MEETING: "/meeting",
  AUTOMATION: "/automation",
  // EXAMPLE_ROUTE_WITH_PARAMS: (params: ParamsType) => `/route/${params}`,
};

// Helper function to build config URLs with tabs
export const buildConfigRoute = (tab?: ConfigTab): string => {
  return tab ? `${ROUTES.CONFIG}?tab=${tab}` : ROUTES.CONFIG;
};

// Typed config route builders for common tabs
export const CONFIG_ROUTES = {
  MODELS: buildConfigRoute("models"),
  RULES: buildConfigRoute("rules"),
  TOOLS: buildConfigRoute("tools"),
  PERMISSIONS: buildConfigRoute("permissions"),
  APPEARANCE: buildConfigRoute("appearance"),
  ADVANCED: buildConfigRoute("advanced"),
  SETTINGS: buildConfigRoute("appearance"),
  HELP: buildConfigRoute("help"),
} as const;

import { useContext } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { IdeMessengerContext } from "../context/IdeMessenger";

/**
 * Open settings in the editor area (singleton panel).
 * When already inside that panel, navigate internally instead.
 */
export function useOpenSettings(): (tab?: string) => void {
  const ideMessenger = useContext(IdeMessengerContext);
  const navigate = useNavigate();
  const location = useLocation();
  return (tab?: string) => {
    if (location.pathname === ROUTES.CONFIG) {
      navigate(tab ? `${ROUTES.CONFIG}?tab=${tab}` : ROUTES.CONFIG);
    } else {
      ideMessenger.post("settings/openEditor", tab ? { tab } : undefined);
    }
  };
}
