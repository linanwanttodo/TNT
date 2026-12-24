import { t } from "core/i18n/index.js";

/**
 * Startup banner for `tnt serve`. The endpoint list is one translated block
 * rather than seven keys: the columns are laid out to line up, and a translator
 * needs to see them together to keep the alignment.
 */
export function renderServerStartupHelp(
  port: number,
  timeoutSeconds: number,
  tokenGateActive = false,
  sessionId?: string,
): string[] {
  const lines = [
    t("serve.started", { port }),
    ...(sessionId ? [t("serve.session", { id: sessionId })] : []),
    t("serve.endpoints"),
    ...t("serve.endpointList").split("\n"),
    timeoutSeconds > 0
      ? t("serve.inactivity", { seconds: timeoutSeconds })
      : t("serve.inactivityDisabled"),
  ];
  if (tokenGateActive) {
    lines.push(t("serve.tokenGateActive"));
  }
  return lines;
}
