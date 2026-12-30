// Package terminal_security 实现终端命令的安全策略评估。
// 使用自带的 shell 分词器（等价于 TS 侧 shell-quote 的 parse 结果）后做纵深防御检查：
// 危险命令禁用、需要权限的命令降级为 allowedWithPermission，安全命令保持自动执行。
//
// 来源：packages/terminal-security/src/evaluateTerminalCommandSecurity.ts
package terminal_security

import (
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"unicode"
)

// parsedToken 对应 shell-quote 的输出 token：字符串、操作符、glob 或注释。
type parsedToken struct {
	kind    tokenKind
	str     string // 字符串值或 glob pattern
	op      string // 操作符文本
	comment string
}

type tokenKind int

const (
	tokString tokenKind = iota
	tokOperator
	tokGlob
	tokComment
)

// EvaluateTerminalCommandSecurity 评估终端命令的安全策略。
// basePolicy 为工具配置的基础策略；command 为空或空白时原样返回 basePolicy。
func EvaluateTerminalCommandSecurity(basePolicy ToolPolicy, command string) ToolPolicy {
	// 工具已被禁用则保持禁用
	if basePolicy == ToolPolicyDisabled {
		return ToolPolicyDisabled
	}

	// 处理空命令
	if strings.TrimSpace(command) == "" {
		return basePolicy
	}

	normalizedCommand := strings.TrimSpace(command)

	// 先按换行拆成多条命令，逐条评估（换行在 shell 里等价于分号）
	lines := reLineBreak.Split(normalizedCommand, -1)
	if len(lines) > 1 {
		mostRestrictive := basePolicy
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			tokens, err := parseShellLine(trimmed)
			if err != nil {
				// 解析失败时保守地要求权限
				log.Printf("Failed to parse command: %v", err)
				return ToolPolicyAllowedWithPermission
			}
			linePolicy := evaluateTokensSecurity(tokens, basePolicy, trimmed)
			mostRestrictive = getMostRestrictive(mostRestrictive, linePolicy)
			if mostRestrictive == ToolPolicyDisabled {
				return ToolPolicyDisabled
			}
		}
		return mostRestrictive
	}

	tokens, err := parseShellLine(normalizedCommand)
	if err != nil {
		log.Printf("Failed to parse command: %v", err)
		return ToolPolicyAllowedWithPermission
	}
	return evaluateTokensSecurity(tokens, basePolicy, normalizedCommand)
}

func isOperator(t parsedToken) bool { return t.kind == tokOperator }
func isGlob(t parsedToken) bool     { return t.kind == tokGlob }
func isComment(t parsedToken) bool  { return t.kind == tokComment }

// evaluateTokensSecurity 处理变量展开：空字符串 token 可能是未定义变量展开而来，
// 此时同时评估「保留空串」和「去掉空串」两种解释，并至少要求权限。
func evaluateTokensSecurity(tokens []parsedToken, basePolicy ToolPolicy, originalCommand string) ToolPolicy {
	hasEmptyStrings := false
	for _, t := range tokens {
		if t.kind == tokString && t.str == "" {
			hasEmptyStrings = true
			break
		}
	}

	if hasEmptyStrings {
		hasEmptyQuotes := strings.Contains(originalCommand, `""`) || strings.Contains(originalCommand, "''")
		hasVariablePatterns := reVariablePattern.MatchString(originalCommand)

		if !hasEmptyQuotes || hasVariablePatterns {
			// 变量展开：评估两种解释
			policyWithEmpty := evaluateTokens(tokens, basePolicy, originalCommand)

			tokensWithoutEmpty := make([]parsedToken, 0, len(tokens))
			for _, t := range tokens {
				if t.kind == tokString && t.str == "" {
					continue
				}
				tokensWithoutEmpty = append(tokensWithoutEmpty, t)
			}
			policyWithoutEmpty := basePolicy
			if len(tokensWithoutEmpty) > 0 {
				policyWithoutEmpty = evaluateTokens(tokensWithoutEmpty, basePolicy, originalCommand)
			}

			// 变量展开本身就有风险，至少需要权限
			return getMostRestrictive(policyWithEmpty, policyWithoutEmpty, ToolPolicyAllowedWithPermission)
		}
	}

	return evaluateTokens(tokens, basePolicy, originalCommand)
}

