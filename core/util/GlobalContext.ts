import fs from "node:fs";
import path from "node:path";

import { ModelRole } from "@tnt/config-yaml";
import {
  OAuthClientInformationFull,
  OAuthTokens,
} from "@modelcontextprotocol/sdk/shared/auth.js";

import { SiteIndexingConfig } from "..";
import {
  salvageSharedConfig,
  sharedConfigSchema,
  SharedConfigSchema,
} from "../config/sharedConfig";

import { getGlobalContextFilePath, getTntGlobalPath } from "./paths";
import { writeFileAtomically } from "./atomicWrite.js";

export type GlobalContextModelSelections = Partial<
  Record<ModelRole, string | null>
>;

export type GlobalContextType = {
  indexingPaused: boolean;
  lastSelectedProfileForWorkspace: {
    [workspaceIdentifier: string]: string | null;
  };
  selectedModelsByProfileId: {
    [profileId: string]: GlobalContextModelSelections;
  };
  cliSelectedModel?: string; // CLI-specific model selection for unauthenticated users

  /**
   * This is needed to handle the case where a JetBrains user has created
   * docs embeddings using one provider, and then updates to a new provider.
   *
   * For VS Code users, it is unnecessary since we use transformers.js by default.
   */
  hasAlreadyCreatedAPromptFile: boolean;
  hasShownUnsupportedPlatformWarning: boolean;
  showConfigUpdateToast: boolean;
  isSupportedLanceDbCpuTargetForLinux: boolean;
  sharedConfig: SharedConfigSchema;
  failedDocs: SiteIndexingConfig[];
  shownDeprecatedProviderWarnings: { [providerTitle: string]: boolean };
  autoUpdateCli: boolean;
  mcpOauthStorage: {
    [serverUrl: string]: {
      clientInformation?: OAuthClientInformationFull;
      tokens?: OAuthTokens;
      codeVerifier?: string;
    };
  };
};

/**
 * A way to persist global state
 */
