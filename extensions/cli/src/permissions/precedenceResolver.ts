/**
 * CLI binding: precedence splicing lives in core; the settings layer is
 * loaded through the shared rule repository.
 */
import {
  resolvePermissionPrecedence as coreResolve,
  type PermissionSources as CorePermissionSources,
} from "core/permissions/rules.js";
import type { ToolPermissionPolicy } from "core/permissions/types.js";

import { loadPermissionPoliciesFromSettings } from "core/config/settings.js";

export interface PermissionSources {
  commandLineFlags?: CorePermissionSources["commandLineFlags"];
  /** Whether to load settings/yaml rules (default true). */
  personalSettings?: boolean;
  useDefaults?: boolean;
  agentPolicies?: ToolPermissionPolicy[];
}

export function resolvePermissionPrecedence(
  sources: PermissionSources,
): ToolPermissionPolicy[] {
  return coreResolve({
    commandLineFlags: sources.commandLineFlags,
    agentPolicies: sources.agentPolicies,
    settingsPolicies:
      sources.personalSettings === false
        ? undefined
        : (loadPermissionPoliciesFromSettings() ?? undefined),
    useDefaults: sources.useDefaults,
  });
}
