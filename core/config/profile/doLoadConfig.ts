import fs from "fs";

import {
  AssistantUnrolled,
  ConfigResult,
  ConfigValidationError,
  PackageIdentifier,
} from "@tnt/config-yaml";

import {
  TntConfig,
  IDE,
  ILLMLogger,
  RuleWithSource,
  SerializedTntConfig,
  SlashCommandDescWithSource,
  Tool,
} from "../../";
import { stringifyMcpPrompt } from "../../commands/slash/mcpSlashCommand";
import { convertRuleBlockToSlashCommand } from "../../commands/slash/ruleBlockSlashCommand";
import { initSlashCommand } from "../../promptFiles/initPrompt";
import { encodeMCPToolUri } from "../../tools/callTool";
import { getMCPToolName } from "../../tools/mcpToolName";
import { GlobalContext } from "../../util/GlobalContext";
import { getConfigJsonPath, getConfigYamlPath } from "../../util/paths";
import { localPathOrUriToPath } from "../../util/pathToUri";
import { IdeInfoService } from "../../util/IdeInfoService";
import { TTS } from "../../util/tts";
import { applySettingsModelsToConfig } from "../applySettingsModels";
import { getWorkspaceTntRuleDotFiles } from "../getWorkspaceTntRuleDotFiles";
import { loadTntConfigFromJson } from "../load";
import { CodebaseRulesCache } from "../markdown/loadCodebaseRules";
import { loadMarkdownRules } from "../markdown/loadMarkdownRules";
import { migrateJsonSharedConfig } from "../migrateSharedConfig";
import { rectifySelectedModelsFromGlobalContext } from "../selectedModels";
import { loadTntConfigFromYaml } from "../yaml/loadYaml";

async function loadRules(ide: IDE) {
  const rules: RuleWithSource[] = [];
  const errors = [];

  // Add rules from .tntrules files
  const { rules: yamlRules, errors: continueRulesErrors } =
    await getWorkspaceTntRuleDotFiles(ide);
  rules.unshift(...yamlRules);
  errors.push(...continueRulesErrors);

  // Add rules from markdown files in .tnt/rules
  const { rules: markdownRules, errors: markdownRulesErrors } =
    await loadMarkdownRules(ide);
  rules.unshift(...markdownRules);
  errors.push(...markdownRulesErrors);

  // Add colocated rules from CodebaseRulesCache
  const codebaseRulesCache = CodebaseRulesCache.getInstance();
  rules.unshift(...codebaseRulesCache.rules);
  errors.push(...codebaseRulesCache.errors);

  return { rules, errors };
}

