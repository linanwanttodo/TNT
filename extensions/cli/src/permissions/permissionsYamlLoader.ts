/**
 * Legacy permissions.yaml access + the canonical rule parser (core).
 * The yaml file is read-only legacy input; settings.json is where
 * rules are written now.
 */
import fs from "fs";
import path from "path";

import { writeFileAtomically } from "core/util/atomicWrite.js";
import YAML from "yaml";

import { env } from "../config/env.js";
import { logger } from "../utils/logger.js";

export { parseToolPattern } from "core/permissions/rules.js";
export { ruleListsToPolicies as yamlConfigToPolicies } from "core/permissions/rules.js";

export interface PermissionsYamlConfig {
  allow?: string[];
  ask?: string[];
  exclude?: string[];
}

export function permissionsYamlPath(): string {
  return path.resolve(path.join(env.continueHome, "permissions.yaml"));
}

export function loadPermissionsYaml(): PermissionsYamlConfig | null {
  const filePath = permissionsYamlPath();
  try {
    if (!fs.existsSync(filePath)) return null;
    const parsed = YAML.parse(
      fs.readFileSync(filePath, "utf-8"),
    ) as PermissionsYamlConfig;
    if (parsed && typeof parsed === "object") {
      const validKeys = ["allow", "ask", "exclude"];
      const valid = Object.keys(parsed).every(
        (key) =>
          validKeys.includes(key) &&
          (!parsed[key as keyof PermissionsYamlConfig] ||
            Array.isArray(parsed[key as keyof PermissionsYamlConfig])),
      );
      if (valid) return parsed;
    }
    logger.warn("Invalid permissions YAML structure", { path: filePath });
    return null;
  } catch (error) {
    logger.error("Failed to load permissions YAML", { error, path: filePath });
    return null;
  }
}

export async function ensurePermissionsYamlExists(): Promise<void> {
  const filePath = permissionsYamlPath();
  await fs.promises.mkdir(path.dirname(filePath), { recursive: true });
  if (!fs.existsSync(filePath)) {
    writeFileAtomically(
      filePath,
      `# tnt tool permissions\n\n# Tools that are automatically allowed without prompting\nallow: []\n\n# Tools that require user confirmation before execution\nask: []\n\n# Tools that are completely excluded (model won't know they exist)\nexclude: []\n`,
    );
    logger.info("Created default permissions.yaml", { path: filePath });
  }
}
