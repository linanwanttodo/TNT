// Sqlite 只读查询守卫测试，逐条对应 TS 的 sqlite.vitest.ts。
// 来源：core/tools/sqlite.vitest.ts
package tools

import "testing"

func TestIsReadOnlyQuery(t *testing.T) {
	cases := []struct {
		name  string
		query string
		want  bool
	}{
		{name: "plain SELECT", query: "SELECT * FROM users", want: true},
		{name: "WITH", query: "WITH x AS (SELECT 1) SELECT * FROM x", want: true},
		{name: "EXPLAIN", query: "EXPLAIN QUERY PLAN SELECT * FROM users", want: true},
		{name: "PRAGMA table_info(users)", query: "PRAGMA table_info(users)", want: true},
		{name: "PRAGMA table_list", query: "PRAGMA table_list", want: true},
		{name: "PRAGMA index_list('users')", query: "PRAGMA index_list('users')", want: true},
		{name: "PRAGMA journal_mode", query: "PRAGMA journal_mode", want: true},
		{name: "PRAGMA writable_schema=ON", query: "PRAGMA writable_schema=ON", want: false},
		{name: "PRAGMA journal_mode=WAL", query: "PRAGMA journal_mode=WAL", want: false},
		{name: "PRAGMA journal_mode(WAL)", query: "PRAGMA journal_mode(WAL)", want: false},
		{name: "PRAGMA foreign_keys = OFF", query: "PRAGMA foreign_keys = OFF", want: false},
		{name: "PRAGMA defer_foreign_keys(1)", query: "PRAGMA defer_foreign_keys(1)", want: false},
		{name: "multiple statements", query: "SELECT 1; DELETE FROM users", want: false},
		{name: "DELETE", query: "DELETE FROM users", want: false},
		{name: "unterminated quote", query: "SELECT 'unterminated", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsReadOnlyQuery(tc.query); got != tc.want {
				t.Fatalf("IsReadOnlyQuery(%q) = %v, want %v", tc.query, got, tc.want)
			}
		})
	}
}
