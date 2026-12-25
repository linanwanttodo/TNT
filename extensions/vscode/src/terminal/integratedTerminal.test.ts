import { describe, expect, it } from "vitest";

import {
  IntegratedTerminalRunner,
  MAX_TERMINAL_SESSIONS,
  killChildProcess,
  type PseudoTerminalLike,
  type ProcessExit,
  type ProcessOptions,
  type TerminalLike,
  type TerminalProcess,
  type TerminalUi,
} from "./integratedTerminal";

class FakeTerminal implements TerminalLike {
  shown = false;
  preserveFocus: boolean | undefined;
  disposed = false;
  written = "";
  private writeListeners: ((data: string) => void)[] = [];

  constructor(
    public readonly name: string,
    public readonly pty: PseudoTerminalLike,
  ) {
    pty.onDidWrite((data) => {
      this.written += data;
    });
  }

  show(preserveFocus?: boolean): void {
    this.shown = true;
    this.preserveFocus = preserveFocus;
  }

  dispose(): void {
    this.disposed = true;
  }

  type(input: string): void {
    this.pty.handleInput(input);
  }

  closeByUser(): void {
    this.pty.close();
  }
}

class FakeProcess implements TerminalProcess {
  written: string[] = [];
  killed = 0;
  private dataListeners: ((data: string) => void)[] = [];
  private exitListeners: ((event: ProcessExit) => void)[] = [];

  onData(listener: (data: string) => void): void {
    this.dataListeners.push(listener);
  }

  onExit(listener: (event: ProcessExit) => void): void {
    this.exitListeners.push(listener);
  }

  write(data: string): void {
    this.written.push(data);
  }

  kill(): void {
    this.killed += 1;
  }

  emit(data: string): void {
    for (const listener of this.dataListeners) {
      listener(data);
    }
  }

  exit(exitCode: number | null, signal: string | null = null): void {
    for (const listener of this.exitListeners) {
      listener({ exitCode, signal });
    }
  }
}

function createHarness() {
  const terminals: FakeTerminal[] = [];
  const processes: FakeProcess[] = [];
  const starts: ProcessOptions[] = [];
  const ui: TerminalUi = {
    createTerminal: ({ name, pty }) => {
      const terminal = new FakeTerminal(name, pty);
      terminals.push(terminal);
      return terminal;
    },
  };
  const runner = new IntegratedTerminalRunner({
    ui,
    cwd: "/workspace",
    outputLimit: 10_000,
    startProcess: (options) => {
      starts.push(options);
      const process = new FakeProcess();
      processes.push(process);
      return process;
    },
  });
  return { runner, terminals, processes, starts };
}

const options = (sessionId?: string) => ({
  shell: "/bin/bash",
  args: ["-l", "-c", "echo hi"],
  cwd: "/workspace",
  timeoutMs: 60_000,
  sessionId,
});

