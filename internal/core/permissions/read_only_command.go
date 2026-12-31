// 识别只读 shell 命令：plan 模式据此只放行不会写入的命令。
//
// 来源：core/permissions/readOnlyCommand.ts
package permissions

import (
	"path/filepath"
	"regexp"
	"strings"
)

var readOnlyCommands = map[string]struct{}{
	"base64": {}, "cat": {}, "cloc": {}, "cut": {}, "date": {}, "df": {}, "diff": {},
	"du": {}, "echo": {}, "fd": {}, "file": {}, "find": {}, "grep": {}, "head": {},
	"hostname": {}, "id": {}, "jq": {}, "ls": {}, "md5sum": {}, "printenv": {},
	"printf": {}, "pwd": {}, "rg": {}, "sed": {}, "sha256sum": {}, "sort": {},
	"stat": {}, "tail": {}, "tokei": {}, "tree": {}, "type": {}, "uname": {},
	"uniq": {}, "wc": {}, "which": {}, "whoami": {},
}

// writeOrExecFlags 把只读命令变成写者/执行者的长选项。
var writeOrExecFlags = map[string][]string{
	"base64": {"--output"},
	"cloc":   {"--out", "--report-file"},
	"date":   {"--set"},
	"fd":     {"--exec", "--exec-batch"},
	"file":   {"--compile"},
	"find": {
		"-delete", "-exec", "-execdir", "-fls", "-fprint", "-fprint0", "-fprintf", "-ok", "-okdir",
	},
	"git": {
		"--output", "--open-files-in-pager", "--ext-diff", "--textconv", "--edit",
		"--upload-pack", "--receive-pack", "--exec", "--config-env", "--lost-found",
	},
	"rg":    {"--pre", "--pre-glob", "--search-zip", "--hostname-bin"},
	"sed":   {"--in-place", "--file"},
	"sort":  {"--output", "--compress-program"},
	"tokei": {"--output"},
	"tree":  {"--output"},
}

// writeOrExecShortFlags 是短选项形式，同样在短选项簇里匹配。
var writeOrExecShortFlags = map[string]string{
	"base64": "o",
	"date":   "s",
	"fd":     "xX",
	"file":   "C",
	"git":    "O",
	"rg":     "z",
	"sed":    "if",
	"sort":   "o",
	"tree":   "o",
}

var gitReadOnlySubcommands = map[string]struct{}{
	"blame": {}, "cat-file": {}, "describe": {}, "diff": {}, "grep": {}, "log": {},
	"ls-files": {}, "ls-remote": {}, "name-rev": {}, "rev-parse": {}, "shortlog": {},
	"show": {}, "show-ref": {}, "status": {},
}

// gitConditionalSubcommands 的第一个参数决定是否写入，读动词必须排在最前。
var gitConditionalSubcommands = map[string][]string{
	"bisect":          {"log"},
	"bundle":          {"list-heads", "verify"},
	"notes":           {"get-ref", "list", "show"},
	"sparse-checkout": {"list"},
	"stash":           {"list", "show"},
	"submodule":       {"status"},
	"worktree":        {"list"},
}

var gitBareReadSubcommands = map[string]struct{}{
	"notes": {}, "reflog": {}, "remote": {}, "replace": {}, "submodule": {},
}

var gitListOnlyFlags = map[string]*regexp.Regexp{
	"branch": regexp.MustCompile(`^(-a|-r|-v|-vv|--all|--remotes|--verbose|--list|--show-current|--contains(=.+)?|--no-contains(=.+)?|--merged(=.+)?|--no-merged(=.+)?|--points-at(=.+)?|--sort=.+|--format=.+)$`),
	"tag":    regexp.MustCompile(`^(-l|-n\d*|--list|--sort=.+|--format=.+|--contains(=.+)?|--no-contains(=.+)?|--merged(=.+)?|--no-merged(=.+)?|--points-at(=.+)?)$`),
}

var packageManagers = map[string]struct{}{"npm": {}, "pnpm": {}, "yarn": {}}

