import { createAsyncThunk, unwrapResult } from "@reduxjs/toolkit";
import type { CommandResult } from "core/commands/registry/types";
import { setLanguage } from "../../i18n";
import {
  clearCompactingSessionId,
  setCompactingSessionId,
  setSystemCommands,
  setSystemCommandsLoading,
} from "../slices/commandsSlice";
import {
  addLocalCommandMessage,
  newSession,
  setPermissionMode,
  setSessionGoal,
  updateSessionTitle,
  type AgentPermissionMode,
} from "../slices/sessionSlice";
import {
  requestContextPanelOpen,
  requestHistoryPopoverOpen,
  requestModelPickerOpen,
  setPendingRoute,
} from "../slices/uiSlice";
import { selectSelectedProfile } from "../slices/profilesSlice";
import { buildConfigRoute, type ConfigTab } from "../../util/navigation";
import { ThunkApiType } from "../store";
import { loadSession, saveCurrentSession } from "./session";
import { updateSelectedModelByRole } from "./updateSelectedModelByRole";

/**
 * Fetch the host's system command descriptors once and cache them in
 * redux. Safe to dispatch repeatedly; later calls are no-ops. A host that
 * does not answer (older extension, mock without the handler) leaves the
 * GUI with config prompt commands only, exactly as before.
 */
export const fetchSystemCommands = createAsyncThunk<void, void, ThunkApiType>(
  "commands/fetchSystemCommands",
  async (_, { dispatch, extra, getState }) => {
    const { loaded, loading } = getState().commands;
    if (loaded || loading) {
      return;
    }
    dispatch(setSystemCommandsLoading(true));
    try {
      const result = await extra.ideMessenger.request(
        "commands/list",
        undefined,
      );
      if (result.status === "success") {
        dispatch(setSystemCommands(result.content.commands ?? []));
        return;
      }
    } catch {
      // Fall through: no system commands on this host.
    }
    dispatch(setSystemCommands([]));
  },
);

/**
 * Execute one system command in the host and apply its result locally:
 * `message`/`error` render as a local transcript entry that never enters
 * model history, `sessionOp` clears/loads a session, `hostAction` opens
 * the picker/panel the host asked for, `stateChange` re-syncs redux
 * (model switch, compaction), and `prompt` / `none` are handed back to
 * the caller (the send path turns `prompt` into a normal turn and `none`
 * into ordinary model text). Unknown actions/changes degrade to an error
 * entry instead of crashing or silently dropping the intent.
 */
export const executeSystemCommand = createAsyncThunk<
  CommandResult,
  { name: string; args: string[] },
  ThunkApiType
