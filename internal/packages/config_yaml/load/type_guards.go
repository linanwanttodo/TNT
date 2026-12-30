// 类型守卫：判断一个块是否是 `uses`/`with`/`override` 的引用包装。
//
// 来源：packages/config-yaml/src/load/typeGuards.ts
package load

import (
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"
)

var blockItemWrapperSchema = schemas.BlockItemWrapperSchema(data.Schema{}, schemas.DefaultUsesSchema)

// IsBlockItemWrapper 报告 block 是否形如 { uses, with?, override? }。
func IsBlockItemWrapper(block any) bool {
	record, ok := asRecord(block)
	if !ok {
		return false
	}
	_, err := blockItemWrapperSchema.Parse(record)
	return err == nil
}
