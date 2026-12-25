import { t } from "core/i18n/index.js";
import { Box, Text, type DOMElement } from "ink";
import React, { useRef } from "react";

import type { ChatHistoryItem } from "../../../../../core/index.js";
import { useClickRegion } from "../hooks/useClickRegion.js";
import { useTheme } from "../theme/tokens.js";
import type { ThemeName } from "../theme/tokens.js";

import { BottomStatusBar } from "./BottomStatusBar.js";
import { ResourceDebugBar } from "./ResourceDebugBar.js";
import { ScreenContent } from "./ScreenContent.js";

interface ComposerProps {
  /** False while scrolled back: shows the jump hint and pauses the tail. */
  following: boolean;
  /** Context share and session cost, shown centred under the input box. */
  contextReadout?: string;
  /** The session dot's state: a turn in flight, failed, or idle. */
  sessionStatus?: "idle" | "running" | "error";
  /** Returns the transcript to the live tail. */
  onJumpToLatest: () => void;
  statusMessage: string;
  onShowStatusMessage?: (message: string) => void;
  isScreenActive: (screen: any) => boolean;
  services: any;
  handleModelSelect: (model: any) => Promise<void>;
  handleSessionSelect: (sessionId: string) => Promise<void>;
  handleExportSession: (sessionId: string) => Promise<void>;
  handleReload: () => Promise<void>;
  closeCurrentScreen: () => void;
  activePermissionRequest: any;
  activeQuizQuestion: any;
  activeCommandInput: any;
  handleToolPermissionResponse: (
    requestId: string,
    approved: boolean,
    createPolicy?: boolean,
    stopStream?: boolean,
    forSession?: boolean,
  ) => void;
  handleQuizAnswer: (requestId: string, answer: string) => void;
  handleCommandInputAnswer: (requestId: string, value: string) => void;
  handleCommandInputCancel: (requestId: string) => void;
  handleUserMessage: (message: string, imageMap?: Map<string, Buffer>) => void;
  /** Appends a system line to the transcript, for a screen's own outcome. */
  showSystemMessage?: (message: string) => void;
  isWaitingForResponse: boolean;
  isCompacting: boolean;
  /** Messages waiting behind the current turn; drives the queue hint. */
  queuedCount?: number;
  inputMode: boolean;
  handleInterrupt: () => void;
  handleFileAttached: (filePath: string, content: string) => void;
  isInputDisabled: boolean;
  wasInterrupted: boolean;
  isRemoteMode: boolean;
  remoteUrl: string | undefined;
  diffContent: string;
  chatHistory: ChatHistoryItem[];
  handleEditMessage: (messageIndex: number, newContent: string) => void;
  /** Move to an entry of the session tree. */
  handleTreeEntry?: (entryId: string, mode: "switch" | "derive") => void;
  onShowEditSelector: () => void;
  onShowAddModelSelector?: () => void;
  onOpenPalette?: () => void;
  /** Opens the background-jobs list. */
  onOpenJobs?: () => void;
  /** Previews a theme in place while the theme picker is open. */
  onPreviewTheme?: (themeName: ThemeName | "auto") => void;
  /** Rolls the preview back and closes the picker. */
  onCancelThemePreview?: () => void;
  /** Persists the choice and keeps it applied. */
  onSelectTheme?: (themeName: ThemeName | "auto") => void;
  subagentView: { parentSessionId: string; subagentType: string } | null;
  navState: any;
  navigateTo: (screen: any, data?: any) => void;
  contextPercentage?: number;
  contextTokens: number | undefined;
  isVerboseMode: boolean;
  totalCost: number;
}

/**
 * The dock below the transcript: transient notices, the active screen
 * (usually the composer), the verbose debug bar and the status bar. It is the
 * bottom of the Ink frame, directly under the live transcript rows.
 */
export const Composer: React.FC<ComposerProps> = React.memo((props) => {
  const theme = useTheme();
  const hintRef = useRef<DOMElement>(null);

  useClickRegion(hintRef, () => {
    if (!props.following) {
      props.onJumpToLatest();
    }
  });

  return (
    <Box flexDirection="column" flexShrink={0}>
      {/* The row is always allocated, so showing the hint cannot move the
          composer by a row and restart the layout. */}
      <Box ref={hintRef} justifyContent="center" height={1} flexShrink={0}>
        <Text color={theme.accent}>
          {props.following ? " " : t("ui.jumpToLatest")}
        </Text>
      </Box>

      {props.statusMessage && (
        <Box paddingX={1} paddingY={0}>
          <Text color="green">{props.statusMessage}</Text>
        </Box>
      )}

      <ScreenContent
        contextReadout={props.contextReadout}
        isScreenActive={props.isScreenActive}
        services={props.services}
        handleModelSelect={props.handleModelSelect}
        handleSessionSelect={props.handleSessionSelect}
        handleExportSession={props.handleExportSession}
        handleReload={props.handleReload}
        closeCurrentScreen={props.closeCurrentScreen}
        activePermissionRequest={props.activePermissionRequest}
        activeQuizQuestion={props.activeQuizQuestion}
        activeCommandInput={props.activeCommandInput}
        handleToolPermissionResponse={props.handleToolPermissionResponse}
        handleQuizAnswer={props.handleQuizAnswer}
        handleCommandInputAnswer={props.handleCommandInputAnswer}
        handleCommandInputCancel={props.handleCommandInputCancel}
        handleUserMessage={props.handleUserMessage}
        showSystemMessage={props.showSystemMessage}
        onShowStatusMessage={props.onShowStatusMessage}
        isWaitingForResponse={props.isWaitingForResponse}
        isCompacting={props.isCompacting}
        inputMode={props.inputMode}
        handleInterrupt={props.handleInterrupt}
        handleFileAttached={props.handleFileAttached}
        isInputDisabled={props.isInputDisabled}
        wasInterrupted={props.wasInterrupted}
        isRemoteMode={props.isRemoteMode}
        diffContent={props.diffContent}
        chatHistory={props.chatHistory}
        handleEditMessage={props.handleEditMessage}
        handleTreeEntry={props.handleTreeEntry}
        onShowEditSelector={props.onShowEditSelector}
        onShowAddModelSelector={props.onShowAddModelSelector}
        onOpenPalette={props.onOpenPalette}
        onOpenSubagents={() => props.navigateTo?.("subagents")}
        onOpenJobs={props.onOpenJobs}
        onPreviewTheme={props.onPreviewTheme}
        onCancelThemePreview={props.onCancelThemePreview}
        onSelectTheme={props.onSelectTheme}
        subagentView={props.subagentView}
      />

      {props.isVerboseMode && !props.isRemoteMode && (
        <ResourceDebugBar visible={props.navState.currentScreen === "chat"} />
      )}

      {/* The chat screen's composer carries its own footer row (mode,
          directory, model); the status bar remains for the other screens. */}
      {props.navState?.currentScreen !== "chat" && (
        <BottomStatusBar
          remoteUrl={props.remoteUrl}
          isRemoteMode={props.isRemoteMode}
          services={props.services}
          navState={props.navState}
          navigateTo={props.navigateTo}
          closeCurrentScreen={props.closeCurrentScreen}
          onOpenJobs={props.onOpenJobs}
          contextPercentage={props.contextPercentage}
          contextTokens={props.contextTokens}
          isVerboseMode={props.isVerboseMode}
          totalCost={props.totalCost}
          sessionStatus={props.sessionStatus}
        />
      )}
    </Box>
  );
});
