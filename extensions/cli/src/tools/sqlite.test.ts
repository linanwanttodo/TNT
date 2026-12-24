import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { DatabaseSync } from "node:sqlite";

import { sqliteTool } from "core/tools/sqlite.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

let dir: string;
let dbPath: string;

beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-sqlite-"));
  dbPath = path.join(dir, "app.db");
  const db = new DatabaseSync(dbPath);
  db.exec(
    "CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT, active INTEGER);" +
      "INSERT INTO users (name, active) VALUES ('Ada', 1), ('Lin', 0);" +
      "CREATE VIEW active_users AS SELECT name FROM users WHERE active = 1;",
  );
  db.close();
});

afterEach(() => {
  fs.rmSync(dir, { recursive: true, force: true });
});

const run = async (args: any) => {
  const result = await sqliteTool.run!(args);
  return typeof result === "string" ? result : result.content;
};

describe("Sqlite", () => {
  it("lists tables, views, row counts and schema when no query is given", async () => {
    const output = await run({ filepath: dbPath });

    expect(output).toContain("Tables and views (2)");
    expect(output).toContain("users (table) — 2 row(s)");
    expect(output).toContain("active_users (view)");
    expect(output).toContain("CREATE TABLE users");
  });

  it("runs a read-only SELECT and returns rows", async () => {
    const output = await run({
      filepath: dbPath,
      query: "SELECT id, name FROM users ORDER BY id",
    });

    expect(output).toContain("2 row(s)");
    expect(output).toContain('{"id":1,"name":"Ada"}');
    expect(output).toContain('{"id":2,"name":"Lin"}');
  });

  it("caps rows and says how to reach the rest", async () => {
    const db = new DatabaseSync(dbPath);
    for (let i = 0; i < 250; i++) {
      db.exec(`INSERT INTO users (name, active) VALUES ('u${i}', 1)`);
    }
    db.close();

    const output = await run({
      filepath: dbPath,
      query: "SELECT id FROM users",
    });

    expect(output).toContain("200+ row(s)");
    expect(output).toContain("showing the first 200 rows");
  });

  it("refuses writes and multi-statement scripts", async () => {
    const write = await run({
      filepath: dbPath,
      query: "DELETE FROM users",
    });
    expect(write).toContain("read-only statement is allowed");

    const multi = await run({
      filepath: dbPath,
      query: "SELECT 1; DELETE FROM users",
    });
    expect(multi).toContain("read-only statement is allowed");
  });

  it("reports a missing file and an invalid database clearly", async () => {
    const missing = await run({ filepath: path.join(dir, "nope.db") });
    expect(missing).toContain("does not exist");

    const bad = path.join(dir, "not.db");
    fs.writeFileSync(bad, "not a database");
    const invalid = await run({ filepath: bad, query: "SELECT 1" });
    expect(invalid).toContain("query on");
    expect(invalid).toContain("Next step:");
  });

  it("turns big integers and blobs into readable values", async () => {
    const output = await run({
      filepath: dbPath,
      query: "SELECT 9007199254740993 AS big, x'0102' AS blob",
    });

    expect(output).toContain('"big":"9007199254740993"');
    expect(output).toContain("<blob 2 bytes>");
  });
});
