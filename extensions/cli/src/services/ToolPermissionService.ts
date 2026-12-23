import { PermissionEngine } from "core/permissions/engine.js";
import type {
  PermissionMode,
  ToolPermissionPolicy,
  ToolPermissions,
} from "core/permissions/types.js";
import { defaultWorkspaceBoundary } from "core/permissions/workspacePath.js";
import { BUILT_IN_TOOL_NAMES } from "core/tools/builtInToolNames.js";

import { permissionRuleRepository } from "../config/settings.js";
import { cliPermissionCheckContext } from "../permissions/cliCheckContext.js";
import { toolPermissionManager } from "../permissions/permissionManager.js";
import { cliSessionApprovalStore } from "../permissions/sessionApprovals.js";
import { logger } from "../utils/logger.js";

import { BaseService, ServiceWithDependencies } from "./BaseService.js";
import { serviceContainer } from "./ServiceContainer.js";
import {
  AgentFileServiceState,
  MCPServiceState,
  SERVICE_NAMES,
} from "./types.js";

export interface InitializeToolServiceOverrides {
  allow?: string[];
  ask?: string[];
  exclude?: string[];
  mode?: PermissionMode;
  isHeadless?: boolean;
}

export interface ToolPermissionServiceState {
  permissions: ToolPermissions;
  currentMode: PermissionMode;
  isHeadless: boolean;
}

/**
 * CLI service wrapper around the core PermissionEngine. The engine owns
 * mode, flag overrides, agent policies and the policy table; this class
 * only mirrors its state into the service container for reactive UI and
 * generates agent-file policies from CLI service state.
 */
