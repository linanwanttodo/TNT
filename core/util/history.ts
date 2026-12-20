import { randomUUID } from "crypto";
import * as fs from "fs";
import * as path from "path";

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

    // Read and update the sessions list under the cross-process lock:
    // another window/CLI flushing its own index update concurrently
    // must not lose (or resurrect) rows.
    withSessionsListLock(() => {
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
    });
  }

  /**
   * Update the rail flags (pinned / archived) stored in sessions.json.
   * The session file itself is untouched; archiving is a soft delete.
   */
  setFlags(
    sessionId: string,
    flags: { pinned?: boolean; archived?: boolean; unread?: boolean },
  ): BaseSessionMetadata {
    return withSessionsListLock(() => {
      const sessionsListFile = getSessionsListPath();
      const sessionsList =
        safeParseArray<BaseSessionMetadata>(
          fs.readFileSync(sessionsListFile, "utf-8"),
          "Error parsing sessions.json",
        ) ?? [];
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
      writeJsonAtomically(sessionsListFile, sessionsList);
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
    (forked as unknown as Record<string, unknown>).parentSessionId = sessionId;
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
    withSessionsListLock(() => {
      fs.rmSync(getSessionsFolderPath(), { recursive: true, force: true });
    });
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
    const orderedSession: Session = {
      sessionId: mergedSession.sessionId,
      title: mergedSession.title,
      workspaceDirectory: mergedSession.workspaceDirectory,
      history: mergedSession.history,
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

    // Read and update the sessions list under the cross-process lock,
    // re-reading inside it so rows other windows/CLI processes added
    // since this save began are preserved.
    const sessionsListFilePath = getSessionsListPath();
    try {
      withSessionsListLock(() => {
        this.updateSessionsListIndex(session, sessionsListFilePath);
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

  private updateSessionsListIndex(
    session: Session,
    sessionsListFilePath: string,
  ): void {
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

    writeJsonAtomically(sessionsListFilePath, sessionsList);
  }
}

/**
 * Cross-process lock around sessions.json read-modify-write, via an
 * O_EXCL lock file beside the index. Several windows and CLI processes
 * share one global directory; without this, two index updates
 * interleaving their read/modify/write drop each other's rows even
 * though each write is atomic. Every sessions.json mutation in this
 * module (save index update, setFlags, delete, fork via save,
 * clearAll) goes through here. The critical section is a small
 * synchronous read+atomic rename, so spinning briefly is fine. A lock
 * older than the stale threshold is treated as abandoned by a crashed
 * holder and broken.
 */
const SESSIONS_LOCK_TIMEOUT_MS = 5_000;
const SESSIONS_LOCK_STALE_MS = 30_000;

function withSessionsListLock<T>(fn: () => T): T {
  const lockPath = `${getSessionsListPath()}.lock`;
  fs.mkdirSync(path.dirname(lockPath), { recursive: true });
  const token = `${process.pid}:${randomUUID()}`;
  const deadline = Date.now() + SESSIONS_LOCK_TIMEOUT_MS;
  for (;;) {
    try {
      const fd = fs.openSync(lockPath, "wx");
      try {
        fs.writeSync(fd, token);
      } finally {
        fs.closeSync(fd);
      }
      break;
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "EEXIST") {
        throw error;
      }
      try {
        const stat = fs.statSync(lockPath);
        if (Date.now() - stat.mtimeMs > SESSIONS_LOCK_STALE_MS) {
          fs.unlinkSync(lockPath);
          continue;
        }
      } catch {
        continue; // Holder released it; retry the create.
      }
      if (Date.now() >= deadline) {
        throw new Error(
          `Timed out waiting for the sessions.json lock (${lockPath})`,
        );
      }
      // Synchronous sleep: the whole index path is synchronous.
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 10);
    }
  }
  try {
    return fn();
  } finally {
    try {
      // Only remove the lock if it is still ours (it may have been
      // broken as stale and re-acquired by someone else).
      if (fs.readFileSync(lockPath, "utf-8") === token) {
        fs.unlinkSync(lockPath);
      }
    } catch {
      // Already gone; nothing to release.
    }
  }
}

function writeJsonAtomically(filePath: string, data: unknown): void {
  writeFileAtomically(filePath, JSON.stringify(data, undefined, 2));
}

const historyManager = new HistoryManager();

export default historyManager;
