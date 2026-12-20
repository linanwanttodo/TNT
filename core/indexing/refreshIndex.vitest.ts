import { open } from "sqlite";
import sqlite3 from "sqlite3";
import { describe, expect, it } from "vitest";

import {
  DatabaseConnection,
  runInTransaction,
  truncateToLastNBytes,
} from "./refreshIndex";

describe("truncateToLastNBytes", () => {
  it("should return full string if maxBytes greater than string byte length", () => {
    const input = "Hello World";
    const result = truncateToLastNBytes(input, 100);
    expect(result).toBe("Hello World");
  });

  it("should truncate ASCII string correctly", () => {
    const input = "Hello World";
    const result = truncateToLastNBytes(input, 5);
    expect(result).toBe("World");
  });

  it("should handle empty string", () => {
    const input = "";
    const result = truncateToLastNBytes(input, 5);
    expect(result).toBe("");
  });

  it("should handle UTF-8 characters correctly", () => {
    const input = "👋 Hello";
    // 👋 is 4 bytes, space is 1 byte
    const result = truncateToLastNBytes(input, 5);
    expect(result).toBe("Hello");
  });

  it("should handle maxBytes of 0", () => {
    const input = "Hello World";
    const result = truncateToLastNBytes(input, 0);
    expect(result).toBe("");
  });
});

describe("runInTransaction", () => {
  async function freshDb(): Promise<DatabaseConnection> {
    const db: DatabaseConnection = await open({
      filename: ":memory:",
      driver: sqlite3.Database,
    });
    await db.exec("CREATE TABLE t (v TEXT)");
    return db;
  }

  it("commits the batch and joins nested calls", async () => {
    const db = await freshDb();
    await runInTransaction(db, async () => {
      await db.run("INSERT INTO t VALUES ('a')");
      await runInTransaction(db, async () => {
        await db.run("INSERT INTO t VALUES ('b')");
      });
    });
    const rows = await db.all("SELECT v FROM t ORDER BY v");
    expect(rows.map((r) => r.v)).toEqual(["a", "b"]);
    await db.close();
  });

  it("rolls back the whole batch on error", async () => {
    const db = await freshDb();
    await expect(
      runInTransaction(db, async () => {
        await db.run("INSERT INTO t VALUES ('a')");
        throw new Error("boom");
      }),
    ).rejects.toThrow("boom");
    expect(await db.all("SELECT v FROM t")).toEqual([]);
    await db.close();
  });

  it("queues independent top-level transactions instead of colliding", async () => {
    const db = await freshDb();
    await Promise.all([
      runInTransaction(db, async () => {
        await db.run("INSERT INTO t VALUES ('a')");
      }),
      runInTransaction(db, async () => {
        await db.run("INSERT INTO t VALUES ('b')");
      }),
    ]);
    const rows = await db.all("SELECT v FROM t ORDER BY v");
    expect(rows.map((r) => r.v)).toEqual(["a", "b"]);
    await db.close();
  });
});
