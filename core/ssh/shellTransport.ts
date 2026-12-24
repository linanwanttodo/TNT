export interface ShellSpawnSpec {
  command: string;
  args: string[];
  cwd: string;
  env?: NodeJS.ProcessEnv;
  detached?: boolean;
}

/**
 * How a shell session reaches its shell. The local shell spawns a shell
 * process; the SSH transport spawns an ssh channel on the shared master
 * connection and restores the last reported remote directory when the shell is
 * rebuilt.
 */
export interface ShellTransport {
  kind: "local" | "ssh";
  /** Host shown in messages about a lost connection. */
  remoteLabel?: string;
  /** Makes sure the channel can be opened before spawning it. */
  prepare?: () => Promise<void>;
  spawn(remoteCwd: string): ShellSpawnSpec;
  /** Text reported when the transport ends while a command is pending. */
  lostMessage(): string;
  /** Line prepended to the first result after the shell was rebuilt. */
  restartNotice?(restoredCwd: string): string;
}
