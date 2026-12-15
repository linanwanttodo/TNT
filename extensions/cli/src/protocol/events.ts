/**
 * The engine's output vocabulary now lives in core so every surface (CLI,
 * VS Code webview, ACP) can share the same event type. This module re-exports
 * it for the CLI's existing imports.
 */

export * from "core/protocol/agentEvents.js";
