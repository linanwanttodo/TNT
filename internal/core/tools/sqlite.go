// Sqlite 工具：只读打开 SQLite 文件，无 query 时列出表/视图与建表语句，
// 有 query 时执行一条只读语句并返回最多 200 行 JSON 行。
// 来源：core/tools/sqlite.ts
package tools

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	// 纯 Go SQLite 驱动：TS 使用 Node 内置 node:sqlite 的 DatabaseSync，Go 标准库无 SQLite。
	_ "modernc.org/sqlite"
)

const (
	sqliteMaxRows   = 200
	sqliteMaxTables = 100
)

func stripLeadingComments(sqlText string) string {
	text := strings.TrimLeft(sqlText, " \t\n\r\v\f")
	for {
		if strings.HasPrefix(text, "--") {
			newline := strings.Index(text, "\n")
			if newline == -1 {
				text = ""
			} else {
				text = strings.TrimLeft(text[newline+1:], " \t\n\r\v\f")
			}
			continue
		}
		if strings.HasPrefix(text, "/*") {
			end := strings.Index(text, "*/")
			if end == -1 {
				text = ""
			} else {
				text = strings.TrimLeft(text[end+2:], " \t\n\r\v\f")
			}
			continue
		}
		return text
	}
}

var readOnlyPragmas = map[string]bool{
	"application_id": true, "collation_list": true, "compile_options": true,
	"data_version": true, "database_list": true, "encoding": true,
	"foreign_key_check": true, "foreign_key_list": true, "freelist_count": true,
	"function_list": true, "index_info": true, "index_list": true,
	"index_xinfo": true, "integrity_check": true, "journal_mode": true,
	"module_list": true, "page_count": true, "page_size": true,
	"pragma_list": true, "quick_check": true, "schema_version": true,
	"table_info": true, "table_list": true, "table_xinfo": true, "user_version": true,
}

var argumentPragmas = map[string]bool{
	"foreign_key_check": true, "foreign_key_list": true, "index_info": true,
	"index_list": true, "index_xinfo": true, "integrity_check": true,
	"quick_check": true, "table_info": true, "table_list": true, "table_xinfo": true,
}

var readonlyPragmaRe = regexp.MustCompile(`(?i)^pragma\s+(?:[A-Za-z_][A-Za-z0-9_]*\s*\.\s*)?([A-Za-z_][A-Za-z0-9_]*)\s*(?:\(([^)]*)\))?$`)
var readonlyQueryPrefixRe = regexp.MustCompile(`(?i)^(select|with|explain|pragma)\b`)
var pragmaPrefixRe = regexp.MustCompile(`(?i)^pragma\b`)
var trailingSemicolonRe = regexp.MustCompile(`;\s*$`)

func isReadOnlyPragma(statement string) bool {
	match := readonlyPragmaRe.FindStringSubmatch(statement)
	if match == nil {
		return false
	}
	name := strings.ToLower(match[1])
	if !readOnlyPragmas[name] {
		return false
	}
	// 带参数时只有 ARGUMENT_PRAGMAS 里的名称才允许，例如 journal_mode(WAL) 被拒绝。
	if strings.Contains(statement, "(") && !argumentPragmas[name] {
		return false
	}
	return true
}

