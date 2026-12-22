import fs from "node:fs";

import {
  AssistantUnrolled,
  decodePackageIdentifier,
  mergeUnrolledAssistants,
  PackageIdentifier,
} from "@tnt/config-yaml";
import { DefaultApiInterface } from "@tnt/sdk/dist/api/dist/index.js";

import { loadMarkdownRulesWithMetadata } from "../agent/systemMessage.js";
import { BaseCommandOptions } from "../commands/BaseCommandOptions.js";
import { isStringRule } from "../config/hubLoader.js";
import { loadConfiguration, type ConfigSource } from "../config/loader.js";
import { defaultConfigPath } from "../config/modelSelection.js";
import { t } from "../i18n/index.js";
import { getErrorString } from "../utils/error.js";
import { logger } from "../utils/logger.js";

import { BaseService, ServiceWithDependencies } from "./BaseService.js";
import { serviceContainer } from "./ServiceContainer.js";
import { ToolPermissionServiceState } from "./ToolPermissionService.js";
import {
  AgentFileServiceState,
  ApiClientServiceState,
  ConfigServiceState,
  SERVICE_NAMES,
} from "./types.js";

interface ConfigServiceInit {
  configPath: string | undefined;
  apiClient: DefaultApiInterface;
  agentFileState: AgentFileServiceState;
  injectedConfigOptions?: BaseCommandOptions;
  isHeadless?: boolean;
}
/**
 * Service for managing configuration state and operations
 * Handles loading configs from files or assistant slugs
 */