export class ToolPermissionService
  extends BaseService<ToolPermissionServiceState>
  implements ServiceWithDependencies
{
  private engineInstance: PermissionEngine | undefined;

  /**
   * Built on first use, not at import time: constructing the rule repository
   * runs the one-time settings migration/backup, and `services/index.ts`
   * instantiates this service at module load before onboarding/trust.
   */
  get engine(): PermissionEngine {
    if (!this.engineInstance) {
      const repository = permissionRuleRepository();
      this.engineInstance = new PermissionEngine({
        mode: "auto",
        boundary: defaultWorkspaceBoundary,
        checkContext: cliPermissionCheckContext,
        approvals: cliSessionApprovalStore,
        manager: toolPermissionManager,
        // The real repository carries watch(), so external settings edits
        // reload the CLI engine like the VS Code host's instance.
        ruleRepository: repository,
        logger,
      });
    }
    return this.engineInstance;
  }

  constructor() {
    super("ToolPermissionService", {
      permissions: { policies: [] },
      currentMode: "auto",
      isHeadless: false,
    });
  }

  protected override setState(
    newState: Partial<ToolPermissionServiceState>,
  ): void {
    super.setState(newState);
    serviceContainer.set(SERVICE_NAMES.TOOL_PERMISSIONS, this.currentState);
  }

  getDependencies(): string[] {
    return [SERVICE_NAMES.AGENT_FILE, SERVICE_NAMES.MCP];
  }

  private syncFromEngine(): ToolPermissionServiceState {
    const state = this.engine.state;
    this.setState({
      permissions: state.permissions,
      currentMode: state.currentMode,
      isHeadless: this.currentState.isHeadless,
    });
    return { ...this.currentState };
  }

  /**
   * Mirror the engine's current table into service state. The engine
   * re-resolves on its own when an "always" grant persists or the
   * settings file changes under it; without this mirror, callers
   * reading service state keep judging by the pre-grant table and
   * prompt again for what was just granted.
   */
  refreshFromEngine(): ToolPermissionServiceState {
    return this.syncFromEngine();
  }

  override getState(): ToolPermissionServiceState {
    // Lazy mirror: any engine-side re-resolution (grant, external
    // settings edit) is visible to the next reader, not just to
    // callers that remembered to refresh.
    if (
      this.engine.state.permissions.policies !==
        this.currentState.permissions.policies ||
      this.engine.currentMode !== this.currentState.currentMode
    ) {
      this.syncFromEngine();
    }
    return { ...this.currentState };
  }

  generateAgentFilePolicies(
    agentFileServiceState?: AgentFileServiceState,
    mcpServiceState?: MCPServiceState,
  ): ToolPermissionPolicy[] {
    // With --agent, all available tools are allowed if not specified
    const parsedTools = agentFileServiceState?.parsedTools;
    if (!parsedTools) {
      return [
        {
          tool: "*",
          permission: "allow",
        },
      ];
    }

    const policies: ToolPermissionPolicy[] = [];
    const servers = Array.from(mcpServiceState?.connections?.values() ?? []);
    for (const mcpServer of parsedTools.mcpServers) {
      const server = servers?.find(
        (s) => s.config?.sourceSlug && s.config.sourceSlug === mcpServer,
      );
      if (!server) {
        logger.warn("No connected MCP server found ");
        continue;
      }

      const specificTools = parsedTools.tools.filter(
        (t) => t.mcpServer && t.toolName && t.mcpServer === mcpServer,
      );

      // In the `tools` key of an agent is comma separated strings like
      // mcp/server, mcp/server2:tool_name, Bash
      // - this would give the agent access to ALL tools from mcp/server, ONLY tool_name from mcp/server2, and Bash, and no other tools
      // mcp/server
      // - this would give the agent access to ALL tools from mcp/server, and no built-ins
      // built_in, mcp/server
      // - "built_in" keyword can be used to include all built ins
      // Blank = all built-in tools

      // Handle MCP first
      // If ANY mcp tools are specifically called out, only allow those ones for that mcp server
      // Otherwise the blanket allow will cover all MCP tools
      if (specificTools.length) {
        const specificSet = new Set(specificTools.map((t) => t.toolName));
        const notMentioned = server.tools.filter(
          (t) => !specificSet.has(t.name),
        );
        const allowed: ToolPermissionPolicy[] = specificTools.map((t) => ({
          tool: t.toolName!,
          permission: "allow",
        }));
        policies.push(...allowed);
        const disallowed: ToolPermissionPolicy[] = notMentioned.map((t) => ({
          tool: t.name,
          permission: "exclude",
        }));
        policies.push(...disallowed);
      }
    }

    // If mcp servers or specific built-in tools are specified
    // then we only inclue listed built-in tools and exclude all others
    const hasMcp = !!parsedTools.mcpServers?.length;
    const specificBuiltIns = parsedTools.tools
      .filter((t) => !t.mcpServer)
      .map((t) => t.toolName!);
    if (specificBuiltIns.length || (hasMcp && !parsedTools.allBuiltIn)) {
      const allowed: ToolPermissionPolicy[] = specificBuiltIns.map((tool) => ({
        tool,
        permission: "allow",
      }));
      policies.push(...allowed);
      const specificBuiltInSet = new Set(specificBuiltIns);
      const notMentioned = BUILT_IN_TOOL_NAMES.filter(
        (name) => !specificBuiltInSet.has(name),
      );
      const disallowed: ToolPermissionPolicy[] = notMentioned.map((tool) => ({
        tool,
        permission: "exclude",
      }));
      policies.push(...disallowed);
    }

    // Allow all other tools
    policies.push({
      tool: "*",
      permission: "allow",
    });

    return policies;
  }

  initializeSync(
    runtimeOverrides?: InitializeToolServiceOverrides,
    agentFileServiceState?: AgentFileServiceState,
    mcpServiceState?: MCPServiceState,
  ): ToolPermissionServiceState {
    if (runtimeOverrides?.isHeadless !== undefined) {
      this.setState({ isHeadless: runtimeOverrides.isHeadless });
    }
    this.engine.setFlagOverrides({
      allow: runtimeOverrides?.allow,
      ask: runtimeOverrides?.ask,
      exclude: runtimeOverrides?.exclude,
    });
    if (agentFileServiceState?.agentFile) {
      this.engine.setAgentPolicies(
        this.generateAgentFilePolicies(agentFileServiceState, mcpServiceState),
        true,
      );
    } else {
      this.engine.setAgentPolicies([], false);
    }
    if (runtimeOverrides?.mode) {
      this.engine.switchMode(runtimeOverrides.mode);
    } else {
      this.engine.reload();
    }
    (this as any).isInitialized = true;
    return this.syncFromEngine();
  }

  async doInitialize(
    runtimeOverrides?: InitializeToolServiceOverrides,
    agentFileServiceState?: AgentFileServiceState,
    mcpServiceState?: MCPServiceState,
  ): Promise<ToolPermissionServiceState> {
    return this.initializeSync(
      runtimeOverrides,
      agentFileServiceState,
      mcpServiceState,
    );
  }

  getPermissions(): ToolPermissions {
    return this.getState().permissions;
  }

  updatePermissions(newPolicies: ToolPermissionPolicy[]) {
    this.engine.setAgentPolicies(newPolicies, true);
    this.syncFromEngine();
    logger.debug(
      `Updated tool permissions with ${newPolicies.length} policies`,
    );
  }

  switchMode(newMode: PermissionMode): ToolPermissionServiceState {
    const currentMode = this.currentState.currentMode;
    logger.debug(`Switching from mode '${currentMode}' to '${newMode}'`);
    this.engine.switchMode(newMode);
    this.emit("modeChanged", newMode, currentMode);
    return this.syncFromEngine();
  }

  getCurrentMode(): PermissionMode {
    return this.engine.currentMode;
  }

  isHeadless(): boolean {
    return this.currentState.isHeadless;
  }

  /**
   * Reload rules from settings. Flag overrides and agent policies are
   * engine inputs, so they survive; external edits are picked up in
   * every mode (absolute tables re-resolve to themselves).
   */
  async reloadPermissions(): Promise<void> {
    this.engine.reload();
    this.syncFromEngine();
  }

  override isReady(): boolean {
    return true;
  }
}
