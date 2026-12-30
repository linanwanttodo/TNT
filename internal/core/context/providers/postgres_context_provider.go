// PostgreSQL 上下文提供者：按表名取列结构与样例行，并列出血缘中的表。
//
// 来源：core/context/providers/PostgresContextProvider.ts
package providers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

// PostgresPool 是连接池最小接口（对应 pg.Pool）。
type PostgresPool interface {
	Query(ctx context.Context, query string, args ...any) ([]map[string]any, error)
	End() error
}

// PostgresPoolFactory 创建连接池；测试可注入假实现（与 TS 测试 mock pg 对应）。
//
// shortcut: Go 标准库不含 PostgreSQL 驱动，默认用 database/sql 打开 "pgx" 驱动；
// 需在二进制入口注册 github.com/jackc/pgx/v5/stdlib（Captain 统一加依赖后生效）。
var PostgresPoolFactory = func(options map[string]any) (PostgresPool, error) {
	host := providerStringOption(options, "host", "")
	if host == "" {
		host = "localhost"
	}
	port := providerStringOption(options, "port", "")
	if port == "" {
		port = "5432"
	}
	user := providerStringOption(options, "user", "<nil>")
	password := providerStringOption(options, "password", "")
	database := providerStringOption(options, "database", "")
	dsn := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(user, password),
		Host:   net.JoinHostPort(host, port),
		Path:   "/" + database,
	}
	db, err := sql.Open("pgx", dsn.String())
	if err != nil {
		return nil, err
	}
	return &sqlPostgresPool{db: db}, nil
}

type sqlPostgresPool struct {
	db *sql.DB
}

func (p *sqlPostgresPool) Query(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	rows, err := p.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	results := []map[string]any{}
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(columns))
		for i, column := range columns {
			switch value := values[i].(type) {
			case []byte:
				row[column] = string(value)
			default:
				row[column] = value
			}
		}
		results = append(results, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func (p *sqlPostgresPool) End() error {
	return p.db.Close()
}

// PostgresContextProvider 提供表结构与样例行。
type PostgresContextProvider struct {
	*ctxpkg.BaseContextProvider
}

const (
	postgresAllTables      = "__all_tables"
	postgresDefaultSamples = 3
)

var postgresDescription = core.ContextProviderDescription{
	Title:          "postgres",
	DisplayTitle:   "PostgreSQL",
	Description:    "Retrieve PostgreSQL table schema and sample rows",
	Type:           core.ContextProviderTypeSubmenu,
	RenderInlineAs: "",
}

var safeIdentifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// NewPostgresContextProvider 创建 postgres 提供者。
func NewPostgresContextProvider(options map[string]any) *PostgresContextProvider {
	return &PostgresContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, postgresDescription),
	}
}

// DeprecationMessage 返回弃用提示。
func (p *PostgresContextProvider) DeprecationMessage() *string {
	message := "The Postgres context provider is deprecated. Please consider using the Postgres MCP (such as github.com/crystaldba/postgres-mcp) instead."
	return &message
}

func isSafeIdentifier(value string) bool {
	return safeIdentifierPattern.MatchString(value)
}

func (p *PostgresContextProvider) getTableNames(ctx context.Context, pool PostgresPool) ([]string, error) {
	schema := "public"
	filterSchema := true
	if value, ok := p.Options["schema"]; ok {
		if value == nil {
			filterSchema = false
		} else if text, ok := value.(string); ok {
			schema = text
		} else {
			schema = fmt.Sprint(value)
		}
	}
	query := "\nSELECT table_schema, table_name\nFROM information_schema.tables"
	args := []any{}
	if filterSchema {
		query += " WHERE table_schema = $1"
		args = append(args, schema)
	}
	rows, err := pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, fmt.Sprintf("%v.%v", row["table_schema"], row["table_name"]))
	}
	return names, nil
}

// sampleRowsValue 对应 TS 的 `this.options.sampleRows ?? DEFAULT_SAMPLE_ROWS`。
func (p *PostgresContextProvider) sampleRowsValue() float64 {
	if value, ok := p.Options["sampleRows"]; ok && value != nil {
		if parsed, ok := providerToInt(value); ok {
			return float64(parsed)
		}
		if parsed, ok := value.(float64); ok {
			return parsed
		}
	}
	return postgresDefaultSamples
}

