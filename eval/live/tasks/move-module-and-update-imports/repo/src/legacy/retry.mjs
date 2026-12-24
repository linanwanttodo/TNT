export const RETRY_CODES = new Set(["ECONNRESET", "ETIMEDOUT", "EAGAIN"]);

export async function withRetry(fn, { attempts = 3 } = {}) {
  let lastError;
  for (let attempt = 1; attempt <= attempts; attempt += 1) {
    try {
      return await fn(attempt);
    } catch (error) {
      lastError = error;
      if (!RETRY_CODES.has(error?.code) || attempt === attempts) throw error;
    }
  }
  throw lastError;
}
