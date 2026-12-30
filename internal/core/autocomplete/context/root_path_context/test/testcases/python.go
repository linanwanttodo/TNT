// Python 根路径上下文测试用例（TS 的 FUNCTIONS 被注释掉，只保留 CLASSES）。
//
// 来源：core/autocomplete/context/root-path-context/test/testCases/python.ts
package testcases

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

var PythonTestCases = []TestCase{
	{
		NodeType:            "class_definition with multiple superclasses",
		FileName:            "python/classes.py",
		Language:            "Python",
		CursorPosition:      core.Position{Line: 1, Character: 8},
		DefinitionPositions: []util.Position{{Row: 0, Column: 21}, {Row: 0, Column: 29}},
	},
	{
		NodeType:            "class_definition with multiple superclasses",
		FileName:            "python/classes.py",
		Language:            "Python",
		CursorPosition:      core.Position{Line: 4, Character: 8},
		DefinitionPositions: []util.Position{{Row: 3, Column: 31}},
	},
	{
		NodeType:            "class_definition with generic superclasses",
		FileName:            "python/classes.py",
		Language:            "Python",
		CursorPosition:      core.Position{Line: 7, Character: 8},
		DefinitionPositions: []util.Position{{Row: 6, Column: 21}, {Row: 6, Column: 29}, {Row: 6, Column: 41}, {Row: 6, Column: 48}},
	},
	{
		NodeType:            "class_definition with generic superclasses (built in types)",
		FileName:            "python/classes.py",
		Language:            "Python",
		CursorPosition:      core.Position{Line: 10, Character: 8},
		DefinitionPositions: []util.Position{{Row: 9, Column: 24}, {Row: 9, Column: 33}},
	},
}

var _ = core.Position{}
var _ = util.Position{}
