import { setTerminalRunner } from "core/terminal/runner";
import * as vscode from "vscode";

import {
  IntegratedTerminalRunner,
  setActiveIntegratedTerminalRunner,
} from "./integratedTerminal";

export const TERMINAL_EXECUTION_SECTION = "terminal";
export const TERMINAL_EXECUTION_KEY = "execution";
export type TerminalExecutionMode = "integrated" | "background";

export function readTerminalExecutionMode(): TerminalExecutionMode {
  const value = vscode.workspace
    .getConfiguration("tnt")
    .get<string>(`${TERMINAL_EXECUTION_SECTION}.${TERMINAL_EXECUTION_KEY}`);
  return value === "background" ? "background" : "integrated";
}

function createRunner(): IntegratedTerminalRunner {
  return new IntegratedTerminalRunner({
    ui: {
      createTerminal: ({ name, pty }) =>
        vscode.window.createTerminal({
          name,
          pty: pty as unknown as vscode.Pseudoterminal,
        }),
    },
    cwd: () =>
      vscode.workspace.workspaceFolders?.[0]?.uri.fsPath ?? process.cwd(),
  });
}

/**
 * Routes the host's terminal commands to VS Code integrated terminals while
 * `tnt.terminal.execution` is `integrated`, and clears the runner again when
 * the setting switches to `background`, so commands fall back to the CLI's
 * background shell. Re-applied when the setting changes.
 */
export function installIntegratedTerminal(): vscode.Disposable {
  let runner: IntegratedTerminalRunner | null = null;

  const apply = (): void => {
    if (readTerminalExecutionMode() === "integrated") {
      if (!runner) {
        runner = createRunner();
        setActiveIntegratedTerminalRunner(runner);
        setTerminalRunner(runner);
      }
      return;
    }
    setTerminalRunner(null);
    setActiveIntegratedTerminalRunner(null);
    if (runner) {
      const previous = runner;
      runner = null;
      void previous.dispose();
    }
  };

  apply();

  const listener = vscode.workspace.onDidChangeConfiguration((event) => {
    if (
      event.affectsConfiguration(
        `tnt.${TERMINAL_EXECUTION_SECTION}.${TERMINAL_EXECUTION_KEY}`,
      )
    ) {
      apply();
    }
  });

  return {
    dispose() {
      listener.dispose();
      setTerminalRunner(null);
      setActiveIntegratedTerminalRunner(null);
      const previous = runner;
      runner = null;
      void previous?.dispose();
    },
  };
}