var packageManagerReadOnlySubcommands = map[string]struct{}{
	"--version": {}, "-v": {}, "info": {}, "list": {}, "ls": {}, "outdated": {}, "view": {}, "why": {},
}

// dangerousEnvName 匹配能劫持加载/寻呼/配置路径的变量名。
var dangerousEnvName = regexp.MustCompile(`^(LD_|DYLD_|GIT_|XDG_|RIPGREP_|OPENSSL_|PATH$|HOME$|IFS$|ENV$|BASH_ENV$|ZDOTDIR$|PAGER$|MANPAGER$|LESS$|LESSOPEN$|LESSCLOSE$|EDITOR$|VISUAL$|BROWSER$|INPUTRC$|PROMPT_COMMAND$|SHELLOPTS$|BASHOPTS$|PS4$|GLOBIGNORE$|NODE_OPTIONS$|NODE_PATH$|PYTHONSTARTUP$|PYTHONPATH$|PYTHONHOME$|RUBYOPT$|RUBYLIB$|GEM_HOME$|GEM_PATH$|PERL5OPT$|PERL5LIB$|PERLLIB$|SSLKEYLOGFILE$|GNUPGHOME$|SSH_ASKPASS$)`)

var readOnlyEnvAssignmentPattern = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=`)

// IsDangerousEnvAssignment 报告 NAME=value 单词的变量名是否能劫持加载或寻呼。
func IsDangerousEnvAssignment(word string) bool {
	match := readOnlyEnvAssignmentPattern.FindStringSubmatch(word)
	return match != nil && dangerousEnvName.MatchString(match[1])
}

var trustedProgramDirs = map[string]struct{}{
	"/bin": {}, "/usr/bin": {}, "/usr/local/bin": {}, "/opt/homebrew/bin": {}, "/home/linuxbrew/.linuxbrew/bin": {},
}

// hasShellOperator 引号感知地扫描 shell 操作符与替换；未闭合引号按不安全处理。
func hasShellOperator(command string) bool {
	runes := []rune(command)
	var quote rune
	for i := 0; i < len(runes); i++ {
		character := runes[i]
		if quote == '\'' {
			if character == '\'' {
				quote = 0
			}
			continue
		}
		if quote == '"' {
			if character == '"' {
				quote = 0
				continue
			}
			if character == '`' {
				return true
			}
			if character == '$' && i+1 < len(runes) && (runes[i+1] == '(' || runes[i+1] == '{') {
				return true
			}
			if character == '\\' {
				i++
			}
			continue
		}
		if character == '"' || character == '\'' {
			quote = character
			continue
		}
		if character == '\\' {
			return true
		}
		if strings.ContainsRune("<>|;&()`\n", character) {
			return true
		}
		if character == '$' && i+1 < len(runes) && (runes[i+1] == '(' || runes[i+1] == '{') {
			return true
		}
	}
	return quote != 0
}

// tokenizeReadOnly 按引号感知拆词（去掉引号，保留内容）。
func tokenizeReadOnly(command string) []string {
	tokens := []string{}
	var current strings.Builder
	var quote rune
	hasCurrent := false
	runes := []rune(command)
	for i := 0; i < len(runes); i++ {
		character := runes[i]
		if quote != 0 {
			if character == quote {
				quote = 0
			} else if character == '\\' && quote == '"' && i+1 < len(runes) {
				i++
				current.WriteRune(runes[i])
			} else {
				current.WriteRune(character)
			}
			continue
		}
		if character == '"' || character == '\'' {
			quote = character
			hasCurrent = true
			continue
		}
		if character == ' ' || character == '\t' || character == '\n' || character == '\r' || character == '\v' || character == '\f' {
			if hasCurrent || current.Len() > 0 {
				tokens = append(tokens, current.String())
			}
			current.Reset()
			hasCurrent = false
			continue
		}
		current.WriteRune(character)
		hasCurrent = true
	}
	if hasCurrent || current.Len() > 0 {
		tokens = append(tokens, current.String())
	}
	return tokens
}

var shortFlagLetterPattern = regexp.MustCompile(`^-[A-Za-z]`)

