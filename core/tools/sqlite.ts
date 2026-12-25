import * as fs from "node:fs";
import { createRequire } from "node:module";

import { throwIfFileIsSecurityConcern } from "../indexing/ignore.js";

import { throwIfAborted } from "./abort.js";
import { formatToolArgument } from "./formatters.js";
import { formatToolError, inlineToolResultMaxChars } from "./toolOutput.js";
import { Tool, ToolRunContext } from "./types.js";

const MAX_ROWS = 200;
const MAX_TABLES = 100;

interface SqliteStatement {
  setReadBigInts(enabled: boolean): void;
  all(...params: unknown[]): unknown[];
  get(...params: unknown[]): unknown;
  iterate(...params: unknown[]): IterableIterator<unknown>;
}

interface SqliteDatabase {
  prepare(sql: string): SqliteStatement;
  close(): void;
}

type SqliteDatabaseConstructor = new (
  path: string,
  options?: { readOnly?: boolean },
) => SqliteDatabase;

/**
 * Loaded through createRequire so a host whose bundled Node type definitions
 * predate `node:sqlite` still typechecks the shared tool module.
 */
function openDatabase(filepath: string): SqliteDatabase {
  const require = createRequire(import.meta.url);
  const { DatabaseSync } = require("node:sqlite") as {
    DatabaseSync: SqliteDatabaseConstructor;
  };
  return new DatabaseSync(filepath, { readOnly: true });
}

function stripLeadingComments(sql: string): string {
  let text = sql.trimStart();
  for (;;) {
    if (text.startsWith("--")) {
      const newline = text.indexOf("\n");
      text = newline === -1 ? "" : text.slice(newline + 1).trimStart();
      continue;
    }
    if (text.startsWith("/*")) {
      const end = text.indexOf("*/");
      text = end === -1 ? "" : text.slice(end + 2).trimStart();
      continue;
    }
    return text;
  }
}

const READ_ONLY_PRAGMAS = new Set([
  "application_id",
  "collation_list",
  "compile_options",
  "data_version",
  "database_list",
  "encoding",
  "foreign_key_check",
  "foreign_key_list",
  "freelist_count",
  "function_list",
  "index_info",
  "index_list",
  "index_xinfo",
  "integrity_check",
  "journal_mode",
  "module_list",
  "page_count",
  "page_size",
  "pragma_list",
  "quick_check",
  "schema_version",
  "table_info",
  "table_list",
  "table_xinfo",
  "user_version",
]);

const ARGUMENT_PRAGMAS = new Set([
  "foreign_key_check",
  "foreign_key_list",
  "index_info",
  "index_list",
  "index_xinfo",
  "integrity_check",
  "quick_check",
  "table_info",
  "table_list",
  "table_xinfo",
]);

function isReadOnlyPragma(statement: string): boolean {
  const match =
    /^pragma\s+(?:[A-Za-z_][A-Za-z0-9_]*\s*\.\s*)?([A-Za-z_][A-Za-z0-9_]*)\s*(?:\(([^)]*)\))?$/i.exec(
      statement,
    );
  if (!match) return false;
  const name = match[1].toLowerCase();
  if (!READ_ONLY_PRAGMAS.has(name)) return false;
  if (match[2] !== undefined && !ARGUMENT_PRAGMAS.has(name)) return false;
  return true;
}

export function isReadOnlyQuery(query: string): boolean {
  const text = stripLeadingComments(query).replace(/;\s*$/, "").trim();
  if (!/^(select|with|explain|pragma)\b/i.test(text)) return false;
  // A single statement only: a semicolon outside a quoted literal means an
  // earlier statement would run (or be ignored) silently.
  let quote: string | undefined;
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (quote) {
      if (ch === quote) {
        if (text[i + 1] === quote) i++;
        else quote = undefined;
      }
      continue;
    }
    if (ch === "'" || ch === '"' || ch === "`") quote = ch;
    else if (ch === ";") return false;
  }
  if (quote) return false;
  if (/^pragma\b/i.test(text)) return isReadOnlyPragma(text);
  return true;
}

function normalizeValue(value: unknown): unknown {
  if (typeof value === "bigint") {
    return value >= BigInt(Number.MIN_SAFE_INTEGER) &&
      value <= BigInt(Number.MAX_SAFE_INTEGER)
      ? Number(value)
      : value.toString();
  }
  if (value instanceof Uint8Array) {
    return `<blob ${value.length} bytes>`;
  }
  return value;
}

function normalizeRow(row: Record<string, unknown>): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(row)) {
    out[key] = normalizeValue(value);
  }
  return out;
}

function quoteIdentifier(name: string): string {
  return `"${name.replace(/"/g, '""')}"`;
}

