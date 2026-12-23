import {
  AssistantUnrolled,
  AssistantUnrolledNonNullable,
  BLOCK_TYPES,
  ConfigResult,
  ConfigValidationError,
  mergeConfigYamlRequestOptions,
  mergeUnrolledAssistants,
  ModelRole,
  PackageIdentifier,
  RegistryClient,
  unrollAssistant,
  validateConfigYaml,
  convertJsonMcpConfigToYamlMcpConfig,
} from "@tnt/config-yaml";
import { dirname } from "node:path";

import {
  TntConfig,
  IDE,
  IdeInfo,
  IdeSettings,
  ILLMLogger,
  InternalMcpOptions,
} from "../..";
import { getAllPromptFiles } from "../../promptFiles/getPromptFiles";
import { GlobalContext } from "../../util/GlobalContext";
import { modifyAnyConfigWithSharedConfig } from "../sharedConfig";

import { getAllLegacyBuiltInSlashCommands } from "../../commands/slash/built-in-legacy";
import {
  getPluginContributions,
  pluginCommandToSlashCommand,
} from "../../plugins/pluginContributions";
import { convertPromptBlockToSlashCommand } from "../../commands/slash/promptBlockSlashCommand";
import { slashCommandFromPromptFile } from "../../commands/slash/promptFileSlashCommand";
import { getCleanUriPath } from "../../util/uri";
import { loadConfigContextProviders } from "../loadContextProviders";
import { getAllDotTntDefinitionFiles } from "../loadLocalAssistants";
import { unrollLocalYamlBlocks } from "./loadLocalYamlBlocks";
import { LocalPlatformClient } from "./LocalPlatformClient";
import { llmsFromModelConfig } from "./models";
import {
  convertYamlMcpConfigToInternalMcpOptions,
  convertYamlRuleToTntRule,
} from "./yamlToTntConfig";

async function loadConfigYaml(options: {
  overrideConfigYaml: AssistantUnrolled | undefined;
  ideSettings: IdeSettings;
  ide: IDE;
  packageIdentifier: PackageIdentifier;
}): Promise<ConfigResult<AssistantUnrolled>> {
  const { overrideConfigYaml, ideSettings, ide, packageIdentifier } = options;

  // Add local .continue blocks
  // Use "content" field to pass pre-read content directly, avoiding
  // fs.readFileSync which fails for vscode-remote:// URIs in WSL (#6242, #7810)
  const localBlockPromises = BLOCK_TYPES.map(async (blockType) => {
    const localBlocks = await getAllDotTntDefinitionFiles(
      ide,
      { includeGlobal: true, includeWorkspace: true, fileExtType: "yaml" },
      blockType,
    );
    return localBlocks.map((b) => ({
      uriType: "file" as const,
      fileUri: b.path,
      content: b.content,
    }));
  });
  const localPackageIdentifiers: PackageIdentifier[] = (
    await Promise.all(localBlockPromises)
  ).flat();

  // Registry client is only used if local blocks are present, but logic same for hub/local assistants
  const getRegistryClient = async () => {
    const rootPath =
      packageIdentifier.uriType === "file"
        ? dirname(getCleanUriPath(packageIdentifier.fileUri))
        : undefined;
    return new RegistryClient({
      rootPath,
    });
  };

  const errors: ConfigValidationError[] = [];

  let config: AssistantUnrolled | undefined;

  if (overrideConfigYaml) {
    config = overrideConfigYaml;
    if (localPackageIdentifiers.length > 0) {
      const unrolledLocal = await unrollLocalYamlBlocks(
        localPackageIdentifiers,
        ide,
        await getRegistryClient(),
      );
      if (unrolledLocal.errors) {
        errors.push(...unrolledLocal.errors);
      }
      if (unrolledLocal.config) {
        config = mergeUnrolledAssistants(config, unrolledLocal.config);
      }
    }
  } else {
    // This is how we allow use of blocks locally
    const unrollResult = await unrollAssistant(
      packageIdentifier,
      await getRegistryClient(),
      {
        renderSecrets: true,
        currentUserSlug: "",
        platformClient: new LocalPlatformClient(ide),
        injectBlocks: localPackageIdentifiers,
      },
    );
    config = unrollResult.config;
    if (unrollResult.errors) {
      errors.push(...unrollResult.errors);
    }
  }

  if (config) {
    errors.push(...validateConfigYaml(nonNullifyConfigYaml(config)));
  }

  if (errors?.some((error) => error.fatal)) {
    return {
      errors,
      config: undefined,
      configLoadInterrupted: true,
    };
  }

  // Set defaults if undefined (this lets us keep config.json uncluttered for new users)
  return {
    config,
    errors,
    configLoadInterrupted: false,
  };
}