// HasWriteOrExecFlag 报告参数里是否有让读取命令变成写者/执行者的选项。
// 长选项也按 GNU 前缀缩写匹配。
func HasWriteOrExecFlag(program string, args []string) bool {
	longFlags := writeOrExecFlags[program]
	shortFlags := writeOrExecShortFlags[program]
	for _, arg := range args {
		for _, flag := range longFlags {
			if !strings.HasPrefix(flag, "--") && (arg == flag || strings.HasPrefix(arg, flag+"=")) {
				return true
			}
		}
		if strings.HasPrefix(arg, "--") && len(arg) > 2 {
			name := arg[2:]
			if idx := strings.IndexByte(name, '='); idx >= 0 {
				name = name[:idx]
			}
			for _, flag := range longFlags {
				if !strings.HasPrefix(flag, "--") {
					continue
				}
				flagName := flag[2:]
				if name == flagName || strings.HasPrefix(flagName, name) {
					return true
				}
			}
		}
		if shortFlags != "" && shortFlagLetterPattern.MatchString(arg) {
			for _, letter := range arg[1:] {
				if strings.ContainsRune(shortFlags, letter) {
					return true
				}
			}
		}
	}
	return false
}

type sedScriptCursor struct {
	index int
}

func skipSedWhitespace(script []rune, cursor *sedScriptCursor) {
	for cursor.index < len(script) && (script[cursor.index] == ' ' || script[cursor.index] == '\t') {
		cursor.index++
	}
}

func parseSedDelimited(script []rune, cursor *sedScriptCursor, delimiter rune) bool {
	cursor.index++
	for cursor.index < len(script) {
		if script[cursor.index] == '\\' {
			cursor.index += 2
			continue
		}
		if script[cursor.index] == delimiter {
			cursor.index++
			return true
		}
		if script[cursor.index] == '\n' {
			return false
		}
		cursor.index++
	}
	return false
}

func isDigitRune(r rune) bool { return r >= '0' && r <= '9' }

func parseSedAddress(script []rune, cursor *sedScriptCursor) bool {
	skipSedWhitespace(script, cursor)
	atDigit := func() bool {
		return cursor.index < len(script) && isDigitRune(script[cursor.index])
	}
	if atDigit() {
		for atDigit() {
			cursor.index++
		}
		if cursor.index < len(script) && script[cursor.index] == '~' {
			cursor.index++
			if !atDigit() {
				return false
			}
			for atDigit() {
				cursor.index++
			}
		}
		return true
	}
	if cursor.index < len(script) && script[cursor.index] == '$' {
		cursor.index++
		return true
	}
	if cursor.index < len(script) && script[cursor.index] == '/' {
		if !parseSedDelimited(script, cursor, '/') {
			return false
		}
		for cursor.index < len(script) && (script[cursor.index] == 'I' || script[cursor.index] == 'M') {
			cursor.index++
		}
		return true
	}
	if cursor.index < len(script) && script[cursor.index] == '\\' &&
		cursor.index+1 < len(script) &&
		!isLetterDigitRune(script[cursor.index+1]) {
		delimiter := script[cursor.index+1]
		cursor.index++
		if !parseSedDelimited(script, cursor, delimiter) {
			return false
		}
		for cursor.index < len(script) && (script[cursor.index] == 'I' || script[cursor.index] == 'M') {
			cursor.index++
		}
		return true
	}
	return false
}

func isLetterDigitRune(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || isDigitRune(r)
}

