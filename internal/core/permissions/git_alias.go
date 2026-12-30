// 识别效果由配置决定的 git 调用：别名、外部 git-<name> 程序或内联配置覆盖。
//
// 来源：core/permissions/gitAlias.ts
package permissions

import (
	"regexp"
	"strings"
)

// gitBuiltinSubcommands 是 git 自带的子命令；别名无法遮蔽它们，所以按名字本身判断。
var gitBuiltinSubcommands = map[string]struct{}{
	"add": {}, "am": {}, "annotate": {}, "apply": {}, "archive": {}, "backfill": {},
	"bisect": {}, "blame": {}, "branch": {}, "bugreport": {}, "bundle": {}, "cat-file": {},
	"check-attr": {}, "check-ignore": {}, "check-mailmap": {}, "check-ref-format": {},
	"checkout": {}, "checkout-index": {}, "cherry": {}, "cherry-pick": {}, "clean": {},
	"clone": {}, "column": {}, "commit": {}, "commit-graph": {}, "commit-tree": {},
	"config": {}, "count-objects": {}, "credential": {}, "credential-cache": {},
	"credential-store": {}, "describe": {}, "diagnose": {}, "diff": {}, "diff-files": {},
	"diff-index": {}, "diff-tree": {}, "difftool": {}, "fast-export": {}, "fast-import": {},
	"fetch": {}, "fetch-pack": {}, "fmt-merge-msg": {}, "for-each-ref": {},
	"for-each-repo": {}, "format-patch": {}, "fsck": {}, "fsck-objects": {}, "gc": {},
	"get-tar-commit-id": {}, "grep": {}, "hash-object": {}, "help": {}, "hook": {},
	"index-pack": {}, "init": {}, "init-db": {}, "interpret-trailers": {}, "log": {},
	"ls-files": {}, "ls-remote": {}, "ls-tree": {}, "mailinfo": {}, "mailsplit": {},
	"maintenance": {}, "merge": {}, "merge-base": {}, "merge-file": {}, "merge-index": {},
	"merge-ours": {}, "merge-recursive": {}, "merge-subtree": {}, "merge-tree": {},
	"mktag": {}, "mktree": {}, "multi-pack-index": {}, "mv": {}, "name-rev": {},
	"notes": {}, "pack-objects": {}, "pack-redundant": {}, "pack-refs": {}, "patch-id": {},
	"pickaxe": {}, "prune": {}, "prune-packed": {}, "pull": {}, "push": {}, "range-diff": {},
	"read-tree": {}, "rebase": {}, "receive-pack": {}, "reflog": {}, "remote": {},
	"repack": {}, "replace": {}, "rerere": {}, "reset": {}, "restore": {}, "rev-list": {},
	"rev-parse": {}, "revert": {}, "rm": {}, "scalar": {}, "send-pack": {}, "shortlog": {},
	"show": {}, "show-branch": {}, "show-index": {}, "show-ref": {}, "sparse-checkout": {},
	"stage": {}, "stash": {}, "status": {}, "stripspace": {}, "switch": {},
	"symbolic-ref": {}, "tag": {}, "unpack-file": {}, "unpack-objects": {},
	"update-index": {}, "update-ref": {}, "update-server-info": {}, "upload-archive": {},
	"upload-pack": {}, "var": {}, "verify-commit": {}, "verify-pack": {}, "verify-tag": {},
	"version": {}, "whatchanged": {}, "worktree": {}, "write-tree": {},
}

// commandConfigKey 匹配值为命令、钩子目录或另一配置文件的配置键。
var commandConfigKey = regexp.MustCompile(`(?i)^(alias\.|core\.(pager|fsmonitor|hookspath|sshcommand|gitproxy|askpass|editor)|credential(\..*)?\.helper|protocol\..*\.allow|include(if\..*)?\.path|pager\.|diff\.external|merge\..*\.driver|filter\..*\.(clean|smudge|process)|uploadpack\.packobjectshook|sequence\.editor|gpg(\..*)?\.program|signingkey)`)

// commandEnvName 匹配把配置文件、配置值或辅助命令交给 git 的环境变量。
var commandEnvName = regexp.MustCompile(`^GIT_(CONFIG(_COUNT|_KEY_\d+|_VALUE_\d+|_GLOBAL|_SYSTEM|_NOSYSTEM)?|EXTERNAL_DIFF|PAGER|SSH|SSH_COMMAND|ASKPASS|EDITOR|SEQUENCE_EDITOR|GIT_PROXY_COMMAND)$`)

// gitOptionsWithValue 是取值形式为下一个单词的全局 git 选项。
var gitOptionsWithValue = map[string]struct{}{
	"-C": {}, "--git-dir": {}, "--work-tree": {}, "--namespace": {}, "--exec-path": {}, "--super-prefix": {},
}

