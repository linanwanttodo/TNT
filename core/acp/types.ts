/**
 * ACP (Agent Client Protocol) shell types shared between the GUI and the
 * host. TNT's VS Code extension acts as an ACP client: a session runs either
 * on the native TNT kernel or on an external ACP agent process.
 *
 * The `Acp*` types below are the GUI-facing contract (referenced from
 * `core/protocol/coreWebview.ts`). The `AcpWire*` types mirror the subset of
 * the ACP wire schema TNT speaks, as defined by
 * `@agentclientprotocol/sdk` (v1 schema `types.gen.d.ts`); they are
 * re-declared here so `core` does not depend on that SDK. Field shapes must
 * stay faithful to the SDK: when the SDK and this file disagree, the SDK
 * (and agentclientprotocol.com) wins.
 */

// ---------------------------------------------------------------------------
// GUI-facing contract
// ---------------------------------------------------------------------------

export type AcpConfigOption =
  | {
      type: "select";
      id: string;
      name: string;
      category?: string | null;
      description?: string | null;
      currentValue: string;
      options: Array<
        | { value: string; name: string; description?: string | null }
        | {
            group: string;
            name: string;
            options: Array<{
              value: string;
              name: string;
              description?: string | null;
            }>;
          }
      >;
    }
  | {
      type: "boolean";
      id: string;
      name: string;
      category?: string | null;
      description?: string | null;
      currentValue: boolean;
    };

export interface AcpKernelInfo {
  id: string;
  name: string;
  /** "bundled" is the TNT agent shipped inside the extension and launched over ACP. */
  kind: "native" | "bundled" | "external";
  command?: string;
  args?: string[];
  // NOTE: kernel env is deliberately NOT part of this GUI-facing type.
  // Env values may hold secrets; they stay host-side (see KernelRegistry)
  // and are never sent to the webview.
  enabled: boolean;
  /**
   * Whether the launch command was found on PATH. For `npx`-launched
   * kernels this only proves `npx` exists; the agent package itself is
   * downloaded on first run (see `installHint`). Never claim more.
   */
  installed: boolean;
  installHint?: string;
  /** True for the native kernel and the shipped external presets. */
  builtin: boolean;
  /** Display label of the external tool this backend was discovered from. */
  source?: string;
}

export interface AcpSessionState {
  kernelId: string;
  configOptions: AcpConfigOption[];
  modes?: {
    currentModeId: string;
    availableModes: Array<{
      id: string;
      name: string;
      description?: string | null;
    }>;
  } | null;
  /** The external agent's self-reported name (`agentInfo.name`), if any. */
  agentName?: string;
}

// ---------------------------------------------------------------------------
// ACP wire types (subset; mirrors @agentclientprotocol/sdk v1 schema)
// ---------------------------------------------------------------------------

export type AcpWireContentBlock =
  | { type: "text"; text: string }
  | { type: "image"; data: string; mimeType: string; uri?: string | null }
  | { type: "audio"; data: string; mimeType: string }
  | {
      type: "resource_link";
      uri: string;
      name: string;
      title?: string | null;
      description?: string | null;
      mimeType?: string | null;
      size?: number | null;
    }
  | {
      type: "resource";
      resource:
        | { uri: string; text: string; mimeType?: string | null }
        | { uri: string; blob: string; mimeType?: string | null };
    };

export type AcpWireToolCallContent =
  | { type: "content"; content: AcpWireContentBlock }
  | { type: "diff"; path: string; oldText?: string | null; newText: string }
  | { type: "terminal"; terminalId: string };

export type AcpWireToolCallStatus =
  "pending" | "in_progress" | "completed" | "failed";

export type AcpWirePermissionOptionKind =
  "allow_once" | "allow_always" | "reject_once" | "reject_always";

export interface AcpWirePermissionOption {
  optionId: string;
  name: string;
  kind: AcpWirePermissionOptionKind;
}

/** `session/request_permission` params (agent -> client). */
export interface AcpWireRequestPermissionParams {
  sessionId: string;
  toolCall: {
    toolCallId: string;
    title?: string | null;
    name?: string | null;
    kind?: string | null;
    status?: AcpWireToolCallStatus | null;
    rawInput?: unknown;
    content?: AcpWireToolCallContent[] | null;
    locations?: unknown[] | null;
  };
  options: AcpWirePermissionOption[];
}

export type AcpWireRequestPermissionResult = {
  outcome: { outcome: "cancelled" } | { outcome: "selected"; optionId: string };
};

/** A `session/update` notification's `update` payload, before mapping. */
export type AcpWireSessionUpdate = {
  sessionUpdate: string;
  [key: string]: unknown;
};
