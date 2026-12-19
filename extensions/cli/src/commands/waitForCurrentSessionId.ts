/**
 * Poll `resolveCurrentSessionId` until it names a session or the wait
 * runs out; the resolver returns undefined while no session exists yet.
 *
 * The automatic retention pass is scheduled before chat() creates or
 * resumes a session, so reading the current id on the first tick almost
 * always found none and the pass ran with an empty protected set. The
 * scheduler waits for a session to exist (the resume picker can take a
 * while) and skips the start entirely if none appears.
 */
export async function waitForCurrentSessionId(
  resolveCurrentSessionId: () => string | undefined,
  options: { timeoutMs?: number; intervalMs?: number } = {},
): Promise<string | undefined> {
  const timeoutMs = options.timeoutMs ?? 120_000;
  const intervalMs = options.intervalMs ?? 500;
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const sessionId = resolveCurrentSessionId();
    if (sessionId) return sessionId;
    if (Date.now() >= deadline) return undefined;
    await new Promise((resolve) => {
      const timer = setTimeout(resolve, intervalMs);
      // Housekeeping must never keep a short-lived process alive.
      timer.unref?.();
    });
  }
}
