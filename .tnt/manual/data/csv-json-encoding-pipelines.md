---
title: "CSV, JSON, and encoding pipelines"
domain: data
tags: [csv, json, jsonl, jq, encoding, utf8, utf8mb4, iconv, bom, mojibake, python, sqlite, copy, load-data, jsonb]
symptoms:
  - "CSV import fails with Incorrect string value or invalid byte sequence for encoding UTF8"
  - "Excel opens a UTF-8 CSV with garbled characters (mojibake)"
  - "The first CSV column name is wrong or missing because of a BOM"
  - "Quoted commas, doubled quotes, or embedded newlines break CSV parsing"
  - "jq: parse error: Invalid numeric literal / Invalid string"
  - "Large integer IDs lose precision after JSON parsing"
  - "COPY or LOAD DATA rejects rows or turns empty values into NULL unexpectedly"
  - "Chinese text shows as ???, Ã¤Â¸Â­, or ÖÐÎÄ"
  - "file -bi reports iso-8859-1 for a GBK file"
risk: medium
---

# CSV, JSON, and encoding pipelines

## When to use

Use this page when importing or exporting CSV, TSV, JSON, or JSONL between files, scripts, and databases (PostgreSQL `COPY`, MySQL `LOAD DATA`, SQLite), or when text looks garbled, a BOM breaks the first column, JSON fails to parse, quoted CSV fields shift columns, or large IDs lose precision. It covers detection and conversion with `iconv`, `file`, `jq`, Python's `csv`/`json`, SQLite as a workbench, and database load options. Database connection charset settings are covered in [Database connections: auth, TLS, and charset errors](./connection-auth-tls-charset.md).

## 30-second triage

1. Inspect the bytes before trusting any parser or tool:
   ```bash
   file -bi data.csv
   head -c 16 data.csv | od -An -tx1
   ```
   `ef bb bf` at the start is a UTF-8 BOM; `ff fe` is UTF-16 LE; `fe ff` is UTF-16 BE. `0d 0a` line endings mean CRLF. `file -bi` is only a guess: in local tests it reported `iso-8859-1` for a GBK-encoded Chinese file, so confirm with step 2.
2. Validate the encoding strictly:
   ```bash
   iconv -f UTF-8 -t UTF-8 data.csv > /dev/null && echo "valid UTF-8"
   ```
   On failure `iconv` prints `iconv: illegal input sequence at position N` and exits 1; inspect the bytes around `N` (`dd if=data.csv bs=1 skip=N count=32 2>/dev/null | od -An -tx1`). If the file is GBK/GB18030, test `iconv -f GB18030 -t UTF-8 data.csv > /dev/null && echo "valid GB18030"`.
3. Validate structure before loading: for JSON/JSONL run `jq -e . data.json >/dev/null` (exit 0 valid, exit 5 invalid); for CSV count fields per row with Python's `csv` module (not `awk -F,`). Then follow Investigation A (encoding), B (CSV), C (JSON), or D (database load).

## Stop the bleeding

- Never rewrite the only copy in place. `iconv ... > same-file` truncates the input before reading it, and `sed -i` on production data removes the evidence. Write to a new file, validate it, then replace atomically: `iconv -f GB18030 -t UTF-8 raw.csv > clean.csv && iconv -f UTF-8 -t UTF-8 clean.csv >/dev/null && mv clean.csv raw.csv`.
- If a bad import is still running, cancel it (`pg_cancel_backend(pid)` on PostgreSQL, `KILL QUERY id` on MySQL) and check how many rows were committed. Delete the imported rows by batch marker or restore from backup; do not import on top of bad data.
- Load into a staging table first, validate, and merge into the target inside one transaction. **DANGER:** `LOAD DATA ... REPLACE` overwrites conflicting rows (and fires delete/insert triggers and FK cascades); `INSERT ... ON CONFLICT`/`ON DUPLICATE KEY UPDATE` on a production table without a backup can overwrite good rows with malformed data.
- If mojibake is already stored in the database, stop writes, take a backup, and test any reverse transformation on a copy inside a transaction. Some corruption is irreversible (characters replaced by `?` or `U+FFFD` cannot be recovered); in that case re-import from the original source or restore from backup instead of guessing. **DANGER:** a blind `UPDATE` with `convert_from(convert_to(...))` can fail or double-corrupt the column.

