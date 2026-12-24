import fs from "fs";
import os from "os";
import path from "path";

import {
  loadMcpJsonServers,
  mcpJsonPaths,
  removeMcpServer,
  setMcpServerDisabled,
} from "core/mcp/mcpConfig.js";
import { afterAll, beforeEach, describe, expect, it, vi } from "vitest";

const writeControl = vi.hoisted(() => ({ failFor: null as string | null }));

vi.mock("core/util/atomicWrite.js", async (importOriginal) => {
  const actual =
    await importOriginal<typeof import("core/util/atomicWrite.js")>();
  return {
    ...actual,
    writeFileAtomically: (target: string, data: string) => {
      if (writeControl.failFor && target.includes(writeControl.failFor)) {
        throw new Error("injected write failure");
      }
      return actual.writeFileAtomically(target, data);
    },
  };
});

import { trustProject } from "core/config/trust.js";

describe("mcp.json", () => {
  const previousHome = process.env.TNT_GLOBAL_DIR;
  let project: string;

  beforeEach(() => {
    writeControl.failFor = null;
    process.env.TNT_GLOBAL_DIR = fs.mkdtempSync(
      path.join(os.tmpdir(), "tnt-mcp-home-"),
    );
    project = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-mcp-project-"));
    fs.mkdirSync(path.join(project, ".tnt"));
  });

  afterAll(() => {
    if (previousHome === undefined) {
      delete process.env.TNT_GLOBAL_DIR;
    } else {
      process.env.TNT_GLOBAL_DIR = previousHome;
    }
  });

  const write = (file: string, servers: unknown) => {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, JSON.stringify({ mcpServers: servers }), "utf-8");
  };

  it("reads the user file", () => {
    write(path.join(process.env.TNT_GLOBAL_DIR!, "mcp.json"), {
      github: { command: "npx", args: ["github-server"] },
    });

    expect(loadMcpJsonServers(project)).toEqual([
      { name: "github", command: "npx", args: ["github-server"] },
    ]);
  });

  it("merges project servers by name after the user file", () => {
    write(path.join(process.env.TNT_GLOBAL_DIR!, "mcp.json"), {
      github: { command: "user-github" },
      shared: { command: "user-shared" },
    });
    write(path.join(project, ".tnt", "mcp.json"), {
      shared: { command: "project-shared" },
      local: { command: "project-local" },
    });
    trustProject(project);

    expect(loadMcpJsonServers(project)).toEqual([
      { name: "github", command: "user-github" },
      { name: "shared", command: "project-shared" },
      { name: "local", command: "project-local" },
    ]);
  });

  it("ignores project files until they are trusted", () => {
    write(path.join(project, ".tnt", "mcp.json"), {
      local: { command: "project-local" },
    });

    expect(mcpJsonPaths(project)).toEqual([
      path.join(process.env.TNT_GLOBAL_DIR!, "mcp.json"),
    ]);
    expect(loadMcpJsonServers(project)).toEqual([]);
  });

  it("reads the Claude-compatible root .mcp.json when trusted", () => {
    write(path.join(project, ".mcp.json"), {
      compat: { command: "compat-server" },
    });
    trustProject(project);

    expect(loadMcpJsonServers(project).map((server) => server.name)).toEqual([
      "compat",
    ]);
  });

  it("ignores malformed files and entries without taking the others down", () => {
    fs.writeFileSync(
      path.join(process.env.TNT_GLOBAL_DIR!, "mcp.json"),
      "{not json",
      "utf-8",
    );
    write(path.join(project, ".tnt", "mcp.json"), {
      good: { command: "ok" },
      bad: "not-an-object",
    });
    trustProject(project);

    expect(loadMcpJsonServers(project)).toEqual([
      { name: "good", command: "ok" },
    ]);
  });

  it("does not load disabled servers, but can list them", () => {
    write(path.join(process.env.TNT_GLOBAL_DIR!, "mcp.json"), {
      on: { command: "on-server" },
      off: { command: "off-server", disabled: true },
    });

    expect(loadMcpJsonServers(project).map((server) => server.name)).toEqual([
      "on",
    ]);
    expect(
      loadMcpJsonServers(project, { includeDisabled: true }).map(
        (server) => server.name,
      ),
    ).toEqual(["on", "off"]);
  });

  it("disables and re-enables a server in place", () => {
    const file = path.join(process.env.TNT_GLOBAL_DIR!, "mcp.json");
    write(file, { github: { command: "npx", args: ["gh"] } });

    expect(setMcpServerDisabled("github", true, project).status).toBe("done");
    expect(loadMcpJsonServers(project)).toEqual([]);
    expect(
      JSON.parse(fs.readFileSync(file, "utf-8")).mcpServers.github,
    ).toEqual({ command: "npx", args: ["gh"], disabled: true });

    expect(setMcpServerDisabled("github", false, project).status).toBe("done");
    expect(loadMcpJsonServers(project)).toHaveLength(1);
    // Enabling removes the key rather than writing disabled: false.
    expect(
      JSON.parse(fs.readFileSync(file, "utf-8")).mcpServers.github,
    ).not.toHaveProperty("disabled");
  });

  it("removes a server from every writable layer that declares it", () => {
    write(path.join(process.env.TNT_GLOBAL_DIR!, "mcp.json"), {
      shared: { command: "user" },
      keep: { command: "keep" },
    });
    write(path.join(project, ".tnt", "mcp.json"), {
      shared: { command: "project" },
    });
    trustProject(project);

    expect(removeMcpServer("shared", project).status).toBe("done");
    expect(loadMcpJsonServers(project).map((server) => server.name)).toEqual([
      "keep",
    ]);
    expect(removeMcpServer("shared", project).status).toBe("missing");
  });

  it("refuses to edit a server only declared in the read-only layer", () => {
    write(path.join(project, ".mcp.json"), {
      compat: { command: "compat-server" },
    });
    trustProject(project);

    expect(removeMcpServer("compat", project).status).toBe("read-only");
    expect(setMcpServerDisabled("compat", true, project).status).toBe(
      "read-only",
    );
    expect(loadMcpJsonServers(project)).toHaveLength(1);
  });

  it("restores earlier layers when a later file write fails", () => {
    const userFile = path.join(process.env.TNT_GLOBAL_DIR!, "mcp.json");
    const projectFile = path.join(project, ".tnt", "mcp.json");
    write(userFile, { shared: { command: "user" } });
    write(projectFile, { shared: { command: "project" } });
    trustProject(project);
    const userBefore = fs.readFileSync(userFile, "utf-8");

    writeControl.failFor = projectFile;
    expect(() => removeMcpServer("shared", project)).toThrow(
      /injected write failure/,
    );
    writeControl.failFor = null;

    // The user layer was written first, then restored: no half-edit.
    expect(fs.readFileSync(userFile, "utf-8")).toBe(userBefore);
    expect(loadMcpJsonServers(project).map((server) => server.name)).toEqual([
      "shared",
    ]);
  });
});