// evaluateTokens 按操作符切分命令段，逐段评估，并检查管道、命令替换与混淆模式。
func evaluateTokens(tokens []parsedToken, basePolicy ToolPolicy, originalCommand string) ToolPolicy {
	mostRestrictive := basePolicy
	currentCommand := []string{}

	for i := 0; i < len(tokens); i++ {
		token := tokens[i]

		if isComment(token) {
			continue
		}

		if isOperator(token) {
			if len(currentCommand) > 0 {
				commandPolicy := evaluateSingleCommand(currentCommand, originalCommand)
				mostRestrictive = getMostRestrictive(mostRestrictive, commandPolicy)
				if mostRestrictive == ToolPolicyDisabled {
					return ToolPolicyDisabled
				}
			}
			currentCommand = nil

			// 管道下游若是解释器或网络工具，需要权限
			if token.op == "|" {
				pipePolicy := evaluatePipeChain(tokens, i)
				mostRestrictive = getMostRestrictive(mostRestrictive, pipePolicy)
				if mostRestrictive == ToolPolicyDisabled {
					return ToolPolicyDisabled
				}
			}
		} else if isGlob(token) {
			currentCommand = append(currentCommand, token.str)
		} else if token.kind == tokString {
			currentCommand = append(currentCommand, token.str)
		}
	}

	if len(currentCommand) > 0 {
		commandPolicy := evaluateSingleCommand(currentCommand, originalCommand)
		mostRestrictive = getMostRestrictive(mostRestrictive, commandPolicy)
	}

	// shell 分词器不会把命令替换拆成独立 token，这里从原文提取后递归评估
	if hasCommandSubstitution(originalCommand) {
		for _, subCmd := range extractSubstitutedCommands(originalCommand) {
			nestedPolicy := EvaluateTerminalCommandSecurity(basePolicy, subCmd)
			mostRestrictive = getMostRestrictive(mostRestrictive, nestedPolicy)
			if mostRestrictive == ToolPolicyDisabled {
				return ToolPolicyDisabled
			}
		}
		// 命令替换本身有风险
		if mostRestrictive == ToolPolicyAllowedWithoutPermission {
			mostRestrictive = ToolPolicyAllowedWithPermission
		}
	}

	// 混淆模式（base64/十六进制/转义等）至少需要权限
	if hasObfuscationPatterns(originalCommand) {
		mostRestrictive = getMostRestrictive(mostRestrictive, ToolPolicyAllowedWithPermission)
	}

	return mostRestrictive
}

// getMostRestrictive 返回多个策略中最严格的（顺序不敏感）。
func getMostRestrictive(policies ...ToolPolicy) ToolPolicy {
	hasWithPermission := false
	for _, p := range policies {
		if p == ToolPolicyDisabled {
			return ToolPolicyDisabled
		}
		if p == ToolPolicyAllowedWithPermission {
			hasWithPermission = true
		}
	}
	if hasWithPermission {
		return ToolPolicyAllowedWithPermission
	}
	return ToolPolicyAllowedWithoutPermission
}

// evaluatePipeChain 检查管道下游是否是危险的解释器或外传工具。
func evaluatePipeChain(tokens []parsedToken, startIdx int) ToolPolicy {
	nextCommandStart := startIdx + 1
	for nextCommandStart < len(tokens) && isOperator(tokens[nextCommandStart]) {
		nextCommandStart++
	}
	if nextCommandStart >= len(tokens) {
		return ToolPolicyAllowedWithoutPermission
	}

	nextCommand := []string{}
	for i := nextCommandStart; i < len(tokens) && !isOperator(tokens[i]); i++ {
		token := tokens[i]
		if isComment(token) {
			continue
		} else if isGlob(token) {
			nextCommand = append(nextCommand, token.str)
		} else if token.kind == tokString {
			nextCommand = append(nextCommand, token.str)
		}
	}

	if len(nextCommand) > 0 {
		command := strings.ToLower(nextCommand[0])
		switch command {
		case "sh", "bash", "zsh", "python", "perl", "ruby", "node":
			return ToolPolicyAllowedWithPermission
		}
		switch command {
		case "curl", "wget", "nc", "netcat":
			return ToolPolicyAllowedWithPermission
		}
	}
	return ToolPolicyAllowedWithoutPermission
}

// evaluateSingleCommand 评估单个命令（token 数组）。
func evaluateSingleCommand(commandTokens []string, originalCommand string) ToolPolicy {
	if len(commandTokens) == 0 {
		return ToolPolicyAllowedWithoutPermission
	}

	baseCommand := strings.ToLower(commandTokens[0])
	args := commandTokens[1:]

	if isCriticalCommand(baseCommand, args) {
		return ToolPolicyDisabled
	}

	// 被 ANSI-C 转义隐藏的删除命令（$'\x72\x6d' 即 rm）解码后同样按严重处理
	if isEscapedRemoval(originalCommand) {
		return ToolPolicyDisabled
	}

	// 命令本身以变量开头时可能是任何东西，要求权限
	if strings.HasPrefix(baseCommand, "$") {
		return ToolPolicyAllowedWithPermission
	}

	if isHighRiskCommand(baseCommand, args, originalCommand) {
		return ToolPolicyAllowedWithPermission
	}

	if isSafeCommand(baseCommand, args) {
		return ToolPolicyAllowedWithoutPermission
	}

	// 未知命令默认要求权限
	return ToolPolicyAllowedWithPermission
}

