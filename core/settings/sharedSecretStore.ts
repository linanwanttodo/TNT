import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";

import type { SecretStorePort } from "./secrets";

/**
 * Shared secret store: the one `$secret` backend every surface reads and
 * writes, so a key saved from the settings page resolves in the editor,
 * the CLI, and any other process that opens the same global directory.
 *
 * Layout under `<globalDir>/secrets/` (mode 0700):
 * - `.master-key` (0600): 32 random bytes, hex. Created with O_EXCL so two
 *   processes racing the first write converge on one key.
 * - `<sha256(name)>.bin` (0600): JSON envelope {v, iv, tag, data} holding
 *   the value encrypted with AES-256-GCM. The file name is a hash, so a
 *   secret name can neither escape the directory nor leak through a
 *   directory listing.
 *
 * Honest scope: the master key sits next to the ciphertext, so encryption
 * protects against a stray copy of one secret file (a backup, a sync, a
 * pasted listing), not against another process running as the same user.
 * The load-bearing protection is the file permissions, which are tightened
 * on every access. Values are never logged and never appear in errors.
 */

const DIR_MODE = 0o700;
const FILE_MODE = 0o600;
const MASTER_KEY_FILE = ".master-key";
const MAX_NAME_LENGTH = 512;
const MAX_VALUE_LENGTH = 64 * 1024;

export interface SharedSecretStore extends SecretStorePort {
  get(name: string): string | undefined;
  store(name: string, value: string): void;
  delete(name: string): void;
}

function isWindows(): boolean {
  return process.platform === "win32";
}

function tighten(target: string, mode: number): void {
  if (isWindows()) return;
  try {
    fs.chmodSync(target, mode);
  } catch {
    // A filesystem that cannot chmod (some network mounts) must not break
    // secret access; the mode passed at creation still applied where the
    // platform supports it.
  }
}

/** Refuse to follow a symlink where a secret file or directory belongs. */
function assertNotSymlink(target: string): void {
  let stat: fs.Stats;
  try {
    stat = fs.lstatSync(target);
  } catch {
    return; // Missing is fine; creation handles it.
  }
  if (stat.isSymbolicLink()) {
    throw new Error(
      "Refusing to use the shared secret store: a path inside it is a symbolic link.",
    );
  }
}

function validateName(name: string): void {
  if (
    typeof name !== "string" ||
    name.length === 0 ||
    name.length > MAX_NAME_LENGTH ||
    name.includes("\0")
  ) {
    throw new Error("Invalid secret name.");
  }
}

export function sharedSecretsDir(globalDir: string): string {
  return path.join(globalDir, "secrets");
}

