import type { AssistantConfig } from "@tnt/sdk";
import { parseSlashInput } from "core/commands/registry/index.js";
import { t } from "core/i18n/index.js";

import { telemetryService } from "../../telemetry/telemetryService.js";
import {
  getSkillSlashCommandName,
  loadMarkdownSkills,
} from "../../utils/loadMarkdownSkills.js";
import { buildSkillInvocationInput } from "../../utils/skillInvocation.js";

import { createCommandHandlers } from "./handlers/index.js";
import {
  buildLocalCommandInput,
  findLocalCommand,
} from "./loaders/localCommandLoader.js";
import {
  buildPluginCommandInput,
  findPluginCommand,
} from "./loaders/pluginCommands.js";
import { getAllSlashCommands } from "./service.js";
import type { SlashCommandResult } from "./types.js";

const commandHandlers = createCommandHandlers();

export async function handleSlashCommands(
  input: string,
  assistant: AssistantConfig,
): Promise<SlashCommandResult | null> {
  // Only trigger slash commands if slash is the very first character; the
  // core parser also returns null for a bare `/` with no name.
  const parsed = parseSlashInput(input);
  if (!parsed) {
    return null;
  }

  // The parser ends the name at a `/`, so `/usr/bin` and `/help/foo` parse as
  // a name plus a `/...` remainder. The old space-only split treated the
  // whole token as the name, matched nothing, and left such input as
  // ordinary text for the model; keep that instead of running `/help` on
  // `/help/foo`.
  if (input[1 + parsed.name.length] === "/") {
    return null;
  }

  // Lookups use the name as typed: handler, prompt and rule names are
  // case-sensitive here, exactly as they were under the old split. Sources
  // that match case-insensitively (local, skill, plugin) normalize inside
  // their finders, or via `normalizedName` below.
  const command = parsed.name;
  // System handlers get the quote-resolved arguments (`/title "my session"`
  // is one argument). Prompt-style sources below expand to model input, so
  // they get `rawArgs` instead: splicing the remainder in verbatim keeps
  // quotes and spacing the user typed, as `args.join(" ")` did before.
  const { args, rawArgs } = parsed;

  telemetryService.recordSlashCommand(command);

  // `/skills:<name>` (and the full-width colon an IME produces) names one
  // skill directly; the handler's name form is the same as `/skills <name>`.
  const colon = command.search(/[:：]/);
  if (colon > 0) {
    const namespace = command.slice(0, colon).toLowerCase();
    const member = command.slice(colon + 1);
    if (namespace === "skills" && member) {
      return await commandHandlers.skills([member], assistant);
    }
  }

  const handler = commandHandlers[command];
  if (handler) {
    return await handler(args, assistant);
  }

  // Check for custom assistant prompts
  const assistantPrompt = assistant.prompts?.find(
    (prompt) => prompt?.name === command,
  );
  if (assistantPrompt) {
    const newInput = assistantPrompt.prompt + rawArgs;
    return { newInput };
  }

  // Check for invokable rules
  const invokableRule = assistant.rules?.find((rule) => {
    // Handle both string rules and rule objects
    if (!rule || typeof rule === "string") {
      return false;
    }
    const ruleObj = rule as any;
    return ruleObj.invokable === true && ruleObj.name === command;
  });
  if (invokableRule) {
    const ruleObj = invokableRule as any;
    const newInput = ruleObj.rule + " " + rawArgs;
    return { newInput };
  }

  // Prompt commands stored as markdown files are forwarded as new input, the
  // same way plugin commands are. A one-element array makes the builders'
  // `args.join(" ")` reproduce the typed remainder verbatim.
  const rawArgList = rawArgs ? [rawArgs] : [];
  const localCommand = findLocalCommand(command);
  if (localCommand?.enabled) {
    return { newInput: buildLocalCommandInput(localCommand, rawArgList) };
  }

  const { skills } = await loadMarkdownSkills();
  const enabledSkills = skills.filter((skill) => skill.enabled !== false);
  if (enabledSkills.length) {
    const matchingSkill = enabledSkills.find(
      (skill) =>
        getSkillSlashCommandName(skill) === parsed.normalizedName ||
        skill.name.trim().toLowerCase() === parsed.normalizedName,
    );

    if (matchingSkill) {
      return {
        newInput: buildSkillInvocationInput(matchingSkill.name),
      };
    }
  }

  // Plugin commands are prompt-based, so they are forwarded as new input.
  const pluginCommand = findPluginCommand(command);
  if (pluginCommand) {
    return { newInput: buildPluginCommandInput(pluginCommand, rawArgList) };
  }

  // Check if this command would match any available commands (same logic as UI)
  const allCommands = await getAllSlashCommands(assistant);
  const hasMatches = allCommands.some((cmd) =>
    cmd.name.toLowerCase().includes(parsed.normalizedName),
  );

  // If no commands match, treat this as regular text instead of an unknown command
  if (!hasMatches) {
    return null;
  }

  return { output: t("common.slashUnknownCommand", { command }) };
}