function describeSchema(db: SqliteDatabase): string {
  const tables = db
    .prepare(
      `SELECT type, name, sql FROM sqlite_master WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%' ORDER BY name`,
    )
    .all() as Array<{ type: string; name: string; sql: string | null }>;
  if (tables.length === 0) return "The database has no user tables or views.";
  const shown = tables.slice(0, MAX_TABLES);
  const lines = [`Tables and views (${tables.length}):`];
  for (const table of shown) {
    let rows = "";
    try {
      const count = db
        .prepare(`SELECT COUNT(*) AS count FROM ${quoteIdentifier(table.name)}`)
        .get() as { count: number | bigint };
      rows = ` — ${normalizeValue(count.count)} row(s)`;
    } catch {
      // A view over a missing table has no row count; leaving it out is safer
      // than reporting zero.
    }
    lines.push(`- ${table.name} (${table.type})${rows}`);
  }
  if (tables.length > shown.length) {
    lines.push(
      `[Truncated: ${tables.length - shown.length} more table(s)/view(s) omitted.]`,
    );
  }
  lines.push("", "Schema:");
  for (const table of shown) {
    if (table.sql) lines.push(`${table.sql};`);
  }
  return lines.join("\n");
}

export const sqliteTool: Tool = {
  name: "Sqlite",
  displayName: "Sqlite",
  description: `Query a SQLite database read-only, without the sqlite3 CLI.
With no query it returns the tables, views and their CREATE statements. With query it runs one read-only statement (SELECT, WITH, EXPLAIN or PRAGMA) and returns up to ${MAX_ROWS} rows as JSON lines. The file is opened read-only, so writes fail instead of modifying the database.`,
  parameters: {
    type: "object",
    required: ["filepath"],
    properties: {
      filepath: {
        type: "string",
        description: "Path to a .sqlite / .sqlite3 / .db database file",
      },
      query: {
        type: "string",
        description:
          "One read-only SQL statement (SELECT, WITH, EXPLAIN or PRAGMA). Omit to list tables and schema",
      },
    },
  },
  readonly: true,
  isBuiltIn: true,
  interruptible: "signal",
  preprocess: async (args) => {
    const filepath =
      typeof args?.filepath === "string"
        ? args.filepath
        : String(args?.filepath ?? "");
    throwIfFileIsSecurityConcern(filepath);
    const query = typeof args?.query === "string" ? args.query.trim() : "";
    return {
      args: { ...args, filepath, query },
      preview: [
        {
          type: "text",
          content: query
            ? `Will query ${formatToolArgument(filepath)}: ${formatToolArgument(query)}`
            : `Will inspect the schema of ${formatToolArgument(filepath)}`,
        },
      ],
    };
  },
  run: async (
    args: { filepath: string; query?: string },
    context?: ToolRunContext,
  ): Promise<string> => {
    throwIfAborted(context?.signal);
    const filepath = args.filepath;
    let stat: fs.Stats;
    try {
      stat = fs.statSync(filepath);
    } catch {
      return formatToolError({
        what: `database does not exist: ${filepath}`,
        why: "there is nothing at that path to open",
        nextStep: "check the path, or find the database with Glob",
      });
    }
    if (!stat.isFile()) {
      return formatToolError({
        what: `${filepath} is not a file`,
        why: "Sqlite opens one database file",
        nextStep: "pass the path of the .sqlite or .db file",
      });
    }
    const query = typeof args.query === "string" ? args.query.trim() : "";
    if (query && !isReadOnlyQuery(query)) {
      return formatToolError({
        what: "only one read-only statement is allowed",
        why: "Sqlite opens the database read-only and refuses writes, state-changing PRAGMAs or multi-statement scripts",
        nextStep:
          "send a single read-only SELECT, WITH, EXPLAIN or introspection PRAGMA query",
      });
    }
    let db: SqliteDatabase | undefined;
    try {
      db = openDatabase(filepath);
      if (!query) return describeSchema(db);
      const trimmed = query.replace(/;\s*$/, "");
      const prepared = db.prepare(trimmed);
      prepared.setReadBigInts(true);
      const rows: Array<Record<string, unknown>> = [];
      for (const row of prepared.iterate()) {
        throwIfAborted(context?.signal);
        rows.push(row as Record<string, unknown>);
        if (rows.length > MAX_ROWS) break;
      }
      const omitted = rows.length > MAX_ROWS;
      const shown = rows.slice(0, MAX_ROWS).map(normalizeRow);
      const lines = shown.map((row) => JSON.stringify(row));
      const rowNote = omitted
        ? `\n\n[Truncated: showing the first ${MAX_ROWS} rows. Add a WHERE clause or LIMIT/OFFSET to reach the rest.]`
        : "";
      const body = `Query on ${filepath} (${omitted ? `${MAX_ROWS}+` : rows.length} row(s)):\n${lines.join("\n")}${rowNote}`;
      const maxChars = inlineToolResultMaxChars();
      if (body.length > maxChars) {
        return `${body.slice(0, maxChars)}\n\n[Truncated: ${body.length - maxChars} character(s) omitted to stay within the ${maxChars.toLocaleString()}-character limit. Select fewer columns or add LIMIT.]`;
      }
      return body;
    } catch (error) {
      return formatToolError({
        what: `query on ${filepath} failed`,
        why: error instanceof Error ? error.message : String(error),
        nextStep:
          "verify the file is a SQLite database and the SQL names real tables and columns (omit query to list the schema)",
      });
    } finally {
      try {
        db?.close();
      } catch {
        // closing a handle that already failed must not mask the real error.
      }
    }
  },
};
