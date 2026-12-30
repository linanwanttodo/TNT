// Postgres 提供者测试：参数化 schema 与样例数、拒绝非法表名、schema 过滤、关闭连接池。
//
// 来源：core/context/providers/PostgresContextProvider.vitest.ts
package providers

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type fakePostgresQuery struct {
	query string
	args  []any
}

type fakePostgresPool struct {
	queries []fakePostgresQuery
	results [][]map[string]any
	end     int
}

func (p *fakePostgresPool) Query(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	p.queries = append(p.queries, fakePostgresQuery{query: query, args: args})
	if len(p.results) == 0 {
		return []map[string]any{}, nil
	}
	next := p.results[0]
	p.results = p.results[1:]
	return next, nil
}

func (p *fakePostgresPool) End() error {
	p.end++
	return nil
}

func installFakePostgresPool(t *testing.T, pool *fakePostgresPool, factoryErr error) {
	t.Helper()
	previous := PostgresPoolFactory
	PostgresPoolFactory = func(options map[string]any) (PostgresPool, error) {
		if factoryErr != nil {
			return nil, factoryErr
		}
		return pool, nil
	}
	t.Cleanup(func() { PostgresPoolFactory = previous })
}

func TestPostgresContextProviderParameterizesSchemaAndSampleRowsAndClosesPool(t *testing.T) {
	pool := &fakePostgresPool{results: [][]map[string]any{
		{{"column_name": "id", "data_type": "integer"}},
		{{"id": 1}},
	}}
	installFakePostgresPool(t, pool, nil)
	provider := NewPostgresContextProvider(map[string]any{
		"host":       "localhost",
		"database":   "app",
		"sampleRows": 5,
	})

	items, err := provider.GetContextItems(context.Background(), "public.users", core.ContextProviderExtras{})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(pool.queries) != 2 {
		t.Fatalf("expected 2 queries, got %d", len(pool.queries))
	}
	if !strings.Contains(pool.queries[0].query, "WHERE table_schema = $1") {
		t.Fatalf("query[0] = %q", pool.queries[0].query)
	}
	if !strings.Contains(pool.queries[0].query, "AND table_name = $2") {
		t.Fatalf("query[0] = %q", pool.queries[0].query)
	}
	if !reflect.DeepEqual(pool.queries[0].args, []any{"public", "users"}) {
		t.Fatalf("query[0] args = %#v", pool.queries[0].args)
	}
	if pool.queries[1].query != `SELECT * FROM "public"."users" LIMIT $1` {
		t.Fatalf("query[1] = %q", pool.queries[1].query)
	}
	if !reflect.DeepEqual(pool.queries[1].args, []any{5}) {
		t.Fatalf("query[1] args = %#v", pool.queries[1].args)
	}
	if len(items) != 1 || items[0].Name != "app-public.users-schema-and-sample-rows" {
		t.Fatalf("items = %+v", items)
	}
	if !strings.Contains(items[0].Content, "Sample rows:") {
		t.Fatalf("content = %q", items[0].Content)
	}
	if pool.end != 1 {
		t.Fatalf("end called %d times", pool.end)
	}
}

func TestPostgresContextProviderRejectsInvalidTableNames(t *testing.T) {
	pool := &fakePostgresPool{}
	installFakePostgresPool(t, pool, nil)
	provider := NewPostgresContextProvider(map[string]any{"database": "app"})

	_, err := provider.GetContextItems(context.Background(), "public.users; DROP TABLE x", core.ContextProviderExtras{})
	if err == nil || !strings.Contains(err.Error(), "Invalid table name") {
		t.Fatalf("expected Invalid table name error, got %v", err)
	}
	_, err = provider.GetContextItems(context.Background(), "public.users.extra", core.ContextProviderExtras{})
	if err == nil || !strings.Contains(err.Error(), "Table name must be in format schema.table_name") {
		t.Fatalf("expected format error, got %v", err)
	}
	if len(pool.queries) != 0 {
		t.Fatalf("expected no queries, got %d", len(pool.queries))
	}
	if pool.end != 2 {
		t.Fatalf("expected pool end twice, got %d", pool.end)
	}
}

func TestPostgresContextProviderParameterizesSchemaFilterWhenListingAllTables(t *testing.T) {
	pool := &fakePostgresPool{results: [][]map[string]any{
		{{"table_schema": "app", "table_name": "t"}},
		{},
		{},
	}}
	installFakePostgresPool(t, pool, nil)
	provider := NewPostgresContextProvider(map[string]any{
		"database": "app",
		"schema":   "app",
	})

	if _, err := provider.GetContextItems(context.Background(), postgresAllTables, core.ContextProviderExtras{}); err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(pool.queries) != 3 {
		t.Fatalf("expected 3 queries, got %d", len(pool.queries))
	}
	if !strings.Contains(pool.queries[0].query, "WHERE table_schema = $1") {
		t.Fatalf("query[0] = %q", pool.queries[0].query)
	}
	if !reflect.DeepEqual(pool.queries[0].args, []any{"app"}) {
		t.Fatalf("query[0] args = %#v", pool.queries[0].args)
	}
	if !reflect.DeepEqual(pool.queries[1].args, []any{"app", "t"}) {
		t.Fatalf("query[1] args = %#v", pool.queries[1].args)
	}
	if pool.end != 1 {
		t.Fatalf("expected pool end once, got %d", pool.end)
	}
}
