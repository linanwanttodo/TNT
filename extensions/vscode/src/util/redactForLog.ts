/**
 * Log redaction for webview traffic (external audit I15).
 *
 * The webview channel carries plaintext secrets by design
 * (`settings/saveModelSecret`, `settings/addModel`, model configs with
 * apiKeys). Error paths must therefore never log a whole message: only
 * its type and request id are safe identifiers, and free-text error
 * messages get secret-shaped substrings scrubbed before they reach the
 * extension-host log / output panel.
 */

const REDACTED = "********";

/** Scrub secret-shaped substrings from a free-text log line. */
export function redactSecretsInText(text: string): string {
  return text
    .replace(/\bBearer\s+\S+/gi, `Bearer ${REDACTED}`)
    .replace(
      /\b(sk-[A-Za-z0-9_-]{8,}|sk-ant-[A-Za-z0-9_-]{8,}|gh[pousr]_[A-Za-z0-9]{8,}|AKIA[0-9A-Z]{12,})/g,
      REDACTED,
    )
    .replace(
      /((?:api[-_ ]?key|access[-_ ]?token|refresh[-_ ]?token|client[-_ ]?secret|password|passwd|secret|token|authorization)["']?\s*[:=]\s*["']?)[^"'\s,}\]]+/gi,
      `$1${REDACTED}`,
    )
    .replace(
      /([?&](?:key|api[-_]?key|access[-_]?token|token|secret|password|auth|signature|sig)=)[^&#\s]*/gi,
      `$1${REDACTED}`,
    );
}

/**
 * The only parts of a webview message that may be logged: its type and
 * request id. `data` is never included — several message types carry
 * plaintext secret values.
 */
export function summarizeWebviewMessageForLog(msg: unknown): string {
  if (!msg || typeof msg !== "object") return "type=unknown id=unknown";
  const record = msg as Record<string, unknown>;
  const type =
    typeof record.messageType === "string" ? record.messageType : "unknown";
  const id =
    typeof record.messageId === "string" ? record.messageId : "unknown";
  return `type=${type} id=${id}`;
}

/** One safe log line for a failed webview message handler. */
export function webviewErrorLogLine(msg: unknown, error: unknown): string {
  const name = error instanceof Error ? error.name : typeof error;
  const message = error instanceof Error ? error.message : String(error);
  return (
    `Error handling webview message ${summarizeWebviewMessageForLog(msg)}: ` +
    `${name}: ${redactSecretsInText(message)}`
  );
}