## Root cause and investigation

#### A. Encoding, BOM, and mojibake

- Know the usual suspects: UTF-8 (standard for pipelines; optional BOM `EF BB BF`), UTF-16 with BOM (common from Excel "Unicode Text" and PowerShell), GBK/GB18030 (Chinese Windows/Excel CSV), Latin-1/Windows-1252 (legacy Western exports). Databases: PostgreSQL databases have a fixed server encoding (usually UTF8) and a per-session `client_encoding`; MySQL uses `utf8mb4` for full UTF-8 (4-byte, emoji) while the legacy alias `utf8` means `utf8mb3` (3-byte).
- Strict detection in Python gives the exact position and byte:
  ```python
  raw = open("data.csv", "rb").read()
  try:
      text = raw.decode("utf-8")
      print("valid UTF-8, bytes:", len(raw))
  except UnicodeDecodeError as e:
      print(f"invalid UTF-8 at byte {e.start}: {e.reason}")
  ```
  A typical error is `'utf-8' codec can't decode byte 0xd6 in position 0: invalid continuation byte` — `0xd6` is a common lead byte in GBK text.
- Convert to UTF-8 with `iconv`:
  ```bash
  iconv -f GB18030 -t UTF-8 raw.csv > clean.csv
  iconv -f UTF-16 -t UTF-8 raw.csv > clean.csv
  iconv -f UTF-8 -t UTF-8 clean.csv > /dev/null && echo "valid UTF-8"
  ```
  `iconv -f UTF-16` honors the BOM and drops it; forcing `-f UTF-16LE` on a file with a BOM leaves a U+FEFF character at the start. `iconv -c` silently drops invalid bytes — avoid it for data you care about; fix or reject bad rows instead.
- Strip a UTF-8 BOM (the most common cause of a broken first column name, such as `\ufeffid`):
  ```bash
  # GNU sed: remove the BOM only at the start of line 1
  sed '1s/^\xEF\xBB\xBF//' raw.csv > clean.csv
  # Portable alternative when the BOM is present: skip the first 3 bytes
  tail -c +4 raw.csv > clean.csv
  ```
  In Python, `open(path, encoding="utf-8-sig", newline="")` reads files with or without a BOM and strips it. Strip the BOM before `COPY` or `LOAD DATA`; do not assume the database loader ignores it.
- Line endings: `sed 's/\r$//' raw.csv > clean.csv` removes CR from CRLF line endings. For CSV with embedded newlines inside quoted fields, a line-based strip also touches those embedded CRs; use a CSV-aware parser (Python `csv` with `newline=""`) or configure the loader for `\r\n` (MySQL `LINES TERMINATED BY '\r\n'`). Keep LF for database imports unless the loader is told otherwise.
- Excel behavior: Chinese-locale Excel often writes GBK CSV; Excel's "CSV UTF-8" writes UTF-8 with BOM and CRLF; Excel expects BOM + CRLF to open a UTF-8 CSV correctly on Windows. Normalize to UTF-8 without BOM and LF for databases, and export BOM + CRLF (or `.xlsx`) only for Excel consumers.
- Mojibake patterns:
  - `Ã¤Â¸Â­` style: UTF-8 bytes were decoded as Latin-1/Windows-1252 and re-encoded as UTF-8 (double encoding). Sometimes reversible on a sample: `"Ã¤Â¸Â­".encode("latin-1").decode("utf-8")`.
  - `ÖÐÎÄ` style: GBK bytes were decoded as Latin-1. Recoverable only if the original GBK bytes are still recoverable: `"ÖÐÎÄ".encode("latin-1").decode("gb18030")`.
  - `???` or `\uFFFD` (replacement character): characters were already lost when converted; no code can restore them. Re-import from source or restore from backup.
  - Test any candidate transformation on a copy first. For PostgreSQL, a reversible double-encoding repair looks like `convert_from(convert_to(col, 'LATIN1'), 'UTF8')`; it throws an error if any character cannot be represented in LATIN1, so run it in a `SELECT` preview before any `UPDATE`, inside a transaction, after a backup.
