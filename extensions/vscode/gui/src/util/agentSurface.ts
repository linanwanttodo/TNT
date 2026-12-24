export type AgentSurface = "sidebar" | "editor";

/**
 * Which host container the Agent webview is currently mounted in. Both use the
 * same app; only the editor panel adds the centred empty state and the header
 * context controls.
 */
export function getAgentSurface(): AgentSurface {
  if (typeof window === "undefined") {
    return "sidebar";
  }
  return (window as { tntAgentSurface?: string }).tntAgentSurface === "editor"
    ? "editor"
    : "sidebar";
}

export function isEditorAgentSurface(): boolean {
  return getAgentSurface() === "editor";
}