export function createSharedSecretStore(globalDir: string): SharedSecretStore {
  const dir = sharedSecretsDir(globalDir);

  const ensureDir = (): void => {
    assertNotSymlink(dir);
    fs.mkdirSync(dir, { recursive: true, mode: DIR_MODE });
    assertNotSymlink(dir);
    tighten(dir, DIR_MODE);
  };

  const fileFor = (name: string): string => {
    validateName(name);
    const digest = crypto.createHash("sha256").update(name).digest("hex");
    return path.join(dir, `${digest}.bin`);
  };

  const masterKey = (create: boolean): Buffer | undefined => {
    const keyPath = path.join(dir, MASTER_KEY_FILE);
    assertNotSymlink(keyPath);
    const readKey = (): Buffer | undefined => {
      try {
        const raw = fs.readFileSync(keyPath, "utf8").trim();
        tighten(keyPath, FILE_MODE);
        const key = Buffer.from(raw, "hex");
        return key.length === 32 ? key : undefined;
      } catch {
        return undefined;
      }
    };
    const existing = readKey();
    if (existing) return existing;
    if (!create) return undefined;
    ensureDir();
    const key = crypto.randomBytes(32);
    const tmp = `${keyPath}.tmp-${process.pid}-${crypto
      .randomBytes(6)
      .toString("hex")}`;
    try {
      const fd = fs.openSync(tmp, "wx", FILE_MODE);
      try {
        fs.writeFileSync(fd, key.toString("hex"));
        fs.fsyncSync(fd);
      } finally {
        fs.closeSync(fd);
      }
      // Link the fully written key into place: the loser of a first-write
      // race sees the winner's complete key instead of a 0-byte file
      // created before its bytes were written.
      try {
        fs.linkSync(tmp, keyPath);
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code !== "EEXIST") throw error;
      }
      tighten(keyPath, FILE_MODE);
    } catch {
      throw new Error("Could not create the shared secret store key.");
    } finally {
      try {
        fs.rmSync(tmp, { force: true });
      } catch {
        // Already gone.
      }
    }
    // Read back whichever key won the create; retry briefly in case an
    // older writer is still filling a file it created first.
    for (let attempt = 0; attempt < 20; attempt++) {
      const resolved = readKey();
      if (resolved) return resolved;
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 5);
    }
    return undefined;
  };

  const writeAtomically = (target: string, contents: string): void => {
    assertNotSymlink(target);
    const tmp = `${target}.tmp-${process.pid}-${crypto
      .randomBytes(6)
      .toString("hex")}`;
    try {
      const fd = fs.openSync(tmp, "wx", FILE_MODE);
      try {
        fs.writeFileSync(fd, contents);
        fs.fsyncSync(fd);
      } finally {
        fs.closeSync(fd);
      }
      fs.renameSync(tmp, target);
      tighten(target, FILE_MODE);
    } catch (error) {
      try {
        fs.unlinkSync(tmp);
      } catch {
        // Already gone.
      }
      throw error;
    }
  };

  return {
    get(name: string): string | undefined {
      const target = fileFor(name);
      try {
        assertNotSymlink(dir);
        assertNotSymlink(target);
        if (!fs.existsSync(target)) return undefined;
        tighten(dir, DIR_MODE);
        tighten(target, FILE_MODE);
        const key = masterKey(false);
        if (!key) return undefined;
        const envelope = JSON.parse(fs.readFileSync(target, "utf8")) as {
          v?: unknown;
          iv?: unknown;
          tag?: unknown;
          data?: unknown;
        };
        if (
          envelope.v !== 1 ||
          typeof envelope.iv !== "string" ||
          typeof envelope.tag !== "string" ||
          typeof envelope.data !== "string"
        ) {
          return undefined;
        }
        const decipher = crypto.createDecipheriv(
          "aes-256-gcm",
          key,
          Buffer.from(envelope.iv, "base64"),
        );
        decipher.setAuthTag(Buffer.from(envelope.tag, "base64"));
        const plain = Buffer.concat([
          decipher.update(Buffer.from(envelope.data, "base64")),
          decipher.final(),
        ]);
        return plain.toString("utf8") || undefined;
      } catch {
        // Missing, corrupt, or tampered: the caller sees "no key", never a
        // partial value and never an error carrying secret material.
        return undefined;
      }
    },

    store(name: string, value: string): void {
      const target = fileFor(name);
      if (!value || value.length > MAX_VALUE_LENGTH) {
        throw new Error("Invalid secret value.");
      }
      ensureDir();
      const key = masterKey(true);
      if (!key) {
        throw new Error("Could not open the shared secret store.");
      }
      const iv = crypto.randomBytes(12);
      const cipher = crypto.createCipheriv("aes-256-gcm", key, iv);
      const data = Buffer.concat([
        cipher.update(value, "utf8"),
        cipher.final(),
      ]);
      writeAtomically(
        target,
        JSON.stringify({
          v: 1,
          iv: iv.toString("base64"),
          tag: cipher.getAuthTag().toString("base64"),
          data: data.toString("base64"),
        }),
      );
    },

    delete(name: string): void {
      const target = fileFor(name);
      try {
        assertNotSymlink(target);
        fs.unlinkSync(target);
      } catch {
        // Deleting a missing secret is a no-op (rollback paths rely on it).
      }
    },
  };
}