export default async function doLoadConfig(options: {
  ide: IDE;
  llmLogger: ILLMLogger;
  overrideConfigJson?: SerializedTntConfig;
  overrideConfigYaml?: AssistantUnrolled;
  profileId: string;
  overrideConfigYamlByPath?: string;
  packageIdentifier: PackageIdentifier;
}): Promise<ConfigResult<TntConfig>> {
  const {
    ide,
    llmLogger,
    overrideConfigJson,
    overrideConfigYaml,
    profileId,
    overrideConfigYamlByPath,
    packageIdentifier,
  } = options;

  // Loaded here rather than at module scope: this is the last step of every
  // config load, and these three carry the mcp manager, its provider and the
  // tool definitions behind them.
  const [
    { MCPManagerSingleton },
    { default: MCPContextProvider },
    { getConfigDependentToolDefinitions },
  ] = await Promise.all([
    import("../../context/mcp/MCPManagerSingleton"),
    import("../../context/providers/MCPContextProvider"),
    import("../../tools"),
  ]);

  const ideInfo = await ide.getIdeInfo();
  const uniqueId = await ide.getUniqueId();
  const ideSettings = await ide.getIdeSettings();

  // Migrations for old config files
  // Removes
  const configJsonPath = getConfigJsonPath();
  if (fs.existsSync(configJsonPath)) {
    migrateJsonSharedConfig(configJsonPath, ide);
  }

  const configYamlPath = localPathOrUriToPath(
    overrideConfigYamlByPath || getConfigYamlPath(ideInfo.ideType),
  );

  let newConfig: TntConfig | undefined;
  let errors: ConfigValidationError[] | undefined;
  let configLoadInterrupted = false;
  let configName: string | undefined;

  const hasPreReadContent =
    packageIdentifier.uriType === "file" &&
    packageIdentifier.content !== undefined;

  if (
    overrideConfigYaml ||
    hasPreReadContent ||
    fs.existsSync(configYamlPath)
  ) {
    const result = await loadTntConfigFromYaml({
      ide,
      ideSettings,
      ideInfo,
      uniqueId,
      llmLogger,
      overrideConfigYaml,
      packageIdentifier,
    });
    newConfig = result.config;
    errors = result.errors;
    configLoadInterrupted = result.configLoadInterrupted;
    configName = result.configName;
  } else {
    const result = await loadTntConfigFromJson(
      ide,
      ideSettings,
      ideInfo,
      uniqueId,
      llmLogger,
      overrideConfigJson,
    );
    newConfig = result.config;
    errors = result.errors;
    configLoadInterrupted = result.configLoadInterrupted;
  }

  if (configLoadInterrupted || !newConfig) {
    return {
      errors,
      config: newConfig,
      configLoadInterrupted: true,
      configName,
    };
  }

  // TODO using config result but result with non-fatal errors is an antipattern?
  // Remove ability have undefined errors, just have an array
  errors = [...(errors ?? [])];

  // Unified-settings models join the runtime table on both loader paths,
  // so a model added on the settings page is selectable and runnable in
  // the editor exactly as in the CLI. An explicitly overridden config
  // (programmatic/test use) stays exactly what the caller declared.
  let settingsDefaultModel: string | undefined;
  if (!overrideConfigYaml && !overrideConfigJson) {
    const applied = await applySettingsModelsToConfig(newConfig, {
      ide,
      uniqueId,
      llmLogger,
    });
    settingsDefaultModel = applied.defaultModelName;
    for (const warning of applied.warnings) {
      errors.push({ fatal: false, message: warning });
    }
  }

  // Load rules and always include the RulesContextProvider
  const { rules, errors: rulesErrors } = await loadRules(ide);
  errors.push(...rulesErrors);
  newConfig.rules.unshift(...rules);

  // Convert invokable rules to slash commands
  for (const rule of newConfig.rules) {
    if (rule.invokable) {
      try {
        const slashCommand = convertRuleBlockToSlashCommand(rule);
        (newConfig.slashCommands ??= []).push(slashCommand);
      } catch (e) {
        errors.push({
          message: `Error converting invokable rule ${rule.name} to slash command: ${e instanceof Error ? e.message : e}`,
          fatal: false,
        });
      }
    }
  }

  newConfig.slashCommands.push(initSlashCommand);

  // Show deprecation warnings for providers
  const globalContext = new GlobalContext();
  newConfig.contextProviders.forEach((provider) => {
    if (provider.deprecationMessage) {
      const providerTitle = provider.description.title;
      const shownWarnings =
        globalContext.get("shownDeprecatedProviderWarnings") ?? {};
      if (!shownWarnings[providerTitle]) {
        void ide.showToast("warning", provider.deprecationMessage);
        globalContext.update("shownDeprecatedProviderWarnings", {
          ...shownWarnings,
          [providerTitle]: true,
        });
      }
    }
  });

  // Rectify model selections for each role
  newConfig = rectifySelectedModelsFromGlobalContext(
    newConfig,
    profileId,
    settingsDefaultModel,
  );

  // Add things from MCP servers
  const mcpManager = MCPManagerSingleton.getInstance();
  const mcpServerStatuses = mcpManager.getStatuses();

  const serializableStatuses = mcpServerStatuses.map((server) => {
    const { client, ...rest } = server;
    return rest;
  });
  newConfig.mcpServerStatuses = serializableStatuses;

  for (const server of mcpServerStatuses) {
    server.errors.forEach((error) => {
      // MCP errors will also show as config loading errors
      errors.push({
        fatal: false,
        message: error,
      });
    });
    if (server.status === "connected") {
      const serverTools: Tool[] = server.tools.map((tool) => ({
        displayTitle: server.name + " " + tool.name,
        function: {
          description: tool.description,
          name: getMCPToolName(server, tool),
          parameters: tool.inputSchema,
        },
        faviconUrl: server.faviconUrl,
        readonly: false,
        type: "function" as const,
        uri: encodeMCPToolUri(server.id, tool.name),
        group: server.name,
        originalFunctionName: tool.name,
        mcpMeta: tool._meta,
      }));
      newConfig.tools.push(...serverTools);

      // Fetch MCP prompt content during config load
      const serverSlashCommands: SlashCommandDescWithSource[] =
        await Promise.all(
          server.prompts.map(async (prompt) => {
            let promptContent: string | undefined;

            try {
              // Fetch the actual prompt content from the MCP server
              const mcpPromptResponse = await mcpManager.getPrompt(
                server.name,
                prompt.name,
                {}, // Empty args for now - TODO: handle prompt arguments
              );
              promptContent = stringifyMcpPrompt(mcpPromptResponse);
            } catch (error) {
              console.warn(
                `Failed to fetch MCP prompt content for ${prompt.name} from server ${server.name}:`,
                error,
              );
              // Keep promptContent as undefined so the UI can show a fallback
            }

            return {
              name: prompt.name,
              description: prompt.description ?? "MCP Prompt",
              source: "mcp-prompt",
              prompt: promptContent, // Store the actual prompt content
              mcpServerName: server.name, // Used in client to retrieve prompt
              mcpArgs: prompt.arguments,
            };
          }),
        );
      newConfig.slashCommands.push(...serverSlashCommands);

      const submenuItems = server.resources
        .map((resource) => ({
          title: resource.name,
          description: resource.description ?? resource.name,
          id: resource.uri,
          icon: server.faviconUrl,
        }))
        .concat(
          server.resourceTemplates.map((template) => ({
            title: template.name,
            description: template.description ?? template.name,
            id: template.uriTemplate,
            icon: server.faviconUrl,
          })),
        );
      if (submenuItems.length > 0) {
        const serverContextProvider = new MCPContextProvider({
          submenuItems,
          mcpId: server.id,
          serverName: server.name,
        });
        newConfig.contextProviders.push(serverContextProvider);
      }
    }
  }

  newConfig.tools.push(
    ...(await getConfigDependentToolDefinitions({
      rules: newConfig.rules,
      enableExperimentalTools:
        newConfig.experimental?.enableExperimentalTools ?? false,
      isRemote: await ide.isWorkspaceRemote(),
      modelName: newConfig.selectedModelByRole.chat?.model,
      ide,
    })),
  );

  // Detect duplicate tool names
  const counts: Record<string, number> = {};
  newConfig.tools.forEach((tool) => {
    if (counts[tool.function.name]) {
      counts[tool.function.name] = counts[tool.function.name] + 1;
    } else {
      counts[tool.function.name] = 1;
    }
  });

  Object.entries(counts).forEach(([toolName, count]) => {
    if (count > 1) {
      errors!.push({
        fatal: false,
        message: `Duplicate (${count}) tools named "${toolName}" detected. Permissions will conflict and usage may be unpredictable`,
      });
    }
  });

  const ruleCounts: Record<string, number> = {};
  newConfig.rules.forEach((rule) => {
    if (rule.name) {
      if (ruleCounts[rule.name]) {
        ruleCounts[rule.name] = ruleCounts[rule.name] + 1;
      } else {
        ruleCounts[rule.name] = 1;
      }
    }
  });

  Object.entries(ruleCounts).forEach(([ruleName, count]) => {
    if (count > 1) {
      errors!.push({
        fatal: false,
        message: `Duplicate (${count}) rules named "${ruleName}" detected. This may cause unexpected behavior`,
      });
    }
  });

  // VS Code has an IDE telemetry setting
  // Since it's a security concern we use OR behavior on false
  if (
    newConfig.allowAnonymousTelemetry !== false &&
    ideInfo.ideType === "vscode"
  ) {
    if ((await ide.isTelemetryEnabled()) === false) {
      newConfig.allowAnonymousTelemetry = false;
    }
  }

  // Setup IdeInfoService
  IdeInfoService.setup(uniqueId, ideInfo);

  // TODO: pass config to pre-load non-system TTS models
  await TTS.setup();

  return {
    config: newConfig,
    errors,
    configLoadInterrupted: false,
    configName,
  };
}
