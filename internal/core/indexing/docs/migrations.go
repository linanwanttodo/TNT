// 文档索引的一次性数据迁移（LanceDB 列重命名、SQLite 列调整与配置搬移）。
// 来源：core/indexing/docs/migrations.ts
package docs

import (
	"context"
	"database/sql"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// LanceTableMigration 是 LanceDB 迁移需要的最小表接口。
// shortcut: 未引入 vectordb 等价库，真实 LanceDB 迁移在接入 Lance 实现后驱动此接口。
type LanceTableMigration interface {
	SchemaFieldNames(ctx context.Context) ([]string, error)
	AlterColumns(ctx context.Context, renameFrom, renameTo string) error
}

// RunLanceMigrations 把旧 docs 表的 baseurl 列重命名为 starturl。
func RunLanceMigrations(ctx context.Context, table LanceTableMigration) error {
	return util.Migrate("rename_baseurl_column_for_lance_docs", func() error {
		if table == nil {
			return nil
		}
		fields, err := table.SchemaFieldNames(ctx)
		if err != nil {
			return err
		}
		for _, field := range fields {
			if field == "baseurl" {
				return table.AlterColumns(ctx, "baseurl", "starturl")
			}
		}
		return nil
	}, nil)
}

// RunSqliteMigrations 执行 docs sqlite 的两次历史迁移。
func RunSqliteMigrations(ctx context.Context, db *sql.DB) error {
	err := util.Migrate("sqlite_modify_docs_columns_and_copy_to_config", func() error {
		pragma, err := tableColumns(ctx, db, DocsServiceSqliteTableName)
		if err != nil {
			return err
		}
		hasFaviconCol := false
		hasBaseURLCol := false
		for _, column := range pragma {
			if column == "favicon" {
				hasFaviconCol = true
			}
			if column == "baseUrl" {
				hasBaseURLCol = true
			}
		}
		if !hasFaviconCol {
			if _, err := db.ExecContext(ctx, "ALTER TABLE "+DocsServiceSqliteTableName+" ADD COLUMN favicon BLOB;"); err != nil {
				return err
			}
		}
		if hasBaseURLCol {
			if _, err := db.ExecContext(ctx, "ALTER TABLE "+DocsServiceSqliteTableName+" RENAME COLUMN baseUrl TO startUrl;"); err != nil {
				return err
			}
		}
		needsToUpdateConfig := !hasFaviconCol || hasBaseURLCol
		if needsToUpdateConfig {
			rows, err := db.QueryContext(ctx, "SELECT title, startUrl FROM "+DocsServiceSqliteTableName)
			if err != nil {
				return err
			}
			sqliteDocs := []core.SiteIndexingConfig{}
			for rows.Next() {
				var doc core.SiteIndexingConfig
				if err := rows.Scan(&doc.Title, &doc.StartURL); err != nil {
					rows.Close()
					return err
				}
				sqliteDocs = append(sqliteDocs, doc)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			util.EditConfigFile(
				func(config core.SerializedTntConfig) core.SerializedTntConfig {
					config.Docs = append(config.Docs, sqliteDocs...)
					return config
				},
				func(config map[string]any) map[string]any {
					docs, _ := config["docs"].([]any)
					for _, doc := range sqliteDocs {
						docs = append(docs, map[string]any{
							"name":     doc.Title,
							"startUrl": doc.StartURL,
						})
					}
					config["docs"] = docs
					return config
				},
			)
		}
		return nil
	}, nil)
	if err != nil {
		return err
	}
	return util.Migrate("sqlite_delete_docs_with_no_embeddingsProviderId", func() error {
		pragma, err := tableColumns(ctx, db, DocsServiceSqliteTableName)
		if err != nil {
			return err
		}
		for _, column := range pragma {
			if column == "embeddingsProviderId" {
				return nil
			}
		}
		_, err = db.ExecContext(ctx, "DROP TABLE "+DocsServiceSqliteTableName+";")
		return err
	}, nil)
}

func tableColumns(ctx context.Context, db *sql.DB, table string) ([]string, error) {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+table+");")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := []string{}
	for rows.Next() {
		cols, err := rows.Columns()
		if err != nil {
			return nil, err
		}
		values := make([]any, len(cols))
		pointers := make([]any, len(cols))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return nil, err
		}
		for i, col := range cols {
			if strings.EqualFold(col, "name") {
				if name, ok := values[i].(string); ok {
					columns = append(columns, name)
				}
			}
		}
	}
	return columns, rows.Err()
}