// IsReadOnlyQuery 判断 SQL 是否是一条只读语句（SELECT/WITH/EXPLAIN 或只读 PRAGMA）。
func IsReadOnlyQuery(query string) bool {
	text := strings.TrimSpace(trailingSemicolonRe.ReplaceAllString(stripLeadingComments(query), ""))
	if !readonlyQueryPrefixRe.MatchString(text) {
		return false
	}
	// 只允许单条语句：引号外出现分号说明前面还有（或被忽略的）语句。
	var quote byte
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if quote != 0 {
			if ch == quote {
				if i+1 < len(text) && text[i+1] == quote {
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			quote = ch
		} else if ch == ';' {
			return false
		}
	}
	if quote != 0 {
		return false
	}
	if pragmaPrefixRe.MatchString(text) {
		return isReadOnlyPragma(text)
	}
	return true
}

func sqliteNormalizeValue(value any) any {
	switch v := value.(type) {
	case int64:
		if v >= -9007199254740991 && v <= 9007199254740991 {
			return float64(v)
		}
		return strconv.FormatInt(v, 10)
	case []byte:
		return fmt.Sprintf("<blob %d bytes>", len(v))
	}
	return value
}

func sqliteNormalizeRow(row map[string]any) map[string]any {
	out := make(map[string]any, len(row))
	for key, value := range row {
		out[key] = sqliteNormalizeValue(value)
	}
	return out
}

func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func sqliteDescribeSchema(db *sql.DB) (string, error) {
	rows, err := db.Query(`SELECT type, name, sql FROM sqlite_master WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return "", err
	}
	type tableEntry struct {
		kind string
		name string
		sql  sql.NullString
	}
	tables := make([]tableEntry, 0)
	for rows.Next() {
		var entry tableEntry
		if err := rows.Scan(&entry.kind, &entry.name, &entry.sql); err != nil {
			rows.Close()
			return "", err
		}
		tables = append(tables, entry)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(tables) == 0 {
		return "The database has no user tables or views.", nil
	}
	shown := tables
	if len(shown) > sqliteMaxTables {
		shown = shown[:sqliteMaxTables]
	}
	lines := []string{fmt.Sprintf("Tables and views (%d):", len(tables))}
	for _, table := range shown {
		rowInfo := ""
		var count any
		if err := db.QueryRow("SELECT COUNT(*) AS count FROM " + quoteIdentifier(table.name)).Scan(&count); err == nil {
			rowInfo = fmt.Sprintf(" — %v row(s)", sqliteNormalizeValue(count))
		}
		lines = append(lines, fmt.Sprintf("- %s (%s)%s", table.name, table.kind, rowInfo))
	}
	if len(tables) > len(shown) {
		lines = append(lines, fmt.Sprintf("[Truncated: %d more table(s)/view(s) omitted.]", len(tables)-len(shown)))
	}
	lines = append(lines, "", "Schema:")
	for _, table := range shown {
		if table.sql.Valid && table.sql.String != "" {
			lines = append(lines, table.sql.String+";")
		}
	}
	return strings.Join(lines, "\n"), nil
}

func openSqliteReadOnly(filepath string) (*sql.DB, error) {
	abs, err := filepath_Abs(filepath)
	if err != nil {
		abs = filepath
	}
	return sql.Open("sqlite", "file:"+abs+"?mode=ro")
}

func sqliteToolPreprocess(args map[string]any) (PreprocessToolCallResult, error) {
	filepathValue := ""
	if raw, ok := args["filepath"]; ok {
		if s, ok := raw.(string); ok {
			filepathValue = s
		} else if raw != nil {
			filepathValue = fmt.Sprint(raw)
		}
	}
	if err := throwIfFileIsSecurityConcern(filepathValue); err != nil {
		return PreprocessToolCallResult{}, err
	}
	query := ""
	if raw, ok := args["query"].(string); ok {
		query = strings.TrimSpace(raw)
	}
	nextArgs := make(map[string]any, len(args)+1)
	for k, v := range args {
		nextArgs[k] = v
	}
	nextArgs["filepath"] = filepathValue
	nextArgs["query"] = query
	content := fmt.Sprintf("Will inspect the schema of %s", formatToolArgument(filepathValue))
	if query != "" {
		content = fmt.Sprintf("Will query %s: %s", formatToolArgument(filepathValue), formatToolArgument(query))
	}
	return PreprocessToolCallResult{
		Args:    nextArgs,
		Preview: []ToolCallPreview{{Type: "text", Content: content}},
	}, nil
}

func sqliteToolRun(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
	var ctx context.Context
	if runCtx != nil && runCtx.Signal != nil {
		ctx = runCtx.Signal
	} else {
		ctx = context.Background()
	}
	if err := ThrowIfAborted(ctx); err != nil {
		return nil, err
	}
	filepathValue, _ := args["filepath"].(string)
	stat, err := os.Stat(filepathValue)
	if err != nil {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("database does not exist: %s", filepathValue),
			Why:      "there is nothing at that path to open",
			NextStep: "check the path, or find the database with Glob",
		}), nil
	}
	if !stat.Mode().IsRegular() {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("%s is not a file", filepathValue),
			Why:      "Sqlite opens one database file",
			NextStep: "pass the path of the .sqlite or .db file",
		}), nil
	}
	query := ""
	if raw, ok := args["query"].(string); ok {
		query = strings.TrimSpace(raw)
	}
	if query != "" && !IsReadOnlyQuery(query) {
		return FormatToolError(FormatToolErrorOptions{
			What:     "only one read-only statement is allowed",
			Why:      "Sqlite opens the database read-only and refuses writes, state-changing PRAGMAs or multi-statement scripts",
			NextStep: "send a single read-only SELECT, WITH, EXPLAIN or introspection PRAGMA query",
		}), nil
	}
	db, err := openSqliteReadOnly(filepathValue)
	if err != nil {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("query on %s failed", filepathValue),
			Why:      err.Error(),
			NextStep: "verify the file is a SQLite database and the SQL names real tables and columns (omit query to list the schema)",
		}), nil
	}
	defer db.Close()
	if query == "" {
		schema, err := sqliteDescribeSchema(db)
		if err != nil {
			return FormatToolError(FormatToolErrorOptions{
				What:     fmt.Sprintf("query on %s failed", filepathValue),
				Why:      err.Error(),
				NextStep: "verify the file is a SQLite database and the SQL names real tables and columns (omit query to list the schema)",
			}), nil
		}
		return schema, nil
	}
	trimmed := trailingSemicolonRe.ReplaceAllString(query, "")
	rows, err := db.QueryContext(ctx, trimmed)
	if err != nil {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("query on %s failed", filepathValue),
			Why:      err.Error(),
			NextStep: "verify the file is a SQLite database and the SQL names real tables and columns (omit query to list the schema)",
		}), nil
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("query on %s failed", filepathValue),
			Why:      err.Error(),
			NextStep: "verify the file is a SQLite database and the SQL names real tables and columns (omit query to list the schema)",
		}), nil
	}
	rawRows := make([]map[string]any, 0)
	for rows.Next() {
		if err := ThrowIfAborted(ctx); err != nil {
			return nil, err
		}
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return FormatToolError(FormatToolErrorOptions{
				What:     fmt.Sprintf("query on %s failed", filepathValue),
				Why:      err.Error(),
				NextStep: "verify the file is a SQLite database and the SQL names real tables and columns (omit query to list the schema)",
			}), nil
		}
		row := make(map[string]any, len(columns))
		for i, col := range columns {
			row[col] = values[i]
		}
		rawRows = append(rawRows, row)
		if len(rawRows) > sqliteMaxRows {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return FormatToolError(FormatToolErrorOptions{
			What:     fmt.Sprintf("query on %s failed", filepathValue),
			Why:      err.Error(),
			NextStep: "verify the file is a SQLite database and the SQL names real tables and columns (omit query to list the schema)",
		}), nil
	}
	omitted := len(rawRows) > sqliteMaxRows
	shownRows := rawRows
	if len(shownRows) > sqliteMaxRows {
		shownRows = shownRows[:sqliteMaxRows]
	}
	lines := make([]string, 0, len(shownRows))
	for _, row := range shownRows {
		normalized := sqliteNormalizeRow(row)
		encoded, err := json.Marshal(normalized)
		if err != nil {
			encoded = []byte("{}")
		}
		lines = append(lines, string(encoded))
	}
	rowNote := ""
	if omitted {
		rowNote = fmt.Sprintf("\n\n[Truncated: showing the first %d rows. Add a WHERE clause or LIMIT/OFFSET to reach the rest.]", sqliteMaxRows)
	}
	countLabel := fmt.Sprintf("%d", len(rawRows))
	if omitted {
		countLabel = fmt.Sprintf("%d+", sqliteMaxRows)
	}
	body := fmt.Sprintf("Query on %s (%s row(s)):\n%s%s", filepathValue, countLabel, strings.Join(lines, "\n"), rowNote)
	maxChars := inlineToolResultMaxChars()
	if len(body) > maxChars {
		return fmt.Sprintf("%s\n\n[Truncated: %d character(s) omitted to stay within the %s-character limit. Select fewer columns or add LIMIT.]",
			body[:maxChars], len(body)-maxChars, formatLocaleNumber(int64(maxChars))), nil
	}
	return body, nil
}

// sqliteTool 是 SQLite 只读查询工具。
var sqliteTool = Tool{
	Name:          "Sqlite",
	DisplayName:   "Sqlite",
	Description:   sqliteToolDescription(),
	Parameters:    sqliteToolParameters(),
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Preprocess:    sqliteToolPreprocess,
	Run:           sqliteToolRun,
}

func sqliteToolDescription() string {
	return fmt.Sprintf(`Query a SQLite database read-only, without the sqlite3 CLI.
With no query it returns the tables, views and their CREATE statements. With query it runs one read-only statement (SELECT, WITH, EXPLAIN or PRAGMA) and returns up to %d rows as JSON lines. The file is opened read-only, so writes fail instead of modifying the database.`, sqliteMaxRows)
}

func sqliteToolParameters() ToolParametersSchema {
	return ToolParametersSchema{
		Type:     "object",
		Required: []string{"filepath"},
		Properties: map[string]ParameterSchema{
			"filepath": {
				Type:        "string",
				Description: "Path to a .sqlite / .sqlite3 / .db database file",
			},
			"query": {
				Type:        "string",
				Description: "One read-only SQL statement (SELECT, WITH, EXPLAIN or PRAGMA). Omit to list tables and schema",
			},
		},
	}
}

// filepath_Abs 包装 filepath.Abs，避免与局部变量 filepath 同名冲突。
func filepath_Abs(p string) (string, error) {
	return filepath.Abs(p)
}
