// 判断 config.yaml 块属于哪种块类型（context/models/docs/mcpServers/data/rules/prompts）。
//
// 来源：packages/config-yaml/src/load/getBlockType.ts
package load

import (
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"
)

// BlockTypeSchema 对应 TS 的 blockTypeSchema（枚举校验）。
var BlockTypeSchema = data.Enum(
	"models",
	"context",
	"data",
	"mcpServers",
	"rules",
	"prompts",
	"docs",
)

func nonEmptySlice(value any) bool {
	list, ok := value.([]any)
	return ok && len(list) > 0
}

// GetBlockType 返回配置中首个非空块所需的类型；全空时返回 nil。
func GetBlockType(block schemas.ConfigYaml) *BlockType {
	checks := []struct {
		key  string
		kind BlockType
	}{
		{"context", "context"},
		{"models", "models"},
		{"docs", "docs"},
		{"mcpServers", "mcpServers"},
		{"data", "data"},
		{"rules", "rules"},
		{"prompts", "prompts"},
	}
	for _, check := range checks {
		if nonEmptySlice(block[check.key]) {
			kind := check.kind
			return &kind
		}
	}
	return nil
}