- Database-side encoding hints: PostgreSQL `COPY ... WITH (FORMAT csv, ENCODING 'GB18030')` converts from the file encoding to the server encoding; MySQL `LOAD DATA ... CHARACTER SET utf8mb4` tells the server how to interpret the file. If the table or connection is `utf8mb3`, emoji fail with `Incorrect string value` — see the connection page.

#### B. CSV structure and parsing

- RFC 4180 rules that break naive tools: fields containing the delimiter, a double quote, or a newline must be enclosed in double quotes; a literal quote inside a quoted field is doubled (`""`); the header row may be present or absent; line endings may be CRLF or LF. A file like `id,name\n1,"a,b"\n2,"line1\nline2"\n` has two data rows, not three, and `awk -F,` / `cut -d,` / `wc -l` all give wrong answers.
- Inspect the first lines with invisible characters visible: `head -3 data.csv | sed -n l` shows `\r` as `\r`, tabs as `\t`, and line ends as `$`. Check the delimiter: European Excel exports often use `;`, and "CSV" from mainframe or BI tools may be tab-separated.
- Validate field counts and header names with Python before loading:
  ```python
  import csv, sys
  path = sys.argv[1]
  with open(path, newline="", encoding="utf-8-sig") as f:
      reader = csv.reader(f)
      header = next(reader)
      print("columns:", len(header), header)
      bad = 0
      for lineno, row in enumerate(reader, start=2):
          if len(row) != len(header):
              print(f"row {lineno}: expected {len(header)} fields, got {len(row)}")
              bad += 1
      print("bad rows:", bad)
  ```
  Very large fields raise `_csv.Error: field larger than field limit (131072)`; raise the limit with `csv.field_size_limit(10_000_000)` if you genuinely have multi-megabyte text fields.
- Value pitfalls:
  - **NULL versus empty string**: PostgreSQL CSV treats an unquoted empty field as `NULL` and a quoted empty field `""` as an empty string. `WITH (FORMAT csv, NULL '')` makes empty mean NULL; `FORCE_NULL (col)` converts quoted empty strings to NULL; `FORCE_NOT_NULL (col)` keeps empty strings as empty strings (PostgreSQL 17+ accepts `*`). MySQL `LOAD DATA` reads `\N` as NULL and an empty field as an empty string unless you map it, for example `SET col = NULLIF(@col, '')`.
  - **Numbers and dates**: decimal commas (`1,23`), thousands separators, `DD/MM/YYYY` versus `MM/DD/YYYY`, timestamps without timezone, leading zeros lost when Excel treats ZIP codes or phone numbers as numbers, scientific notation for long IDs. Read identifiers as text and validate types explicitly.
  - **Ragged rows and duplicate headers**: a missing trailing field shifts nothing in CSV (it is just short), an extra field aborts strict loaders; duplicate header names (`name,name`) break `DictReader` and column mapping. Fix headers explicitly.
  - **Excel formula injection**: when exporting user-controlled CSV that someone opens in Excel, fields beginning with `=`, `+`, `-`, `@`, tab, or CR can be evaluated as formulas. Prefix with a single quote or strip the leading character for spreadsheet-facing exports.
