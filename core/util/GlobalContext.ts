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
  /**
   * Read-modify-write one key. A malformed existing file is NEVER deleted
   * or overwritten (audit #15/#20): the update throws so the caller sees
   * the failure and the original bytes survive for manual repair. The
   * old salvage-and-recreate path silently discarded every other key
   * (including MCP OAuth tokens) on a single JSON typo.
   */
  update<T extends keyof GlobalContextType>(
    key: T,
    value: GlobalContextType[T],
  ) {
    const filepath = getGlobalContextFilePath();
    if (!fs.existsSync(filepath)) {
      writeFileAtomically(filepath, JSON.stringify({ [key]: value }, null, 2));
      return;
    }
    const data = fs.readFileSync(filepath, "utf-8");
    let parsed: unknown;
    try {
      parsed = JSON.parse(data);
    } catch (e: any) {
      throw new Error(
        `Refusing to overwrite malformed global context file ${filepath}: ${e?.message ?? e}. Fix or remove the file manually; no values were written.`,
      );
    }
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      throw new Error(
        `Refusing to overwrite malformed global context file ${filepath}: root is not an object. Fix or remove the file manually; no values were written.`,
      );
    }
    (parsed as Record<string, unknown>)[key] = value;
    writeFileAtomically(filepath, JSON.stringify(parsed, null, 2));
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
      // Never delete the corrupted file on read (audit #15/#20): it may
      // hold OAuth tokens / selections the user can still repair by hand.
      console.warn(
        `Error parsing global context (file preserved, not deleted): ${e}`,
      );
      if (key === "sharedConfig") {
        // Privacy fail-safe: salvage security-sensitive sharedConfig
        // values read-only so e.g. allowAnonymousTelemetry=false is not
        // silently reset to its default by a JSON typo elsewhere.
        try {
          const match = data.match(/"sharedConfig"\s*:\s*({[^}]*})/);
          if (match) {
            const salvaged = salvageSharedConfig(JSON.parse(match[1]));
            if (Object.keys(salvaged).length > 0) {
              return salvaged as GlobalContextType[T];
            }
          }
        } catch {
          // Salvage is best-effort.
        }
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

  /**
   * Missing file -> {}. Malformed file -> null: readers use defaults,
   * writers refuse to clobber a repairable settings.json (audit #20).
   */
  private readUserSettings(): Record<string, any> | null {
    let raw: string;
    try {
      raw = fs.readFileSync(this.settingsFilePath(), "utf-8");
    } catch (error: any) {
      return error?.code === "ENOENT" ? {} : null;
    }
    try {
      const parsed = JSON.parse(raw);
      return parsed && typeof parsed === "object" && !Array.isArray(parsed)
        ? parsed
        : null;
    } catch {
      return null;
    }
  }

  getSharedConfig(): SharedConfigSchema {
    const settings = this.readUserSettings() ?? {};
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
    // Privacy fail-safe (audit #15): when unified settings do not carry
    // a value, salvage it read-only from the legacy globalContext
    // sharedConfig (even when that file is corrupted) so e.g.
    // allowAnonymousTelemetry=false is never silently reset to default.
    // Settings values always win; nothing is written back here.
    try {
      const legacy = this.get("sharedConfig") as
        | Record<string, unknown>
        | undefined;
      if (legacy && typeof legacy === "object") {
        const salvaged = salvageSharedConfig(legacy);
        for (const [key, value] of Object.entries(salvaged)) {
          if (shared[key] === undefined && value !== undefined) {
            shared[key] = value;
          }
        }
      }
    } catch {
      // Salvage is best-effort.
    }
    const result = sharedConfigSchema.safeParse(shared);
    return result.success ? result.data : salvageSharedConfig(shared);
  }

  updateSharedConfig(
    newValues: Partial<SharedConfigSchema>,
  ): SharedConfigSchema {
    const settings = this.readUserSettings();
    if (settings === null) {
      console.error(
        `Refusing to overwrite malformed settings file: ${this.settingsFilePath()}`,
      );
      return this.getSharedConfig();
    }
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
