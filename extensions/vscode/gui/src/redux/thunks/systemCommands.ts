import { createAsyncThunk, unwrapResult } from "@reduxjs/toolkit";
import type { CommandResult } from "core/commands/registry/types";
import { setLanguage } from "../../i18n";
import {
  setSystemCommands,
  setSystemCommandsLoading,
} from "../slices/commandsSlice";
import {
  addLocalCommandMessage,
  newSession,
  setSessionGoal,
  updateSessionTitle,
} from "../slices/sessionSlice";
import { ThunkApiType } from "../store";
import { loadSession, saveCurrentSession } from "./session";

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
 * model history, `sessionOp clear` starts a new session, and `prompt` /
 * `none` are handed back to the caller (the send path turns `prompt` into
 * a normal turn and `none` into ordinary model text).
 */
export const executeSystemCommand = createAsyncThunk<
  CommandResult,
  { name: string; args: string[] },
  ThunkApiType
>(
  "commands/executeSystemCommand",
  async ({ name, args }, { dispatch, extra, getState }) => {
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
      return { type: "error", message };
    }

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
        dispatch(addLocalCommandMessage({ text: result.message, error: true }));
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
      case "hostAction":
      case "stateChange":
        // Phase 1 hosts do not return these; if one does, say so instead
        // of silently dropping the intent.
        dispatch(
          addLocalCommandMessage({
            text: `/${name} is not supported in this pane yet.`,
            error: true,
          }),
        );
        break;
      case "prompt":
      case "none":
        break;
    }
    return result;
  },
);