describe("IntegratedTerminalRunner", () => {
  it("runs a command in a visible integrated terminal and returns its output", async () => {
    const { runner, terminals, processes, starts } = createHarness();

    const pending = runner.run(options());
    expect(terminals).toHaveLength(1);
    expect(terminals[0].name).toBe("TNT");
    expect(terminals[0].shown).toBe(true);
    expect(starts[0]).toMatchObject({
      command: "/bin/bash",
      args: ["-l", "-c", "echo hi"],
      cwd: "/workspace",
    });

    processes[0].emit("hi\n");
    processes[0].exit(0);
    const result = await pending;

    expect(result).toEqual({
      output: "hi\n",
      exitCode: 0,
      signal: null,
      timedOut: false,
    });
    expect(terminals[0].written).toContain("$ echo hi");
    expect(terminals[0].written).toContain("hi");
  });

  it("opens one terminal per session and reuses it within a session", async () => {
    const { runner, terminals, processes } = createHarness();

    const first = runner.run(options("alpha"));
    processes[0].exit(0);
    await first;

    const second = runner.run(options("alpha"));
    processes[1].exit(0);
    await second;

    const other = runner.run(options("beta"));
    processes[2].exit(0);
    await other;

    expect(terminals.map((terminal) => terminal.name)).toEqual([
      "TNT (alpha)",
      "TNT (beta)",
    ]);
    expect(terminals[0].written).toContain("$ echo hi");
    expect(runner.sessionNames()).toHaveLength(2);

    // The shared session terminal holds both runs.
    expect(terminals[0].written.match(/\$ echo hi/g)).toHaveLength(2);
    expect(terminals[1].written.match(/\$ echo hi/g)).toHaveLength(1);
  });

  it("reads terminal output back for the most recent session", async () => {
    const { runner, processes } = createHarness();

    const pending = runner.run(options("s1"));
    processes[0].emit("build ok\n");
    processes[0].exit(0);
    await pending;

    expect(runner.readOutput("s1")).toContain("build ok");
    expect(runner.readOutput()).toContain("build ok");
    expect(runner.readAllOutput()).toContain("# TNT (s1)");
  });

  it("writes into a running command and forwards terminal typing to its stdin", async () => {
    const { runner, terminals, processes } = createHarness();

    const pending = runner.run(options("alpha"));
    expect(runner.sendText("alpha", "yes")).toBe(true);
    expect(processes[0].written).toEqual(["yes\n"]);

    terminals[0].type("y");
    expect(processes[0].written).toEqual(["yes\n", "y"]);

    processes[0].exit(0);
    await pending;
    expect(runner.sendText(undefined, "late")).toBe(false);
  });

  it("kills the process on timeout and reports it", async () => {
    const { runner, processes } = createHarness();

    const pending = runner.run({ ...options(), timeoutMs: 5 });
    processes[0].emit("partial\n");
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(processes[0].killed).toBe(1);
    processes[0].exit(null, "SIGTERM");
    const result = await pending;

    expect(result.timedOut).toBe(true);
    expect(result.output).toBe("partial\n");
  });

  it("kills the process when the run is aborted", async () => {
    const { runner, processes } = createHarness();
    const controller = new AbortController();

    const pending = runner.run(options(), controller.signal);
    controller.abort();
    expect(processes[0].killed).toBe(1);
    processes[0].exit(null, "SIGTERM");
    const result = await pending;

    expect(result.signal).toBe("SIGTERM");
    expect(result.timedOut).toBe(false);
  });

  it("opens a fresh terminal after the user closes the current one", async () => {
    const { runner, terminals, processes } = createHarness();

    const first = runner.run(options());
    processes[0].exit(0);
    await first;

    terminals[0].closeByUser();
    expect(runner.sessionNames()).toEqual([]);

    const second = runner.run(options());
    expect(terminals).toHaveLength(2);
    processes[1].emit("again\n");
    processes[1].exit(0);
    expect((await second).output).toBe("again\n");
  });

  it("keeps only the tail of the output buffer", async () => {
    const { runner, processes } = createHarness();

    const pending = runner.run(options());
    processes[0].emit("x".repeat(9000));
    processes[0].emit("tail\n");
    processes[0].exit(0);
    await pending;

    expect(runner.readOutput().length).toBeLessThan(10_100);
    expect(runner.readOutput()).toContain("tail");
  });

  it("serializes commands in one session and disposes every terminal", async () => {
    const { runner, terminals, processes } = createHarness();

    const first = runner.run(options("alpha"));
    const second = runner.run(options("alpha"));
    expect(processes).toHaveLength(1);

    processes[0].exit(0);
    await first;
    expect(processes).toHaveLength(2);
    processes[1].exit(0);
    await second;

    await runner.dispose();
    expect(terminals[0].disposed).toBe(true);
    expect(runner.sessionNames()).toEqual([]);
  });

  it("does not share one terminal between runs without a session id", async () => {
    const { runner, terminals, processes } = createHarness();

    const first = runner.run(options());
    processes[0].exit(0);
    await first;

    const second = runner.run(options());
    processes[1].exit(0);
    await second;

    expect(terminals).toHaveLength(2);
    expect(terminals[0].written.match(/\$ echo hi/g)).toHaveLength(1);
    expect(terminals[1].written.match(/\$ echo hi/g)).toHaveLength(1);
  });

  it("caps live session terminals and evicts the least recently used", async () => {
    const { runner, processes, terminals } = createHarness();

    for (let index = 0; index < MAX_TERMINAL_SESSIONS + 2; index++) {
      const pending = runner.run(options(`s${index}`));
      processes[index].exit(0);
      await pending;
    }

    expect(runner.sessionNames()).toHaveLength(MAX_TERMINAL_SESSIONS);
    expect(terminals[0].disposed).toBe(true);
    expect(terminals[1].disposed).toBe(true);
    expect(terminals[2].disposed).toBe(false);
  });

  it("kills the process tree on Windows instead of only the shell", () => {
    const killed: number[] = [];
    const child = {
      pid: 4242,
      exitCode: null,
      signalCode: null,
      kill: () => {
        killed.push(-1);
        return true;
      },
    };
    const tree: number[] = [];
    killChildProcess(child, "win32", (pid) => tree.push(pid));
    expect(tree).toEqual([4242]);
    expect(killed).toEqual([-1]);
  });
});
