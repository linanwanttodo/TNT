// 读文件后沿路径向上发现尚未进入上下文的项目指令文件：每目录按 agentFileNames
// 顺序取第一个（AGENTS.md 优先，CLAUDE.md 等兜底），按真实路径去重，
// symlink 指向同一文件的只注入一次。
package prompt

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

var (
	loadedInstructionsMu sync.Mutex
	loadedInstructions   = map[string]struct{}{}
)

func init() {
	tools.NearbyInstructionsProvider = NearbyInstructions
}

// InstructionRealPath 返回解析 symlink 后的真实路径，用作指令文件去重的键。
func InstructionRealPath(filePath string) string {
	if resolved, err := filepath.EvalSymlinks(filePath); err == nil {
		return resolved
	}
	if abs, err := filepath.Abs(filePath); err == nil {
		return abs
	}
	return filepath.Clean(filePath)
}

// ForgetLoadedInstructions 清空已加载指令文件的记录。
func ForgetLoadedInstructions() {
	loadedInstructionsMu.Lock()
	loadedInstructions = map[string]struct{}{}
	loadedInstructionsMu.Unlock()
}

func recordLoadedInstruction(filePath string) {
	loadedInstructionsMu.Lock()
	loadedInstructions[InstructionRealPath(filePath)] = struct{}{}
	loadedInstructionsMu.Unlock()
}

func claimInstruction(filePath string) bool {
	real := InstructionRealPath(filePath)
	loadedInstructionsMu.Lock()
	defer loadedInstructionsMu.Unlock()
	if _, seen := loadedInstructions[real]; seen {
		return false
	}
	loadedInstructions[real] = struct{}{}
	return true
}

// NearbyInstructions 沿 readFile 所在目录向上到项目根寻找尚未加载的指令文件，
// 返回可追加到 Read 结果后的文本；没有新文件时返回空串。
func NearbyInstructions(readFile string) string {
	real := InstructionRealPath(readFile)
	dir := filepath.Dir(real)
	root := ProjectRoot(dir)
	entries := make([]string, 0, 2)
	used := 0
	for _, directory := range directoriesRootToCwd(root, dir) {
		for _, name := range agentFileNames {
			file := filepath.Join(directory, name)
			stat, err := os.Stat(file)
			if err != nil || !stat.Mode().IsRegular() {
				continue
			}
			if InstructionRealPath(file) == real {
				break
			}
			body := LoadInstructionFile(file, root)
			if strings.TrimSpace(body) == "" {
				break
			}
			entry := "Rules from " + projectDocLabelFor(root, file) + ":\n" + body
			if used+len([]rune(entry)) > ProjectDocsMaxChars {
				return formatNearbyInstructions(entries)
			}
			if !claimInstruction(file) {
				break
			}
			entries = append(entries, entry)
			used += len([]rune(entry))
			break
		}
	}
	return formatNearbyInstructions(entries)
}

func formatNearbyInstructions(entries []string) string {
	if len(entries) == 0 {
		return ""
	}
	return "\n\nProject instructions found near this file (not yet in context):\n" +
		strings.Join(entries, "\n\n") + "\n"
}