var (
	gitAssignmentPattern = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=`)
	gitExeSuffixPattern  = regexp.MustCompile(`(?i)\.exe$`)
	gitWordSplitPattern  = regexp.MustCompile(`[\s\t]+`)
	gitPathSplitPattern  = regexp.MustCompile(`[\\/]`)
)

func gitStripQuotes(word string) string {
	if strings.HasPrefix(word, `"`) || strings.HasPrefix(word, `'`) {
		word = word[1:]
	}
	if strings.HasSuffix(word, `"`) || strings.HasSuffix(word, `'`) {
		word = word[:len(word)-1]
	}
	return word
}

func gitProgramName(word string) string {
	parts := gitPathSplitPattern.Split(gitStripQuotes(word), -1)
	name := word
	if len(parts) > 0 {
		name = parts[len(parts)-1]
	}
	return strings.ToLower(gitExeSuffixPattern.ReplaceAllString(name, ""))
}

type leadingCommand struct {
	program    string
	args       []string
	commandEnv bool
}

// leadingGitCommand 找到片段真正启动的程序，穿透前置赋值与只透传参数的包装程序。
func leadingGitCommand(segment string) *leadingCommand {
	words := splitOnWhitespaceTabs(segment)

	index := 0
	commandEnv := false

	takeAssignments := func() {
		for index < len(words) {
			match := gitAssignmentPattern.FindStringSubmatch(words[index])
			if match == nil {
				return
			}
			if commandEnvName.MatchString(match[1]) {
				commandEnv = true
			}
			index++
		}
	}

	takeAssignments()
	for index < len(words) {
		program := gitProgramName(words[index])
		if program == "env" {
			index++
			for index < len(words) && strings.HasPrefix(words[index], "-") {
				// -u NAME 与 --unset NAME 把名字放在下一个单词。
				if words[index] == "-u" || words[index] == "--unset" {
					index += 2
				} else {
					index++
				}
			}
			takeAssignments()
			continue
		}
		if program == "command" || program == "exec" || program == "nohup" {
			index++
			for index < len(words) && strings.HasPrefix(words[index], "-") {
				// exec -a name 把名字放在下一个单词。
				if words[index] == "-a" {
					index += 2
				} else {
					index++
				}
			}
			takeAssignments()
			continue
		}
		if program == "timeout" || program == "nice" {
			index++
			for index < len(words) && strings.HasPrefix(words[index], "-") {
				switch words[index] {
				case "-k", "-s", "-n", "--signal", "--kill-after":
					index += 2
				default:
					index++
				}
			}
			if program == "timeout" && index < len(words) {
				index++
			}
			takeAssignments()
			continue
		}
		return &leadingCommand{program: program, args: append([]string(nil), words[index+1:]...), commandEnv: commandEnv}
	}
	return nil
}

func splitOnWhitespaceTabs(segment string) []string {
	fields := strings.FieldsFunc(strings.TrimSpace(segment), func(r rune) bool {
		return r == ' ' || r == '\t'
	})
	return fields
}

// GitSegmentShape 描述一个命令片段若是 git 调用时的形态。
type GitSegmentShape struct {
	// Subcommand 是子命令单词；没有子命令时为空。
	Subcommand string
	// ConfigDefined 为真表示效果由行外配置决定：别名、外部子命令、内联配置或环境变量。
	ConfigDefined bool
}

// ParseGitSegmentShape 返回片段的形态，非 git 调用返回 nil。
func ParseGitSegmentShape(segment string) *GitSegmentShape {
	leading := leadingGitCommand(segment)
	if leading == nil || leading.program != "git" {
		return nil
	}
	configDefined := leading.commandEnv
	args := leading.args
	for index := 0; index < len(args); index++ {
		arg := gitStripQuotes(args[index])
		if arg == "-c" || arg == "--config-env" {
			value := ""
			if index+1 < len(args) {
				value = args[index+1]
			}
			if commandConfigKey.MatchString(gitStripQuotes(value)) {
				configDefined = true
			}
			index++
			continue
		}
		if strings.HasPrefix(arg, "-c") && len(arg) > 2 {
			if commandConfigKey.MatchString(arg[2:]) {
				configDefined = true
			}
			continue
		}
		if strings.HasPrefix(arg, "--config-env=") {
			if commandConfigKey.MatchString(arg[len("--config-env="):]) {
				configDefined = true
			}
			continue
		}
		if _, ok := gitOptionsWithValue[arg]; ok {
			index++
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		subcommand := strings.ToLower(arg)
		_, builtin := gitBuiltinSubcommands[subcommand]
		return &GitSegmentShape{
			Subcommand:    subcommand,
			ConfigDefined: configDefined || !builtin,
		}
	}
	return &GitSegmentShape{ConfigDefined: configDefined}
}

// IsConfigDefinedGitSegment 报告单个片段是否为效果由配置决定的 git 调用。
func IsConfigDefinedGitSegment(segment string) bool {
	shape := ParseGitSegmentShape(segment)
	return shape != nil && shape.ConfigDefined
}
