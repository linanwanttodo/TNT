// 工具并发声明：批次内工具调用之间可并行还是必须独占/按路径串行。
// 纯数据，planner 据此分组；唯一的运行时输入是 MCP 只读工具表。
// 来源：core/tools/specs/concurrency.ts
package specs

import (
	"regexp"
	"strings"
	"sync"
)

// mcpSharedTools 是 MCP 服务端标注为只读的工具名，注册时写入。
var (
	mcpSharedToolsMu sync.Mutex
	mcpSharedTools   = map[string]struct{}{}
)

// RegisterMcpSharedTool 把一个 MCP 只读工具登记为可共享并发步骤。
func RegisterMcpSharedTool(toolName string) {
	mcpSharedToolsMu.Lock()
	defer mcpSharedToolsMu.Unlock()
	mcpSharedTools[toolName] = struct{}{}
}

// GetMcpSharedTools 返回 MCP 只读工具集合的副本。
func GetMcpSharedTools() map[string]struct{} {
	mcpSharedToolsMu.Lock()
	defer mcpSharedToolsMu.Unlock()
	copyMap := make(map[string]struct{}, len(mcpSharedTools))
	for name := range mcpSharedTools {
		copyMap[name] = struct{}{}
	}
	return copyMap
}

// ClearMcpSharedTools 是测试接缝：表随进程存活，测试需要干净状态。
func ClearMcpSharedTools() {
	mcpSharedToolsMu.Lock()
	defer mcpSharedToolsMu.Unlock()
	mcpSharedTools = map[string]struct{}{}
}

// Concurrency 描述工具调用相对同批其他调用的运行方式。
type Concurrency struct {
	// Kind 取 "shared" | "exclusive" | "keyed"。
	Kind string
	// KeysFrom 仅在 Kind == "keyed" 时使用，从参数解析串行键。
	KeysFrom func(args map[string]any) []string
}

// MAXParallelReads 是一步里最多并行放入的无键调用数。
const MAXParallelReads = 8

// GlobalSlot 是无法归属到更窄分片的工作使用的槽名。
const GlobalSlot = " global"

var alwaysExclusiveCommands = map[string]struct{}{
	"apt": {}, "apt-get": {}, "brew": {}, "bun": {}, "cargo": {}, "chmod": {},
	"chown": {}, "composer": {}, "curl": {}, "docker": {}, "gem": {}, "git": {},
	"go": {}, "gradle": {}, "kubectl": {}, "ln": {}, "mv": {}, "npm": {}, "npx": {},
	"pacman": {}, "pip": {}, "pip3": {}, "pnpm": {}, "podman": {}, "rm": {},
	"rsync": {}, "sudo": {}, "systemctl": {}, "wget": {}, "yarn": {},
}

var conditionalExclusiveSubcommands = map[string]struct{}{
	"dotnet": {}, "gh": {}, "hub": {}, "mvn": {}, "nix": {}, "pnpm": {},
	"powershell": {}, "pwsh": {},
}

var writeCommandPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\brm\b`),
	regexp.MustCompile(`\bmv\b`),
	regexp.MustCompile(`\bcp\b`),
	regexp.MustCompile(`\bmkdir\b`),
	regexp.MustCompile(`\btouch\b`),
	regexp.MustCompile(`\bchmod\b`),
	regexp.MustCompile(`\bchown\b`),
	regexp.MustCompile(`\bln\b`),
	regexp.MustCompile(`\bsed\b[^|]*\bi\b`),
	regexp.MustCompile(`\btee\b`),
	regexp.MustCompile(`\btruncate\b`),
	regexp.MustCompile(`\bdd\b[^|]*\bof=`),
	regexp.MustCompile(`\bpatch\b`),
	regexp.MustCompile(`\bgit\b`),
	// 输出重定向同样是在写文件；前置字符组避免把算术里的 a > b 当成重定向，
	// 并放过 >( 进程替换。
	regexp.MustCompile(`(^|[^0-9<>])>{1,2}([^>]|$)`),
}

var commandSegmentPattern = regexp.MustCompile(`&&|\|\||;|\|`)
var firstWordPattern = regexp.MustCompile(`^[\w./-]+`)
var whitespacePattern = regexp.MustCompile(`\s+`)

func firstToken(command string) string {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		return ""
	}
	// 取任意复合段的第一段第一个词，`foo && git ...` 也能解析。
	segment := strings.TrimSpace(commandSegmentPattern.Split(trimmed, -1)[0])
	match := firstWordPattern.FindString(segment)
	if match == "" {
		return ""
	}
	parts := strings.Split(match, "/")
	return parts[len(parts)-1]
}

func isMutatingCommand(command string) bool {
	if strings.TrimSpace(command) == "" {
		return false
	}
	tokens := whitespacePattern.Split(command, -1)
	head := firstToken(command)
	if _, ok := alwaysExclusiveCommands[head]; ok {
		return true
	}
	if _, ok := conditionalExclusiveSubcommands[head]; ok {
		for _, token := range tokens {
			if token == "install" || token == "add" {
				return true
			}
		}
	}
	for _, pattern := range writeCommandPatterns {
		if pattern.MatchString(command) {
			return true
		}
	}
	return false
}

// ConcurrencyClaim 是一次工具调用解析后的执行槽。
type ConcurrencyClaim struct {
	Exclusive bool
	Keys      []string
}

var toolConcurrency = map[string]Concurrency{
	"Read":       {Kind: "shared"},
	"Search":     {Kind: "shared"},
	"Grep":       {Kind: "shared"},
	"List":       {Kind: "shared"},
	"Fetch":      {Kind: "shared"},
	"Diff":       {Kind: "shared"},
	"Skills":     {Kind: "shared"},
	"Status":     {Kind: "shared"},
	"ReadLints":  {Kind: "shared"},
	"LS":         {Kind: "shared"},
	"Write":      {Kind: "keyed", KeysFrom: keysFromPathArgument},
	"Edit":       {Kind: "keyed", KeysFrom: keysFromPathArgument},
	"MultiEdit":  {Kind: "keyed", KeysFrom: keysFromPathArgument},
	"ApplyPatch": {Kind: "keyed", KeysFrom: keysFromPathArgument},
	"Create":     {Kind: "keyed", KeysFrom: keysFromPathArgument},
	"Bash": {
		Kind: "keyed",
		// 修改型命令无法从路径推断影响面，退回全局独占槽；只读命令无写冲突，保持共享。
		KeysFrom: func(args map[string]any) []string {
			command := ""
			if value, ok := args["command"].(string); ok {
				command = value
			}
			if isMutatingCommand(command) {
				return nil
			}
			return []string{"shell:read"}
		},
	},
	"Subagent":    {Kind: "keyed", KeysFrom: subagentKeys},
	"Checklist":   {Kind: "exclusive"},
	"Exit":        {Kind: "exclusive"},
	"AskQuestion": {Kind: "exclusive"},
}

// TOOL_CONCURRENCY 暴露并发表（与 TS 同名导出的只读映射）。
var TOOL_CONCURRENCY = toolConcurrency

func pathKeys(rawPath any) []string {
	value, ok := rawPath.(string)
	if !ok || strings.TrimSpace(value) == "" {
		return nil
	}
	return []string{NormalizePathKey(value)}
}

// pathArgumentNames 是文件修改类工具表示目标路径的参数名。
// Write 用 filepath，Edit/MultiEdit 用 file_path；只认一种拼写会让键解析失败，
// 把所有写操作压到全局槽上，串行化无关文件的编辑。
var pathArgumentNames = []string{"path", "filepath", "file_path", "filePath"}

func keysFromPathArgument(args map[string]any) []string {
	for _, name := range pathArgumentNames {
		if keys := pathKeys(args[name]); len(keys) > 0 {
			return keys
		}
	}
	return nil
}

// subagentKeys 从子代理建议的 files 列表生成键；不重叠的并行，重叠的串行。
// 未声明 files 的子代理退回全局独占槽。
func subagentKeys(args map[string]any) []string {
	rawFiles, ok := args["files"]
	if !ok {
		return nil
	}
	switch files := rawFiles.(type) {
	case []any:
		keys := make([]string, 0, len(files))
		for _, raw := range files {
			if file, ok := raw.(string); ok {
				keys = append(keys, NormalizePathKey(file))
			}
		}
		return keys
	case []string:
		keys := make([]string, 0, len(files))
		for _, file := range files {
			keys = append(keys, NormalizePathKey(file))
		}
		return keys
	default:
		return nil
	}
}

// NormalizePathKey 把路径键规范化（去掉 . 与可消解 ..），使 `./src/a.ts`
// 与 `src/a.ts` 落到同一分片；绝对路径与相对路径保持区分。
func NormalizePathKey(rawPath string) string {
	isAbsolute := strings.HasPrefix(rawPath, "/")
	segments := make([]string, 0)
	for _, segment := range strings.Split(rawPath, "/") {
		if segment == "" || segment == "." {
			continue
		}
		if segment == ".." && len(segments) > 0 && segments[len(segments)-1] != ".." {
			segments = segments[:len(segments)-1]
			continue
		}
		segments = append(segments, segment)
	}
	joined := strings.Join(segments, "/")
	if isAbsolute {
		return "/" + joined
	}
	return joined
}

// ClaimForToolCall 解析一次工具调用应占用的执行槽。
func ClaimForToolCall(toolName string, args map[string]any) ConcurrencyClaim {
	spec, ok := toolConcurrency[toolName]
	if !ok {
		// 未知工具多为 MCP 工具：服务端常有隐藏状态，保守视为独占；
		// 但服务端标注只读（readOnlyHint）的已在 mcp 构建时登记为可共享。
		mcpSharedToolsMu.Lock()
		_, shared := mcpSharedTools[toolName]
		mcpSharedToolsMu.Unlock()
		if shared {
			return ConcurrencyClaim{Exclusive: false, Keys: nil}
		}
		return ConcurrencyClaim{Exclusive: true, Keys: nil}
	}
	if spec.Kind == "shared" {
		return ConcurrencyClaim{Exclusive: false, Keys: nil}
	}
	if spec.Kind == "exclusive" || spec.KeysFrom == nil {
		return ConcurrencyClaim{Exclusive: true, Keys: nil}
	}
	keys := spec.KeysFrom(args)
	if len(keys) == 0 {
		return ConcurrencyClaim{Exclusive: true, Keys: nil}
	}
	return ConcurrencyClaim{Exclusive: false, Keys: keys}
}