export class ConfigService
  extends BaseService<ConfigServiceState>
  implements ServiceWithDependencies
{
  /**
   * Which source the last load resolved. A reload has to go back through the
   * same route: an explicit --config file is passed again, while the default
   * config.yaml goes back as a default file so unified-settings models are
   * merged in as they were on startup.
   */
  private configSourceType: ConfigSource["type"] | undefined;

  constructor() {
    super("ConfigService", {
      config: null,
      configPath: undefined,
      selectedModel: null,
    });
  }

  /**
   * Declare dependencies on other services
   */
  getDependencies(): string[] {
    return [
      SERVICE_NAMES.AUTH,
      SERVICE_NAMES.API_CLIENT,
      SERVICE_NAMES.AGENT_FILE,
    ];
  }

  getAdditionalBlocksFromOptions(
    injectedConfigOptions: BaseCommandOptions | undefined,
    agentFileState: AgentFileServiceState | undefined,
  ): {
    injected: PackageIdentifier[];
    additional: AssistantUnrolled;
  } {
    const packageIdentifiers: PackageIdentifier[] = [];
    const additional: AssistantUnrolled = {
      name: "hidden",
      version: "1.0.0",
      rules: [],
      mcpServers: [],
      prompts: [],
    };

    const options = injectedConfigOptions || {};

    this.processModels(options.model || [], agentFileState, packageIdentifiers);
    this.processMcpServers(
      options.mcp || [],
      agentFileState,
      packageIdentifiers,
      additional,
    );
    this.processAgentFileRules(agentFileState, packageIdentifiers);
    this.processRulesAndPrompts(
      options.rule || [],
      options.prompt || [],
      packageIdentifiers,
      additional,
    );
    this.processAgentFilePrompt(agentFileState, additional);

    return {
      injected: packageIdentifiers,
      additional,
    };
  }

  private processModels(
    models: string[],
    agentFileState: AgentFileServiceState | undefined,
    packageIdentifiers: PackageIdentifier[],
  ): void {
    const allModels = [...models];
    if (agentFileState?.agentFile?.model) {
      allModels.push(agentFileState.agentFile.model);
    }

    for (const model of allModels) {
      try {
        packageIdentifiers.push(decodePackageIdentifier(model));
      } catch (e) {
        logger.warn(`Failed to add model "${model}": ${getErrorString(e)}`);
      }
    }
  }

  private processMcpServers(
    mcps: string[],
    agentFileState: AgentFileServiceState | undefined,
    packageIdentifiers: PackageIdentifier[],
    additional: AssistantUnrolled,
  ): void {
    const allMcps = [
      ...mcps,
      ...(agentFileState?.parsedTools?.mcpServers || []),
    ];

    for (const mcp of allMcps) {
      try {
        if (this.isUrl(mcp)) {
          additional.mcpServers!.push({
            name: new URL(mcp).hostname,
            url: mcp,
          });
        } else {
          packageIdentifiers.push(decodePackageIdentifier(mcp));
        }
      } catch (e) {
        logger.warn(`Failed to add MCP server "${mcp}": ${getErrorString(e)}`);
      }
    }
  }

  private processAgentFileRules(
    agentFileState: AgentFileServiceState | undefined,
    packageIdentifiers: PackageIdentifier[],
  ): void {
    for (const rule of agentFileState?.parsedRules || []) {
      try {
        packageIdentifiers.push(decodePackageIdentifier(rule));
      } catch (e) {
        logger.warn(
          `Failed to get rule "${rule} (from agent file)": ${getErrorString(e)}`,
        );
      }
    }
  }

  private processRulesAndPrompts(
    rules: string[],
    prompts: string[],
    packageIdentifiers: PackageIdentifier[],
    additional: AssistantUnrolled,
  ): void {
    const allRulesAndPrompts = [...rules, ...prompts];

    for (const item of allRulesAndPrompts) {
      try {
        if (isStringRule(item)) {
          additional.rules!.push(item);
        } else {
          packageIdentifiers.push(decodePackageIdentifier(item));
        }
      } catch (e) {
        logger.warn(
          `Failed to load rule or prompt "${item}": ${getErrorString(e)}`,
        );
      }
    }
  }

  private processAgentFilePrompt(
    agentFileState: AgentFileServiceState | undefined,
    additional: AssistantUnrolled,
  ): void {
    if (agentFileState?.agentFile?.prompt) {
      additional.prompts!.push({
        name: `Agent prompt (${agentFileState.agentFile.name})`,
        prompt: agentFileState.agentFile.prompt,
        description: agentFileState.agentFile.description,
      });
    }
  }

  private isUrl(value: string): boolean {
    return value.startsWith("http://") || value.startsWith("https://");
  }

  async addDefaultChatModelIfNone(
    config: AssistantUnrolled,
    isHeadless?: boolean,
  ): Promise<AssistantUnrolled> {
    const hasChatModel = !!config.models?.find(
      (m) => !!m && (!m.roles || m.roles.includes("chat")),
    );
    if (!hasChatModel && isHeadless) {
      // Headless has nobody to answer the provider setup, so a run without a
      // chat model fails loudly. Interactive runs land on the provider setup
      // instead; the slug fallback that used to fill this gap resolved
      // through the package hub, which no longer exists - every startup
      // without a model printed its own failure to the terminal.
      throw new Error(t("services.noModelHeadless"));
    }
    return config;
  }

  private async loadConfig(
    init: ConfigServiceInit,
  ): Promise<ConfigServiceState> {
    const { configPath, apiClient, injectedConfigOptions, agentFileState } =
      init;
    const { injected, additional } = this.getAdditionalBlocksFromOptions(
      injectedConfigOptions,
      agentFileState,
    );

    const result = await loadConfiguration(
      configPath,
      apiClient,
      injected,
      init.isHeadless,
    );

    const loadedConfig = result.config;
    const merged = mergeUnrolledAssistants(loadedConfig, additional);

    const markdownRules = loadMarkdownRulesWithMetadata();
    if (markdownRules.length > 0) {
      const existingRuleContents = new Set(
        (merged.rules ?? []).map((r) => (typeof r === "string" ? r : r?.rule)),
      );
      const newRules = markdownRules.filter(
        (r) => !existingRuleContents.has(r.rule),
      );
      merged.rules = [...(merged.rules ?? []), ...newRules];
    }

    const withModel = await this.addDefaultChatModelIfNone(
      merged,
      init.isHeadless,
    );

    // The loader reads the default config.yaml when no --config path was
    // given, so the service has to record that file: without it a later
    // reload - a model added from the TUI, for one - had no path to re-read
    // and left the running process with the model list it started with.
    const resolvedConfigPath =
      configPath ??
      (result.source.type === "local-config-yaml"
        ? defaultConfigPath()
        : undefined);
    this.configSourceType = result.source.type;

    // Config URI persistence is now handled by the streamlined loader
    logger.debug("ConfigService initialized successfully");

    const state = {
      config: withModel,
      configPath: resolvedConfigPath,
      selectedModel: result.selectedModel ?? null,
    };
    this.setState(state);

    return state;
  }

  /**
   * Initialize the config service
   */
  async doInitialize(init: ConfigServiceInit): Promise<ConfigServiceState> {
    const result = await this.loadConfig(init);

    // Config URI persistence is now handled by the streamlined loader
    logger.debug("ConfigService initialized successfully");

    return result;
  }

  /**
   * Switch to a new configuration
   */
  async switchConfig(init: ConfigServiceInit): Promise<ConfigServiceState> {
    logger.debug("Switching configuration", {
      from: this.currentState.configPath,
      to: init.configPath,
    });

    try {
      const state = await this.loadConfig(init);
      logger.debug("Configuration switched successfully", {
        newConfigPath: init.configPath,
      });

      return state;
    } catch (error: any) {
      logger.error("Failed to switch configuration:", error);
      this.emit("error", error);
      throw error;
    }
  }

  /**
   * Reload the current configuration
   */
  async reload(
    init: Omit<ConfigServiceInit, "configPath">,
  ): Promise<ConfigServiceState> {
    // An explicit --config file stays explicit: its model table is exactly
    // what that file declares. The default config.yaml goes back through the
    // loader as a default file, because passing its path made the loader take
    // it for an explicit one and drop the unified-settings models on reload.
    const explicitPath =
      this.configSourceType === "cli-flag"
        ? this.currentState.configPath
        : undefined;
    // A run that started before any config.yaml existed recorded no path. By
    // the time it reloads, the interactive setup may have written the default
    // file, and that file is what the loader now reads.
    const hasDefaultFile =
      this.configSourceType === "local-config-yaml" ||
      fs.existsSync(defaultConfigPath());
    if (!explicitPath && !hasDefaultFile) {
      throw new Error(t("services.noConfigPathForReload"));
    }

    logger.debug("Reloading current configuration");

    return this.switchConfig({
      ...init,
      configPath: explicitPath,
    });
  }

  /**
   * Update the configuration path and notify the service container
   * This triggers automatic dependent service reloads via the reactive system
   */
  async updateConfigPath(newConfigPath: string | undefined): Promise<void> {
    logger.debug("Updating config path", {
      from: this.currentState.configPath,
      to: newConfigPath,
    });

    try {
      // Get the API client state needed for config loading
      const { apiClient } = await serviceContainer.get<ApiClientServiceState>(
        SERVICE_NAMES.API_CLIENT,
      );

      if (!apiClient) {
        throw new Error(t("services.apiClientUnavailable"));
      }

      const agentFileState = await serviceContainer.get<AgentFileServiceState>(
        SERVICE_NAMES.AGENT_FILE,
      );

      const toolPermissionsState =
        await serviceContainer.get<ToolPermissionServiceState>(
          SERVICE_NAMES.TOOL_PERMISSIONS,
        );

      const result = await this.loadConfig({
        agentFileState,
        apiClient,
        configPath: newConfigPath,
        injectedConfigOptions: {},
        isHeadless: toolPermissionsState.isHeadless,
      });

      // Manually reload dependent services (MODEL, MCP) to pick up the new config
      await serviceContainer.reload(SERVICE_NAMES.MODEL);
      await serviceContainer.reload(SERVICE_NAMES.MCP);

      logger.debug("Configuration path updated successfully", {
        newConfigPath,
        configName: result.config?.name,
      });
    } catch (error: any) {
      logger.error("Failed to update configuration path:", error);
      this.emit("error", error);
      throw error;
    }
  }

  setState(newState: Partial<ConfigServiceState>): void {
    super.setState(newState);
    serviceContainer.set(SERVICE_NAMES.CONFIG, this.currentState);
  }
}
