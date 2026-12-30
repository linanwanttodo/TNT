// 破坏性命令识别：重写历史或删除文件的命令不能由允许规则或会话批准覆盖。
//
// 来源：core/permissions/destructiveCommands.ts
package permissions

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// DestructiveCommandNotice 是模型在破坏性命令碰到允许规则或会话批准时读到的说明。
const DestructiveCommandNotice = "This command destroys history or files the request did not name, so an allow rule or a session approval cannot answer for it. Approve this call to run it."

var (
	destructiveDestroyShortFlags = regexp.MustCompile(`^["']|["']$`)
	destructiveSplitWords        = regexp.MustCompile(`[\s\t]+`)
	destructiveShellVariable     = regexp.MustCompile(`^\$[{A-Za-z_]`)
	destructiveAssignment        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	destructiveExeSuffix         = regexp.MustCompile(`(?i)\.exe$`)
)

func destructiveStripQuotes(word string) string {
	if strings.HasPrefix(word, `"`) || strings.HasPrefix(word, `'`) {
		word = word[1:]
	}
	if strings.HasSuffix(word, `"`) || strings.HasSuffix(word, `'`) {
		word = word[:len(word)-1]
	}
	return word
}

func shortFlagHas(word, letter string) bool {
	return strings.HasPrefix(word, "-") &&
		!strings.HasPrefix(word, "--") &&
		len(word) > 1 &&
		strings.Contains(word[1:], letter)
}

func destructiveGitSubcommand(words []string) (string, []string, bool) {
	index := 0
	for index < len(words) {
		word := words[index]
		switch word {
		case "-C", "-c", "--git-dir", "--work-tree", "--namespace", "--exec-path":
			index += 2
			continue
		}
		if strings.HasPrefix(word, "-") {
			index++
			continue
		}
		return word, words[index+1:], true
	}
	return "", nil, false
}

func containsArg(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func isDestructiveGit(words []string) bool {
	subcommand, rest, ok := destructiveGitSubcommand(words)
	if !ok {
		return false
	}
	switch subcommand {
	case "reset":
		return containsArg(rest, "--hard")
	case "clean":
		for _, arg := range rest {
			if arg == "--dry-run" || shortFlagHas(arg, "n") {
				return false
			}
		}
		for _, arg := range rest {
			if arg == "--force" || shortFlagHas(arg, "f") {
				return true
			}
		}
		return false
	case "checkout":
		if containsArg(rest, "--") {
			return true
		}
		for _, arg := range rest {
			if arg == "-f" || arg == "--force" {
				return true
			}
		}
		for _, arg := range rest {
			if !strings.HasPrefix(arg, "-") && destructiveStripQuotes(arg) == "." {
				return true
			}
		}
		return false
	case "restore":
		stagedOnly := false
		worktree := false
		for _, arg := range rest {
			if arg == "--staged" || arg == "-S" {
				stagedOnly = true
			}
			if arg == "--worktree" || arg == "-W" {
				worktree = true
			}
		}
		return worktree || !stagedOnly
	case "branch":
		return containsArg(rest, "-D")
	case "stash":
		return len(rest) > 0 && (rest[0] == "drop" || rest[0] == "clear")
	case "push":
		for _, arg := range rest {
			if arg == "-f" || arg == "--force" || arg == "--force-with-lease" || strings.HasPrefix(arg, "--force-with-lease=") {
				return true
			}
		}
		return false
	case "filter-branch":
		return true
	case "reflog":
		return len(rest) > 0 && rest[0] == "expire"
	case "gc":
		for _, arg := range rest {
			if arg == "--prune" || arg == "--prune=now" {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func destructiveExpandHome(target string) string {
	if target == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return target
	}
	if strings.HasPrefix(target, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, target[2:])
		}
	}
	return target
}

func isDestructiveRm(args []string, boundary *WorkspaceBoundary) bool {
	recursive := false
	force := false
	targets := []string{}
	for _, raw := range args {
		if raw == "--" {
			continue
		}
		if strings.HasPrefix(raw, "--") {
			if raw == "--recursive" {
				recursive = true
			}
			if raw == "--force" {
				force = true
			}
			continue
		}
		if strings.HasPrefix(raw, "-") && len(raw) > 1 {
			if shortFlagHas(raw, "r") || shortFlagHas(raw, "R") {
				recursive = true
			}
			if shortFlagHas(raw, "f") {
				force = true
			}
			continue
		}
		targets = append(targets, destructiveStripQuotes(raw))
	}
	if !recursive || !force || len(targets) == 0 {
		return false
	}
	for _, target := range targets {
		if destructiveShellVariable.MatchString(target) {
			return true
		}
		resolved := resolvePathFrom(boundary.Root(), destructiveExpandHome(target))
		if resolved == boundary.Root() || !boundary.IsWithin(resolved, "") {
			return true
		}
	}
	return false
}

func destructiveSegment(segment string, boundary *WorkspaceBoundary) bool {
	words := destructiveSplitWords.Split(strings.TrimSpace(segment), -1)
	filtered := words[:0]
	for _, word := range words {
		if word != "" {
			filtered = append(filtered, word)
		}
	}
	words = filtered
	index := 0
	for index < len(words) && destructiveAssignment.MatchString(words[index]) {
		index++
	}
	if index >= len(words) {
		return false
	}
	program := strings.ToLower(destructiveExeSuffix.ReplaceAllString(filepath.Base(destructiveStripQuotes(words[index])), ""))
	args := words[index+1:]
	if program == "git" {
		return isDestructiveGit(args)
	}
	if program == "rm" {
		return isDestructiveRm(args, boundary)
	}
	return false
}

// IsDestructiveCommand 报告命令是否销毁历史或工作树状态。
func IsDestructiveCommand(command any, boundary *WorkspaceBoundary) bool {
	if boundary == nil {
		boundary = DefaultWorkspaceBoundary
	}
	text, ok := command.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return false
	}
	for _, segment := range CommandSegments(text) {
		if destructiveSegment(segment, boundary) {
			return true
		}
	}
	return false
}

// IsDestructiveCall 是带工具名的拼写，供批准缓存与策略门使用。
func IsDestructiveCall(toolName string, toolArgs any, boundary *WorkspaceBoundary) bool {
	if toolName != "Bash" {
		return false
	}
	args, _ := toolArgs.(map[string]any)
	if args == nil {
		return false
	}
	return IsDestructiveCommand(args["command"], boundary)
}
