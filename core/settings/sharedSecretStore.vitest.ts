import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { createSharedSecretStore, sharedSecretsDir } from "./sharedSecretStore";

const SECRET = "sk-test-do-not-leak-1234567890";

describe("shared secret store", () => {
  let globalDir: string;

  beforeEach(() => {
    globalDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-secrets-"));
  });

  afterEach(() => {
    fs.rmSync(globalDir, { recursive: true, force: true });
  });

  it("round-trips across independent instances (cross-process shape)", () => {
    const writer = createSharedSecretStore(globalDir);
    writer.store("model:deepseek-flash", SECRET);
    // A second instance shares nothing in memory with the first, exactly
    // like the CLI process reading what the editor process wrote.
    const reader = createSharedSecretStore(globalDir);
    expect(reader.get("model:deepseek-flash")).toBe(SECRET);
    expect(reader.get("model:missing")).toBeUndefined();
  });

  it("never stores the plaintext or the secret name on disk", () => {
    createSharedSecretStore(globalDir).store("model:deepseek-flash", SECRET);
    const dir = sharedSecretsDir(globalDir);
    for (const entry of fs.readdirSync(dir)) {
      expect(entry).not.toContain("deepseek");
      const contents = fs.readFileSync(path.join(dir, entry), "utf8");
      expect(contents).not.toContain(SECRET);
    }
  });

  it("tightens directory and file permissions", () => {
    if (process.platform === "win32") return;
    const dir = sharedSecretsDir(globalDir);
    fs.mkdirSync(dir, { recursive: true });
    fs.chmodSync(dir, 0o755);
    createSharedSecretStore(globalDir).store("model:a", SECRET);
    expect(fs.statSync(dir).mode & 0o777).toBe(0o700);
    for (const entry of fs.readdirSync(dir)) {
      expect(fs.statSync(path.join(dir, entry)).mode & 0o777).toBe(0o600);
    }
    // A later read re-tightens a file someone loosened.
    const file = fs
      .readdirSync(dir)
      .map((entry) => path.join(dir, entry))
      .find((entry) => entry.endsWith(".bin"))!;
    fs.chmodSync(file, 0o644);
    expect(createSharedSecretStore(globalDir).get("model:a")).toBe(SECRET);
    expect(fs.statSync(file).mode & 0o777).toBe(0o600);
  });

  it("a traversal-shaped name cannot escape the secrets directory", () => {
    const store = createSharedSecretStore(globalDir);
    store.store("../../etc/passwd", SECRET);
    expect(store.get("../../etc/passwd")).toBe(SECRET);
    expect(fs.existsSync(path.join(globalDir, "etc"))).toBe(false);
    expect(fs.readdirSync(sharedSecretsDir(globalDir))).toHaveLength(2);
  });

  it("overwrites and deletes", () => {
    const store = createSharedSecretStore(globalDir);
    store.store("model:a", SECRET);
    store.store("model:a", "sk-rotated");
    expect(store.get("model:a")).toBe("sk-rotated");
    store.delete("model:a");
    expect(store.get("model:a")).toBeUndefined();
    store.delete("model:a"); // rollback-safe no-op
  });

  it("corrupt or tampered ciphertext reads as missing, never partial", () => {
    const store = createSharedSecretStore(globalDir);
    store.store("model:a", SECRET);
    const dir = sharedSecretsDir(globalDir);
    const file = fs
      .readdirSync(dir)
      .map((entry) => path.join(dir, entry))
      .find((entry) => entry.endsWith(".bin"))!;
    const envelope = JSON.parse(fs.readFileSync(file, "utf8"));
    envelope.data = Buffer.from("tampered").toString("base64");
    fs.writeFileSync(file, JSON.stringify(envelope));
    expect(store.get("model:a")).toBeUndefined();
    fs.writeFileSync(file, "not json at all");
    expect(store.get("model:a")).toBeUndefined();
  });

  it("refuses a symlinked secrets directory instead of writing through it", () => {
    if (process.platform === "win32") return;
    const elsewhere = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-else-"));
    try {
      fs.symlinkSync(elsewhere, sharedSecretsDir(globalDir));
      const store = createSharedSecretStore(globalDir);
      expect(() => store.store("model:a", SECRET)).toThrow(/symbolic link/);
      expect(store.get("model:a")).toBeUndefined();
      expect(fs.readdirSync(elsewhere)).toHaveLength(0);
    } finally {
      fs.rmSync(elsewhere, { recursive: true, force: true });
    }
  });

  it("rejects empty names and values without echoing them", () => {
    const store = createSharedSecretStore(globalDir);
    expect(() => store.store("", SECRET)).toThrow("Invalid secret name.");
    expect(() => store.store("model:a", "")).toThrow("Invalid secret value.");
  });

  it("publishes the master key whole without leaving staging files", () => {
    const store = createSharedSecretStore(globalDir);
    store.store("model:a", SECRET);
    const dir = sharedSecretsDir(globalDir);
    expect(
      fs.readdirSync(dir).filter((entry) => entry.includes(".tmp-")),
    ).toEqual([]);
    const key = fs.readFileSync(path.join(dir, ".master-key"), "utf-8");
    expect(key).toMatch(/^[0-9a-f]{64}$/);
  });
});
