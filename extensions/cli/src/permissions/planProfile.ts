import { engineServices, hasEngineServices } from "../engine/context.js";
import { services } from "../services/index.js";
import { setSessionPromptProfile } from "../session/index.js";

/**
 * Plan is the one profile with a permission twin, so the two axes move together
 * here rather than in each caller: a plan that could still write code is not the
 * plan the user asked for.
 *
 * This lives outside the profile text module on purpose: that module is read
 * while the system message is assembled, and pulling the service container into
 * that path would put it in a cycle with the message service itself.
 */
export function enterPlanProfile(): boolean {
  if (hasEngineServices()) {
    // A hosted turn owns its mode through the port; the process-wide
    // session profile belongs to the CLI's session, not this host's.
    const switchMode = engineServices().toolPermissions.switchMode;
    if (!switchMode) {
      return false;
    }
    switchMode("plan");
    return true;
  }
  setSessionPromptProfile("plan");
  try {
    services.toolPermissions.switchMode("plan");
  } catch {
    // A missing permission service must not cost the user the profile.
  }
  return true;
}

/** Leave plan: changes are allowed again and the profile goes back to default. */
export function exitPlanProfile(): boolean {
  if (hasEngineServices()) {
    const switchMode = engineServices().toolPermissions.switchMode;
    if (!switchMode) {
      return false;
    }
    switchMode("default");
    return true;
  }
  try {
    services.toolPermissions.switchMode("default");
  } catch {
    // A missing permission service must not strand the session in plan mode.
  }
  setSessionPromptProfile(undefined);
  return true;
}