// sampleRowsForDescription 保留 TS 里 undefined 会拼成 "undefined" 的表现。
func (p *PostgresContextProvider) sampleRowsForDescription() string {
	value, ok := p.Options["sampleRows"]
	if !ok || value == nil {
		return "undefined"
	}
	return fmt.Sprint(value)
}

// marshalIndent 模拟 JSON.stringify(value, null, 2)（不转义 HTML 字符）。
func marshalIndent(value any) string {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return "null"
	}
	return strings.TrimSuffix(buffer.String(), "\n")
}

// GetContextItems 查询表结构与样例行并组装上下文条目。
func (p *PostgresContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	pool, err := PostgresPoolFactory(p.Options)
	if err != nil {
		return nil, err
	}

	items := []core.ContextItem{}
	run := func() error {
		tableNames := []string{}
		if query == postgresAllTables {
			names, err := p.getTableNames(ctx, pool)
			if err != nil {
				return err
			}
			tableNames = append(tableNames, names...)
		} else {
			tableNames = append(tableNames, query)
		}

		for _, tableName := range tableNames {
			parts := strings.Split(tableName, ".")
			if len(parts) != 2 {
				return fmt.Errorf("Table name must be in format schema.table_name, got %s", tableName)
			}
			schemaName, tablePart := parts[0], parts[1]
			if !isSafeIdentifier(schemaName) || !isSafeIdentifier(tablePart) {
				return fmt.Errorf("Invalid table name %s; expected schema.table with simple identifiers", tableName)
			}
			schemaQuery := "\nSELECT column_name, data_type, character_maximum_length\nFROM INFORMATION_SCHEMA.COLUMNS\nWHERE table_schema = $1\n  AND table_name = $2"
			tableSchema, err := pool.Query(ctx, schemaQuery, schemaName, tablePart)
			if err != nil {
				return err
			}

			sampleRows := p.sampleRowsValue()
			limit := int(sampleRows)
			if sampleRows < 0 {
				limit = 0
			}
			sampleRowResults, err := pool.Query(ctx, `SELECT * FROM "`+schemaName+`"."`+tablePart+`" LIMIT $1`, limit)
			if err != nil {
				return err
			}

			database := providerStringOption(p.Options, "database", "")
			prompt := "Postgres schema for database " + database + " table " + tableName + ":\n"
			prompt += marshalIndent(tableSchema) + "\n\n"
			prompt += "Sample rows: " + marshalIndent(sampleRowResults)

			items = append(items, core.ContextItem{
				Name:        database + "-" + tableName + "-schema-and-sample-rows",
				Description: "Schema and sample rows for table " + tableName,
				Content:     prompt,
			})
		}
		return nil
	}
	if err := run(); err != nil {
		_ = pool.End()
		return nil, errors.New("Failed to query PostgreSQL database: " + err.Error())
	}
	_ = pool.End()
	return items, nil
}

// LoadSubmenuItems 列出所有表并追加 “All tables”。
func (p *PostgresContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	pool, err := PostgresPoolFactory(p.Options)
	if err != nil {
		return nil, err
	}
	items := []core.ContextSubmenuItem{}
	run := func() error {
		tableNames, err := p.getTableNames(ctx, pool)
		if err != nil {
			return err
		}
		sampleRows := p.sampleRowsForDescription()
		for _, tableName := range tableNames {
			items = append(items, core.ContextSubmenuItem{
				ID:          tableName,
				Title:       tableName,
				Description: "Schema from " + tableName + " and " + sampleRows + " sample rows.",
			})
		}
		items = append(items, core.ContextSubmenuItem{
			ID:          postgresAllTables,
			Title:       "All tables",
			Description: "Schema from all tables and " + sampleRows + " sample rows each.",
		})
		return nil
	}
	if err := run(); err != nil {
		_ = pool.End()
		return nil, errors.New("Failed to query PostgreSQL database: " + err.Error())
	}
	_ = pool.End()
	return items, nil
}