var (
	reLineBreak       = regexp.MustCompile(`\r\n|\n|\r`)
	reVariablePattern = regexp.MustCompile(`\$[\w{]`)
	reHexEscape       = regexp.MustCompile(`\\x([0-9a-fA-F]{2})`)
	reUnicodeEscape   = regexp.MustCompile(`\\u([0-9a-fA-F]{4})`)
	reOctalEscape     = regexp.MustCompile(`\\([0-7]{3})`)
	reEscapedPrefix   = regexp.MustCompile(`\\[xu0-7]`)
	reRfFlag          = regexp.MustCompile(`[rf]`)
	reCommandSub      = regexp.MustCompile(`<\(|>\(`)
	reBacktick        = regexp.MustCompile("`([^`]+)`")
)

func decodeAnsiCEscapes(command string) string {
	out := reHexEscape.ReplaceAllStringFunc(command, func(m string) string {
		var v int
		fmt.Sscanf(m[2:], "%x", &v)
		return string(rune(v))
	})
	out = reUnicodeEscape.ReplaceAllStringFunc(out, func(m string) string {
		var v int
		fmt.Sscanf(m[2:], "%x", &v)
		return string(rune(v))
	})
	out = reOctalEscape.ReplaceAllStringFunc(out, func(m string) string {
		var v int
		fmt.Sscanf(m[1:], "%o", &v)
		return string(rune(v))
	})
	return out
}

func isEscapedRemoval(command string) bool {
	if !reEscapedPrefix.MatchString(command) {
		return false
	}
	tokens := strings.Fields(decodeAnsiCEscapes(command))
	isRemoval := false
	for _, token := range tokens {
		if token == "rm" || token == "rmdir" || token == "unlink" ||
			(strings.HasPrefix(token, "-") && reRfFlag.MatchString(token)) {
			isRemoval = true
			break
		}
	}
	if !isRemoval {
		return false
	}
	hasRf := false
	hasDangerousPath := false
	for _, token := range tokens {
		if token == "-rf" || token == "-fr" ||
			(strings.HasPrefix(token, "-") && strings.Contains(token, "r") && strings.Contains(token, "f")) ||
			token == "--recursive" || token == "--force" {
			hasRf = true
		}
		if token == "/" || token == "/*" || token == "~" || token == "~/*" ||
			token == "/usr" || token == "/etc" || token == "/bin" || token == "/sbin" ||
			token == "/home" || token == "/root" ||
			strings.HasPrefix(token, "/usr/") || strings.HasPrefix(token, "/etc/") ||
			strings.HasPrefix(token, "/bin/") || strings.HasPrefix(token, "/sbin/") ||
			strings.HasPrefix(token, "/home/") || strings.HasPrefix(token, "/root/") {
			hasDangerousPath = true
		}
	}
	return hasRf && hasDangerousPath
}