>(
  "commands/executeSystemCommand",
  async ({ name, args }, { dispatch, extra, getState }) => {
    // Compaction rewrites the stored history, so it must not run under a
    // live turn. Refuse instantly from the GUI's streaming state; the
    // host re-checks authoritatively before compacting.
    if (name === "compact" && getState().session.isStreaming) {
      const message =
        "Cannot compact while a turn is running. Wait for it to finish (or stop it), then run /compact again.";
      dispatch(addLocalCommandMessage({ text: message, error: true }));
      return { type: "error", message } as CommandResult;
    }
    const compactSessionId =
      name === "compact" ? getState().session.id : undefined;
    if (name === "compact") {
      if (
        compactSessionId &&
        getState().commands.compactingSessionIds.includes(compactSessionId)
      ) {
        const message =
          "A compaction is already in progress. Wait for it to finish before running /compact again.";
        dispatch(addLocalCommandMessage({ text: message, error: true }));
        return { type: "error", message } as CommandResult;
      }
      // Mark in-flight before the host round-trip so the send path can
      // refuse to start a turn for this session until it settles. The
      // host enforces the same mutex authoritatively.
      if (compactSessionId) {
        dispatch(setCompactingSessionId(compactSessionId));
      }
      dispatch(addLocalCommandMessage({ text: "Compacting conversation…" }));
    }
    const clearCompacting = () => {
      if (compactSessionId) {
        dispatch(clearCompactingSessionId(compactSessionId));
      }
    };
    let result: CommandResult;
    try {
      const response = await extra.ideMessenger.request("commands/execute", {
        name,
        args,
        sessionId: getState().session.id,
      });
      if (response.status === "error") {
        throw new Error(response.error);
      }
      result = response.content;
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      dispatch(
        addLocalCommandMessage({
          text: `/${name} failed: ${message}`,
          error: true,
        }),
      );
      clearCompacting();
      return { type: "error", message };
    }

    try {
      switch (result.type) {
        case "message": {
          // Reflect host-side state changes the GUI also displays. The host
          // has already persisted title/goal; language lives webview-side,
          // so a validated /language switch is applied here for real.
          const joinedArgs = args.join(" ").trim();
          if ((name === "title" || name === "rename") && joinedArgs) {
            dispatch(updateSessionTitle(joinedArgs));
          } else if (name === "goal" && joinedArgs) {
            dispatch(
              setSessionGoal(
                joinedArgs.toLowerCase() === "clear" ||
                  joinedArgs.toLowerCase() === "none"
                  ? undefined
                  : joinedArgs,
              ),
            );
          } else if (name === "language" && args[0]) {
            const requested = args[0].trim().toLowerCase();
            if (requested === "en" || requested === "english") {
              setLanguage("en");
            } else if (requested.startsWith("zh") || requested === "中文") {
              setLanguage("zh");
            }
          }
          dispatch(addLocalCommandMessage({ text: result.text }));
          break;
        }
        case "error":
          dispatch(
            addLocalCommandMessage({ text: result.message, error: true }),
          );
          break;
        case "sessionOp":
          if (result.op === "clear") {
            // Save the outgoing session before starting the new one; a
            // bare newSession() would drop unsaved history (e.g. local
            // title/goal edits and any turn the engine has not persisted
            // yet). Unlike the New Session button, /clear must not switch
            // first and save in the background: if the save fails, the
            // user stays in this session and is told it was not saved,
            // instead of landing in a fresh session believing the old
            // one is safely on disk. An empty session has nothing to
            // save, so just start fresh.
            if (getState().session.history.length > 0) {
              try {
                unwrapResult(
                  await dispatch(
                    saveCurrentSession({
                      openNewSession: false,
                      generateTitle: true,
                    }),
                  ),
                );
              } catch (error) {
                // unwrapResult rethrows the thunk's serialized error, not
                // necessarily an Error instance.
                const message =
                  error instanceof Error
                    ? error.message
                    : ((error as { message?: unknown })?.message?.toString() ??
                      String(error));
                const text = `/${name} failed: this session could not be saved (${message}), so it has not been cleared. Your conversation is still here; fix the save problem and run /${name} again.`;
                dispatch(addLocalCommandMessage({ text, error: true }));
                return { type: "error", message: text };
              }
            }
            dispatch(newSession());
          } else if (result.op === "load" && result.sessionId) {
            await dispatch(
              loadSession({
                sessionId: result.sessionId,
                saveCurrentSession: true,
              }),
            );
          } else {
            dispatch(
              addLocalCommandMessage({
                text: `/${name} is not supported in this pane yet.`,
                error: true,
              }),
            );
          }
          break;
        case "hostAction": {
          const action = result.action;
          if (action.kind === "openPicker" && action.picker === "model") {
            if (getState().ui.modelPickerMounted > 0) {
              dispatch(requestModelPickerOpen());
            } else {
              dispatch(
                addLocalCommandMessage({
                  text: "The model picker isn't visible in this view, so /model could not open it. Use `/model <name>` to switch directly, or return to the chat view and run /model again.",
                  error: true,
                }),
              );
            }
          } else if (
            action.kind === "openPicker" &&
            action.picker === "session"
          ) {
            if (getState().ui.historyPopoverMounted > 0) {
              dispatch(requestHistoryPopoverOpen());
            } else {
              dispatch(
                addLocalCommandMessage({
                  text: "The session history isn't visible in this view, so /resume could not open it. Use `/resume <title or id>` or `/sessions`, or return to the chat view and run /resume again.",
                  error: true,
                }),
              );
            }
          } else if (
            action.kind === "openConfig" &&
            typeof action.tab === "string"
          ) {
            dispatch(
              setPendingRoute(buildConfigRoute(action.tab as ConfigTab)),
            );
          } else if (action.kind === "openContextPanel") {
            const session = getState().session;
            if (
              session.contextPercentage === undefined &&
              !session.tokenBreakdown
            ) {
              dispatch(
                addLocalCommandMessage({
                  text: "No context usage yet — it appears after the first model turn.",
                }),
              );
            } else {
              dispatch(requestContextPanelOpen());
            }
          } else if (
            action.kind === "openFile" &&
            typeof action.path === "string"
          ) {
            extra.ideMessenger.post("showFile", { filepath: action.path });
          } else {
            dispatch(
              addLocalCommandMessage({
                text: `/${name} asked for an action this pane does not know (${String(action.kind)}).`,
                error: true,
              }),
            );
          }
          break;
        }
        case "stateChange": {
          const change = result.change;
          if (
            change.kind === "model" &&
            typeof change.modelTitle === "string"
          ) {
            await dispatch(
              updateSelectedModelByRole({
                role: "chat",
                modelTitle: change.modelTitle,
                selectedProfile: selectSelectedProfile(getState()),
              }),
            );
            dispatch(
              addLocalCommandMessage({
                text: `Model switched to **${change.modelTitle}**.`,
              }),
            );
          } else if (
            change.kind === "permissionMode" &&
            typeof change.mode === "string"
          ) {
            const mode = change.mode as AgentPermissionMode;
            dispatch(setPermissionMode(mode));
            // Same channel the mode picker uses; ModeSelect also re-sends
            // on change, but send here too so the host hears it even when
            // the picker is unmounted.
            void extra.ideMessenger.request("permissions/setMode", {
              mode,
              sessionId: getState().session.id,
            });
            dispatch(
              addLocalCommandMessage({
                text: `Permission mode set to **${mode}**.`,
              }),
            );
          } else if (change.kind === "compacted") {
            // The host persisted the compacted history. Reload it only
            // when that session is still the one on screen: the user may
            // have switched away while compaction ran, and yanking them
            // back would discard the view they chose. The compacted
            // history is on disk either way and loads on return.
            const stillCurrent =
              typeof change.sessionId === "string" &&
              change.sessionId === getState().session.id;
            if (stillCurrent) {
              await dispatch(
                loadSession({
                  sessionId: change.sessionId as string,
                  saveCurrentSession: false,
                }),
              );
            }
            const text =
              typeof change.message === "string"
                ? change.message
                : "Conversation compacted.";
            dispatch(
              addLocalCommandMessage({
                text: stillCurrent
                  ? text
                  : `${text} That session is not open right now; it will show the compacted history when you return to it.`,
              }),
            );
          } else {
            dispatch(
              addLocalCommandMessage({
                text: `/${name} reported a state change this pane does not know (${String(change.kind)}).`,
                error: true,
              }),
            );
          }
          break;
        }
        case "prompt":
        case "none":
          break;
      }
    } finally {
      clearCompacting();
    }
    return result;
  },
);
