// 危险命令前缀：解释器、包运行器、shell 或包装程序开头的允许规则不能回答任意代码。
//
// 来源：core/permissions/dangerousCommandPrefixes.ts
package permissions

import (
	"regexp"
	"strings"
)

// DangerousAllowPrefixes 是让允许规则失效的起始词组合。
var DangerousAllowPrefixes = [][]string{
	{"python"}, {"python2"}, {"python3"}, {"node"}, {"nodejs"}, {"deno"}, {"bun"}, {"tsx"}, {"ts-node"},
	{"ruby"}, {"perl"}, {"php"}, {"lua"}, {"Rscript"},
	{"awk"}, {"gawk"}, {"mawk"}, {"nawk"},

	{"npx"}, {"bunx"}, {"pnpm", "dlx"}, {"yarn", "dlx"}, {"pipx", "run"}, {"uvx"},
	{"npm", "run"}, {"pnpm", "run"}, {"yarn", "run"}, {"bun", "run"},
	{"npm", "exec"}, {"pnpm", "exec"}, {"yarn", "exec"}, {"bun", "x"},

	{"bash"}, {"sh"}, {"zsh"}, {"fish"}, {"dash"}, {"ksh"}, {"csh"}, {"tcsh"},
	{"powershell"}, {"pwsh"}, {"cmd"}, {"eval"}, {"exec"}, {"env"}, {"xargs"},
	{"command"}, {"nohup"}, {"timeout"}, {"watch"}, {"script"}, {"busybox"},

	{"ssh"}, {"scp"}, {"sftp"}, {"rsync"}, {"sudo"}, {"su"}, {"doas"}, {"pkexec"},
	{"runas"}, {"curl"}, {"wget"}, {"nc"}, {"netcat"},
}

var (
	dangerousSplitPattern   = regexp.MustCompile(`[\s\t]+`)
	dangerousProgramSlashes = regexp.MustCompile(`[\\/]`)
	dangerousExePattern     = regexp.MustCompile(`(?i)\.exe$`)
)

func dangerousLeadingWords(segment string) []string {
	words := dangerousSplitPattern.Split(strings.TrimSpace(segment), -1)
	index := 0
	for index < len(words) && destructiveAssignment.MatchString(words[index]) {
		index++
	}
	if index >= len(words) {
		return nil
	}
	parts := dangerousProgramSlashes.Split(words[index], -1)
	program := words[index]
	if len(parts) > 0 {
		program = parts[len(parts)-1]
	}
	program = strings.Trim(program, `"'`)
	program = dangerousExePattern.ReplaceAllString(program, "")
	return append([]string{program}, words[index+1:]...)
}

func isDangerousPrefix(words []string) bool {
	for _, prefix := range DangerousAllowPrefixes {
		if len(prefix) > len(words) {
			continue
		}
		match := true
		for i, word := range prefix {
			if words[i] != word {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// HasDangerousAllowPrefix 报告命令是否有任一分段以可运行任意代码的词开头。
func HasDangerousAllowPrefix(command any) bool {
	text, ok := command.(string)
	if !ok {
		return false
	}
	for _, segment := range CommandSegments(text) {
		words := dangerousLeadingWords(segment)
		if len(words) > 0 && isDangerousPrefix(words) {
			return true
		}
	}
	return false
}
