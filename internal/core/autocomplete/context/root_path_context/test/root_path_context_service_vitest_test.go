// RootPathContextService 的用例驱动测试：按 testCases 校验类型定义跳转位置。
//
// 来源：core/autocomplete/context/root-path-context/test/RootPathContextService.vitest.ts
package test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/context/root_path_context/test/testcases"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func TestRootPathContextService(t *testing.T) {
	testCases := make([]testcases.TestCase, 0, len(testcases.PythonTestCases)+len(testcases.TypescriptTestCases)+3)
	testCases = append(testCases, testcases.PythonTestCases...)
	testCases = append(testCases, testcases.TypescriptTestCases...)
	testCases = append(testCases,
		testcases.TestCase{
			NodeType:       "function_definition",
			FileName:       "file1.php",
			Language:       "PHP",
			CursorPosition: core.Position{Line: 12, Character: 32},
			DefinitionPositions: []util.Position{
				{Row: 10, Column: 26}, // Person
				{Row: 10, Column: 44}, // Address
			},
		},
		testcases.TestCase{
			NodeType:       "method_declaration",
			FileName:       "file1.php",
			Language:       "PHP",
			CursorPosition: core.Position{Line: 26, Character: 35},
			DefinitionPositions: []util.Position{
				{Row: 15, Column: 29}, // BaseClass
				{Row: 15, Column: 55}, // FirstInterface
				{Row: 15, Column: 72}, // SecondInterface
				{Row: 25, Column: 43}, // Person
				{Row: 25, Column: 61}, // Address
			},
		},
		testcases.TestCase{
			NodeType:       "function_declaration",
			FileName:       "file1.go",
			Language:       "Go",
			CursorPosition: core.Position{Line: 7, Character: 21},
			DefinitionPositions: []util.Position{
				{Row: 6, Column: 33}, // models.User
				{Row: 6, Column: 50}, // models.Address
			},
		},
	)

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.Language+": "+tc.NodeType, func(t *testing.T) {
			testRootPathContext(t, "files", tc.FileName, tc.CursorPosition, tc.DefinitionPositions)
		})
	}
}