- SQLite as a local CSV/JSON workbench (verified with sqlite3 3.46):
  ```bash
  # Auto-create a table: the first row becomes column names
  sqlite3 :memory: ".mode csv" ".import --csv plain.csv t" "SELECT count(*) FROM t;"
  # Pre-create the table, then skip the header explicitly
  sqlite3 :memory: "CREATE TABLE t(id INTEGER, name TEXT);" \
    ".mode csv" ".import --csv --skip 1 plain.csv t" "SELECT * FROM t;"
  # Emit JSON
  sqlite3 -json :memory: "SELECT 1 AS id, '中文' AS name;"
  ```
  Pitfall confirmed in local tests: `.import --csv --skip 1` on a file whose table does not exist yet skips the header and then uses the **first data row** as column names, producing a table with columns like `"1"` and `"José"`. Either omit `--skip 1` when letting SQLite create the table, or pre-create the table and keep `--skip 1`. SQLite also treats imported columns as TEXT unless the table was pre-created with types.

#### C. JSON and JSONL

- Formats: JSON is one document (often an array of objects); JSONL/NDJSON is one JSON value per line, which streams, appends, and parallelizes well. Convert with jq:
  ```bash
  jq -c '.[]' users.json > users.jsonl      # array -> JSONL
  jq -s . users.jsonl > users.json          # JSONL -> array (loads everything in memory)
  ```
- Validation: `jq -e . data.json >/dev/null` exits 0 for valid JSON and 5 for invalid, printing `jq: parse error: Invalid numeric literal at line 1, column 5` or `Invalid string: control characters from U+0000 through U+001F must be escaped`. Python gives line and column: `python3 -m json.tool data.json >/dev/null` prints `json.decoder.JSONDecodeError: Expecting value: line 1 column 1 (char 0)`. Common causes: trailing commas, single quotes, unquoted keys, comments, raw newlines inside strings, and concatenated JSON objects without newlines.
- JSONL to CSV with correct quoting (tested):
  ```bash
  { echo '"id","name"'; jq -r '[.id, .name] | @csv' users.jsonl; } > users.csv
  jq -r '[.id, .name] | @tsv' users.jsonl > users.tsv
  ```
  `@csv` quotes strings containing commas or quotes and leaves numbers bare; `@tsv` escapes tabs, newlines, and backslashes. Missing fields become `null` in `@csv` output; use `// ""` to substitute an empty string.
- Numbers and precision: JSON numbers are IEEE-754 doubles in JavaScript and many tools. Integers above 2^53-1 (`9007199254740991`) lose precision after `JSON.parse` in JavaScript; jq 1.8 preserves big integer literals (locally verified: `{"id":9007199254740993}` round-trips unchanged), but not every parser does. PostgreSQL `jsonb` stores numbers as `numeric` (exact, though formatting like `1.0` is normalized); MySQL `JSON` stores integers up to 64-bit and falls back to double beyond that. Safest: serialize IDs as strings (`"id": "9007199254740993"`) and keep them as text until validated.
- Large files: use streaming (`jq -c`, `jq --stream`, Python line-by-line `for line in f: json.loads(line)`); avoid `jq -s`, `json.load(f)` on multi-GB files, and `pandas.read_csv` without `chunksize`/`dtype=str`. Raise recursion/size limits only after understanding the input.

#### D. Loading into databases

**PostgreSQL `COPY` / `psql \copy`:**

```sql
-- Server-side: file must be readable by the postgres OS user; needs pg_read_server_files or superuser
COPY users (id, email, created_at) FROM '/srv/import/users.csv'
WITH (FORMAT csv, HEADER true, ENCODING 'UTF8', NULL '');

-- Client-side: psql reads the file locally; needs INSERT on the table
\copy users (id, email, created_at) FROM 'users.csv' WITH (FORMAT csv, HEADER true)
```

