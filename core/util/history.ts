import * as fs from "fs";

import { BaseSessionMetadata, Session } from "../index.js";
import {
  externalizeHistoryAttachments,
  rehydrateEditorStateAttachments,
} from "../attachments/materialize.js";
// Side effect: registers the node attachment store as materialize's
// backend (inert if this module is ever bundled for the browser).
import "../attachments/attachmentStore.js";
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

export class HistoryManager {
  list(options: ListHistoryOptions): BaseSessionMetadata[] {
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
    // Delete a session
    const sessionFile = getSessionFilePath(sessionId);
    if (!fs.existsSync(sessionFile)) {
      throw new Error(`Session file ${sessionFile} does not exist`);
    }
    fs.unlinkSync(sessionFile);

    // Read and update the sessions list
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
    fs.rmSync(getSessionsFolderPath(), { recursive: true, force: true });
  }

  /** Whether a session file is actually persisted for this id. */
  exists(sessionId: string): boolean {
    return fs.existsSync(getSessionFilePath(sessionId));
  }

  load(sessionId: string): Session {
    try {
      const sessionFile = getSessionFilePath(sessionId);
      if (!fs.existsSync(sessionFile)) {
        throw new Error(`Session file ${sessionFile} does not exist`);
      }
      const session: Session = JSON.parse(fs.readFileSync(sessionFile, "utf8"));
      session.sessionId = sessionId;
      // Editor thumbnails need data URLs again; message attachment parts
      // stay as refs until send time. Old sessions with inline base64 are
      // untouched by this and keep working.
      try {
        if (Array.isArray(session.history)) {
          session.history = rehydrateEditorStateAttachments(session.history);
        }
      } catch (e) {
        console.warn(`Failed to rehydrate editor attachments: ${e}`);
      }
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
    // Merge over the persisted session first. Not every caller knows
    // every field: the GUI save carries only the fields its state holds
    // (title/history/mode/goal/...), so writing it verbatim erased the
    // parentSessionId, usage, delegation depth and everything else the
    // engine or a host command had persisted. A field the caller omits
    // means "no opinion, keep what is on disk"; a field present with
    // value `undefined` means "clear it" (e.g. /goal clear loads the
    // session, sets goal to undefined and saves).
    const sessionFilePath = getSessionFilePath(session.sessionId);
    const merged: Record<string, unknown> = {};
    if (fs.existsSync(sessionFilePath)) {
      try {
        const existing: unknown = JSON.parse(
          fs.readFileSync(sessionFilePath, "utf8"),
        );
        if (existing && typeof existing === "object") {
          Object.assign(merged, existing);
        }
      } catch {
        // The persisted file is unreadable, so there is nothing to
        // preserve; overwriting it is the only way the session can be
        // saved at all, which is what save did before this merge.
      }
    }
    for (const [key, value] of Object.entries(session)) {
      if (value === undefined) {
        delete merged[key];
      } else {
        merged[key] = value;
      }
    }
    const mergedSession = merged as unknown as Session;

    // Save the main session json file
    // Explicitely rewriting here to influence the written key order in the file!
    // e.g. id at the top, history next, etc.
    // Move inline base64 images into the attachment store for the written
    // copy only; the caller's session object is not modified. If storing
    // fails, save the session as-is rather than losing the conversation.
    let historyToWrite = mergedSession.history;
    try {
      historyToWrite = externalizeHistoryAttachments(mergedSession.history);
    } catch (e) {
      console.warn(
        `Failed to externalize attachments, saving session inline: ${e}`,
      );
    }
    const orderedSession: Session = {
      sessionId: mergedSession.sessionId,
      title: mergedSession.title,
      workspaceDirectory: mergedSession.workspaceDirectory,
      history: historyToWrite,
    };
    if (mergedSession.mode) {
      orderedSession.mode = mergedSession.mode;
    }
    if (mergedSession.chatModelTitle !== undefined) {
      orderedSession.chatModelTitle = mergedSession.chatModelTitle;
    }
    if (mergedSession.usage !== undefined) {
      orderedSession.usage = mergedSession.usage;
    }

    // The remaining optional fields - the goal, the output style, the
    // delegation link - are read back from this file (the root list hides
    // children by parentSessionId, a resumed child reads its depth), so
    // everything else the merged session carries is copied too. Writing
    // only the ordered keys above silently dropped them.
    const written = orderedSession as unknown as Record<string, unknown>;
    for (const [key, value] of Object.entries(mergedSession)) {
      if (value !== undefined && !(key in written)) {
        written[key] = value;
      }
    }

    writeJsonAtomically(sessionFilePath, orderedSession);

    // Read and update the sessions list
    const sessionsListFilePath = getSessionsListPath();
    try {
      const rawSessionsList = fs.readFileSync(sessionsListFilePath, "utf-8");

      let sessionsList: BaseSessionMetadata[];
      try {
        sessionsList = JSON.parse(rawSessionsList);
      } catch (e) {
        if (rawSessionsList.trim() === "") {
          writeJsonAtomically(sessionsListFilePath, []);
          sessionsList = [];
        } else {
          throw e;
        }
      }

      let found = false;
      const messageCount = session.history.filter(
        (item) => item.message.role === "assistant",
      ).length;
      for (const sessionMetadata of sessionsList) {
        if (sessionMetadata.sessionId === session.sessionId) {
          sessionMetadata.title = session.title;
          sessionMetadata.workspaceDirectory = session.workspaceDirectory;
          sessionMetadata.messageCount = messageCount;
          // Mirror the fields list views filter on, so /resume and
          // /subagents read only this index instead of loading every
          // transcript to find parent/subagent links.
          sessionMetadata.parentSessionId = session.parentSessionId;
          sessionMetadata.subagentType = session.subagentType;
          sessionMetadata.chatModelTitle = session.chatModelTitle;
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
          parentSessionId: session.parentSessionId,
          subagentType: session.subagentType,
          chatModelTitle: session.chatModelTitle,
        };
        sessionsList.push(sessionMetadata);
      }

      writeJsonAtomically(sessionsListFilePath, sessionsList);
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
