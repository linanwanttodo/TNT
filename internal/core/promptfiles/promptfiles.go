// Package promptfiles 提供 .prompt 与 .tnt/rules 文件目录常量、解析、创建与读取。
//
// 来源：core/promptFiles/index.ts（TS barrel；Go 侧由同包文件自动导出）
package promptfiles

const (
	DEFAULT_PROMPTS_FOLDER_V1 = ".prompts"
	DEFAULT_PROMPTS_FOLDER_V2 = ".tnt/prompts"
	DEFAULT_RULES_FOLDER      = ".tnt/rules"
	RULES_DIR_NAME            = "rules"
	PROMPTS_DIR_NAME          = "prompts"
)

// SUPPORTED_PROMPT_CONTEXT_PROVIDERS 是提示文件里可引用的上下文提供者。
var SUPPORTED_PROMPT_CONTEXT_PROVIDERS = []string{
	"file",
	"clipboard",
	"repo-map",
	"currentFile",
	"os",
	"problems",
	"codebase",
	"tree",
	"open",
	"debugger",
	"terminal",
	"diff",
}
