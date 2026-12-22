import fs from "fs";

/**
 * When running on Windows, but inside WSL, shell commands need to run using the WSL environment.
 */
export function isRunningInWsl(): boolean {
  // WSL only applies when platform reports as Linux
  if (process.platform !== "linux") {
    return false;
  }

  if (process.env.WSL_DISTRO_NAME) {
    return true;
  }

  // Check /proc/version for Microsoft/WSL indicators
  try {
    const procVersion = fs.readFileSync("/proc/version", "utf8").toLowerCase();
    return procVersion.includes("microsoft") || procVersion.includes("wsl");
  } catch {
    return false;
  }
}

export function resolveBashTimeoutMs(timeout?: number): number {
  // The spec's shell-mode timeout: 180 seconds of no output by default,
  // capped at ten minutes when the call supplies one. The floor matters as
  // much as the cap: a zero or negative timeout used to arm a timer that had
  // already expired, killing the command before it produced anything and
  // reporting that as a timeout the caller asked for.
  let TIMEOUT_MS = 180000;
  if (timeout !== undefined && Number.isFinite(timeout)) {
    const cappedTimeout = Math.max(1, Math.min(timeout, 600));
    TIMEOUT_MS = cappedTimeout * 1000;
  } else if (
    process.env.NODE_ENV === "test" &&
    process.env.TEST_TERMINAL_TIMEOUT
  ) {
    TIMEOUT_MS = parseInt(process.env.TEST_TERMINAL_TIMEOUT, 10);
  }
  return TIMEOUT_MS;
}

/**
 * Windows PowerShell reports a failed native program as exit code 1 instead
 * of the program's own code. Carry `$LASTEXITCODE` out on a new line (so a
 * trailing `# comment` on the command cannot swallow the statement) after the
 * command finishes normally; `exit` inside the command still wins.
 */
export function windowsCommandWithExitCode(command: string): string {
  return `${command}\nif ($null -ne $LASTEXITCODE) { exit $LASTEXITCODE }`;
}

// Helper function to use login shell on Unix/macOS and PowerShell on Windows and available shell in WSL
// Trust model: `command` is the model/user terminal tool call, which the CLI
// is explicitly asked to execute - running it through a shell IS the product.
// The spawn is array-form around a fixed shell binary with the command as a
// single argument, so the shell sees exactly the one command and nothing else
// is concatenated around it. Windows appends one exit-code propagation line
// after that command so the shell process reports the program's own code.
export function getShellCommand(command: string): {
  shell: string;
  args: string[];
} {
  if (process.platform === "win32") {
    // Windows: Use PowerShell
    return {
      shell: "powershell.exe",
      args: [
        "-NoLogo",
        "-ExecutionPolicy",
        "Bypass",
        "-Command",
        windowsCommandWithExitCode(command),
      ],
    };
  }

  if (isRunningInWsl()) {
    // in WSL, bash is always available
    const wslShell = process.env.SHELL || "/bin/bash";
    return {
      shell: wslShell,
      args: ["-l", "-c", command],
    };
  }

  // Unix/macOS: Use login shell to source .bashrc/.zshrc etc.
  const userShell = process.env.SHELL || "/bin/bash";
  return { shell: userShell, args: ["-l", "-c", command] };
}