func parseSedCommand(script []rune, cursor *sedScriptCursor) bool {
	if cursor.index >= len(script) {
		return false
	}
	command := script[cursor.index]
	cursor.index++
	if strings.ContainsRune("pd=nNhHgGx", command) {
		return true
	}
	if command == 'q' || command == 'Q' || command == 'l' {
		for cursor.index < len(script) && isDigitRune(script[cursor.index]) {
			cursor.index++
		}
		return true
	}
	if command == 's' || command == 'y' {
		if cursor.index >= len(script) {
			return false
		}
		delimiter := script[cursor.index]
		if delimiter == 0 || isLetterDigitRune(delimiter) || delimiter == '\\' || delimiter == ' ' || delimiter == '\t' {
			return false
		}
		if !parseSedDelimited(script, cursor, delimiter) {
			return false
		}
		if !parseSedDelimited(script, cursor, delimiter) {
			return false
		}
		if command == 's' {
			for cursor.index < len(script) && strings.ContainsRune("0123456789gpimMI", script[cursor.index]) {
				cursor.index++
			}
		}
		return true
	}
	if strings.ContainsRune("btT", command) {
		skipSedWhitespace(script, cursor)
		for cursor.index < len(script) && (isLetterDigitRune(script[cursor.index]) || script[cursor.index] == '_') {
			cursor.index++
		}
		return true
	}
	return false
}

func isReadOnlySedScript(script string) bool {
	runes := []rune(script)
	cursor := &sedScriptCursor{}
	n := len(runes)

	for {
		skipSedWhitespace(runes, cursor)
		if cursor.index >= n {
			return true
		}
		character := runes[cursor.index]
		if character == ';' || character == '\n' || character == '}' {
			cursor.index++
			continue
		}
		if character == '#' {
			for cursor.index < n && runes[cursor.index] != '\n' {
				cursor.index++
			}
			continue
		}
		if character == ':' {
			cursor.index++
			skipSedWhitespace(runes, cursor)
			for cursor.index < n && (isLetterDigitRune(runes[cursor.index]) || runes[cursor.index] == '_') {
				cursor.index++
			}
		} else {
			if parseSedAddress(runes, cursor) {
				skipSedWhitespace(runes, cursor)
				if cursor.index < n && runes[cursor.index] == ',' {
					cursor.index++
					skipSedWhitespace(runes, cursor)
					if cursor.index < n && (runes[cursor.index] == '+' || runes[cursor.index] == '~') {
						cursor.index++
						if !(cursor.index < n && isDigitRune(runes[cursor.index])) {
							return false
						}
						for cursor.index < n && isDigitRune(runes[cursor.index]) {
							cursor.index++
						}
					} else if !parseSedAddress(runes, cursor) {
						return false
					}
				}
				skipSedWhitespace(runes, cursor)
				if cursor.index < n && runes[cursor.index] == '!' {
					cursor.index++
					skipSedWhitespace(runes, cursor)
				}
			}
			if cursor.index >= n {
				return false
			}
			if runes[cursor.index] == '{' {
				cursor.index++
				continue
			}
			if !parseSedCommand(runes, cursor) {
				return false
			}
		}
		skipSedWhitespace(runes, cursor)
		if cursor.index < n && !strings.ContainsRune(";}\n#", runes[cursor.index]) {
			return false
		}
	}
}

var sedInertLongFlags = map[string]struct{}{
	"--quiet": {}, "--silent": {}, "--regexp-extended": {}, "--posix": {},
	"--null-data": {}, "--separate": {}, "--unbuffered": {}, "--sandbox": {},
	"--debug": {}, "--help": {}, "--version": {},
}

// IsReadOnlySedArguments 解析 sed 参数：只接受惰性选项和只读脚本。
func IsReadOnlySedArguments(args []string) bool {
	scripts := []string{}
	operandsOnly := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !operandsOnly && arg == "--" {
			operandsOnly = true
			continue
		}
		if !operandsOnly && strings.HasPrefix(arg, "--") {
			if _, ok := sedInertLongFlags[arg]; ok {
				continue
			}
			if arg == "--expression" {
				if i+1 >= len(args) {
					return false
				}
				scripts = append(scripts, args[i+1])
				i++
				continue
			}
			if strings.HasPrefix(arg, "--expression=") {
				scripts = append(scripts, arg[len("--expression="):])
				continue
			}
			return false
		}
		if !operandsOnly && shortFlagLetterPattern.MatchString(arg) {
			consumedNext := false
			for j := 1; j < len(arg); j++ {
				letter := rune(arg[j])
				if strings.ContainsRune("nErzsubl", letter) {
					continue
				}
				if letter == 'e' {
					attached := arg[j+1:]
					if attached != "" {
						scripts = append(scripts, attached)
					} else if i+1 < len(args) {
						scripts = append(scripts, args[i+1])
						consumedNext = true
					} else {
						return false
					}
					break
				}
				return false
			}
			if consumedNext {
				i++
			}
			continue
		}
		if len(scripts) == 0 {
			scripts = append(scripts, arg)
		}
	}
	if len(scripts) == 0 {
		return false
	}
	for _, script := range scripts {
		if !isReadOnlySedScript(script) {
			return false
		}
	}
	return true
}

