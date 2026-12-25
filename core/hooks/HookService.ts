/**
 * HookService — service container integration for the hooks system.
 *
 * Loads hook configuration from settings files and provides a `fireEvent`
 * method that integration points call to trigger hooks.
 */

import { loadHooksConfig } from "./hookConfig.js";
import type { HookEventResult, HookInput, HooksConfig } from "./types.js";
import { logger } from "../util/log.js";

import { BaseService } from "../services/BaseService.js";

import { runHooks } from "./hookRunner.js";

// ---------------------------------------------------------------------------
// Service state
// ---------------------------------------------------------------------------

export interface HookServiceState {
  /** The merged hooks config from all settings files */
  config: HooksConfig;
  /** Whether all hooks are disabled (disableAllHooks: true) */
  disabled: boolean;
  /** Hooks whose "once" execution already ran, keyed by session id. */
  onceKeys: Map<string, Set<string>>;
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

/** Session buckets kept for once-only hook deduplication. */
const MAX_ONCE_KEY_SESSIONS = 128;

export class HookService extends BaseService<HookServiceState> {
  private cwd: string;

  constructor() {
    super("hooks", {
      config: {},
      disabled: false,
      onceKeys: new Map(),
    });
    this.cwd = process.cwd();
  }

  async doInitialize(cwd?: string): Promise<HookServiceState> {
    if (cwd) {
      this.cwd = cwd;
    }

    const loaded = loadHooksConfig(this.cwd);

    const eventCount = Object.keys(loaded.hooks).length;
    const handlerCount = Object.values(loaded.hooks).reduce(
      (sum, groups) =>
        sum + (groups?.reduce((s, g) => s + g.hooks.length, 0) ?? 0),
      0,
    );

    if (handlerCount > 0) {
      logger.debug(
        `Hooks loaded: ${handlerCount} handler(s) across ${eventCount} event type(s)`,
      );
    }

    return {
      config: loaded.hooks,
      disabled: loaded.disabled,
      onceKeys: new Map(),
    };
  }

  /**
   * Fire a hook event and return the aggregated result.
   *
   * This is the main entry point used by all integration points.
   * Returns a no-op result if hooks are disabled.
   */
  async fireEvent(
    input: HookInput,
    signal?: AbortSignal,
  ): Promise<HookEventResult> {
    if (this.currentState.disabled) {
      return { blocked: false, results: [] };
    }

    if (Object.keys(this.currentState.config).length === 0) {
      return { blocked: false, results: [] };
    }

    try {
      const sessionId = input.session_id || "default";
      let onceKeys = this.currentState.onceKeys.get(sessionId);
      if (!onceKeys) {
        onceKeys = new Set();
        if (this.currentState.onceKeys.size >= MAX_ONCE_KEY_SESSIONS) {
          const oldest = this.currentState.onceKeys.keys().next().value;
          if (oldest !== undefined) {
            this.currentState.onceKeys.delete(oldest);
          }
        }
        this.currentState.onceKeys.set(sessionId, onceKeys);
      }
      const result = await runHooks(
        this.currentState.config,
        input,
        input.cwd || this.cwd,
        onceKeys,
        signal,
      );
      return result;
    } catch (error) {
      logger.warn(`Hook event ${input.hook_event_name} failed:`, error);
      // Hook errors should not break the main flow
      return { blocked: false, results: [] };
    }
  }

  /**
   * Reload hooks config from disk (e.g., after config file changes).
   */
  async reloadConfig(): Promise<void> {
    const loaded = loadHooksConfig(this.cwd);
    this.setState({
      config: loaded.hooks,
      disabled: loaded.disabled,
    });
  }

  /**
   * Get the session-level common fields that go into every hook input.
   * Integration points should call this and spread it into their event-specific input.
   */
  getCommonFields(
    sessionId: string,
    transcriptPath: string,
    permissionMode?: string,
  ): {
    session_id: string;
    transcript_path: string;
    cwd: string;
    permission_mode?: string;
  } {
    return {
      session_id: sessionId,
      transcript_path: transcriptPath,
      cwd: this.cwd,
      permission_mode: permissionMode,
    };
  }
}