- `\copy` is usually the safe default for developers and operators because it needs no server filesystem access or superuser role. Load into a staging table first (`CREATE TEMP TABLE stage (LIKE users INCLUDING DEFAULTS); \copy stage ...;`), validate counts and values, then `INSERT INTO users SELECT ... FROM stage ON CONFLICT DO NOTHING;` inside a transaction.
- Error handling: by default the first bad row aborts the whole `COPY`. PostgreSQL 17+ supports `ON_ERROR ignore` (skips rows that fail data-type conversion, emits a `NOTICE` with the skipped count; constraint violations still abort), and PostgreSQL 18+ adds `REJECT_LIMIT n` to cap how many bad rows are skipped (`WITH (FORMAT csv, HEADER true, ON_ERROR ignore, REJECT_LIMIT 100)`). Skipped rows are not quarantined automatically; re-run with a rejects table or pre-validate if you need the bad rows.
- Exporting: `\copy (SELECT id, email FROM users) TO 'users.csv' WITH (FORMAT csv, HEADER true)` writes on the client; `COPY (SELECT ...) TO STDOUT WITH (FORMAT csv, HEADER true)` streams to stdout. For JSON export, `SELECT row_to_json(t) FROM (SELECT id, email FROM users) t;` produces JSONL, and `SELECT json_agg(t) FROM (...) t;` produces one array (memory grows with the result; avoid for large tables).
- Loading JSONL into PostgreSQL: JSON text contains backslashes and commas, so plain text-format `COPY` mangles `\"`/`\t` escapes and CSV format splits on commas. Either load with a driver (batch `INSERT ... VALUES (%s::jsonb)`), or for line-per-object files use control characters that cannot appear raw in JSON:
  ```sql
  \copy events (payload) FROM 'events.jsonl' WITH (FORMAT csv, DELIMITER E'\x1f', QUOTE E'\x1e')
  ```
  Test this on a sample first; the raw control characters `U+001F`/`U+001E` are illegal unescaped inside JSON strings, so every line is read as one verbatim field.

**MySQL `LOAD DATA`:**

```sql
LOAD DATA LOCAL INFILE 'users.csv' INTO TABLE users
CHARACTER SET utf8mb4
FIELDS TERMINATED BY ',' OPTIONALLY ENCLOSED BY '"' ESCAPED BY '"'
LINES TERMINATED BY '\n'
IGNORE 1 LINES
(id, email, @created_at)
SET created_at = NULLIF(@created_at, '');
```

- `LOCAL` makes the client read the file and send it, so the server needs `local_infile = ON` (default OFF in MySQL 8.x) and the client needs `mysql --local-infile=1`. Without `LOCAL`, `LOAD DATA INFILE` needs the `FILE` privilege and the file must sit in the directory named by `SHOW VARIABLES LIKE 'secure_file_priv';`. Enabling `local_infile` on the server lets a malicious or compromised server request arbitrary client files, so enable it per session where possible.
- `ESCAPED BY '"'` matches RFC 4180 doubled quotes; MySQL's default escape character is backslash, which misreads `""` and `\"`. Use `LINES TERMINATED BY '\r\n'` for CRLF files or normalize them first.
- After loading, check the summary line (`Records: N Deleted: 0 Skipped: 0 Warnings: 0`) and `SHOW WARNINGS LIMIT 20;` — truncated values, incorrect integers, and skipped rows show up there. Load into a staging table, validate, then `INSERT ... ON DUPLICATE KEY UPDATE` or `INSERT IGNORE` deliberately; avoid `LOAD DATA ... REPLACE` on production.
- JSON in MySQL: `JSON_VALID(col)` for validation, `JSON_EXTRACT(doc, '$.user.id')` or `doc->>'$.user.id'` to read, `JSON_TABLE` to expand arrays into rows, and stored generated columns plus an index for fields you filter on:
  ```sql
  ALTER TABLE events
    ADD COLUMN user_id VARCHAR(64) GENERATED ALWAYS AS (payload->>'$.user_id') STORED,
    ADD INDEX idx_events_user_id (user_id);
  ```
