// Package definitions 定义内置工具的名称、展示文案与 JSON 参数 schema。
// 来源：core/tools/definitions/index.ts
package definitions

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

// BuiltInGroupName 对应 TS 的 BUILT_IN_GROUP_NAME。
const BuiltInGroupName = "Built-In"

// builtInToolNames 对应 TS 的 BuiltInToolNames 枚举字段。
type builtInToolNames struct {
	ReadFile              string
	ReadFileRange         string
	EditExistingFile      string
	SingleFindAndReplace  string
	MultiEdit             string
	ReadCurrentlyOpenFile string
	CreateNewFile         string
	RunTerminalCommand    string
	GrepSearch            string
	FileGlobSearch        string
	ViewDiff              string
	LSTool                string
	CreateRuleBlock       string
	RequestRule           string
	FetchUrlContent       string
	CodebaseTool          string
	ReadSkill             string
	ViewRepoMap           string
	ViewSubdirectory      string
}

// BuiltInToolNames 是内置工具名常量表，值与 TS 枚举一致。
var BuiltInToolNames = builtInToolNames{
	ReadFile:              "read_file",
	ReadFileRange:         "read_file_range",
	EditExistingFile:      "edit_existing_file",
	SingleFindAndReplace:  "single_find_and_replace",
	MultiEdit:             "multi_edit",
	ReadCurrentlyOpenFile: "read_currently_open_file",
	CreateNewFile:         "create_new_file",
	RunTerminalCommand:    "run_terminal_command",
	GrepSearch:            "grep_search",
	FileGlobSearch:        "file_glob_search",
	ViewDiff:              "view_diff",
	LSTool:                "ls",
	CreateRuleBlock:       "create_rule_block",
	RequestRule:           "request_rule",
	FetchUrlContent:       "fetch_url_content",
	CodebaseTool:          "codebase",
	ReadSkill:             "read_skill",
	ViewRepoMap:           "view_repo_map",
	ViewSubdirectory:      "view_subdirectory",
}

// toolPolicyFromCore 把 core.ToolPolicy（当前为 any 占位）转成 terminal-security 的 ToolPolicy。
func toolPolicyFromCore(value core.ToolPolicy) terminal_security.ToolPolicy {
	switch v := value.(type) {
	case terminal_security.ToolPolicy:
		return v
	case string:
		return terminal_security.ToolPolicy(v)
	default:
		return ""
	}
}
