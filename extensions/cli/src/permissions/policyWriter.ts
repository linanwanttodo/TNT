/** Rule generation lives in core; persistence goes through settings. */
import { addSettingsPolicyRule } from "core/config/settings.js";

export { generatePolicyRule } from "core/permissions/rules.js";

/**
 * Adds a permanent allow rule to settings.json permissions.allow.
 * settings.json is the only file this writes; permissions.yaml is
 * read-only legacy input.
 */
export async function addPolicyRule(policyRule: string): Promise<void> {
  await addSettingsPolicyRule(policyRule);
}
