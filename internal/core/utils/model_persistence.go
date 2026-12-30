// CLI 模型选择的持久化（存 GlobalContext，供未登录用户使用）。
//
// 来源：core/utils/modelPersistence.ts
package utils

import "github.com/linanwanttodo/TNT/internal/core/util"

// GetPersistedModelName 读取持久化的 CLI 模型名；未设置返回 nil。
func GetPersistedModelName() *string {
	globalContext := &util.GlobalContext{}
	value, ok := globalContext.Get("cliSelectedModel")
	if !ok {
		return nil
	}
	name, ok := value.(string)
	if !ok {
		return nil
	}
	return &name
}

// PersistModelName 持久化 CLI 模型名；nil 表示清除。
func PersistModelName(modelName *string) {
	globalContext := &util.GlobalContext{}
	if modelName == nil {
		_ = globalContext.Update("cliSelectedModel", nil)
		return
	}
	_ = globalContext.Update("cliSelectedModel", *modelName)
}
