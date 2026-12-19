import * as fs from "fs";

import { BaseSessionMetadata, Session } from "../index.js";
import { ListHistoryOptions } from "../protocol/core.js";

import { NEW_SESSION_TITLE } from "./constants.js";
import { writeFileAtomically } from "./atomicWrite.js";
import {
  getSessionFilePath,
  getSessionsFolderPath,
  getSessionsListPath,
} from "./paths.js";
function safeParseArray<T>(
  value: string,
  errorMessage: string = "Error parsing array",
): T[] | undefined {
  try {
    return JSON.parse(value) as T[];
  } catch (e: any) {
    console.warn(`${errorMessage}: ${e}`);
    return undefined;
  }
}

/** Coalesce sessions.json index writes within this window. */
export const SESSIONS_LIST_DEBOUNCE_MS = 500;

export class HistoryManager {
  /**
   * Pending sessions.json contents. The session file itself is always
   * written synchronously in `save` (that is the copy that must survive
   * a crash); the index is metadata and was previously re-read,
   * re-serialized and rewritten in full on every save. Index updates
   * are now merged in memory and flushed at most once per debounce
   * window. `list`/`delete`/`clearAll` flush first so callers never
   * observe a stale index, and a crash inside the window can at worst
   * leave the index one save behind the session files.
   */
  private pendingSessionsList: BaseSessionMetadata[] | null = null;
  private sessionsListTimer: ReturnType<typeof setTimeout> | null = null;

  /** Write any pending sessions.json update immediately. */
  flushSessionsList(): void {
    if (this.sessionsListTimer) {
      clearTimeout(this.sessionsListTimer);
      this.sessionsListTimer = null;
    }
    if (this.pendingSessionsList) {
      const pending = this.pendingSessionsList;
      this.pendingSessionsList = null;
      writeJsonAtomically(getSessionsListPath(), pending);
    }
  }

  private scheduleSessionsListWrite(list: BaseSessionMetadata[]): void {
    this.pendingSessionsList = list;
    if (this.sessionsListTimer) {
      return;
    }
    this.sessionsListTimer = setTimeout(() => {
      this.sessionsListTimer = null;
      this.flushSessionsList();
    }, SESSIONS_LIST_DEBOUNCE_MS);
    this.sessionsListTimer.unref?.();
  }

  private readSessionsList(): BaseSessionMetadata[] {
    if (this.pendingSessionsList) {
      return this.pendingSessionsList;
    }
    const filepath = getSessionsListPath();
    if (!fs.existsSync(filepath)) {
      return [];
    }
    const raw = fs.readFileSync(filepath, "utf-8");
    if (raw.trim() === "") {
      return [];
    }
    return JSON.parse(raw) as BaseSessionMetadata[];
  }

  list(options: ListHistoryOptions): BaseSessionMetadata[] {
    this.flushSessionsList();
    const filepath = getSessionsListPath();
    if (!fs.existsSync(filepath)) {
      return [];
    }
    const content = fs.readFileSync(filepath, "utf8");

    let sessions = safeParseArray<BaseSessionMetadata>(content) ?? [];
    sessions = sessions
      .filter((session: any) => {
        // Filter out old format
        return typeof session.session_id !== "string";
        // Reverse to show newest first; sessions.json is chronological by creation
      })
      .reverse();

    // Filter by workspace directory if provided
    if (options.workspaceDirectory) {
      const target = options.workspaceDirectory.toLowerCase();
      sessions = sessions.filter(
        (session) =>
          typeof session.workspaceDirectory === "string" &&
          session.workspaceDirectory.toLowerCase() === target,
      );
    }

    // Apply limit and offset
    if (options.limit) {
      const offset = options.offset || 0;
      sessions = sessions.slice(offset, offset + options.limit);
    }

    return sessions;
  }

