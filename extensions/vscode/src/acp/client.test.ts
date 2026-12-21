import fs from "fs";
import os from "os";
import path from "path";
import { describe, expect, it } from "vitest";

import {
  AcpClient,
  buildAgentEnv,
  buildWindowsCommandLine,
  planSpawn,
  quoteWindowsToken,
} from "./client";

describe("buildAgentEnv", () => {
  it("keeps only allowlisted host vars plus explicit kernel env", () => {
    const env = buildAgentEnv(
      {
        PATH: "/usr/bin",
        HOME: "/home/user",
        ANTHROPIC_API_KEY: "sk-ant",
        OPENAI_API_KEY: "sk-openai",
        AWS_SECRET_ACCESS_KEY: "aws-secret",
        GITHUB_TOKEN: "gh-token",
      },
      { MY_KERNEL_VAR: "1", PATH: "/custom" },
      ["ANTHROPIC_"],
    );
    expect(env).toEqual({
      PATH: "/custom",
      HOME: "/home/user",
      ANTHROPIC_API_KEY: "sk-ant",
      MY_KERNEL_VAR: "1",
    });
  });
});

describe("Windows command quoting", () => {
  it("quotes metacharacters so args cannot chain commands", () => {
    expect(quoteWindowsToken("plain")).toBe("plain");
    expect(quoteWindowsToken("-y")).toBe("-y");
    expect(quoteWindowsToken("a&calc")).toBe('"a&calc"');
    expect(quoteWindowsToken("a|b")).toBe('"a|b"');
    expect(quoteWindowsToken("hello world")).toBe('"hello world"');
    expect(quoteWindowsToken("")).toBe('""');
    expect(quoteWindowsToken("C:\\Program Files\\agent\\")).toBe(
      '"C:\\Program Files\\agent\\\\"',
    );
    expect(buildWindowsCommandLine("npx", ["-y", "pkg&evil"])).toBe(
      'npx -y "pkg&evil"',
    );
  });

  it("rejects quotes/newlines instead of escaping them unsafely", () => {
    expect(() => quoteWindowsToken('a" & calc')).toThrow(/not supported/);
    expect(() => quoteWindowsToken("a\nb")).toThrow(/not supported/);
  });

  it("spawns .exe directly and .cmd shims via quoted cmd.exe", () => {
    expect(planSpawn("C:\\tools\\agent.exe", ["--acp"], "win32", {})).toEqual({
      file: "C:\\tools\\agent.exe",
      args: ["--acp"],
    });

    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-acp-win-"));
    try {
      fs.writeFileSync(path.join(dir, "npx.CMD"), "@echo off\r\n");
      fs.writeFileSync(path.join(dir, "agent.EXE"), "MZ");
      const env = { PATH: dir, PATHEXT: ".EXE;.CMD;.BAT;.COM" };
      const shim = planSpawn("npx", ["-y", "pkg&evil"], "win32", env);
      expect(shim.file).toBe("cmd.exe");
      expect(shim.windowsVerbatimArguments).toBe(true);
      expect(shim.args.slice(0, 3)).toEqual(["/d", "/s", "/c"]);
      expect(shim.args[3]).toContain('"pkg&evil"');
      expect(shim.args[3]).not.toContain(" pkg&evil");

      const exe = planSpawn("agent", ["--acp"], "win32", env);
      expect(exe.file).toBe(path.join(dir, "agent.EXE"));
      expect(exe.args).toEqual(["--acp"]);
      expect(exe.windowsVerbatimArguments).toBeUndefined();
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("never uses a shell on POSIX", () => {
    expect(planSpawn("npx", ["-y", "pkg"], "linux", {})).toEqual({
      file: "npx",
      args: ["-y", "pkg"],
    });
  });
});

describe("AcpClient stdout robustness", () => {
  it("ignores non-object JSON lines instead of crashing", async () => {
    const script = [
      'process.stdout.write("null\\n42\\n\\"noise\\"\\n[]\\nnot json\\n");',
      'let buf="";process.stdin.on("data",(c)=>{buf+=c;const i=buf.indexOf("\\n");if(i<0)return;const m=JSON.parse(buf.slice(0,i));process.stdout.write(JSON.stringify({jsonrpc:"2.0",id:m.id,result:{protocolVersion:1}})+"\\n");});',
    ].join("");
    const client = new AcpClient({
      command: process.execPath,
      args: ["-e", script],
      onNotification: () => undefined,
      onRequest: async () => ({}),
    });
    try {
      await expect(client.initialize()).resolves.toMatchObject({
        protocolVersion: 1,
      });
    } finally {
      client.dispose();
    }
  });

  it("rejects in-flight and later requests after dispose", async () => {
    const script = 'setInterval(()=>{},1000);';
    const client = new AcpClient({
      command: process.execPath,
      args: ["-e", script],
      onNotification: () => undefined,
      onRequest: async () => ({}),
      initializeTimeoutMs: 5000,
    });
    // Successful initialize first, so the client is live with a prompt in
    // flight (timeout 0 must not leave it pending forever across dispose).
    const initializePromise = client.initialize();
    // Immediately issue a no-timeout prompt while initialize is in flight;
    // neither is answered by the fixture.
    const promptPromise = client.prompt("mock-session", [
      { type: "text", text: "hi" },
    ]);
    await new Promise((resolve) => setTimeout(resolve, 50));
    const initializeRejected = expect(initializePromise).rejects.toThrow(
      /connection closed/,
    );
    const promptRejected = expect(promptPromise).rejects.toThrow(
      /connection closed/,
    );
    client.dispose();
    await initializeRejected;
    await promptRejected;
    await expect(client.prompt("mock-session", [])).rejects.toThrow(
      /connection closed/,
    );
    await expect(client.request("ping", {})).rejects.toThrow(
      /connection closed/,
    );
  });

  it("rejects and clears a timed-out request", async () => {
    const script = 'setInterval(()=>{},1000);';
    const client = new AcpClient({
      command: process.execPath,
      args: ["-e", script],
      onNotification: () => undefined,
      onRequest: async () => ({}),
    });
    try {
      await expect(client.request("slow", {}, 30)).rejects.toThrow(
        /timed out/,
      );
      const pending = (
        client as unknown as { pending: Map<number, unknown> }
      ).pending;
      await expect.poll(() => pending.size).toBe(0);
    } finally {
      client.dispose();
    }
  });

  it("caps stdout buffering and fails instead of growing unbounded", async () => {
    const script =
      'process.stdout.write("x".repeat(100000));setInterval(()=>{},1000);';
    const client = new AcpClient({
      command: process.execPath,
      args: ["-e", script],
      onNotification: () => undefined,
      onRequest: async () => ({}),
      maxStdoutBufferBytes: 1024,
      initializeTimeoutMs: 5000,
    });
    try {
      await expect(client.initialize()).rejects.toThrow(/without a newline/);
      expect(client.isExited).toBe(true);
    } finally {
      client.dispose();
    }
  });
});
