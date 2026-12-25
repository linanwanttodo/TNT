import { t } from "core/i18n/index.js";
import { logger } from "core/util/log.js";
import React from "react";

import { applyProviderSetup } from "../../services/modelCatalog.js";
import { ProviderSetupScreen } from "../../startup/ProviderSetupScreen.js";
import { CommandPalette } from "../CommandPalette.js";
import { ChatScreenContent } from "../components/ChatScreenContent.js";
import type { ScreenContentProps } from "../components/ScreenContent.js";
import { SessionSelectorWithLoading } from "../components/SessionSelectorWithLoading.js";
import { ThemeSelector } from "../components/ThemeSelector.js";
import { ConfigSelector } from "../ConfigSelector.js";
import type { NavigationScreen } from "../context/NavigationContext.js";
import { DiffViewer } from "../DiffViewer.js";
import { EditMessageSelector } from "../EditMessageSelector.js";
import { JobsSelector } from "../JobsSelector.js";
import { MCPMarketplace } from "../MCPMarketplace.js";
import { MCPSelector } from "../MCPSelector.js";
import { ModelSelector } from "../ModelSelector.js";
import { PluginsBrowser } from "../PluginsBrowser.js";
import { SkillsBrowser } from "../SkillsBrowser.js";
import { TaskBoardSelector } from "../TaskBoardSelector.js";
import { TeamTasksSelector } from "../TeamTasksSelector.js";
import { TreeSelector } from "../TreeSelector.js";
import { UpdateSelector } from "../UpdateSelector.js";
import { UsageScreen } from "../UsageScreen.js";

/**
 * The screens the navigation context can resolve, as a table rather than a
 * chain of identity checks. Adding a screen means adding one entry here; the
 * dispatcher in `ScreenContent` does not grow.
 */
export interface ScreenDefinition {
  id: NavigationScreen;
  render: (props: ScreenContentProps) => React.ReactElement;
}

