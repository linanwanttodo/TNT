// 静态上下文（hole 类型、相关类型/头文件）的数据结构。
//
// 来源：core/autocomplete/context/static-context/types.ts
package static_context

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// Filepath / RelevantType / RelevantHeader 是标注用的字符串别名。
type (
	Filepath       = string
	RelevantType   = string
	RelevantHeader = string
)

// TypeSpanAndSourceFile 是一个类型片段及其所在文件。
type TypeSpanAndSourceFile struct {
	TypeSpan   string `json:"typeSpan"`
	SourceFile string `json:"sourceFile"`
}

// TypeSpanAndSourceFileAndAst 在类型片段基础上附带解析树。
type TypeSpanAndSourceFileAndAst struct {
	TypeSpan   string     `json:"typeSpan"`
	SourceFile string     `json:"sourceFile"`
	Ast        *util.Tree `json:"-"`
}

// HoleContext 是光标处“洞”的函数上下文（悬停文本、函数名、类型、区间等）。
type HoleContext struct {
	FullHoverResult  string     `json:"fullHoverResult"`
	FunctionName     string     `json:"functionName"`
	FunctionTypeSpan string     `json:"functionTypeSpan"`
	ReturnTypeIsAny  bool       `json:"returnTypeIsAny"`
	Range            core.Range `json:"range"`
	Source           string     `json:"source"`
}

// RelevantTypes 是“标识符 -> 类型片段”的有序映射（map 在 Go 中无序，调用方按 key 取用）。
type RelevantTypes = map[string]TypeSpanAndSourceFileAndAst

// RelevantHeaders 是去重后的相关头文件声明（保持插入顺序，对应 TS 的 Set<TypeSpanAndSourceFile>）。
type RelevantHeaders = []TypeSpanAndSourceFile

// StaticContext 是格式化/日志用的静态上下文。
type StaticContext struct {
	HoleType        string              `json:"holeType"`
	RelevantTypes   map[string][]string `json:"relevantTypes"`
	RelevantHeaders map[string][]string `json:"relevantHeaders"`
}
