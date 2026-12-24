/**
 * Pure guards against stale session saves overwriting newer history.
 *
 * Two writers race on one session file: the GUI background-saves the
 * session it is switching away from (its in-memory copy, possibly
 * captured mid-stream, with title generation in between), while the
 * host saves the authoritative history when the running turn ends.
 * Whichever lands last used to win, so a slow GUI save could roll the
 * session back to its partial pre-turn-end history.
 *
 * The host therefore treats its turn-end save as authoritative: a GUI
 * save arriving during a turn is deferred to metadata-only (title /
 * mode / model) applied after the turn, and a GUI save arriving after
 * the turn whose history is an exact, shorter prefix of the host's
 * final history is the same stale copy landing late. Exact-prefix is
 * deliberately strict: a save whose history merely differs (the GUI's
 * own post-turn copy, a user edit) is never second-guessed.
 */

function itemJson(history: unknown): string[] | null {
  if (!Array.isArray(history)) {
    return null;
  }
  try {
    return history.map((item) => JSON.stringify(item));
  } catch {
    return null;
  }
}

/**
 * True when `incoming` history is a strict prefix of `authoritative`
 * (every item identical, at least one authoritative item missing):
 * the signature of a copy captured before the authoritative save.
 */
export function isStaleHistoryPrefix(
  incoming: unknown,
  authoritative: unknown,
): boolean {
  const incomingItems = itemJson(incoming);
  const authoritativeItems = itemJson(authoritative);
  if (!incomingItems || !authoritativeItems) {
    return false;
  }
  if (incomingItems.length >= authoritativeItems.length) {
    return false;
  }
  return incomingItems.every(
    (item, index) => item === authoritativeItems[index],
  );
}

/**
 * True when a turn is being started from a stale GUI copy: the GUI
 * history is the on-disk history minus its tail, plus the new user
 * message appended. In the normal flow the GUI copy before the new
 * message equals the disk history exactly, so disk being strictly
 * longer than that prefix means another writer advanced the session
 * after this copy was taken, and running the turn would overwrite
 * their messages at turn end.
 */
export function isStaleTurnHistory(
  guiHistory: unknown,
  diskHistory: unknown,
): boolean {
  if (!Array.isArray(guiHistory) || guiHistory.length === 0) {
    return false;
  }
  return isStaleHistoryPrefix(guiHistory.slice(0, -1), diskHistory);
}
