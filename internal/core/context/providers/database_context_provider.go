// 数据库上下文提供者：按连接与表名给出表结构（schema）。
//
// 来源：core/context/providers/DatabaseContextProvider.ts
package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

// DatabaseAdapter 是数据库结构读取适配器（对应 dbinfoz 的 getDatabaseAdapter）。
type DatabaseAdapter interface {
	GetAllTablesAndSchemas(ctx context.Context, database string) (map[string]any, error)
}

// DatabaseAdapterFactory 按连接类型与连接信息创建适配器。
// shortcut: 第三方包 dbinfoz 无 Go 等价实现，默认未注册任何适配器；需要数据库提供者时注入实现。
var DatabaseAdapterFactory = func(connectionType string, connection map[string]any) (DatabaseAdapter, error) {
	return nil, fmt.Errorf("no database adapter registered for %s", connectionType)
}

// DatabaseContextProvider 提供数据库表结构。
type DatabaseContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var databaseDescription = core.ContextProviderDescription{
	Title:          "database",
	DisplayTitle:   "Database",
	Description:    "Table schemas",
	Type:           core.ContextProviderTypeSubmenu,
	RenderInlineAs: "",
}

// NewDatabaseContextProvider 创建数据库提供者。
func NewDatabaseContextProvider(options map[string]any) *DatabaseContextProvider {
	return &DatabaseContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, databaseDescription),
	}
}

// DeprecationMessage 返回弃用提示。
func (p *DatabaseContextProvider) DeprecationMessage() *string {
	message := "The database context provider is deprecated and may be removed in a later version. Please consider using a database MCP server like postgres-mcp (https://github.com/linanwanttodo/TNT/anthropic/postgres-mcp) instead."
	return &message
}

type databaseConnection struct {
	name             string
	connectionType   string
	database         string
	connectionConfig map[string]any
}

func (p *DatabaseContextProvider) connections() []databaseConnection {
	raw, ok := p.Options["connections"].([]any)
	if !ok {
		return nil
	}
	result := make([]databaseConnection, 0, len(raw))
	for _, entry := range raw {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		conn := databaseConnection{}
		conn.name, _ = m["name"].(string)
		conn.connectionType, _ = m["connection_type"].(string)
		if connection, ok := m["connection"].(map[string]any); ok {
			conn.connectionConfig = connection
			conn.database, _ = connection["database"].(string)
		}
		result = append(result, conn)
	}
	return result
}

// GetContextItems 按 query 的 "<连接名>.<表名|all>" 返回表结构。
func (p *DatabaseContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	contextItems := []core.ContextItem{}
	connections := p.connections()
	if len(connections) == 0 {
		return contextItems, nil
	}
	parts := strings.SplitN(query, ".", 2)
	connectionName := parts[0]
	table := ""
	if len(parts) > 1 {
		table = parts[1]
	}
	for _, connection := range connections {
		if connection.name != connectionName {
			continue
		}
		adapter, err := DatabaseAdapterFactory(connection.connectionType, connection.connectionConfig)
		if err != nil {
			return nil, err
		}
		tablesAndSchemas, err := adapter.GetAllTablesAndSchemas(ctx, connection.database)
		if err != nil {
			return nil, err
		}
		if table == "all" {
			prompt := fmt.Sprintf("Schema for all tables on %s is ", connection.connectionType)
			encoded, _ := json.Marshal(tablesAndSchemas)
			prompt += string(encoded)
			contextItems = append(contextItems, core.ContextItem{
				Name:        fmt.Sprintf("%s-all-tables-schemas", connectionName),
				Description: "Schema for all tables.",
				Content:     prompt,
			})
			continue
		}
		for tableName, schema := range tablesAndSchemas {
			if table != tableName {
				continue
			}
			prompt := fmt.Sprintf("Schema for %s on %s is ", tableName, connection.connectionType)
			encoded, _ := json.Marshal(schema)
			prompt += string(encoded)
			contextItems = append(contextItems, core.ContextItem{
				Name:        fmt.Sprintf("%s-%s-schema", connectionName, tableName),
				Description: fmt.Sprintf("%s Schema", tableName),
				Content:     prompt,
			})
		}
	}
	return contextItems, nil
}

// LoadSubmenuItems 列出每个连接的 all 条目与各表条目。
func (p *DatabaseContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	contextItems := []core.ContextSubmenuItem{}
	for _, connection := range p.connections() {
		adapter, err := DatabaseAdapterFactory(connection.connectionType, connection.connectionConfig)
		if err != nil {
			return nil, err
		}
		tablesAndSchemas, err := adapter.GetAllTablesAndSchemas(ctx, connection.database)
		if err != nil {
			return nil, err
		}
		contextItems = append(contextItems, core.ContextSubmenuItem{
			ID:          connection.name + ".all",
			Title:       connection.name + " all table schemas",
			Description: "",
		})
		for tableName := range tablesAndSchemas {
			contextItems = append(contextItems, core.ContextSubmenuItem{
				ID:          connection.name + "." + tableName,
				Title:       connection.name + "." + tableName + " schema",
				Description: "",
			})
		}
	}
	return contextItems, nil
}
