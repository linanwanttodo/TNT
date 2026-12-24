import { t } from "core/i18n/index.js";
import { getActiveSshSession } from "core/ssh/session.js";
import {
  disposeShellSessions,
  peekShellSession,
} from "core/tools/shellSession.js";

import type { SlashCommandResult } from "../types.js";

/**
 * `/ssh status` shows the shared connection and where the remote shell is;
 * `/ssh disconnect` closes the master and the remote shell channel. The next
 * command reconnects through the same socket.
 */
export async function handleSsh(args: string[]): Promise<SlashCommandResult> {
  const session = getActiveSshSession();
  if (!session) {
    return { output: t("ssh.noSession"), localOnly: true };
  }
  const sub = (args[0] ?? "status").toLowerCase();
  if (sub === "status") {
    const connected = await session.master.check();
    const cwd =
      peekShellSession()?.currentCwd ?? session.remoteCwd ?? t("ssh.home");
    const socket = session.master.socketPath ?? t("ssh.noSocket");
    const forwards = [
      ...session.localForwards.map((spec) => `-L ${spec}`),
      ...session.remoteForwards.map((spec) => `-R ${spec}`),
    ].join(", ");
    return {
      output: t("ssh.status", {
        destination: session.destination,
        state: connected ? t("ssh.statusUp") : t("ssh.statusDown"),
        socket,
        cwd,
        forwards: forwards || t("ssh.none"),
      }),
      localOnly: true,
    };
  }
  if (sub === "disconnect") {
    await session.master.exit();
    disposeShellSessions();
    return {
      output: t("ssh.disconnected", { destination: session.destination }),
      localOnly: true,
    };
  }
  return { output: t("ssh.usage"), localOnly: true };
}
