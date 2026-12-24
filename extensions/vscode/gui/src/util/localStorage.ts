import { JSONContent } from "@tiptap/react";
import { OnboardingStatus } from "../components/OnboardingCard";

type LocalStorageTypes = {
  isExploreDialogOpen: boolean;
  hasDismissedExploreDialog: boolean;
  onboardingStatus?: OnboardingStatus;
  hasDismissedOnboardingCard: boolean;
  mainTextEntryCounter: number;
  ide: "vscode" | "jetbrains";
  vsCodeUriScheme: string;
  fontSize: number;
  [key: `inputHistory_${string}`]: JSONContent[];
  extensionVersion: string;
  showTutorialCard: boolean;
  shownProfilesIntroduction: boolean;
  disableIndexing: boolean;
  hasDismissedDeprecationBanner: boolean;
  contextUsageCollapsed: boolean;
  language: "zh" | "en";
  /**
   * Workflow timeline direction. Key name matches the planned unified
   * settings key `ui.workflowDirection` so it can migrate as-is when the
   * settings page lands; until then it lives in GUI local preferences.
   */
  "ui.workflowDirection": "vertical" | "horizontal";
  agentSettingsPrefs: AgentSettingsPrefs;
  /** Set once legacy prefs were reported to unified settings (S2). */
  settingsLocalStorageReportedV1: boolean;
  agentModelConfigs: Record<string, AgentModelPrefs>;
  /** Favorite model keys (`<kernelId>::<modelValue>`), in insertion order. */
  favoriteModels: string[];
};

export interface AgentModelPrefs {
  context?: string;
  effort?: string;
  /**
   * Stored preferences only: no engine code consumes agentModelConfigs yet,
   * so Fast/MAX Mode (like Context/Effort) do not change native requests.
   * The selector labels them as preference-only.
   */
  fast?: boolean;
  maxMode?: boolean;
}

export interface AgentSettingsPrefs {
  submitWithCtrlEnter?: boolean;
  newMessages?: "steer" | "queue";
  queuedMessages?: "steer" | "queue";
  usageSummary?: "auto" | "always" | "never";
  agentAutocomplete?: boolean;
  autoApproveModeTransitions?: boolean;
  includeThirdPartyConfigs?: boolean;
  webSearchTool?: boolean;
  autoAcceptWebSearch?: boolean;
  webFetchTool?: boolean;
  waitForMcpAuth?: boolean;
}

export enum LocalStorageKey {
  IsExploreDialogOpen = "isExploreDialogOpen",
  HasDismissedExploreDialog = "hasDismissedExploreDialog",
}

export function getLocalStorage<T extends keyof LocalStorageTypes>(
  key: T,
): LocalStorageTypes[T] | undefined {
  const value = localStorage.getItem(key);

  if (value === null) {
    return undefined;
  }

  try {
    return JSON.parse(value);
  } catch (error) {
    console.error(
      `Error parsing ${key} from local storage. Value was ${value}\n\n`,
      error,
    );
    return undefined;
  }
}

export function setLocalStorage<T extends keyof LocalStorageTypes>(
  key: T,
  value: LocalStorageTypes[T],
): void {
  localStorage.setItem(key, JSON.stringify(value));

  // Dispatch custom event to notify current tab listeners
  window.dispatchEvent(
    new CustomEvent("localStorageChange", {
      detail: { key, value },
    }),
  );
}