function nonNullifyConfigYaml(
  unrolledAssistant: AssistantUnrolled,
): AssistantUnrolledNonNullable {
  return {
    ...unrolledAssistant,
    data: unrolledAssistant.data?.filter((k) => !!k),
    context: unrolledAssistant.context?.filter((k) => !!k),
    docs: unrolledAssistant.docs?.filter((k) => !!k),
    mcpServers: unrolledAssistant.mcpServers?.filter((k) => !!k),
    models: unrolledAssistant.models?.filter((k) => !!k),
    prompts: unrolledAssistant.prompts?.filter((k) => !!k),
    rules: unrolledAssistant.rules?.filter((k) => !!k).map((k) => k!),
  };
}

export async function configYamlToTntConfig(options: {
  unrolledAssistant: AssistantUnrolled;
  ide: IDE;
  ideInfo: IdeInfo;
  uniqueId: string;
  llmLogger: ILLMLogger;
}): Promise<{ config: TntConfig; errors: ConfigValidationError[] }> {
  let { unrolledAssistant, ide, ideInfo, uniqueId, llmLogger } = options;

  const localErrors: ConfigValidationError[] = [];

  // Loaded here rather than at module scope: this file is reached from the
  // config layer, and each of these four carries the registry behind it - the
  // tool definitions, the mcp providers, the embeddings runtime.
  const [
    { MCPManagerSingleton },
    { default: TransformersJsEmbeddingsProvider },
    { loadJsonMcpConfigs },
    { getBaseToolDefinitions },
  ] = await Promise.all([
    import("../../context/mcp/MCPManagerSingleton"),
    import("../../llm/llms/TransformersJsEmbeddingsProvider"),
    import("../../context/mcp/json/loadJsonMcpConfigs"),
    import("../../tools"),
  ]);

  const continueConfig: TntConfig = {
    slashCommands: [],
    tools: getBaseToolDefinitions(),
    mcpServerStatuses: [],
    contextProviders: [],
    modelsByRole: {
      chat: [],
      edit: [],
      apply: [],
      embed: [],
      autocomplete: [],
      rerank: [],
      summarize: [],
      title: [],
      classify: [],
      subagent: [],
      search: [],
      advisor: [],
      commitMessage: [],
    },
    selectedModelByRole: {
      chat: null,
      edit: null, // not currently used
      apply: null,
      embed: null,
      autocomplete: null,
      rerank: null,
      summarize: null,
      title: null,
      classify: null,
      subagent: null,
      search: null,
      advisor: null,
      commitMessage: null,
    },
    rules: [],
    requestOptions: { ...unrolledAssistant.requestOptions },
  };

  const config = nonNullifyConfigYaml(unrolledAssistant);

  for (const rule of config.rules ?? []) {
    const convertedRule = convertYamlRuleToTntRule(rule);
    continueConfig.rules.push(convertedRule);
  }

  continueConfig.data = config.data?.map((d) => ({
    ...d,
    requestOptions: mergeConfigYamlRequestOptions(
      d.requestOptions,
      continueConfig.requestOptions,
    ),
  }));
  continueConfig.docs = config.docs?.map((doc) => ({
    title: doc.name,
    startUrl: doc.startUrl,
    rootUrl: doc.rootUrl,
    faviconUrl: doc.faviconUrl,
    sourceFile: doc.sourceFile,
  }));

  // Prompt files -
  try {
    const promptFiles = await getAllPromptFiles(ide, undefined, true);

    promptFiles.forEach((file) => {
      try {
        const slashCommand = slashCommandFromPromptFile(
          file.path,
          file.content,
        );
        if (slashCommand) {
          continueConfig.slashCommands?.push(slashCommand);
        }
      } catch (e) {
        // If the file is in a rules directory, we can provide a more helpful error message
        // because we know it's likely a rule definition
        const isRuleFile =
          file.path.toLowerCase().includes("/rules/") ||
          file.path.toLowerCase().includes("\\rules\\");

        let message = `Failed to convert prompt file ${file.path} to slash command: ${e instanceof Error ? e.message : e}`;

        if (isRuleFile) {
          const isYamlError =
            e instanceof Error &&
            (e.name?.includes("YAML") || e.message.includes("flow sequence"));

          const prefix = isYamlError
            ? "Failed to parse rule definition"
            : "Failed to process rule definition";

          const errorDetails = e instanceof Error ? e.message : String(e);
          message = `${prefix} ${file.path}: ${errorDetails}`;
        }

        localErrors.push({
          fatal: false,
          message,
        });
      }
    });
  } catch (e) {
    localErrors.push({
      fatal: false,
      message: `Error loading local prompt files: ${e instanceof Error ? e.message : e}`,
    });
  }

  // Built-in commands are always available, even with no prompt files.
  for (const command of getAllLegacyBuiltInSlashCommands()) {
    if (!continueConfig.slashCommands?.some((c) => c.name === command.name)) {
      continueConfig.slashCommands?.push({
        ...command,
        source: "built-in-legacy",
      });
    }
  }

  config.prompts?.forEach((prompt) => {
    try {
      const slashCommand = convertPromptBlockToSlashCommand(prompt);
      continueConfig.slashCommands?.push(slashCommand);
    } catch (e) {
      localErrors.push({
        message: `Error loading prompt ${prompt.name}: ${e instanceof Error ? e.message : e}`,
        fatal: false,
      });
    }
  });

  const pluginContributions = getPluginContributions();
  for (const pluginCommand of pluginContributions?.commands ?? []) {
    if (
      !continueConfig.slashCommands?.some(
        (command) => command.name === pluginCommand.name,
      )
    ) {
      continueConfig.slashCommands?.push(
        pluginCommandToSlashCommand(pluginCommand),
      );
    }
  }

  // Models
  const defaultModelRoles: ModelRole[] = [
    "chat",
    "summarize",
    "apply",
    "edit",
    "commitMessage",
  ];
  for (const model of config.models ?? []) {
    model.roles = model.roles ?? defaultModelRoles; // Default to all 4 chat-esque roles if not specified

    try {
      const llms = await llmsFromModelConfig({
        model,
        uniqueId,
        llmLogger,
        config: continueConfig,
      });

      if (model.roles?.includes("chat")) {
        continueConfig.modelsByRole.chat.push(...llms);
      }

      if (model.roles?.includes("summarize")) {
        continueConfig.modelsByRole.summarize.push(...llms);
      }

      if (model.roles?.includes("title")) {
        continueConfig.modelsByRole.title.push(...llms);
      }

      if (model.roles?.includes("classify")) {
        continueConfig.modelsByRole.classify.push(...llms);
      }

      if (model.roles?.includes("apply")) {
        continueConfig.modelsByRole.apply.push(...llms);
      }

      if (model.roles?.includes("edit")) {
        continueConfig.modelsByRole.edit.push(...llms);
      }

      if (model.roles?.includes("autocomplete")) {
        continueConfig.modelsByRole.autocomplete.push(...llms);
      }

      if (model.roles?.includes("embed")) {
        const { provider } = model;
        if (provider === "transformers.js") {
          // The provider runs on Node with bundled weights, so an explicit
          // config entry works for every host. Only the auto-enable below is
          // limited to VS Code: downloading a model is a choice, not a default.
          continueConfig.modelsByRole.embed.push(
            new TransformersJsEmbeddingsProvider({ title: model.name }),
          );
        } else {
          continueConfig.modelsByRole.embed.push(...llms);
        }
      }

      if (model.roles?.includes("rerank")) {
        continueConfig.modelsByRole.rerank.push(...llms);
      }

      if (model.roles?.includes("subagent")) {
        continueConfig.modelsByRole.subagent.push(...llms);
      }

      if (model.roles?.includes("advisor")) {
        continueConfig.modelsByRole.advisor.push(...llms);
      }

      if (model.roles?.includes("commitMessage")) {
        continueConfig.modelsByRole.commitMessage.push(...llms);
      }
    } catch (e) {
      localErrors.push({
        fatal: false,
        message: `Failed to load model:\nName: ${model.name}\nModel: ${model.model}\nProvider: ${model.provider}\n${e instanceof Error ? e.message : e}`,
      });
    }
  }

  // Add transformers js to the embed models in vs code if not already added
  if (
    ideInfo.ideType === "vscode" &&
    !continueConfig.modelsByRole.embed.find(
      (m) => m.providerName === "transformers.js",
    )
  ) {
    continueConfig.modelsByRole.embed.push(
      new TransformersJsEmbeddingsProvider(),
    );
  }

  const { providers, errors: contextErrors } = await loadConfigContextProviders(
    config.context,
    !!config.docs?.length,
    ideInfo.ideType,
  );

  continueConfig.contextProviders = providers;
  localErrors.push(...contextErrors);

  // Trigger MCP server refreshes (Config is reloaded again once connected!)
  const mcpManager = MCPManagerSingleton.getInstance();

  const mcpOptions: InternalMcpOptions[] = (config.mcpServers ?? []).map(
    (server) =>
      convertYamlMcpConfigToInternalMcpOptions(server, config.requestOptions),
  );
  const { errors: jsonMcpErrors, mcpServers } = await loadJsonMcpConfigs(
    ide,
    true,
    config.requestOptions,
  );
  localErrors.push(...jsonMcpErrors);
  mcpOptions.push(...mcpServers);

  for (const [name, mcpJson] of Object.entries(
    pluginContributions?.mcpServers ?? {},
  )) {
    if (mcpOptions.some((server) => server.name === name)) {
      continue;
    }
    const { warnings, yamlConfig } = convertJsonMcpConfigToYamlMcpConfig(
      name,
      mcpJson as any,
    );
    localErrors.push(
      ...warnings.map((warning) => ({ fatal: false, message: warning })),
    );
    mcpOptions.push(
      convertYamlMcpConfigToInternalMcpOptions(
        { ...yamlConfig, sourceFile: "plugin" },
        config.requestOptions,
      ),
    );
  }

  mcpManager.setConnections(mcpOptions, false, { ide });

  return { config: continueConfig, errors: localErrors };
}

