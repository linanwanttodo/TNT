// TruncateToLastNBytes 与 RunInTransaction 测试。
// 来源：core/indexing/refreshIndex.vitest.ts
package indexing

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestTruncateToLastNBytes(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		maxBytes int
		want     string
	}{
		{"full string when max greater than length", "Hello World", 100, "Hello World"},
		{"ASCII", "Hello World", 5, "World"},
		{"empty", "", 5, ""},
		{"UTF-8 multi-byte", "👋 Hello", 5, "Hello"},
		{"maxBytes 0", "Hello World", 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TruncateToLastNBytes(tc.input, tc.maxBytes); got != tc.want {
				t.Errorf("TruncateToLastNBytes(%q, %d) = %q, want %q", tc.input, tc.maxBytes, got, tc.want)
			}
		})
	}
}

func freshTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec("CREATE TABLE t (v TEXT)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	return db
}

func TestRunInTransactionCommitsAndJoinsNested(t *testing.T) {
	ctx := context.Background()
	db := freshTestDB(t)
	defer db.Close()
	err := RunInTransaction(ctx, db, func(ctx context.Context) error {
		if _, err := execInCtx(ctx, db, "INSERT INTO t VALUES ('a')"); err != nil {
			return err
		}
		return RunInTransaction(ctx, db, func(ctx context.Context) error {
			_, err := execInCtx(ctx, db, "INSERT INTO t VALUES ('b')")
			return err
		})
	})
	if err != nil {
		t.Fatalf("transaction: %v", err)
	}
	rows, err := db.Query("SELECT v FROM t ORDER BY v")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()
	got := []string{}
	for rows.Next() {
		var v string
		_ = rows.Scan(&v)
		got = append(got, v)
	}
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("rows = %v", got)
	}
}

func TestRunInTransactionRollsBackOnError(t *testing.T) {
	ctx := context.Background()
	db := freshTestDB(t)
	defer db.Close()
	err := RunInTransaction(ctx, db, func(ctx context.Context) error {
		if _, err := execInCtx(ctx, db, "INSERT INTO t VALUES ('a')"); err != nil {
			return err
		}
		return errors.New("boom")
	})
	if err == nil || err.Error() != "boom" {
		t.Fatalf("expected boom, got %v", err)
	}
	rows, _ := db.Query("SELECT v FROM t")
	defer rows.Close()
	if rows.Next() {
		t.Fatal("rollback failed, rows remain")
	}
}

func TestRunInTransactionQueuesIndependentCalls(t *testing.T) {
	ctx := context.Background()
	db := freshTestDB(t)
	defer db.Close()
	errCh := make(chan error, 2)
	go func() {
		errCh <- RunInTransaction(ctx, db, func(ctx context.Context) error {
			_, err := execInCtx(ctx, db, "INSERT INTO t VALUES ('a')")
			return err
		})
	}()
	go func() {
		errCh <- RunInTransaction(ctx, db, func(ctx context.Context) error {
			_, err := execInCtx(ctx, db, "INSERT INTO t VALUES ('b')")
			return err
		})
	}()
	if err := <-errCh; err != nil {
		t.Fatalf("transaction 1: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("transaction 2: %v", err)
	}
	rows, _ := db.Query("SELECT v FROM t ORDER BY v")
	defer rows.Close()
	got := []string{}
	for rows.Next() {
		var v string
		_ = rows.Scan(&v)
		got = append(got, v)
	}
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("rows = %v", got)
	}
}
