import { randomUUID } from "crypto";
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
import { withSessionsListLock } from "./sessionsListLock.js";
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
   * Pending sessions.json index updates, keyed by session id. The session
   * file itself is always written synchronously in `save` (that is the
   * copy that must survive a crash); the index is metadata and was
   * previously re-read, re-serialized and rewritten in full on every
   * save. Updates are now coalesced in memory and flushed at most once
   * per debounce window.
   *
   * Only the rows this process touched are kept pending — never a full
   * snapshot of the index. A snapshot taken at save time and written
   * 500ms later silently overwrote rows other windows/CLI processes had
   * added in between, orphaning their session files. Flushing instead
   * re-reads the index from disk under a cross-process lock and merges
   * just these rows into whatever is current.
   *
   * `list`/`delete` flush first so callers never observe a stale index,
   * and a process-exit hook flushes synchronously so a clean shutdown
   * inside the window does not lose the update either.
   */
  private pendingIndexUpdates = new Map<string, BaseSessionMetadata>();
  private sessionsListTimer: ReturnType<typeof setTimeout> | null = null;

  constructor() {
    // Clean shutdown inside the debounce window (extension host exit,
    // CLI gracefulExit -> process.exit) must not drop the pending index
    // update. `exit` handlers may only do synchronous work, which the
    // flush is. A hard kill can still lose it; the session file itself
    // is already on disk by then.
    process.once("exit", () => {
      try {
        this.flushSessionsList();
      } catch {
        // Nothing useful can be done while exiting.
      }
    });
  }

  /** Write any pending sessions.json update immediately. */
  flushSessionsList(): void {
    if (this.sessionsListTimer) {
      clearTimeout(this.sessionsListTimer);
      this.sessionsListTimer = null;
    }
    if (this.pendingIndexUpdates.size === 0) {
      return;
    }
    const updates = this.pendingIndexUpdates;
    this.pendingIndexUpdates = new Map();
    try {
      withSessionsListLock(getSessionsListPath(), () => {
        const sessionsList = readSessionsListFromDisk();
        for (const update of updates.values()) {
          const existing = sessionsList.find(
            (entry) => entry.sessionId === update.sessionId,
          );
          if (existing) {
            existing.title = update.title;
            existing.workspaceDirectory = update.workspaceDirectory;
            existing.messageCount = update.messageCount;
            // Mirror the fields list views filter on, so /resume and
            // /subagents read only this index instead of loading every
            // transcript to find parent/subagent links.
            existing.parentSessionId = update.parentSessionId;
            existing.subagentType = update.subagentType;
            existing.chatModelTitle = update.chatModelTitle;
          } else {
            sessionsList.push(update);
          }
        }
        writeJsonAtomically(getSessionsListPath(), sessionsList);
      });
    } catch (error) {
      // Keep the updates pending so a later flush can retry instead of
      // silently dropping index rows (newer updates for the same session
      // win over the restored ones). The failure is logged, not thrown:
      // list/delete callers read the index and must not fail because an
      // index write could not land.
      for (const [id, update] of updates) {
        if (!this.pendingIndexUpdates.has(id)) {
          this.pendingIndexUpdates.set(id, update);
        }
      }
      console.error("Error flushing sessions.json index:", error);
    }
  }

  private scheduleSessionsListWrite(update: BaseSessionMetadata): void {
    this.pendingIndexUpdates.set(update.sessionId, update);
    if (this.sessionsListTimer) {
      return;
    }
    this.sessionsListTimer = setTimeout(() => {
      this.sessionsListTimer = null;
      try {
        this.flushSessionsList();
      } catch (error) {
        console.error("Error flushing sessions.json index:", error);
      }
    }, SESSIONS_LIST_DEBOUNCE_MS);
    this.sessionsListTimer.unref?.();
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
    const sessionFile = getSessionFilePath(sessionId);
    if (!fs.existsSync(sessionFile)) {
      throw new Error(`Session file ${sessionFile} does not exist`);
    }
    // Unlink + index row removal under the same cross-process lock the
    // flush merge uses, re-reading the index inside the lock, so a
    // concurrent writer's rows are preserved.
    withSessionsListLock(getSessionsListPath(), () => {
      fs.unlinkSync(sessionFile);
      const sessionsList = readSessionsListFromDisk().filter(
        (session) => session.sessionId !== sessionId,
      );
      writeJsonAtomically(getSessionsListPath(), sessionsList);
      // A debounced row whose flush failed above must not be re-added
      // later; the session being deleted is gone for good.
      this.pendingIndexUpdates.delete(sessionId);
    });
  }

  /**
   * Update the rail flags (pinned / archived / unread) stored in
   * sessions.json. The session file itself is untouched; archiving is a
   * soft delete.
   */
  setFlags(
    sessionId: string,
    flags: { pinned?: boolean; archived?: boolean; unread?: boolean },
  ): BaseSessionMetadata {
    // Land any debounced index update first so this read-modify-write
    // operates on the latest rows, then serialize under the same
    // cross-process lock the debounced flush uses.
    this.flushSessionsList();
    return withSessionsListLock(getSessionsListPath(), () => {
      const sessionsList = readSessionsListFromDisk();
      const metadata = sessionsList.find((s) => s.sessionId === sessionId);
      if (!metadata) {
        throw new Error(`Session ${sessionId} not found in sessions list`);
      }
      if (flags.pinned !== undefined) {
        metadata.pinned = flags.pinned;
      }
      if (flags.archived !== undefined) {
        metadata.archived = flags.archived;
      }
      if (flags.unread !== undefined) {
        metadata.unread = flags.unread;
      }
      writeJsonAtomically(getSessionsListPath(), sessionsList);
      return metadata;
    });
  }

  /**
   * Fork a session: copy its full history into a brand-new session file
   * with a fresh id. The original is untouched. Returns the new metadata.
   */
  fork(sessionId: string): BaseSessionMetadata {
    const sessionFile = getSessionFilePath(sessionId);
    if (!fs.existsSync(sessionFile)) {
      throw new Error(`Session file for ${sessionId} does not exist`);
    }
    // Parse strictly instead of via load(): load() degrades a corrupt
    // file to an empty session, and forking that would silently
    // produce an empty conversation that looks like a successful fork.
    let original: Session;
    try {
      original = JSON.parse(fs.readFileSync(sessionFile, "utf8")) as Session;
    } catch (e) {
      throw new Error(
        `Cannot fork session ${sessionId}: its file is corrupt (${e})`,
      );
    }
    if (!original || !Array.isArray(original.history)) {
      throw new Error(
        `Cannot fork session ${sessionId}: its file is corrupt ` +
          `(no history array)`,
      );
    }
    const forked: Session = {
      ...original,
      sessionId: randomUUID(),
      title: `${original.title || NEW_SESSION_TITLE} (fork)`,
      history: JSON.parse(JSON.stringify(original.history)),
    };
    // Session-scoped accounting and runtime state do not carry over:
    // the fork's cumulative usage starts from zero (inheriting the
    // original's would double-count its spend), messages queued for
    // the original's delegated run must not replay here, and the goal
    // lifecycle (iteration/timings) belongs to the original session.
    delete forked.usage;
    delete forked.pendingSubagentMessages;
    delete forked.goalState;
    // A fork is a top-level session, not a subagent child: leaving
    // parentSessionId set would hide it from /sessions and let retention
    // prune it together with the original.
    delete (forked as unknown as Record<string, unknown>).parentSessionId;
    this.save(forked);
    const metadata = this.list({}).find(
      (s) => s.sessionId === forked.sessionId,
    );
    if (!metadata) {
      throw new Error("Forked session was not recorded in sessions list");
    }
    return metadata;
  }

  clearAll() {
    if (this.sessionsListTimer) {
      clearTimeout(this.sessionsListTimer);
      this.sessionsListTimer = null;
    }
    this.pendingIndexUpdates.clear();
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

    // Update the sessions list index (debounced; see pendingIndexUpdates).
    // The current index is parsed here only to surface a corrupt
    // sessions.json to the caller exactly as before; the pending update
    // carries just this session's row, and the flush re-reads and merges
    // under lock, so rows written by other processes meanwhile survive.
    const sessionsListFilePath = getSessionsListPath();
    try {
      const sessionsList = readSessionsListFromDisk();
      const existing = sessionsList.find(
        (entry) => entry.sessionId === session.sessionId,
      );
      const pendingExisting = this.pendingIndexUpdates.get(session.sessionId);
      const messageCount = session.history.filter(
        (item) => item.message.role === "assistant",
      ).length;
      this.scheduleSessionsListWrite({
        sessionId: session.sessionId,
        title: session.title,
        dateCreated:
          existing?.dateCreated ??
          pendingExisting?.dateCreated ??
          String(Date.now()),
        workspaceDirectory: session.workspaceDirectory,
        messageCount,
        parentSessionId: session.parentSessionId,
        subagentType: session.subagentType,
        chatModelTitle: session.chatModelTitle,
      });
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

function readSessionsListFromDisk(): BaseSessionMetadata[] {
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

function writeJsonAtomically(filePath: string, data: unknown): void {
  writeFileAtomically(filePath, JSON.stringify(data, undefined, 2));
}

const historyManager = new HistoryManager();

export default historyManager;