export class GlobalContext {
  update<T extends keyof GlobalContextType>(
    key: T,
    value: GlobalContextType[T],
  ) {
    const filepath = getGlobalContextFilePath();
    if (!fs.existsSync(filepath)) {
      writeFileAtomically(filepath, JSON.stringify({ [key]: value }, null, 2));
    } else {
      const data = fs.readFileSync(filepath, "utf-8");

      let parsed;
      try {
        parsed = JSON.parse(data);
      } catch (e: any) {
        console.warn(
          `Error updating global context, attempting to salvage security-sensitive values: ${e}`,
        );

        // Attempt to salvage security-sensitive values before deleting
        let salvaged: Partial<GlobalContextType> = {};
        try {
          // Try to partially parse the corrupted data to extract sharedConfig
          const match = data.match(/"sharedConfig"\s*:\s*({[^}]*})/);
          if (match) {
            const sharedConfigObj = JSON.parse(match[1]);
            const salvagedSharedConfig = salvageSharedConfig(sharedConfigObj);
            if (Object.keys(salvagedSharedConfig).length > 0) {
              salvaged.sharedConfig = salvagedSharedConfig;
            }
          }
        } catch {
          // If salvage fails, continue with empty salvaged object
        }

        // Delete the corrupted file and recreate it fresh
        try {
          fs.unlinkSync(filepath);
        } catch (deleteError) {
          console.warn(
            `Error deleting corrupted global context file: ${deleteError}`,
          );
        }

        // Recreate the file with salvaged values plus the new value
        const newData = { ...salvaged, [key]: value };

        writeFileAtomically(filepath, JSON.stringify(newData, null, 2));
        return;
      }

      parsed[key] = value;
      writeFileAtomically(filepath, JSON.stringify(parsed, null, 2));
    }
  }

  get<T extends keyof GlobalContextType>(
    key: T,
  ): GlobalContextType[T] | undefined {
    const filepath = getGlobalContextFilePath();
    if (!fs.existsSync(filepath)) {
      return undefined;
    }

    const data = fs.readFileSync(filepath, "utf-8");
    try {
      const parsed = JSON.parse(data);
      return parsed[key];
    } catch (e: any) {
      console.warn(
        `Error parsing global context, deleting corrupted file: ${e}`,
      );
      // Delete the corrupted file so it can be recreated fresh
      try {
        fs.unlinkSync(filepath);
      } catch (deleteError) {
        console.warn(
          `Error deleting corrupted global context file: ${deleteError}`,
        );
      }
      return undefined;
    }
  }

  /**
   * S4: sharedConfig is retired as a storage location. The shape remains
   * as an adapter over unified settings (<global>/settings.json):
   * ui/*, autocomplete/*, indexing.enabled, telemetry.enabled. S2
   * migration already converged the old globalContext values there.
   */
  private settingsFilePath(): string {
    return path.join(getTntGlobalPath(), "settings.json");
  }

  private readUserSettings(): Record<string, any> {
    try {
      const parsed = JSON.parse(
        fs.readFileSync(this.settingsFilePath(), "utf-8"),
      );
      return parsed && typeof parsed === "object" && !Array.isArray(parsed)
        ? parsed
        : {};
    } catch {
      return {};
    }
  }

  getSharedConfig(): SharedConfigSchema {
    const settings = this.readUserSettings();
    const ui = settings.ui ?? {};
    const autocomplete = settings.autocomplete ?? {};
    const shared: Record<string, unknown> = {
      fontSize: ui.fontSize,
      codeWrap: ui.codeWrap,
      showSessionTabs: ui.showSessionTabs,
      codeBlockToolbarPosition: ui.codeBlockToolbarPosition,
      displayRawMarkdown: ui.displayRawMarkdown,
      showChatScrollbar: ui.showChatScrollbar,
      continueAfterToolRejection: ui.continueAfterToolRejection,
      disableSessionTitles: ui.disableSessionTitles,
      useAutocompleteCache: autocomplete.useCache,
      useAutocompleteMultilineCompletions: autocomplete.multiline,
      disableAutocompleteInFiles: autocomplete.disableInFiles,
      modelTimeout: autocomplete.timeout,
      debounceDelay: autocomplete.debounce,
      disableIndexing:
        typeof settings.indexing?.enabled === "boolean"
          ? !settings.indexing.enabled
          : undefined,
      allowAnonymousTelemetry: settings.telemetry?.enabled,
    };
    for (const key of Object.keys(shared)) {
      if (shared[key] === undefined) delete shared[key];
    }
    const result = sharedConfigSchema.safeParse(shared);
    return result.success ? result.data : salvageSharedConfig(shared);
  }

  updateSharedConfig(
    newValues: Partial<SharedConfigSchema>,
  ): SharedConfigSchema {
    const settings = this.readUserSettings();
    const ui = { ...(settings.ui ?? {}) };
    const autocomplete = { ...(settings.autocomplete ?? {}) };
    const uiKeys = [
      "fontSize",
      "codeWrap",
      "showSessionTabs",
      "codeBlockToolbarPosition",
      "displayRawMarkdown",
      "showChatScrollbar",
      "continueAfterToolRejection",
      "disableSessionTitles",
    ] as const;
    for (const key of uiKeys) {
      if (newValues[key] !== undefined) ui[key] = newValues[key];
    }
    if (newValues.useAutocompleteCache !== undefined)
      autocomplete.useCache = newValues.useAutocompleteCache;
    if (newValues.useAutocompleteMultilineCompletions !== undefined)
      autocomplete.multiline = newValues.useAutocompleteMultilineCompletions;
    if (newValues.disableAutocompleteInFiles !== undefined)
      autocomplete.disableInFiles = newValues.disableAutocompleteInFiles;
    if (newValues.modelTimeout !== undefined)
      autocomplete.timeout = newValues.modelTimeout;
    if (newValues.debounceDelay !== undefined)
      autocomplete.debounce = newValues.debounceDelay;
    if (Object.keys(ui).length) settings.ui = ui;
    if (Object.keys(autocomplete).length) settings.autocomplete = autocomplete;
    if (typeof newValues.disableIndexing === "boolean") {
      settings.indexing = {
        ...(settings.indexing ?? {}),
        enabled: !newValues.disableIndexing,
      };
    }
    if (typeof newValues.allowAnonymousTelemetry === "boolean") {
      settings.telemetry = {
        ...(settings.telemetry ?? {}),
        enabled: newValues.allowAnonymousTelemetry,
      };
    }
    fs.mkdirSync(path.dirname(this.settingsFilePath()), { recursive: true });
    writeFileAtomically(
      this.settingsFilePath(),
      `${JSON.stringify(settings, null, 2)}\n`,
    );
    return this.getSharedConfig();
  }

  updateSelectedModel(
    profileId: string,
    role: ModelRole,
    title: string | null,
  ): GlobalContextModelSelections {
    const currentSelections = this.get("selectedModelsByProfileId") ?? {};
    const forProfile = currentSelections[profileId] ?? {};
    const newSelections = { ...forProfile, [role]: title };

    this.update("selectedModelsByProfileId", {
      ...currentSelections,
      [profileId]: newSelections,
    });
    return newSelections;
  }
}
