import fs from "node:fs";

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

import { getGlobalContextFilePath } from "./paths";
import { writeFileAtomically } from "./atomicWrite.js";

export type GlobalContextModelSelections = Partial<
  Record<ModelRole, string | null>
>;

export type GlobalContextType = {
  indexingPaused: boolean;
  lastSelectedProfileForWorkspace: {
    [workspaceIdentifier: string]: string | null;
  };
  lastSelectedOrgIdForWorkspace: {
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
  hasDismissedConfigTsNoticeJetBrains: boolean;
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

  getSharedConfig(): SharedConfigSchema {
    const sharedConfig = this.get("sharedConfig") ?? {};
    const result = sharedConfigSchema.safeParse(sharedConfig);
    if (result.success) {
      return result.data;
    } else {
      // in case of damaged shared config, repair it
      // Attempt to salvage any values that are security concerns
      console.error("Failed to load shared config, salvaging...", result.error);
      const salvagedConfig = salvageSharedConfig(sharedConfig);
      try {
        this.update("sharedConfig", salvagedConfig);
      } catch (error) {
        // Malformed file: keep the salvaged values in memory, preserve
        // the original file for manual repair.
        console.error("Failed to persist salvaged shared config:", error);
      }
      return salvagedConfig;
    }
  }

  updateSharedConfig(
    newValues: Partial<SharedConfigSchema>,
  ): SharedConfigSchema {
    const currentSharedConfig = this.getSharedConfig();
    const updatedSharedConfig = { ...currentSharedConfig, ...newValues };
    this.update("sharedConfig", updatedSharedConfig);
    return updatedSharedConfig;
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
