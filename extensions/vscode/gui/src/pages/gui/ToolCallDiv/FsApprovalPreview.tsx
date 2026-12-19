import { ToolCallState } from "core";

/**
 * Approval-card preview for external-agent fs operations
 * (fs/write_text_file / sensitive fs/read_text_file). The host puts
 * the path, sensitive reason and a diff/content preview into
 * parsedArgs; without rendering them here the user would be approving
 * a write blind — the generic tool card shows neither path nor
 * content for unknown tool names.
 */
export function fsApprovalArgs(toolCallState: ToolCallState): {
  path: string;
  operation?: string;
  sensitive?: string;
  bytes?: number;
  preview?: string;
  previewTruncated?: boolean;
  isNewFile?: boolean;
} | null {
  const args = toolCallState.parsedArgs as
    | Record<string, unknown>
    | undefined;
  if (!args || typeof args.path !== "string") {
    return null;
  }
  const isFsApproval =
    typeof args.preview === "string" ||
    (typeof args.sensitive === "string" &&
      (args.operation === "read" || args.operation === "write"));
  if (!isFsApproval) {
    return null;
  }
  return {
    path: args.path,
    operation: typeof args.operation === "string" ? args.operation : undefined,
    sensitive: typeof args.sensitive === "string" ? args.sensitive : undefined,
    bytes: typeof args.bytes === "number" ? args.bytes : undefined,
    preview: typeof args.preview === "string" ? args.preview : undefined,
    previewTruncated: args.previewTruncated === true,
    isNewFile: args.isNewFile === true,
  };
}

export function FsApprovalPreview({
  toolCallState,
}: {
  toolCallState: ToolCallState;
}) {
  const args = fsApprovalArgs(toolCallState);
  if (!args) {
    return null;
  }
  return (
    <div className="agent-fs-approval-preview">
      <div className="agent-fs-approval-path">
        {args.operation === "read" ? "Read " : "Write "}
        <code>{args.path}</code>
        {args.isNewFile ? " (new file)" : ""}
        {args.bytes !== undefined ? ` — ${args.bytes} bytes` : ""}
      </div>
      {args.sensitive && (
        <div className="agent-fs-approval-sensitive">
          Sensitive file: {args.sensitive}
        </div>
      )}
      {args.preview !== undefined && (
        <pre className="agent-tool-output">{args.preview}</pre>
      )}
      {args.operation === "read" && args.sensitive && (
        <div>
          The agent will receive this file's contents if you approve.
        </div>
      )}
    </div>
  );
}
