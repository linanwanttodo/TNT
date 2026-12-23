import * as fs from "fs";
import * as path from "path";

import { hasRtkGuidance, loadGlobalExternalRules } from "./externalRules.js";
import { loadInstructionFile } from "./instructionIncludes.js";
import { loadProjectDocs } from "./projectDocs.js";
import type { RuleSource } from "./systemMessage.js";

export interface RuleObject {
  readonly rule: string;
  readonly name?: string;
  readonly sourceFile?: string;
}

export interface SharedRuleOptions {
  readonly cwd: string;
  readonly home?: string;
  readonly leadingSources?: readonly RuleSource[];
  readonly trailingSources?: readonly RuleSource[];
  readonly additionalRules?: readonly string[];
  readonly processRule?: (spec: string) => Promise<string>;
  readonly configYamlRules?: () => Promise<string[]>;
  readonly markdownRules?: () => readonly RuleObject[];
  readonly rtkGuidance?: string | null;
}

/**
 * The layered rule material shared by the CLI and the VS Code host. Platform
 * inputs that need a service container or a plugin loader are passed in as
 * ports; the order here is the order RULES_PREAMBLE declares.
 */
export async function collectSharedRuleSources(
  options: SharedRuleOptions,
): Promise<RuleSource[]> {
  const cwd = options.cwd;
  const sources: RuleSource[] = [...(options.leadingSources ?? [])];

  try {
    for (const source of loadGlobalExternalRules(options.home)) {
      sources.push(source);
    }
  } catch (error) {
    console.warn("common.agentConfigReadFailed", error);
  }

  try {
    for (const doc of loadProjectDocs(cwd)) {
      sources.push({ id: `userRules:agent:${doc.label}`, text: doc.text });
    }

    const tntRulesPath = path.join(cwd, ".tntrules");
    if (fs.existsSync(tntRulesPath)) {
      sources.push({
        id: "userRules:tntrules",
        text: `Rules from .tntrules:\n${loadInstructionFile(tntRulesPath, cwd)}`,
      });
    }

    const localPath = path.join(cwd, "AGENTS.local.md");
    if (fs.existsSync(localPath)) {
      sources.push({
        id: "userRules:agent-local",
        text: `Rules from AGENTS.local.md, which is not committed:\n${loadInstructionFile(localPath, cwd)}`,
      });
    }
  } catch (error) {
    console.warn("common.agentConfigReadFailed", error);
  }

  if (options.additionalRules && options.additionalRules.length > 0) {
    for (let index = 0; index < options.additionalRules.length; index++) {
      if (!options.processRule) continue;
      try {
        const processed = await options.processRule(
          options.additionalRules[index],
        );
        sources.push({ id: `userRules:cli:${index}`, text: processed });
      } catch (error) {
        console.warn("common.ruleProcessFailed", error);
      }
    }
  }

  const processedRules = sources
    .filter((source) => source.id.startsWith("userRules:cli:"))
    .map((source) => source.text);
  for (const rule of (await options.configYamlRules?.()) ?? []) {
    if (!rule) continue;
    sources.push({
      id: `userRules:config:${processedRules.length}`,
      text: rule,
    });
    processedRules.push(rule);
  }

  const existingRulesSet = new Set(processedRules);
  const seenIds = new Set(sources.map((source) => source.id));
  for (const [index, rule] of (options.markdownRules?.() ?? []).entries()) {
    if (existingRulesSet.has(rule.rule)) continue;
    existingRulesSet.add(rule.rule);
    const relative = rule.sourceFile ? path.relative(cwd, rule.sourceFile) : "";
    let id = `userRules:rule:${relative || rule.name || index}`;
    if (seenIds.has(id)) id = `${id}#${index}`;
    seenIds.add(id);
    sources.push({ id, text: rule.rule });
  }

  if (
    options.rtkGuidance &&
    !hasRtkGuidance(sources.map((source) => source.text))
  ) {
    sources.push({ id: "userRules:rtk-guidance", text: options.rtkGuidance });
  }

  sources.push(...(options.trailingSources ?? []));
  return sources.filter((source) => source.text !== "");
}
