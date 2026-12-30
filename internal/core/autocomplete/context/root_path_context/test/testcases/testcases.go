// 根路径上下文测试的统一用例数据结构。
//
// 来源：core/autocomplete/context/root-path-context/test/testCases/index.ts
package testcases

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// TestCase 描述一个文件位置应触发的定义跳转位置。
type TestCase struct {
	NodeType            string
	FileName            string
	Language            string
	CursorPosition      core.Position
	DefinitionPositions []util.Position
}