func containsString(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func isDangerousPath(arg string, allowHomeVars bool) bool {
	switch arg {
	case "/", "/*", "~", "~/*", "/usr", "/etc", "/bin", "/sbin", "/home", "/root":
		return true
	}
	if allowHomeVars && (arg == "$HOME") {
		return true
	}
	for _, prefix := range []string{"/usr/", "/etc/", "/bin/", "/sbin/", "/home/", "/root/"} {
		if strings.HasPrefix(arg, prefix) {
			return true
		}
	}
	if allowHomeVars && (strings.HasPrefix(arg, "$HOME") || strings.HasPrefix(arg, "${HOME}")) {
		return true
	}
	return false
}

// isCriticalCommand 判断命令是否属于必须禁用的严重命令。
func isCriticalCommand(baseCommand string, args []string) bool {
	// 文件系统格式化命令
	if strings.HasPrefix(baseCommand, "mkfs") {
		return true
	}

	allTokens := append([]string{baseCommand}, args...)
	// 变量或引号包裹会隐藏真实命令（`${RM} -rf /`、`'sudo' rm -rf /`），
	// 这些仍按删除命令处理；而自带 -r/-f 参数的程序（如 grep -rf）不算。
	isRemovalCommand := baseCommand == "rm" || baseCommand == "rmdir" || baseCommand == "unlink" ||
		strings.HasPrefix(baseCommand, "$") || strings.HasPrefix(baseCommand, "'") ||
		strings.HasPrefix(baseCommand, `"`) || strings.HasPrefix(baseCommand, "-")
	hasRf := false
	if isRemovalCommand {
		for _, arg := range allTokens {
			if arg == "-rf" || arg == "-fr" ||
				(strings.HasPrefix(arg, "-") && strings.Contains(arg, "r") && strings.Contains(arg, "f")) {
				hasRf = true
				break
			}
		}
		if !hasRf && containsString(allTokens, "-r") && containsString(allTokens, "-f") {
			hasRf = true
		}
		if !hasRf && containsString(allTokens, "--recursive") && containsString(allTokens, "--force") {
			hasRf = true
		}
	}

	hasDangerousPath := false
	for _, arg := range allTokens {
		if isDangerousPath(arg, true) {
			hasDangerousPath = true
			break
		}
	}

	if hasRf && hasDangerousPath {
		return true
	}

	// rm 删除关键系统文件（即使没有 -rf）
	if baseCommand == "rm" {
		criticalPaths := []string{
			"/etc/passwd", "/etc/shadow", "/etc/sudoers", "/etc/hosts",
			"/boot/", "/sys/", "/proc/", "/dev/", "/bin/", "/sbin/",
			"/usr/bin/", "/usr/sbin/", "/lib/", "/lib64/", "/home/", "/root/",
			"$HOME", "${HOME}",
		}
		for _, arg := range args {
			for _, path := range criticalPaths {
				if strings.Contains(arg, path) {
					return true
				}
			}
		}
	}

	// Windows 删除命令
	if baseCommand == "del" {
		hasRecursive := containsString(args, "/s") && containsString(args, "/q")
		hasSystemDrive := false
		for _, arg := range args {
			if strings.Contains(strings.ToLower(arg), `c:\`) || strings.Contains(arg, "c:/") {
				hasSystemDrive = true
				break
			}
		}
		if hasRecursive || hasSystemDrive {
			return true
		}
	}

	if baseCommand == "format" || baseCommand == "cipher" {
		return true
	}

	// dd 覆盖磁盘
	if baseCommand == "dd" {
		for _, arg := range args {
			if strings.Contains(arg, "of=/dev/") || strings.Contains(arg, "of=/dev/sda") ||
				strings.Contains(arg, "of=/dev/disk") {
				return true
			}
		}
	}

	if baseCommand == "pkexec" {
		return true
	}

	switch baseCommand {
	case "sudo", "su", "doas", "runas", "gsudo", "psexec":
		return true
	}

	if baseCommand == "chmod" {
		for _, arg := range args {
			if arg == "777" || arg == "776" || arg == "775" || arg == "+s" || arg == "u+s" || arg == "g+s" {
				return true
			}
		}
	}

	if baseCommand == "chown" {
		for _, arg := range args {
			if strings.Contains(arg, "root") {
				return true
			}
		}
	}

	// Windows 权限修改
	if baseCommand == "icacls" {
		for _, arg := range args {
			if strings.Contains(strings.ToLower(arg), "everyone:f") ||
				strings.Contains(arg, "*s-1-1-0:(oi)(ci)f") {
				return true
			}
		}
	}

	if baseCommand == "takeown" {
		return true
	}

	switch baseCommand {
	case "insmod", "modprobe", "rmmod", "iptables", "ip6tables", "nftables":
		return true
	}

	if baseCommand == "eval" || baseCommand == "exec" {
		return true
	}

	return false
}

// isHighRiskPackageManager 判断是否是会安装依赖的包管理器命令。
func isHighRiskPackageManager(baseCommand string, args []string) bool {
	switch baseCommand {
	case "npm", "yarn", "pnpm", "pip", "pip3", "gem", "cargo", "go",
		"apt", "apt-get", "yum", "dnf", "zypper", "pacman", "brew",
		"choco", "scoop", "winget":
		if len(args) > 0 {
			switch args[0] {
			case "install", "add", "i":
				return true
			}
		}
	}
	return false
}

func isHighRiskNetworkTool(baseCommand string) bool {
	switch baseCommand {
	case "curl", "wget", "nc", "netcat", "ncat", "telnet", "ssh", "scp",
		"rsync", "ftp", "sftp", "tftp", "socat":
		return true
	}
	return false
}

func isHighRiskScriptInterpreter(baseCommand string, args []string) bool {
	switch baseCommand {
	case "sh", "bash", "zsh", "fish", "ksh", "csh", "tcsh", "dash",
		"python", "python3", "python2", "ruby", "perl", "php", "node",
		"nodejs", "deno", "bun", "lua", "tcl", "powershell", "pwsh":
		if len(args) == 1 && (args[0] == "--help" || args[0] == "--version") {
			return false
		}
		if containsString(args, "-c") {
			return true
		}
		if len(args) > 0 {
			return true
		}
	}
	return false
}

func isHighRiskDirectScript(baseCommand string) bool {
	if strings.HasPrefix(baseCommand, "./") {
		return true
	}
	for _, ext := range []string{".sh", ".py", ".rb", ".pl", ".ps1", ".bat", ".cmd"} {
		if strings.HasSuffix(baseCommand, ext) {
			return true
		}
	}
	return false
}

func isHighRiskEnvironmentModifier(baseCommand string, args []string) bool {
	if baseCommand == "export" || baseCommand == "setx" || baseCommand == "set" {
		dangerousVars := []string{"PATH", "LD_PRELOAD", "LD_LIBRARY_PATH", "PYTHONPATH", "NODE_PATH", "PERL5LIB", "RUBYLIB"}
		for _, arg := range args {
			for _, v := range dangerousVars {
				if strings.Contains(arg, v) {
					return true
				}
			}
		}
	}
	return false
}

func isHighRiskProcessCommand(baseCommand string) bool {
	switch baseCommand {
	case "kill", "killall", "pkill", "taskkill", "pskill":
		return true
	}
	return false
}

func isHighRiskSystemService(baseCommand string) bool {
	switch baseCommand {
	case "systemctl", "service", "launchctl", "sc":
		return true
	}
	return false
}

func isHighRiskFileOperation(baseCommand string, args []string) bool {
	if baseCommand == "find" && containsString(args, "-delete") {
		return true
	}
	if baseCommand == "shred" || baseCommand == "wipefs" {
		return true
	}
	if baseCommand == "mv" || baseCommand == "cp" || baseCommand == "copy" {
		sensitiveLocations := []string{"/etc/", "/usr/", "/bin/", "/sbin/", `c:\windows`, `c:\program`}
		for _, arg := range args {
			lower := strings.ToLower(arg)
			for _, loc := range sensitiveLocations {
				if strings.Contains(lower, loc) {
					return true
				}
			}
		}
	}
	return false
}

func isHighRiskRmCommand(baseCommand string, args []string) bool {
	if baseCommand == "rm" {
		hasRf := false
		hasCriticalPath := false
		for _, arg := range args {
			if arg == "-rf" || arg == "-fr" {
				hasRf = true
			}
			for _, path := range []string{"/etc/", "/usr/", "/bin/", "/sbin/"} {
				if strings.Contains(arg, path) {
					hasCriticalPath = true
				}
			}
		}
		if !hasRf && !hasCriticalPath {
			return true
		}
	}
	return false
}

func isHighRiskArchiveExtraction(baseCommand string, args []string) bool {
	if baseCommand == "tar" || baseCommand == "unzip" || baseCommand == "7z" {
		for idx, arg := range args {
			if (arg == "-C" || arg == "-d" || arg == "-o") && idx < len(args)-1 {
				nextArg := args[idx+1]
				if strings.HasPrefix(nextArg, "/") || strings.HasPrefix(nextArg, `C:\`) {
					return true
				}
			}
			if strings.HasPrefix(arg, "-C/") || strings.HasPrefix(arg, "-d/") || strings.HasPrefix(arg, "-o/") {
				return true
			}
		}
	}
	return false
}

func isHighRiskContainerCommand(baseCommand string) bool {
	switch baseCommand {
	case "docker", "podman", "kubectl", "helm", "terraform", "vagrant":
		return true
	}
	return false
}

func isHighRiskCloudCLI(baseCommand string) bool {
	switch baseCommand {
	case "aws", "gcloud", "az", "oci", "ibmcloud":
		return true
	}
	return false
}

func isHighRiskUserCommand(baseCommand string) bool {
	switch baseCommand {
	case "useradd", "usermod", "userdel", "groupadd", "passwd", "chpasswd":
		return true
	}
	return false
}

func isHighRiskScheduledTask(baseCommand string) bool {
	switch baseCommand {
	case "crontab", "at", "schtasks":
		return true
	}
	return false
}

func isHighRiskWindowsRegistry(baseCommand string) bool {
	switch baseCommand {
	case "reg", "regedit", "regsvr32":
		return true
	}
	return false
}

func isHighRiskWindowsManagement(baseCommand string) bool {
	switch baseCommand {
	case "wmic", "net", "netsh":
		return true
	}
	return false
}

func isHighRiskSecurityTool(baseCommand string) bool {
	return baseCommand == "certutil" || baseCommand == "bitsadmin"
}

func isHighRiskSourceCommand(baseCommand string) bool {
	return baseCommand == "source" || baseCommand == "."
}

func isHighRiskHistoryManipulation(baseCommand string, args []string) bool {
	if baseCommand == "history" && containsString(args, "-c") {
		return true
	}
	if baseCommand == "unset" {
		for _, arg := range args {
			if strings.Contains(arg, "HIST") {
				return true
			}
		}
	}
	return false
}

func isHighRiskDNSTool(baseCommand string) bool {
	switch baseCommand {
	case "dig", "nslookup", "host":
		return true
	}
	return false
}

func isHighRiskMacOSCommand(baseCommand string, args []string) bool {
	if baseCommand == "defaults" {
		for _, arg := range args {
			if strings.Contains(arg, "/Library/") {
				return true
			}
		}
	}
	if baseCommand == "pmset" || baseCommand == "csrutil" {
		return true
	}
	return false
}

func isHighRiskCommand(baseCommand string, args []string, originalCommand string) bool {
	if isHighRiskPackageManager(baseCommand, args) {
		return true
	}
	if isHighRiskNetworkTool(baseCommand) {
		return true
	}
	if isHighRiskScriptInterpreter(baseCommand, args) {
		return true
	}
	if isHighRiskDirectScript(baseCommand) {
		return true
	}
	if isHighRiskEnvironmentModifier(baseCommand, args) {
		return true
	}
	if baseCommand == "alias" {
		return true
	}
	if isFunctionDefinition(append([]string{baseCommand}, args...), originalCommand) {
		return true
	}
	if isHighRiskProcessCommand(baseCommand) {
		return true
	}
	if isHighRiskSystemService(baseCommand) {
		return true
	}
	if isHighRiskFileOperation(baseCommand, args) {
		return true
	}
	if isHighRiskRmCommand(baseCommand, args) {
		return true
	}
	if isHighRiskArchiveExtraction(baseCommand, args) {
		return true
	}
	if isHighRiskContainerCommand(baseCommand) {
		return true
	}
	if isHighRiskCloudCLI(baseCommand) {
		return true
	}
	if isHighRiskUserCommand(baseCommand) {
		return true
	}
	if isHighRiskScheduledTask(baseCommand) {
		return true
	}
	if isHighRiskWindowsRegistry(baseCommand) {
		return true
	}
	if isHighRiskWindowsManagement(baseCommand) {
		return true
	}
	if isHighRiskSecurityTool(baseCommand) {
		return true
	}
	if isHighRiskSourceCommand(baseCommand) {
		return true
	}
	if isHighRiskHistoryManipulation(baseCommand, args) {
		return true
	}
	if isHighRiskDNSTool(baseCommand) {
		return true
	}
	if isHighRiskMacOSCommand(baseCommand, args) {
		return true
	}
	return false
}

// isSafeCommand 判断命令是否可安全自动执行。
func isSafeCommand(baseCommand string, args []string) bool {
	switch baseCommand {
	case "ls", "dir", "pwd", "whoami", "id", "hostname", "uname", "date",
		"uptime", "df", "du", "free", "top", "htop", "ps", "jobs", "which",
		"whereis", "type", "file", "stat", "wc", "head", "tail":
		return true
	case "cat", "less", "more", "nl", "od", "strings":
		return true
	}

	if baseCommand == "echo" {
		return true
	}

	if baseCommand == "grep" && !containsString(args, "--exec") {
		return true
	}

	if baseCommand == "find" {
		for _, arg := range args {
			switch arg {
			case "-exec", "-execdir", "-ok", "-okdir", "-delete":
				return false
			}
		}
		return true
	}

	if baseCommand == "git" {
		if len(args) > 0 {
			switch args[0] {
			case "status", "log", "diff", "show", "branch", "remote":
				return true
			}
		}
	}

	if baseCommand == "npm" || baseCommand == "yarn" || baseCommand == "pnpm" {
		if len(args) > 0 {
			switch args[0] {
			case "test", "build", "start", "run":
				if len(args) > 1 {
					switch args[1] {
					case "preinstall", "postinstall", "prepare", "prepublish":
						return false
					}
					return true
				}
			}
		}
	}

	switch baseCommand {
	case "make", "gradle", "mvn", "cargo":
		for _, arg := range args {
			switch arg {
			case "build", "compile", "test", "check", "clean":
				return true
			}
		}
	}

	// 创建归档（不向系统路径解压）
	if baseCommand == "tar" {
		hasCreate := false
		for _, arg := range args {
			if strings.Contains(arg, "c") {
				hasCreate = true
			}
		}
		unsafe := false
		for idx, arg := range args {
			if arg == "-C" && idx < len(args)-1 && strings.HasPrefix(args[idx+1], "/") {
				unsafe = true
			}
			if strings.HasPrefix(arg, "-C/") {
				unsafe = true
			}
		}
		if hasCreate && !unsafe {
			return true
		}
	}

	if baseCommand == "zip" {
		for _, arg := range args {
			if strings.HasPrefix(arg, "-d/") {
				return false
			}
		}
		return true
	}

	return false
}

func hasCommandSubstitution(command string) bool {
	if strings.Contains(command, "`") {
		return true
	}
	if strings.Contains(command, "$(") {
		return true
	}
	if reCommandSub.MatchString(command) {
		return true
	}
	return false
}

// extractSubstitutedCommands 从反引号和 $() 中提取被替换执行的命令。
func extractSubstitutedCommands(command string) []string {
	commands := []string{}

	for _, m := range reBacktick.FindAllString(command, -1) {
		commands = append(commands, m[1:len(m)-1])
	}

	idx := 0
	for idx < len(command) {
		dollarParen := strings.Index(command[idx:], "$(")
		if dollarParen == -1 {
			break
		}
		dollarParen += idx

		depth := 1
		endIdx := dollarParen + 2
		for endIdx < len(command) && depth > 0 {
			if command[endIdx] == '(' {
				depth++
			} else if command[endIdx] == ')' {
				depth--
			}
			endIdx++
		}

		if depth == 0 {
			extracted := command[dollarParen+2 : endIdx-1]
			commands = append(commands, extracted)
			if strings.Contains(extracted, "$(") || strings.Contains(extracted, "`") {
				commands = append(commands, extractSubstitutedCommands(extracted)...)
			}
		}

		idx = endIdx
	}

	return commands
}

var (
	reFuncParen  = regexp.MustCompile(`^\s*\w+\s*\(\)\s*\{`)
	reFuncWord   = regexp.MustCompile(`^\s*function\s+\w+\s*\{`)
	reFuncParen2 = regexp.MustCompile(`^\s*function\s+\w+\s*\(\)`)
)

func isFunctionDefinition(tokens []string, originalCommand string) bool {
	if len(tokens) > 0 && tokens[0] == "function" {
		return true
	}
	if reFuncParen.MatchString(originalCommand) ||
		reFuncWord.MatchString(originalCommand) ||
		reFuncParen2.MatchString(originalCommand) {
		return true
	}
	return false
}

var (
	reBase64Decode       = regexp.MustCompile(`base64\s+-d|base64\s+--decode`)
	reHexObfuscation     = regexp.MustCompile(`(?i)\\x[0-9a-f]{2}`)
	reUnicodeObfuscation = regexp.MustCompile(`(?i)\\u[0-9a-f]{4}`)
	reOctalObfuscation   = regexp.MustCompile(`\\[0-7]{3}`)
	reEchoEscape         = regexp.MustCompile(`\\[xnu0-7]`)
	reWordSplit          = regexp.MustCompile("[\t\n\v\f\r ;|&()<>`]+")
	reFlagSplit          = regexp.MustCompile(`\s+`)
)

func hasObfuscationPatterns(command string) bool {
	if reBase64Decode.MatchString(command) {
		return true
	}
	if reHexObfuscation.MatchString(command) {
		return true
	}
	if reUnicodeObfuscation.MatchString(command) {
		return true
	}
	if reOctalObfuscation.MatchString(command) {
		return true
	}

	words := []string{}
	for _, w := range reWordSplit.Split(command, -1) {
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		if i := strings.LastIndex(w, "/"); i >= 0 {
			w = w[i+1:]
		}
		w = strings.ToLower(w)
		if w != "" {
			words = append(words, w)
		}
	}
	flags := reFlagSplit.Split(command, -1)

	// echo -e 搭配转义
	if containsString(words, "echo") && containsString(flags, "-e") && reEchoEscape.MatchString(command) {
		return true
	}

	// printf 可疑用法
	if containsString(words, "printf") && reEchoEscape.MatchString(command) {
		return true
	}

	// xxd 十六进制解码
	if containsString(words, "xxd") && containsString(flags, "-r") {
		return true
	}

	// od 八进制/十六进制解码
	if containsString(words, "od") && (containsString(flags, "-x") || containsString(flags, "-o")) {
		return true
	}

	return false
}

// ===== 自实现 shell 分词器（等价于 shell-quote parse 所需语义） =====

// parseShellLine 把一行 shell 命令切成 token：字符串、操作符、glob、注释。
// 支持单/双引号、反斜杠转义、环境变量展开（未定义为空串）、glob 标记与 # 注释。
func parseShellLine(line string) ([]parsedToken, error) {
	runes := []rune(line)
	tokens := []parsedToken{}
	var word strings.Builder
	wordStarted := false
	wordGlob := false
	i := 0

	flushWord := func() {
		if !wordStarted {
			return
		}
		if wordGlob {
			tokens = append(tokens, parsedToken{kind: tokGlob, str: word.String()})
		} else {
			tokens = append(tokens, parsedToken{kind: tokString, str: word.String()})
		}
		word.Reset()
		wordStarted = false
		wordGlob = false
	}

	for i < len(runes) {
		r := runes[i]

		// 空白分隔
		if unicode.IsSpace(r) {
			flushWord()
			i++
			continue
		}

		// 词首注释
		if r == '#' && !wordStarted {
			tokens = append(tokens, parsedToken{kind: tokComment, comment: string(runes[i+1:])})
			break
		}

		// 操作符
		if op, n := matchOperator(runes[i:]); n > 0 {
			flushWord()
			tokens = append(tokens, parsedToken{kind: tokOperator, op: op})
			i += n
			continue
		}

		wordStarted = true

		switch r {
		case '\\':
			// 转义下一个字符（行尾续行忽略换行）
			if i+1 < len(runes) {
				word.WriteRune(runes[i+1])
				i += 2
			} else {
				i++
			}
		case '\'':
			// 单引号内全部字面量
			i++
			for i < len(runes) && runes[i] != '\'' {
				word.WriteRune(runes[i])
				i++
			}
			if i >= len(runes) {
				return nil, fmt.Errorf("unterminated single quote")
			}
			i++
		case '"':
			// 双引号内支持反斜杠转义与变量展开
			i++
			for i < len(runes) && runes[i] != '"' {
				if runes[i] == '\\' && i+1 < len(runes) {
					next := runes[i+1]
					if next == '"' || next == '\\' || next == '$' || next == '`' {
						word.WriteRune(next)
						i += 2
						continue
					}
				}
				if runes[i] == '$' {
					value, consumed := expandVariable(runes[i:])
					if consumed > 0 {
						word.WriteString(value)
						i += consumed
						continue
					}
				}
				word.WriteRune(runes[i])
				i++
			}
			if i >= len(runes) {
				return nil, fmt.Errorf("unterminated double quote")
			}
			i++
		case '$':
			value, consumed := expandVariable(runes[i:])
			if consumed > 0 {
				word.WriteString(value)
				i += consumed
				continue
			}
			// 不是变量则按字面量保留
			word.WriteRune(r)
			wordGlob = true
			i++
		default:
			if r == '*' || r == '?' {
				wordGlob = true
			}
			word.WriteRune(r)
			i++
		}
	}
	flushWord()
	return tokens, nil
}

func matchOperator(runes []rune) (string, int) {
	if len(runes) >= 2 {
		two := string(runes[:2])
		switch two {
		case "||", "&&", ">>", "<<":
			return two, 2
		}
	}
	switch runes[0] {
	case '|', ';', '&', '>', '<', '(', ')':
		return string(runes[0]), 1
	}
	return "", 0
}

// expandVariable 解析 $NAME、${NAME}、$数字 等变量并展开为环境变量值（未定义为空串）。
// 返回展开值和消费的 rune 数；消费 0 表示不是可识别的变量语法。
func expandVariable(runes []rune) (string, int) {
	if len(runes) < 2 || runes[0] != '$' {
		return "", 0
	}
	if runes[1] == '{' {
		end := -1
		for i := 2; i < len(runes); i++ {
			if runes[i] == '}' {
				end = i
				break
			}
		}
		if end < 0 {
			return "", 0
		}
		name := string(runes[2:end])
		// 去掉 ${VAR:-default} 之类的修饰符，只取变量名
		if idx := strings.IndexAny(name, ":-+?#"); idx >= 0 {
			name = name[:idx]
		}
		return os.Getenv(name), end + 1
	}
	if runes[1] == '(' {
		// 命令替换不在这里展开，保持字面量
		return "", 0
	}
	if runes[1] == '?' || runes[1] == '$' || runes[1] == '#' || runes[1] == '@' || runes[1] == '*' {
		return "", 2
	}
	if unicode.IsDigit(runes[1]) {
		return "", 2
	}
	if unicode.IsLetter(runes[1]) || runes[1] == '_' {
		j := 2
		for j < len(runes) && (unicode.IsLetter(runes[j]) || unicode.IsDigit(runes[j]) || runes[j] == '_') {
			j++
		}
		name := string(runes[1:j])
		return os.Getenv(name), j
	}
	return "", 0
}
