// Sqlite 工具：只读列表、SELECT、行数上限、拒绝写/多语句、缺失与损坏库诊断、大整数与 blob 渲染。
// 来源：extensions/cli/src/tools/sqlite.test.ts
package tools_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	_ "modernc.org/sqlite"
)

func runSqlite(t *testing.T, args map[string]any) string {
	t.Helper()
	result, err := findBuiltInTool(t, "Sqlite").Run(args, nil)
	if err != nil {
		t.Fatal(err)
	}
	return tools.ToolResultContent(result)
}

func TestSqliteTool(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "app.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT, active INTEGER);" +
		"INSERT INTO users (name, active) VALUES ('Ada', 1), ('Lin', 0);" +
		"CREATE VIEW active_users AS SELECT name FROM users WHERE active = 1;"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	t.Run("lists tables, views, row counts and schema when no query is given", func(t *testing.T) {
		output := runSqlite(t, map[string]any{"filepath": dbPath})
		for _, want := range []string{"Tables and views (2)", "users (table) — 2 row(s)", "active_users (view)", "CREATE TABLE users"} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in:\n%s", want, output)
			}
		}
	})

	t.Run("runs a read-only SELECT and returns rows", func(t *testing.T) {
		output := runSqlite(t, map[string]any{"filepath": dbPath, "query": "SELECT id, name FROM users ORDER BY id"})
		for _, want := range []string{"2 row(s)", `{"id":1,"name":"Ada"}`, `{"id":2,"name":"Lin"}`} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in:\n%s", want, output)
			}
		}
	})

	t.Run("caps rows and says how to reach the rest", func(t *testing.T) {
		many := filepath.Join(dir, "many.db")
		manyDB, err := sql.Open("sqlite", many)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manyDB.Exec("CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT, active INTEGER);"); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 250; i++ {
			if _, err := manyDB.Exec("INSERT INTO users (name, active) VALUES (?, 1)", "u"+itoa(i)); err != nil {
				t.Fatal(err)
			}
		}
		_ = manyDB.Close()

		output := runSqlite(t, map[string]any{"filepath": many, "query": "SELECT id FROM users"})
		for _, want := range []string{"200+ row(s)", "showing the first 200 rows"} {
			if !strings.Contains(output, want) {
				t.Fatalf("missing %q in:\n%s", want, output)
			}
		}
	})

	t.Run("refuses writes and multi-statement scripts", func(t *testing.T) {
		write := runSqlite(t, map[string]any{"filepath": dbPath, "query": "DELETE FROM users"})
		if !strings.Contains(write, "read-only statement is allowed") {
			t.Fatalf("unexpected write output:\n%s", write)
		}
		multi := runSqlite(t, map[string]any{"filepath": dbPath, "query": "SELECT 1; DELETE FROM users"})
		if !strings.Contains(multi, "read-only statement is allowed") {
			t.Fatalf("unexpected multi output:\n%s", multi)
		}
	})

	t.Run("reports a missing file and an invalid database clearly", func(t *testing.T) {
		missing := runSqlite(t, map[string]any{"filepath": filepath.Join(dir, "nope.db")})
		if !strings.Contains(missing, "does not exist") {
			t.Fatalf("unexpected missing output:\n%s", missing)
		}
		bad := filepath.Join(dir, "not.db")
		if err := os.WriteFile(bad, []byte("not a database"), 0o644); err != nil {
			t.Fatal(err)
		}
		invalid := runSqlite(t, map[string]any{"filepath": bad, "query": "SELECT 1"})
		if !strings.Contains(invalid, "query on") || !strings.Contains(invalid, "Next step:") {
			t.Fatalf("unexpected invalid output:\n%s", invalid)
		}
	})

	t.Run("turns big integers and blobs into readable values", func(t *testing.T) {
		output := runSqlite(t, map[string]any{"filepath": dbPath, "query": "SELECT 9007199254740993 AS big, x'0102' AS blob"})
		if !strings.Contains(output, `"big":"9007199254740993"`) {
			t.Fatalf("missing big integer in:\n%s", output)
		}
		// Go 的 json.Marshal 会转义 < >，按字段语义断言解码后的值。
		if !strings.Contains(output, `"blob"`) || !strings.Contains(output, `blob 2 bytes`) {
			t.Fatalf("missing blob rendering in:\n%s", output)
		}
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}