var uniqValueLongFlags = map[string]struct{}{
	"--skip-fields": {}, "--skip-chars": {}, "--check-chars": {},
}

var uniqInertLongFlags = map[string]struct{}{
	"--count": {}, "--repeated": {}, "--unique": {}, "--ignore-case": {},
	"--zero-terminated": {}, "--help": {}, "--version": {},
}

// IsReadOnlyUniqArguments 解析 uniq 参数：第二个操作数是输出文件，写入即非只读。
func IsReadOnlyUniqArguments(args []string) bool {
	operands := 0
	operandsOnly := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !operandsOnly && arg == "--" {
			operandsOnly = true
			continue
		}
		if !operandsOnly && strings.HasPrefix(arg, "--") {
			equals := strings.IndexByte(arg, '=')
			name := arg
			if equals >= 0 {
				name = arg[:equals]
			}
			if equals < 0 {
				if _, ok := uniqInertLongFlags[name]; ok {
					continue
				}
			}
			if name == "--all-repeated" || name == "--group" {
				continue
			}
			if _, ok := uniqValueLongFlags[name]; ok {
				if equals < 0 {
					i++
					if i >= len(args) {
						return false
					}
				}
				continue
			}
			return false
		}
		if !operandsOnly && shortFlagLetterPattern.MatchString(arg) {
			for j := 1; j < len(arg); j++ {
				letter := rune(arg[j])
				if strings.ContainsRune("cduizD", letter) {
					continue
				}
				if strings.ContainsRune("fsw", letter) {
					if j == len(arg)-1 {
						i++
						if i >= len(args) {
							return false
						}
					}
					break
				}
				return false
			}
			continue
		}
		operands++
		if operands > 1 {
			return false
		}
	}
	return true
}

var hostnameLongFlags = map[string]struct{}{
	"--alias": {}, "--all-fqdns": {}, "--domain": {}, "--fqdn": {}, "--ip-address": {},
	"--all-ip-addresses": {}, "--short": {}, "--yp": {}, "--nis": {}, "--verbose": {},
	"--help": {}, "--version": {},
}

// IsReadOnlyHostnameArguments 解析 hostname 参数：操作数、-F/--file 与 -b/--boot 会设置主机名。
func IsReadOnlyHostnameArguments(args []string) bool {
	operandsOnly := false
	for _, arg := range args {
		if !operandsOnly && arg == "--" {
			operandsOnly = true
			continue
		}
		if operandsOnly {
			return false
		}
		if strings.HasPrefix(arg, "--") {
			if _, ok := hostnameLongFlags[arg]; ok {
				continue
			}
			return false
		}
		if shortFlagLetterPattern.MatchString(arg) {
			ok := true
			for _, letter := range arg[1:] {
				if !strings.ContainsRune("aAdfiIsyv", letter) {
					ok = false
					break
				}
			}
			if ok {
				continue
			}
			return false
		}
		return false
	}
	return true
}

