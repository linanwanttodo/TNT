// 项目指令文件发现：从项目根逐目录走到工作目录，每目录取一个文件，顺序稳定。
// 项目根是工作目录或其上级第一个带 .git 标记的目录，绝不越过它读取父项目规则。
//
// 来源：core/prompt/projectDocs.ts
package prompt

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ProjectDocSeparator 分隔相邻两份项目文档。
const ProjectDocSeparator = "--- project-doc ---"

// ProjectDocsMaxChars 是项目文档集合的总预算（进入缓存前缀）。
const ProjectDocsMaxChars = 32 * 1024

var agentFileNames = []string{
	"AGENTS.override.md",
	"AGENTS.md",
	".tnt/AGENTS.md",
	"AGENT.md",
	"CLAUDE.md",
	"CODEX.md",
}

// ProjectDoc 是一份项目指令文件。
type ProjectDoc struct {
	// Label 是相对项目根的路径，用正斜杠。
	Label string
	// Text 是带标签的正文（非首份时带分隔符）。
	Text string
}

// ProjectRoot 从 start 向上寻找带 .git 的目录；找不到时把 start 当成整个项目。
func ProjectRoot(startArgs ...string) string {
	start := ""
	if len(startArgs) > 0 {
		start = startArgs[0]
	}
	if start == "" {
		if cwd, err := os.Getwd(); err == nil {
			start = cwd
		}
	}
	resolved, err := filepath.Abs(start)
	if err != nil {
		resolved = filepath.Clean(start)
	}
	cursor := resolved
	for {
		if _, err := os.Stat(filepath.Join(cursor, ".git")); err == nil {
			return cursor
		}
		parent := filepath.Dir(cursor)
		if parent == cursor {
			return resolved
		}
		cursor = parent
	}
}

func directoriesRootToCwd(root, cwd string) []string {
	relative, err := filepath.Rel(root, cwd)
	if err != nil || relative == "." || relative == "" {
		return []string{root}
	}
	if strings.HasPrefix(relative, "..") || filepath.IsAbs(relative) {
		return []string{cwd}
	}
	directories := []string{root}
	cursor := root
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		cursor = filepath.Join(cursor, part)
		directories = append(directories, cursor)
	}
	return directories
}

// ProjectDocFiles 返回项目贡献的指令文件，根在前、工作目录在后；每目录至多一个文件。
func ProjectDocFiles(cwdArgs ...string) (root string, files []string) {
	cwd := ""
	if len(cwdArgs) > 0 {
		cwd = cwdArgs[0]
	}
	if cwd == "" {
		if current, err := os.Getwd(); err == nil {
			cwd = current
		}
	}
	root = ProjectRoot(cwd)
	files = make([]string, 0)
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		absCwd = filepath.Clean(cwd)
	}
	// symlink 指向同一文件的只收一次，否则同一份规则会在前缀里出现两遍。
	seen := make(map[string]struct{})
	for _, directory := range directoriesRootToCwd(root, absCwd) {
		for _, name := range agentFileNames {
			file := filepath.Join(directory, name)
			if stat, err := os.Stat(file); err == nil && stat.Mode().IsRegular() {
				real := InstructionRealPath(file)
				if _, dup := seen[real]; dup {
					break
				}
				seen[real] = struct{}{}
				files = append(files, file)
				break
			}
		}
	}
	return root, files
}

func projectDocLabelFor(root, file string) string {
	relative, err := filepath.Rel(root, file)
	if err != nil {
		return file
	}
	return strings.ReplaceAll(relative, string(filepath.Separator), "/")
}

func truncatedDocNote(label string, budget int) string {
	return fmt.Sprintf("\n\n[Truncated: project instructions stop at %s characters; %s was cut here and any later file is not shown.]",
		formatCommas(int64(budget)), label)
}

// LoadProjectDocs 按顺序读取发现的文件（展开 @include）并施加上限。
// 预算计入标签与分隔符，因为它们同样是计费字节。
func LoadProjectDocs(cwd string, maxCharsArgs ...int) []ProjectDoc {
	if cwd == "" {
		if current, err := os.Getwd(); err == nil {
			cwd = current
		}
	}
	maxChars := ProjectDocsMaxChars
	if len(maxCharsArgs) > 0 && maxCharsArgs[0] > 0 {
		maxChars = maxCharsArgs[0]
	}
	root, files := ProjectDocFiles(cwd)
	docs := make([]ProjectDoc, 0)
	used := 0

	for _, file := range files {
		label := projectDocLabelFor(root, file)
		header := "Rules from " + label + ":\n"
		separator := ""
		if len(docs) > 0 {
			separator = ProjectDocSeparator + "\n\n"
		}
		body := LoadInstructionFile(file, cwd)
		// 已经在提示词里的规则，读文件时不再作为附近指令重复注入。
		recordLoadedInstruction(file)
		entry := separator + header + body

		if used+len([]rune(entry)) <= maxChars {
			docs = append(docs, ProjectDoc{Label: label, Text: entry})
			used += len([]rune(entry))
			continue
		}

		room := maxChars - used - len([]rune(separator)) - len([]rune(header))
		kept := ""
		if room > 0 {
			runes := []rune(body)
			if len(runes) < room {
				room = len(runes)
			}
			kept = string(runes[:room])
		}
		docs = append(docs, ProjectDoc{
			Label: label,
			Text:  separator + header + kept + truncatedDocNote(label, maxChars),
		})
		break
	}

	return docs
}
