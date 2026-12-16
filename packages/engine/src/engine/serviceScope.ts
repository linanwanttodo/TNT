import { services as processServices } from "../services/index.js";
import { serviceContainer } from "../services/ServiceContainer.js";
import {
  SERVICE_NAMES,
  type MCPServiceState,
  type ModelServiceState,
} from "../services/types.js";

import type { EngineServices } from "./context.js";
import type { SessionRuntime } from "./runtime.js";
import { createRuntime } from "./runtime.js";
import { currentScope } from "./runtimeContext.js";

export type ServicesType = typeof processServices;

/**
 * The service set for the current runtime scope, or the process singleton when
 * no runtime installed one. Tests that mock `services/index.js` with a
 * `services` object keep intercepting this fallback.
 */
export function currentServices(): ServicesType {
  const scoped = currentScope()?.services as ServicesType | undefined;
  return scoped ?? processServices;
}

/**
 * The model state for the current scope. Inside a runtime the runtime's own
 * model wrapper answers; outside one the registry loads the service through
 * the container as before, so lazy initialization and test doubles still work.
 */
export async function getModelState(): Promise<ModelServiceState> {
  const scope = currentScope();
  if (scope) {
    return (scope.engine as EngineServices).model.getState();
  }
  return serviceContainer.get<ModelServiceState>(SERVICE_NAMES.MODEL);
}

export async function getMcpState(): Promise<MCPServiceState> {
  const scope = currentScope();
  if (scope) {
    const scoped = scope.services as ServicesType | undefined;
    if (scoped?.mcp) return scoped.mcp.getState();
  }
  return serviceContainer.get<MCPServiceState>(SERVICE_NAMES.MCP);
}

/**
 * The runtime a CLI turn runs in when the caller installed none. It is bound to
 * the live process services and session, so behaviour is unchanged while the
 * turn still runs inside an explicit scope rather than reading the singleton
 * from every engine module.
 */
export function createProcessRuntime(sessionId: string): SessionRuntime | null {
  const proc = processServices;
  if (
    typeof proc.chatHistory?.getHistory !== "function" ||
    typeof proc.toolPermissions?.getState !== "function" ||
    typeof proc.model?.getState !== "function"
  ) {
    return null;
  }
  return createRuntime({
    sessionId,
    cwd: process.cwd(),
    model: proc.model.getState().model?.name,
    permissionMode: proc.toolPermissions.getState().currentMode,
    isHeadless: proc.toolPermissions.isHeadless(),
    chatHistory: proc.chatHistory,
    session: null,
  });
}