- JSON in PostgreSQL: use `jsonb` for indexing and operators (`->`, `->>`, `#>`, `#>>`, `@>`, `?`, `jsonb_path_query`), `json` when exact text formatting must be preserved. Index with GIN (`CREATE INDEX ON events USING gin (payload jsonb_path_ops);` for `@>` containment) or an expression index for one field (`CREATE INDEX ON events ((payload->>'user_id'));`). Validate shape with `CHECK (jsonb_typeof(payload) = 'object')`.

## Solutions

### Safe default

1. **Keep raw inputs immutable.** Store the original file with its checksum (`sha256sum raw.csv > raw.sha256`), write derived files to new names, and replace only after validation.
2. **Normalize at the edge**: detect encoding (`file -bi` plus strict `iconv`/Python decode), convert to UTF-8 without BOM (`iconv -f GB18030 -t UTF-8`, `sed '1s/^\xEF\xBB\xBF//'`, or Python `utf-8-sig`), normalize line endings for the loader, and log the detected source encoding.
3. **Validate structure before loading**: header names and count, per-row field counts, required fields, type checks, duplicate keys, and row totals; fail with row numbers. Keep rejected rows in a rejects file with the original line, never drop them silently.
4. **Load into staging, then merge**: staging table → validation queries → `INSERT ... SELECT` (with explicit conflict handling) inside a transaction → count check. Use `psql \copy` (PostgreSQL) or `LOAD DATA LOCAL INFILE` with `--local-infile=1` (MySQL) with explicit `FORMAT`/`FIELDS`/`LINES`/`NULL` options.
5. **Stream large files** with Python `csv`/`json` line by line, `jq -c`/`--stream`, and batched inserts (1,000 to 10,000 rows per batch); never load the whole file into memory.
6. **Treat JSON as data with a schema**: validate with `jq -e` or Python, keep IDs above 2^53-1 as strings, store in `jsonb`/`JSON`, index extracted fields with expression/generated columns, and avoid `json_agg` on large result sets.
7. **Export deliberately**: UTF-8 without BOM and LF for pipelines; UTF-8 with BOM and CRLF (or `.xlsx`) for Excel consumers; escape formula-leading characters; include only approved columns; encrypt and set retention for anything with personal data.

### Alternatives and trade-offs

- **CSV vs JSONL vs Parquet/Avro**: CSV is universal and Excel-friendly but has weak typing, quoting rules, and no nesting; JSONL handles nested data and streams well but is verbose and needs schema validation; Parquet/Avro give typed schemas, column pruning, and compression for analytics at the cost of extra tooling and non-human-readable files.
- **jq vs Python vs SQLite**: jq is concise for JSON reshaping and streaming; Python's `csv`/`json` handle CSV↔JSON with headers, types, and validation better; SQLite is a zero-setup local workbench (`.import --csv`, `-json`, `json_each`) for inspecting medium files, not a production warehouse.
- **Database-native loaders vs application inserts**: `COPY` and `LOAD DATA` are typically an order of magnitude faster, but error reporting is terse and options are easy to get wrong; application loaders validate per row and can call APIs, at lower throughput. Use native loaders into staging, then SQL transforms.
- **In-place mojibake repair vs re-import**: re-importing from the original source with the correct encoding is safest; `convert_from(convert_to(...))` repairs are only for confirmed reversible double-encoding, after a backup and a preview on a copy. Lossy corruption (`?`, `U+FFFD`) cannot be repaired.
- **UTF-8 BOM**: required by some Excel workflows and tolerated by Python `utf-8-sig`, but it breaks naive header parsing and loaders; use it only for Excel-facing exports, never as the internal pipeline format.
- **pandas/polars/DuckDB**: convenient for typed CSV/JSON/Parquet transforms and SQL over files; pandas loads data into memory (use `chunksize` or `dtype=str` for IDs), while DuckDB/Polars handle larger-than-memory workloads with less code.

## Verify the fix

