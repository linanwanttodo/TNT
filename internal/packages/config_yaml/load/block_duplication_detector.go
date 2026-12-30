// 块去重检测器：按块类型记录 name/标识，合并多个包时丢弃重复块。
//
// 来源：packages/config-yaml/src/load/blockDuplicationDetector.ts
package load

// BlockType 是 config.yaml 顶层块类型。
type BlockType string

// BLOCK_TYPES 保持 TS 中的声明顺序。
var BLOCK_TYPES = []BlockType{
	"models",
	"context",
	"data",
	"mcpServers",
	"rules",
	"prompts",
	"docs",
}

// BlockDuplicationDetector 记录每个块类型已见过的标识。
type BlockDuplicationDetector struct {
	records map[BlockType]map[string]struct{}
}

// NewBlockDuplicationDetector 创建检测器。
func NewBlockDuplicationDetector() *BlockDuplicationDetector {
	records := make(map[BlockType]map[string]struct{}, len(BLOCK_TYPES))
	for _, blockType := range BLOCK_TYPES {
		records[blockType] = make(map[string]struct{})
	}
	return &BlockDuplicationDetector{records: records}
}

func (d *BlockDuplicationDetector) check(identifier string, blockType BlockType) bool {
	if d.records[blockType] == nil {
		d.records[blockType] = make(map[string]struct{})
	}
	if _, exists := d.records[blockType][identifier]; exists {
		return true
	}
	d.records[blockType][identifier] = struct{}{}
	return false
}

func blockField(block any, key string) string {
	record, ok := asRecord(block)
	if !ok {
		return ""
	}
	if value, ok := record[key].(string); ok {
		return value
	}
	return ""
}

func isRuleDuplicated(d *BlockDuplicationDetector, rule any) bool {
	if s, ok := rule.(string); ok {
		return d.check(s, "rules")
	}
	return d.check(blockField(rule, "name"), "rules")
}

func isContextDuplicated(d *BlockDuplicationDetector, context any) bool {
	// TS: context.name ?? context.params?.title ?? context.provider（存在即取，空串也算存在）。
	record, _ := asRecord(context)
	key := ""
	if record != nil {
		if name, exists := record["name"]; exists && name != nil {
			key, _ = name.(string)
		} else if params, ok := asRecord(record["params"]); ok {
			if title, exists := params["title"]; exists && title != nil {
				key, _ = title.(string)
			} else {
				key, _ = record["provider"].(string)
			}
		} else {
			key, _ = record["provider"].(string)
		}
	}
	return d.check(key, "context")
}

func blockFieldRaw(block any, key string) any {
	record, ok := asRecord(block)
	if !ok {
		return nil
	}
	return record[key]
}

// IsDuplicated 判断 block 是否与同类型已见块重复；nil 块不参与去重。
func (d *BlockDuplicationDetector) IsDuplicated(block any, blockType BlockType) bool {
	if block == nil {
		return false
	}
	switch blockType {
	case "rules":
		return isRuleDuplicated(d, block)
	case "context":
		return isContextDuplicated(d, block)
	default:
		return d.check(blockField(block, "name"), blockType)
	}
}