func isReadOnlyGitConfig(args []string) bool {
	index := 0
	for index < len(args) {
		arg := args[index]
		switch arg {
		case "--global", "--local", "--system", "--worktree":
			index++
			continue
		}
		if arg == "-f" || arg == "--file" || arg == "--blob" {
			index += 2
			continue
		}
		if strings.HasPrefix(arg, "--file=") || strings.HasPrefix(arg, "--blob=") {
			index++
			continue
		}
		break
	}
	if index >= len(args) {
		return false
	}
	verb := args[index]
	switch verb {
	case "--get", "--get-all", "--get-regexp", "--get-urlmatch", "-l", "--list":
	default:
		return false
	}
	operands := 0
	for _, arg := range args[index+1:] {
		if !strings.HasPrefix(arg, "-") {
			operands++
		}
	}
	limit := 1
	if verb == "--get-regexp" {
		limit = 2
	}
	return operands <= limit
}

// IsReadOnlyGitArguments 判断某个 git 子命令调用是否只读。
func IsReadOnlyGitArguments(subcommand string, args []string) bool {
	if listOnly, ok := gitListOnlyFlags[subcommand]; ok {
		for _, arg := range args {
			if !listOnly.MatchString(arg) {
				return false
			}
		}
		return true
	}
	switch subcommand {
	case "config":
		return isReadOnlyGitConfig(args)
	case "remote":
		for _, arg := range args {
			if arg != "-v" && arg != "--verbose" {
				return false
			}
		}
		return true
	case "reflog":
		if len(args) == 0 || args[0] == "show" {
			return true
		}
		for _, arg := range args {
			if !strings.HasPrefix(arg, "-") {
				return false
			}
		}
		return true
	case "replace":
		if len(args) == 0 {
			return true
		}
		for _, arg := range args {
			if arg != "-l" && arg != "--list" {
				return false
			}
		}
		return true
	case "symbolic-ref":
		operands := 0
		for _, arg := range args {
			if !strings.HasPrefix(arg, "-") {
				operands++
			}
			if arg == "-d" || arg == "--delete" || arg == "-m" || arg == "--message" || strings.HasPrefix(arg, "--message=") {
				return false
			}
		}
		return operands <= 1
	}
	if _, ok := gitReadOnlySubcommands[subcommand]; ok {
		return true
	}
	conditional, ok := gitConditionalSubcommands[subcommand]
	if !ok {
		return false
	}
	if len(args) == 0 {
		_, bare := gitBareReadSubcommands[subcommand]
		return bare
	}
	for _, verb := range conditional {
		if args[0] == verb {
			return true
		}
	}
	return false
}

// IsReadOnlyCommand 报告命令是否已知只从工作树读取。
func IsReadOnlyCommand(command any) bool {
	text, ok := command.(string)
	if !ok {
		return false
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || hasShellOperator(trimmed) {
		return false
	}
	tokens := tokenizeReadOnly(trimmed)
	index := 0
	for index < len(tokens) {
		match := readOnlyEnvAssignmentPattern.FindStringSubmatch(tokens[index])
		if match == nil {
			break
		}
		if dangerousEnvName.MatchString(match[1]) {
			return false
		}
		index++
	}
	if index >= len(tokens) {
		return false
	}
	programToken := tokens[index]
	if strings.Contains(programToken, "/") {
		// Windows 上 filepath.Dir 会把分隔符归一成反斜杠，用 ToSlash 对齐白名单。
		if _, ok := trustedProgramDirs[filepath.ToSlash(filepath.Dir(programToken))]; !ok {
			return false
		}
	}
	program := filepath.Base(programToken)
	args := tokens[index+1:]

	if HasWriteOrExecFlag(program, args) {
		return false
	}

	if program == "git" {
		return len(args) > 0 && IsReadOnlyGitArguments(args[0], args[1:])
	}
	if _, ok := packageManagers[program]; ok {
		if len(args) == 0 {
			return true
		}
		_, ok := packageManagerReadOnlySubcommands[args[0]]
		return ok
	}
	if _, ok := readOnlyCommands[program]; !ok {
		return false
	}
	if program == "sed" && !IsReadOnlySedArguments(args) {
		return false
	}
	if program == "uniq" && !IsReadOnlyUniqArguments(args) {
		return false
	}
	if program == "hostname" && !IsReadOnlyHostnameArguments(args) {
		return false
	}
	if program == "date" {
		for _, arg := range args {
			if !strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "+") {
				return false
			}
		}
	}
	return true
}