- **Encoding**: `iconv -f UTF-8 -t UTF-8 output.csv >/dev/null && echo valid` succeeds; `head -c 3 output.csv | od -An -tx1` does not show `ef bb bf` for pipeline files; `grep -c '中文' output.csv` finds the expected rows; an emoji round-trip through the database (`SELECT '中文 😀';`) matches the source.
- **CSV structure**: the parsed row count equals the expected count (count with Python's `csv.reader`, not `wc -l`); every row has the header's field count; a fixture with quoted commas, doubled quotes, and an embedded newline round-trips unchanged; the rejects file is empty or reviewed.
- **Database load**: target row count equals parsed rows minus expected duplicates; `SELECT count(*), count(DISTINCT id) FROM target;` matches expectations; MySQL `SHOW WARNINGS;` is empty or reviewed; PostgreSQL `ON_ERROR ignore` skipped count is zero or reviewed; required columns have no unexpected `NULL`s.
- **JSON**: `jq -e . output.json >/dev/null` exits 0; object count matches; large IDs are unchanged (`jq -r '.id'` returns `9007199254740993`, not `9007199254740992`); in PostgreSQL `SELECT payload->>'id' FROM events WHERE payload->>'id' = '9007199254740993';` finds the row.
- **Pipeline re-run**: running the job twice produces the same row counts (idempotent), and the logged checksum, input row count, loaded row count, and rejected row count are recorded.

## Rollback and aftercare

- Keep the raw source and the pre-load backup; derived files can be regenerated. If a staging load is wrong, `DROP TABLE stage;` or `TRUNCATE stage;`; if data was merged into production, delete by import batch ID or restore from backup.
- Undo an encoding conversion by re-running from the raw source with corrected parameters; never convert back from a file that already lost characters. Undo a database repair by restoring the column from the backup taken before the repair.
- Aftercare: record source quirks (Excel GBK or BOM, decimal comma, date format) in the pipeline docs; add row-count, checksum, and rejects thresholds to the job and alert when they fail; keep small fixtures for quoted CSV, BOM, CRLF, GBK, and large-ID JSON in the test suite; review exports for PII and formula injection; delete derived exports at their retention date.

## Common mistakes

- Editing files in place with `sed -i` or `iconv input > input` (which truncates the input before reading it), or overwriting the only raw copy.
- Using `awk -F,`, `cut -d,`, or `wc -l` on CSV with quoted commas or embedded newlines.
- Trusting `file -bi` alone; it reported `iso-8859-1` for GBK bytes in local tests.
- Leaving a UTF-8 BOM in place and wondering why the first column is `\ufeffid` or "does not exist".
- Treating empty fields, `"NULL"`, and `\N` as interchangeable without setting `NULL`/`FORCE_NULL`/`NULLIF` explicitly.
- Letting Excel convert long IDs or ZIP codes to numbers, or losing precision by parsing big JSON integers as doubles.
- Loading straight into production tables instead of staging, or using `LOAD DATA ... REPLACE` and `INSERT IGNORE` to hide conflicts.
- Ignoring `SHOW WARNINGS` or `ON_ERROR ignore` skipped-row notices.
- Using `jq -s`, `json.load()`, or `pandas.read_csv()` on multi-GB files without streaming or chunking.
- Running a blind mojibake `UPDATE` without a backup, a preview, or a transaction; some corruption cannot be reversed.
- Exporting raw PII to CSV and emailing it around, or leaving formula-leading fields (`=`, `+`, `-`, `@`) unescaped in spreadsheet exports.

## Official documentation

- [PostgreSQL documentation](https://www.postgresql.org/docs/) — official SQL, server configuration, backup and locking reference.
- [MySQL documentation](https://dev.mysql.com/doc/) — official MySQL server, client and replication guides.
- [Redis documentation](https://redis.io/docs/latest/) — official Redis commands, persistence and memory guidance.

## Related pages

- [Database connections: auth, TLS, and charset errors](./connection-auth-tls-charset.md)
- [Backups and restore verification](./backups-restore-verification.md)
- [Data safety rules](./data-safety-rules.md)
- [Slow queries: EXPLAIN, query plans, and indexes](./slow-queries-explain-indexes.md)