export async function loadTntConfigFromYaml(options: {
  ide: IDE;
  ideSettings: IdeSettings;
  ideInfo: IdeInfo;
  uniqueId: string;
  llmLogger: ILLMLogger;
  overrideConfigYaml: AssistantUnrolled | undefined;
  packageIdentifier: PackageIdentifier;
}): Promise<ConfigResult<TntConfig>> {
  const {
    ide,
    ideSettings,
    ideInfo,
    uniqueId,
    llmLogger,
    overrideConfigYaml,
    packageIdentifier,
  } = options;

  const configYamlResult = await loadConfigYaml({
    overrideConfigYaml,
    ideSettings,
    ide,
    packageIdentifier,
  });

  if (!configYamlResult.config || configYamlResult.configLoadInterrupted) {
    return {
      errors: configYamlResult.errors,
      config: undefined,
      configLoadInterrupted: true,
      configName: configYamlResult.configName,
    };
  }

  const { config: continueConfig, errors: localErrors } =
    await configYamlToTntConfig({
      unrolledAssistant: configYamlResult.config,
      ide,
      ideInfo,
      uniqueId,
      llmLogger,
    });

  // Apply shared config
  // TODO: override several of these values with user/org shared config
  // Don't try catch this - has security implications and failure should be fatal
  const sharedConfig = new GlobalContext().getSharedConfig();
  const withShared = modifyAnyConfigWithSharedConfig(
    continueConfig,
    sharedConfig,
  );
  if (withShared.allowAnonymousTelemetry === undefined) {
    withShared.allowAnonymousTelemetry = true;
  }

  return {
    config: withShared,
    errors: [...(configYamlResult.errors ?? []), ...localErrors],
    configLoadInterrupted: false,
    configName: configYamlResult.configName,
  };
}