export const SCREENS: readonly ScreenDefinition[] = [
  {
    id: "mcp",
    render: (props) => <MCPSelector onCancel={props.closeCurrentScreen} />,
  },
  {
    id: "mcpMarket",
    render: (props) => <MCPMarketplace onCancel={props.closeCurrentScreen} />,
  },
  {
    id: "plugins",
    render: (props) => <PluginsBrowser onCancel={props.closeCurrentScreen} />,
  },
  {
    id: "skills",
    render: (props) => (
      <SkillsBrowser
        onCancel={props.closeCurrentScreen}
        onRun={(input) => {
          props.closeCurrentScreen();
          props.handleUserMessage(input);
        }}
      />
    ),
  },
  {
    id: "update",
    render: (props) => <UpdateSelector onCancel={props.closeCurrentScreen} />,
  },
  {
    id: "theme",
    render: (props) => (
      <ThemeSelector
        onPreview={props.onPreviewTheme ?? (() => {})}
        onCancel={props.onCancelThemePreview ?? props.closeCurrentScreen}
        onSelect={props.onSelectTheme ?? (() => {})}
      />
    ),
  },
  {
    id: "config",
    render: (props) => <ConfigSelector onCancel={props.closeCurrentScreen} />,
  },
  {
    id: "usage",
    render: (props) => <UsageScreen onCancel={props.closeCurrentScreen} />,
  },
  {
    id: "palette",
    render: (props) => (
      <CommandPalette
        assistant={props.services?.config?.config}
        onRun={(command) => {
          props.closeCurrentScreen();
          props.handleUserMessage(command);
        }}
        onCancel={props.closeCurrentScreen}
      />
    ),
  },
  {
    id: "model",
    render: (props) => (
      <ModelSelector
        onSelect={props.handleModelSelect}
        onAdd={props.onShowAddModelSelector ?? props.closeCurrentScreen}
        onCancel={props.closeCurrentScreen}
      />
    ),
  },
  {
    id: "addModel",
    render: (props) => (
      <ProviderSetupScreen
        standalone={false}
        onComplete={async (setup) => {
          try {
            const applied = await applyProviderSetup(setup);
            props.closeCurrentScreen();
            props.showSystemMessage?.(
              t("models.added", {
                models: applied.models.join(", "),
                selected: applied.selected ?? "",
              }),
            );
          } catch (error) {
            // The screen keeps the box open and prints this; the log keeps
            // the stack for anyone debugging the write.
            logger.error(
              "Adding the model from the setup screen failed",
              error,
            );
            throw error;
          }
        }}
        onCancel={props.closeCurrentScreen}
      />
    ),
  },
  {
    id: "session",
    render: (props) => (
      <SessionSelectorWithLoading
        onSelect={props.handleSessionSelect}
        onExit={props.closeCurrentScreen}
      />
    ),
  },
  {
    id: "export",
    render: (props) => (
      <SessionSelectorWithLoading
        onSelect={props.handleExportSession}
        onExit={props.closeCurrentScreen}
      />
    ),
  },
  {
    id: "subagents",
    render: (props) => (
      <SessionSelectorWithLoading
        source="subagents"
        parentSessionId={props.subagentView?.parentSessionId}
        onSelect={props.handleSessionSelect}
        onExit={props.closeCurrentScreen}
      />
    ),
  },
  {
    id: "tree",
    render: (props) => (
      <TreeSelector
        onExit={props.closeCurrentScreen}
        onSelect={async (entryId, mode) => {
          props.closeCurrentScreen();
          props.handleTreeEntry?.(entryId, mode);
        }}
      />
    ),
  },
  {
    id: "jobs",
    render: (props) => <JobsSelector onCancel={props.closeCurrentScreen} />,
  },
  {
    id: "taskBoard",
    render: (props) => (
      <TaskBoardSelector onCancel={props.closeCurrentScreen} />
    ),
  },
  {
    id: "teamTasks",
    render: (props) => (
      <TeamTasksSelector onCancel={props.closeCurrentScreen} />
    ),
  },
  {
    id: "diff",
    render: (props) => (
      <DiffViewer
        diffContent={props.diffContent || ""}
        onClose={props.closeCurrentScreen}
      />
    ),
  },
  {
    id: "edit",
    render: (props) => (
      <EditMessageSelector
        chatHistory={props.chatHistory ?? []}
        onEdit={(messageIndex, newContent) => {
          props.handleEditMessage?.(messageIndex, newContent);
          props.closeCurrentScreen();
        }}
        onExit={props.closeCurrentScreen}
      />
    ),
  },
  {
    id: "chat",
    render: (props) => (
      <ChatScreenContent
        contextReadout={props.contextReadout}
        activePermissionRequest={props.activePermissionRequest}
        activeQuizQuestion={props.activeQuizQuestion}
        activeCommandInput={props.activeCommandInput}
        handleToolPermissionResponse={props.handleToolPermissionResponse}
        handleQuizAnswer={props.handleQuizAnswer}
        handleCommandInputAnswer={props.handleCommandInputAnswer}
        handleCommandInputCancel={props.handleCommandInputCancel}
        handleUserMessage={props.handleUserMessage}
        isWaitingForResponse={props.isWaitingForResponse}
        isCompacting={props.isCompacting}
        inputMode={props.inputMode}
        handleInterrupt={props.handleInterrupt}
        assistant={props.services.config?.config || undefined}
        wasInterrupted={props.wasInterrupted ?? false}
        handleFileAttached={props.handleFileAttached}
        isInputDisabled={props.isInputDisabled}
        isRemoteMode={props.isRemoteMode}
        onShowEditSelector={props.onShowEditSelector}
        onOpenPalette={props.onOpenPalette}
        onShowSubagents={props.onOpenSubagents}
        subagentView={props.subagentView}
      />
    ),
  },
];
