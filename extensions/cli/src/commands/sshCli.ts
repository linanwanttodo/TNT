import type { Command } from "commander";
import { t } from "core/i18n/index.js";
import {
  SshDestinationError,
  SshMaster,
  SshMasterError,
  validateDestination,
} from "core/ssh/master.js";
import {
  setActiveSshSession,
  type ActiveSshSession,
} from "core/ssh/session.js";

import { mergeParentOptions } from "../config/sharedOptions.js";

export interface SshCliOptions {
  cwd?: string;
  local?: string[];
  remote?: string[];
  noPersist?: boolean;
  controlPersist?: string;
  /** Test seam: ssh executable to run instead of `ssh` on PATH. */
  sshBinary?: string;
}

export function collectForward(
  value: string,
  previous: string[] | undefined,
): string[] {
  return [...(previous ?? []), value];
}

/**
 * Validates the destination and establishes the shared connection before the
 * TUI starts, so authentication and host-key problems appear right away rather
 * than failing the first command.
 */
export async function createSshSession(
  destination: string,
  options: SshCliOptions = {},
): Promise<ActiveSshSession> {
  validateDestination(destination);
  const persistSeconds = options.controlPersist
    ? Number(options.controlPersist)
    : undefined;
  if (
    persistSeconds !== undefined &&
    (!Number.isInteger(persistSeconds) || persistSeconds < 0)
  ) {
    throw new SshDestinationError(
      t("ssh.invalidControlPersist", {
        value: options.controlPersist ?? "",
      }),
    );
  }
  const master = new SshMaster({
    destination,
    localForwards: options.local ?? [],
    remoteForwards: options.remote ?? [],
    controlPersistSeconds: persistSeconds,
    sshBinary: options.sshBinary,
  });
  await master.ensure();
  const session: ActiveSshSession = {
    destination,
    master,
    localCwd: process.cwd(),
    remoteCwd: options.cwd,
    noPersist: options.noPersist ?? false,
    localForwards: options.local ?? [],
    remoteForwards: options.remote ?? [],
    degraded: master.controlMaster
      ? undefined
      : t("ssh.degraded", { host: destination }),
  };
  setActiveSshSession(session);
  return session;
}

export function registerSshCommand(program: Command): void {
  program
    .command("ssh <destination> [prompt]")
    .description(
      "Start a session on a remote host over a shared SSH connection (ControlMaster)",
    )
    .option(
      "--cwd <path>",
      "Remote directory the shell and file tools start in (default: remote home)",
    )
    .option(
      "-L <spec>",
      "Local port forward [bind:]port:host:hostport (repeatable)",
      collectForward,
    )
    .option(
      "-R <spec>",
      "Remote port forward [bind:]port:host:hostport (repeatable)",
      collectForward,
    )
    .option(
      "--no-persist",
      "Close the shared connection when this session exits",
    )
    .option(
      "--control-persist <seconds>",
      "Seconds the idle connection stays alive (default: 600)",
    )
    .action(
      async (
        destination: string,
        prompt: string | undefined,
        options: SshCliOptions,
      ) => {
        let session: ActiveSshSession;
        try {
          session = await createSshSession(destination, options);
        } catch (error) {
          if (
            error instanceof SshMasterError ||
            error instanceof SshDestinationError
          ) {
            console.error(error.message);
          } else {
            console.error(
              error instanceof Error ? error.message : String(error),
            );
          }
          process.exit(1);
        }
        if (session.degraded) {
          console.error(session.degraded);
        }
        if (session.noPersist) {
          process.once("exit", () => session.master.exitSync());
        }
        const mergedOptions = mergeParentOptions(program, options);
        const { chat } = await import("./chat.js");
        await chat(prompt, mergedOptions);
      },
    );
}