  delete(sessionId: string) {
    // Land any debounced index update first so it cannot resurrect the
    // row this delete is about to remove.
    this.flushSessionsList();
    // Delete a session
    const sessionFile = getSessionFilePath(sessionId);
    if (!fs.existsSync(sessionFile)) {
      throw new Error(`Session file ${sessionFile} does not exist`);
    }
    fs.unlinkSync(sessionFile);

    // Read and update the sessions list (synchronously: a delete the
    // user just asked for should not linger in the index).
    const sessionsListFile = getSessionsListPath();
    const sessionsListRaw = fs.readFileSync(sessionsListFile, "utf-8");
    let sessionsList =
      safeParseArray<BaseSessionMetadata>(
        sessionsListRaw,
        "Error parsing sessions.json",
      ) ?? [];

    sessionsList = sessionsList.filter(
      (session) => session.sessionId !== sessionId,
    );

    writeJsonAtomically(sessionsListFile, sessionsList);
  }

  clearAll() {
    if (this.sessionsListTimer) {
      clearTimeout(this.sessionsListTimer);
      this.sessionsListTimer = null;
    }
    this.pendingSessionsList = null;
    fs.rmSync(getSessionsFolderPath(), { recursive: true, force: true });
  }

  load(sessionId: string): Session {
    try {
      const sessionFile = getSessionFilePath(sessionId);
      if (!fs.existsSync(sessionFile)) {
        throw new Error(`Session file ${sessionFile} does not exist`);
      }
      const session: Session = JSON.parse(fs.readFileSync(sessionFile, "utf8"));
      session.sessionId = sessionId;
      return session;
    } catch (e) {
      console.log(`Error loading session: ${e}`);
      return {
        history: [],
        title: NEW_SESSION_TITLE,
        workspaceDirectory: "",
        sessionId: sessionId,
      };
    }
  }

  save(session: Session) {
    // Save the main session json file
    // Explicitely rewriting here to influence the written key order in the file!
    // e.g. id at the top, history next, etc.
    const orderedSession: Session = {
      sessionId: session.sessionId,
      title: session.title,
      workspaceDirectory: session.workspaceDirectory,
      history: session.history,
    };
    if (session.mode) {
      orderedSession.mode = session.mode;
    }
    if (session.chatModelTitle !== undefined) {
      orderedSession.chatModelTitle = session.chatModelTitle;
    }
    if (session.usage !== undefined) {
      orderedSession.usage = session.usage;
    }

    // The remaining optional fields - the goal, the output style, the
    // delegation link - are read back from this file (the root list hides
    // children by parentSessionId, a resumed child reads its depth), so
    // everything else the caller attached is copied too. Writing only the
    // ordered keys above silently dropped them.
    const written = orderedSession as unknown as Record<string, unknown>;
    for (const [key, value] of Object.entries(session)) {
      if (value !== undefined && !(key in written)) {
        written[key] = value;
      }
    }

    writeJsonAtomically(getSessionFilePath(session.sessionId), orderedSession);

    // Update the sessions list index (debounced; see pendingSessionsList)
    const sessionsListFilePath = getSessionsListPath();
    try {
      const sessionsList = this.readSessionsList();

      let found = false;
      const messageCount = session.history.filter(
        (item) => item.message.role === "assistant",
      ).length;
      for (const sessionMetadata of sessionsList) {
        if (sessionMetadata.sessionId === session.sessionId) {
          sessionMetadata.title = session.title;
          sessionMetadata.workspaceDirectory = session.workspaceDirectory;
          sessionMetadata.messageCount = messageCount;
          found = true;
          break;
        }
      }

      if (!found) {
        const sessionMetadata: BaseSessionMetadata = {
          sessionId: session.sessionId,
          title: session.title,
          dateCreated: String(Date.now()),
          workspaceDirectory: session.workspaceDirectory,
          messageCount,
        };
        sessionsList.push(sessionMetadata);
      }

      this.scheduleSessionsListWrite(sessionsList);
    } catch (error) {
      if (error instanceof SyntaxError) {
        throw new Error(
          `It looks like there is a JSON formatting error in your sessions.json file (${sessionsListFilePath}). Please fix this before creating a new session.`,
        );
      }
      throw new Error(
        `It looks like there is a validation error in your sessions.json file (${sessionsListFilePath}). Please fix this before creating a new session. Error: ${error}`,
      );
    }
  }
}

function writeJsonAtomically(filePath: string, data: unknown): void {
  writeFileAtomically(filePath, JSON.stringify(data, undefined, 2));
}

const historyManager = new HistoryManager();

export default historyManager;
