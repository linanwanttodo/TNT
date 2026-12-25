import { describe, expect, it } from "vitest";

import { isReadOnlyQuery } from "./sqlite.js";

describe("Sqlite read-only query guard", () => {
  it("allows plain SELECT, WITH and EXPLAIN", () => {
    expect(isReadOnlyQuery("SELECT * FROM users")).toBe(true);
    expect(isReadOnlyQuery("WITH x AS (SELECT 1) SELECT * FROM x")).toBe(true);
    expect(isReadOnlyQuery("EXPLAIN QUERY PLAN SELECT * FROM users")).toBe(
      true,
    );
  });

  it("allows introspection PRAGMAs", () => {
    expect(isReadOnlyQuery("PRAGMA table_info(users)")).toBe(true);
    expect(isReadOnlyQuery("PRAGMA table_list")).toBe(true);
    expect(isReadOnlyQuery("PRAGMA index_list('users')")).toBe(true);
    expect(isReadOnlyQuery("PRAGMA journal_mode")).toBe(true);
  });

  it("refuses state-changing PRAGMAs", () => {
    expect(isReadOnlyQuery("PRAGMA writable_schema=ON")).toBe(false);
    expect(isReadOnlyQuery("PRAGMA journal_mode=WAL")).toBe(false);
    expect(isReadOnlyQuery("PRAGMA journal_mode(WAL)")).toBe(false);
    expect(isReadOnlyQuery("PRAGMA foreign_keys = OFF")).toBe(false);
    expect(isReadOnlyQuery("PRAGMA defer_foreign_keys(1)")).toBe(false);
  });

  it("refuses multiple statements and writes", () => {
    expect(isReadOnlyQuery("SELECT 1; DELETE FROM users")).toBe(false);
    expect(isReadOnlyQuery("DELETE FROM users")).toBe(false);
    expect(isReadOnlyQuery("SELECT 'unterminated")).toBe(false);
  });
});
