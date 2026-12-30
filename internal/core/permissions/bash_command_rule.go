// Bash(...) 规则匹配：引号感知的分段、重定向/替换检测、限制性匹配的归一化与允许形状筛选。
//
// 来源：core/permissions/bashCommandRule.ts
package permissions

import (
	"regexp"
	"strings"
	"sync"
	"unicode"
)

type shellScan struct {
	embedded     []string
	redirection  bool
	unterminated bool
}

func runeAt(text []rune, index int) rune {
	if index < 0 || index >= len(text) {
		return 0
	}
	return text[index]
}

func scanSingleQuoted(text []rune, start int, scan *shellScan) int {
	for i := start; i < len(text); i++ {
		if text[i] == '\'' {
			return i + 1
		}
	}
	scan.unterminated = true
	return len(text)
}

func scanAnsiCQuoted(text []rune, start int, scan *shellScan) int {
	i := start
	closed := false
	for i < len(text) {
		if text[i] == '\\' {
			i += 2
			continue
		}
		if text[i] == '\'' {
			closed = true
			i++
			break
		}
		i++
	}
	if !closed {
		scan.unterminated = true
	}
	return i
}

func scanDoubleQuoted(text []rune, start int, scan *shellScan) int {
	i := start
	closed := false
	for i < len(text) {
		inner := text[i]
		if inner == '"' {
			closed = true
			i++
			break
		}
		if inner == '\\' && i+1 < len(text) && strings.ContainsRune("$`\"\\\n", text[i+1]) {
			i += 2
			continue
		}
		if inner == '$' && runeAt(text, i+1) == '(' {
			i = scanSubstitution(text, i+2, scan)
			continue
		}
		if inner == '`' {
			i = scanBacktick(text, i, scan)
			continue
		}
		i++
	}
	if !closed {
		scan.unterminated = true
	}
	return i
}

func scanRegion(text []rune, start int, stopAtParen bool, scan *shellScan) int {
	i := start
	parenDepth := 0
	wordStart := true
	for i < len(text) {
		character := text[i]
		next := runeAt(text, i+1)

		if character == ')' && stopAtParen {
			if parenDepth == 0 {
				return i
			}
			parenDepth--
			i++
			wordStart = true
			continue
		}
		if character == '(' {
			parenDepth++
			i++
			wordStart = true
			continue
		}
		if character == '\\' {
			if i+1 >= len(text) {
				scan.unterminated = true
			}
			i += 2
			wordStart = false
			continue
		}
		if character == '\'' {
			i = scanSingleQuoted(text, i+1, scan)
			wordStart = false
			continue
		}
		if character == '$' && next == '\'' {
			i = scanAnsiCQuoted(text, i+2, scan)
			wordStart = false
			continue
		}
		if character == '"' || (character == '$' && next == '"') {
			offset := 1
			if character == '$' {
				offset = 2
			}
			i = scanDoubleQuoted(text, i+offset, scan)
			wordStart = false
			continue
		}
		if character == '`' {
			i = scanBacktick(text, i, scan)
			wordStart = false
			continue
		}
		if character == '$' && next == '(' {
			i = scanSubstitution(text, i+2, scan)
			wordStart = false
			continue
		}
		if (character == '<' || character == '>') && next == '(' {
			i = scanSubstitution(text, i+2, scan)
			wordStart = false
			continue
		}
		if character == '>' || character == '<' {
			scan.redirection = true
			i++
			wordStart = true
			continue
		}
		if character == '#' && wordStart {
			newline := -1
			for k := i; k < len(text); k++ {
				if text[k] == '\n' {
					newline = k
					break
				}
			}
			if newline < 0 {
				i = len(text)
			} else {
				i = newline
			}
			continue
		}
		if unicode.IsSpace(character) || strings.ContainsRune(";&|", character) {
			wordStart = true
			i++
			continue
		}
		wordStart = false
		i++
	}
	if stopAtParen {
		scan.unterminated = true
	}
	return i
}

func scanSubstitution(text []rune, bodyStart int, scan *shellScan) int {
	end := scanRegion(text, bodyStart, true, scan)
	scan.embedded = append(scan.embedded, string(text[bodyStart:end]))
	if end < len(text) && text[end] == ')' {
		return end + 1
	}
	return end
}

func scanBacktick(text []rune, start int, scan *shellScan) int {
	i := start + 1
	for i < len(text) {
		if text[i] == '\\' && i+1 < len(text) && strings.ContainsRune("$`\\", text[i+1]) {
			i += 2
			continue
		}
		if text[i] == '`' {
			scan.embedded = append(scan.embedded, string(text[start+1:i]))
			return i + 1
		}
		i++
	}
	scan.unterminated = true
	scan.embedded = append(scan.embedded, string(text[start+1:]))
	return len(text)
}

func scanShell(text string) shellScan {
	scan := shellScan{}
	scanRegion([]rune(text), 0, false, &scan)
	return scan
}

func skipSingleQuotedText(command []rune, start int) int {
	for i := start; i < len(command); i++ {
		if command[i] == '\'' {
			return i + 1
		}
	}
	return len(command)
}

func skipAnsiCQuotedText(command []rune, start int) int {
	j := start
	for j < len(command) {
		if command[j] == '\\' {
			j += 2
			continue
		}
		if command[j] == '\'' {
			j++
			break
		}
		j++
	}
	return j
}

func skipDoubleQuotedText(command []rune, start int) int {
	j := start
	for j < len(command) {
		if command[j] == '\\' && j+1 < len(command) && strings.ContainsRune("$`\"\\\n", command[j+1]) {
			j += 2
			continue
		}
		if command[j] == '$' && runeAt(command, j+1) == '(' {
			scan := shellScan{}
			end := scanRegion(command, j+2, true, &scan)
			if end < len(command) && command[end] == ')' {
				j = end + 1
			} else {
				j = end
			}
			continue
		}
		if command[j] == '`' {
			scan := shellScan{}
			j = scanBacktick(command, j, &scan)
			continue
		}
		if command[j] == '"' {
			j++
			break
		}
		j++
	}
	return j
}

func separatorEnd(command []rune, start int, current string) (int, bool) {
	character := command[start]
	next := runeAt(command, start+1)
	if character == '&' && next == '&' {
		return start + 2, true
	}
	if character == '|' && (next == '|' || next == '&') {
		return start + 2, true
	}
	if character == ';' {
		i := start + 1
		for i < len(command) && (command[i] == ';' || command[i] == '&') {
			i++
		}
		return i, true
	}
	if character == '|' {
		return start + 1, true
	}
	if character == '&' {
		trimmed := strings.TrimRightFunc(current, unicode.IsSpace)
		previous := rune(0)
		if trimmed != "" {
			r := []rune(trimmed)
			previous = r[len(r)-1]
		}
		if next != '>' && previous != '>' && previous != '<' {
			return start + 1, true
		}
		return 0, false
	}
	if character == '\n' {
		return start + 1, true
	}
	return 0, false
}

// CommandSegments 在引号、转义、注释与替换嵌套感知下，按命令分隔符切分命令行。
func CommandSegments(command string) []string {
	runes := []rune(command)
	segments := []string{}
	current := []rune{}
	substitutionDepth := 0
	wordStart := true

	flush := func() {
		segment := strings.TrimSpace(string(current))
		if segment != "" {
			segments = append(segments, segment)
		}
		current = current[:0]
		wordStart = true
	}

	i := 0
	for i < len(runes) {
		character := runes[i]
		next := runeAt(runes, i+1)

		if character == '\\' {
			end := i + 2
			if end > len(runes) {
				end = len(runes)
			}
			current = append(current, runes[i:end]...)
			i += 2
			wordStart = false
			continue
		}
		if character == '\'' {
			stop := skipSingleQuotedText(runes, i+1)
			current = append(current, runes[i:stop]...)
			i = stop
			wordStart = false
			continue
		}
		if character == '$' && next == '\'' {
			stop := skipAnsiCQuotedText(runes, i+2)
			current = append(current, runes[i:stop]...)
			i = stop
			wordStart = false
			continue
		}
		if character == '"' || (character == '$' && next == '"') {
			offset := 1
			if character == '$' {
				offset = 2
			}
			stop := skipDoubleQuotedText(runes, i+offset)
			current = append(current, runes[i:stop]...)
			i = stop
			wordStart = false
			continue
		}
		if character == '`' {
			scan := shellScan{}
			stop := scanBacktick(runes, i, &scan)
			current = append(current, runes[i:stop]...)
			i = stop
			wordStart = false
			continue
		}
		if (character == '$' && next == '(') || ((character == '<' || character == '>') && next == '(') {
			substitutionDepth++
			end := i + 2
			if end > len(runes) {
				end = len(runes)
			}
			current = append(current, runes[i:end]...)
			i += 2
			wordStart = true
			continue
		}
		if character == '(' && substitutionDepth > 0 {
			substitutionDepth++
			current = append(current, character)
			i++
			wordStart = true
			continue
		}
		if character == ')' && substitutionDepth > 0 {
			substitutionDepth--
			current = append(current, character)
			i++
			wordStart = false
			continue
		}
		if character == '#' && wordStart && substitutionDepth == 0 {
			newline := -1
			for k := i; k < len(runes); k++ {
				if runes[k] == '\n' {
					newline = k
					break
				}
			}
			if newline < 0 {
				i = len(runes)
			} else {
				i = newline
			}
			continue
		}

		if substitutionDepth == 0 {
			if nextIndex, ok := separatorEnd(runes, i, string(current)); ok {
				flush()
				i = nextIndex
				continue
			}
		}

		current = append(current, character)
		wordStart = unicode.IsSpace(character) || strings.ContainsRune(";&|()<>", character)
		i++
	}
	flush()
	return segments
}

func hasEmbeddedCode(segment string) bool {
	return len(scanShell(segment).embedded) > 0
}

// HasRedirection 报告分段是否有未加引号的重定向；未闭合引号按有重定向处理（fail closed）。
func HasRedirection(segment string) bool {
	scan := scanShell(segment)
	return scan.redirection || scan.unterminated
}

var neverByShape = [][]string{
	{"rm"}, {"rmdir"}, {"dd"}, {"mkfs"}, {"shred"}, {"fdisk"}, {"parted"},
	{"sudo"}, {"doas"}, {"su"}, {"ssh"}, {"scp"}, {"sftp"}, {"curl"}, {"wget"},
	{"docker"}, {"podman"}, {"kubectl"}, {"helm"}, {"terraform"}, {"aws"},
	{"npm", "publish"}, {"yarn", "publish"}, {"pnpm", "publish"}, {"twine", "upload"},
	{"git", "push"}, {"git", "reset"}, {"git", "clean"}, {"git", "rebase"}, {"git", "filter-branch"},
	{"awk"}, {"gawk"}, {"mawk"}, {"nawk"},
}

var ansiCSimpleEscapes = map[rune]string{
	'n': "\n", 't': "\t", 'r': "\r", 'a': "\x07", 'b': "\b", 'e': "\x1b", 'f': "\f", 'v': "\v",
}

func shellWords(segment string) []string {
	words := []string{}
	var current strings.Builder
	var quote rune
	hasCurrent := false
	runes := []rune(segment)
	for i := 0; i < len(runes); i++ {
		character := runes[i]
		if quote == '\'' {
			if character == '\'' {
				quote = 0
			} else {
				current.WriteRune(character)
			}
			continue
		}
		if quote == '"' {
			if character == '"' {
				quote = 0
			} else if character == '\\' && i+1 < len(runes) && strings.ContainsRune("$`\"\\\n", runes[i+1]) {
				i++
				if runes[i] != '\n' {
					current.WriteRune(runes[i])
				}
			} else {
				current.WriteRune(character)
			}
			continue
		}
		if character == '$' && runeAt(runes, i+1) == '\'' {
			hasCurrent = true
			i += 2
			for i < len(runes) && runes[i] != '\'' {
				if runes[i] == '\\' && i+1 < len(runes) {
					escaped := runes[i+1]
					if escaped == 'x' {
						hex := hexPrefix(runes[i+2:])
						if hex != "" {
							var value rune
							for _, h := range hex {
								value <<= 4
								switch {
								case h >= '0' && h <= '9':
									value |= h - '0'
								case h >= 'a' && h <= 'f':
									value |= h - 'a' + 10
								case h >= 'A' && h <= 'F':
									value |= h - 'A' + 10
								}
							}
							current.WriteRune(value)
							i += 2 + len(hex)
							continue
						}
					}
					if simple, ok := ansiCSimpleEscapes[escaped]; ok {
						current.WriteString(simple)
					} else {
						current.WriteRune(escaped)
					}
					i += 2
					continue
				}
				current.WriteRune(runes[i])
				i++
			}
			continue
		}
		if character == '$' && runeAt(runes, i+1) == '"' {
			quote = '"'
			hasCurrent = true
			i++
			continue
		}
		if character == '"' || character == '\'' {
			quote = character
			hasCurrent = true
			continue
		}
		if character == '\\' && i+1 < len(runes) {
			i++
			if runes[i] != '\n' {
				current.WriteRune(runes[i])
			}
			hasCurrent = true
			continue
		}
		if unicode.IsSpace(character) {
			if hasCurrent || current.Len() > 0 {
				words = append(words, current.String())
			}
			current.Reset()
			hasCurrent = false
			continue
		}
		current.WriteRune(character)
		hasCurrent = true
	}
	if hasCurrent || current.Len() > 0 {
		words = append(words, current.String())
	}
	return words
}

func hexPrefix(runes []rune) string {
	count := 0
	for _, r := range runes {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F') {
			count++
			if count == 2 {
				break
			}
			continue
		}
		break
	}
	if count == 0 {
		return ""
	}
	return string(runes[:count])
}

func expandUnquotedIfs(segment string) string {
	runes := []rune(segment)
	var out strings.Builder
	var quote rune
	for i := 0; i < len(runes); i++ {
		character := runes[i]
		if quote != 0 {
			out.WriteRune(character)
			if character == quote {
				quote = 0
			} else if character == '\\' && quote == '"' && i+1 < len(runes) {
				out.WriteRune(runes[i+1])
				i++
			}
			continue
		}
		if character == '"' || character == '\'' {
			quote = character
			out.WriteRune(character)
			continue
		}
		if character == '\\' && i+1 < len(runes) {
			out.WriteRune(character)
			out.WriteRune(runes[i+1])
			i++
			continue
		}
		rest := string(runes[i:])
		if strings.HasPrefix(rest, "${IFS") {
			if close := strings.IndexByte(rest, '}'); close >= 0 {
				out.WriteString(" ")
				i += close
				continue
			}
		}
		if strings.HasPrefix(rest, "$IFS") {
			next := runeAt(runes, i+4)
			if !(isLetterDigitRune(next) || next == '_') {
				out.WriteString(" ")
				i += 3
				continue
			}
		}
		out.WriteRune(character)
	}
	return out.String()
}

func bashBaseName(word string) string {
	if slash := strings.LastIndexByte(word, '/'); slash >= 0 {
		return word[slash+1:]
	}
	return word
}

var (
	bashAssignmentPattern   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	shellPrograms           = map[string]struct{}{"bash": {}, "sh": {}, "zsh": {}, "dash": {}, "ksh": {}, "fish": {}}
	leadingKeywords         = map[string]struct{}{"!": {}, "{": {}, "(": {}, "then": {}, "do": {}, "else": {}, "if": {}, "elif": {}, "while": {}, "until": {}, "coproc": {}}
	legacyAdjustmentPattern = regexp.MustCompile(`^[-+][0-9]+$`)
	functionDefWordPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\(\)$`)
	leadingProgramPrefix    = regexp.MustCompile(`^[( {!]+`)
	shellCFlagPattern       = regexp.MustCompile(`^-[A-Za-z]*c[A-Za-z]*$`)
	redirectionWordPattern  = regexp.MustCompile(`^(?:[0-9]+)?(?:&>>?|&>|>>?|<<?|<>|>&|<&|>\|)(.*)$`)
	prefixRulePattern       = regexp.MustCompile(`^([^*?]+)\*$`)
	globSpecialChars        = ".+^${}()|[]\\"
)

type wrapperSpec struct {
	shortFlags             string
	shortWithArg           string
	shortOptionalAttach    string
	payloadShort           string
	payloadLong            string
	skipOperandUnlessShort string
	skipOperandUnlessLong  string
	longFlags              []string
	longWithArg            []string
	longOptionalArg        []string
	skipOperands           int
	allowAssignments       bool
	legacyAdjustment       bool
	dashIsOption           bool
}

var wrapperSpecs = map[string]wrapperSpec{
	"env": {
		shortFlags: "i0v", shortWithArg: "uCS",
		longFlags:        []string{"ignore-environment", "null", "debug", "help", "version"},
		longWithArg:      []string{"unset", "chdir", "split-string"},
		longOptionalArg:  []string{"block-signal", "default-signal", "ignore-signal"},
		allowAssignments: true, payloadShort: "S", payloadLong: "split-string", dashIsOption: true,
	},
	"nice": {
		shortWithArg: "n", longFlags: []string{"help", "version"},
		longWithArg: []string{"adjustment"}, legacyAdjustment: true,
	},
	"sudo": {
		shortFlags: "AbEeHikKlnPSsvV", shortWithArg: "aCDghpRrTtUu",
		longFlags: []string{
			"askpass", "background", "edit", "set-home", "login", "reset-timestamp",
			"remove-timestamp", "list", "non-interactive", "preserve-groups", "stdin",
			"shell", "validate", "version", "help",
		},
		longWithArg: []string{
			"auth-type", "close-from", "chdir", "group", "host", "prompt", "chroot",
			"role", "command-timeout", "type", "other-user", "user",
		},
		longOptionalArg: []string{"preserve-env"}, allowAssignments: true,
	},
	"doas": {
		shortFlags: "Lns", shortWithArg: "Cu", longFlags: []string{"help", "version"},
	},
	"command": {
		shortFlags: "pvV",
	},
	"builtin": {},
	"exec": {
		shortFlags: "cl", shortWithArg: "a",
	},
	"nohup": {
		longFlags: []string{"help", "version"},
	},
	"setsid": {
		shortFlags: "cw", longFlags: []string{"ctty", "wait", "help", "version"},
	},
	"stdbuf": {
		shortWithArg: "ioe", longFlags: []string{"help", "version"},
		longWithArg: []string{"input", "output", "error"},
	},
	"time": {
		shortFlags: "apv", shortWithArg: "fo",
		longFlags:   []string{"append", "portability", "verbose", "help", "version"},
		longWithArg: []string{"format", "output"},
	},
	"timeout": {
		shortFlags: "v", shortWithArg: "ks",
		longFlags:   []string{"foreground", "preserve-status", "verbose", "help", "version"},
		longWithArg: []string{"kill-after", "signal"}, skipOperands: 1,
	},
	"xargs": {
		shortFlags: "0oprtx", shortWithArg: "adEIJLnPs", shortOptionalAttach: "il",
		longFlags: []string{
			"null", "open-tty", "interactive", "no-run-if-empty", "verbose", "exit",
			"show-limits", "help", "version",
		},
		longWithArg: []string{
			"arg-file", "delimiter", "max-args", "max-procs", "max-chars", "process-slot-var",
		},
		longOptionalArg: []string{"eof", "replace", "max-lines"},
	},
	"watch": {
		shortFlags: "bcdegptx", shortWithArg: "n",
		longFlags: []string{
			"beep", "color", "differences", "errexit", "chgexit", "precise", "no-title",
			"exec", "help", "version",
		},
		longWithArg: []string{"interval"},
	},
	"ionice": {
		shortFlags: "t", shortWithArg: "cnpPu",
		longFlags:   []string{"terse", "help", "version"},
		longWithArg: []string{"class", "level", "pid", "pgid", "uid"},
	},
	"taskset": {
		shortFlags: "ap", shortWithArg: "c",
		longFlags:              []string{"all-tasks", "pid", "help", "version"},
		longWithArg:            []string{"cpu-list"},
		skipOperandUnlessShort: "c", skipOperandUnlessLong: "cpu-list",
	},
	"chrt": {
		shortFlags: "abdifoprR", shortWithArg: "T",
		longFlags: []string{
			"batch", "deadline", "fifo", "idle", "other", "pid", "reset-on-fork",
			"round-robin", "help", "version",
		},
		longWithArg: []string{"sched-runtime", "sched-deadline", "sched-period"}, skipOperands: 1,
	},
	"flock": {
		shortFlags: "Fnosuvx", shortWithArg: "cEw",
		longFlags: []string{
			"shared", "exclusive", "unlock", "nonblock", "close", "verbose", "help", "version",
		},
		longWithArg:  []string{"command", "conflict-exit-code", "timeout"},
		payloadShort: "c", payloadLong: "command",
		skipOperandUnlessShort: "c", skipOperandUnlessLong: "command",
	},
	"unshare": {
		shortFlags: "CfimnpUru",
		longFlags: []string{
			"mount", "uts", "ipc", "net", "pid", "user", "cgroup", "fork", "map-root-user",
			"keep-caps", "help", "version",
		},
		longWithArg:     []string{"setuid", "setgid", "propagation", "map-users", "map-groups"},
		longOptionalArg: []string{"mount-proc", "map-user", "map-group"},
	},
	"nsenter": {
		shortFlags: "CimnpUu", shortWithArg: "t",
		longFlags:       []string{"preserve-credentials", "help", "version"},
		longWithArg:     []string{"target", "setuid", "setgid"},
		longOptionalArg: []string{"mount", "uts", "ipc", "net", "pid", "user", "cgroup"},
	},
}

type wrapperParse struct {
	index    int
	unknown  bool
	payloads []string
	sawShort map[string]struct{}
	sawLong  map[string]struct{}
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func parseWrapperOptions(words []string, index int, spec wrapperSpec) wrapperParse {
	payloads := []string{}
	sawShort := map[string]struct{}{}
	sawLong := map[string]struct{}{}
	done := func(unknown bool) wrapperParse {
		return wrapperParse{index: index, unknown: unknown, payloads: payloads, sawShort: sawShort, sawLong: sawLong}
	}
	for index < len(words) {
		arg := words[index]
		if arg == "--" {
			index++
			return done(false)
		}
		if spec.allowAssignments && bashAssignmentPattern.MatchString(arg) {
			index++
			continue
		}
		if spec.legacyAdjustment && legacyAdjustmentPattern.MatchString(arg) {
			index++
			continue
		}
		if arg == "-" && spec.dashIsOption {
			index++
			continue
		}
		if strings.HasPrefix(arg, "--") && len(arg) > 2 {
			equals := strings.IndexByte(arg, '=')
			name := arg[2:]
			inlineValue := ""
			hasInline := false
			if equals >= 0 {
				name = arg[2:equals]
				inlineValue = arg[equals+1:]
				hasInline = true
			}
			allLong := make([]string, 0, len(spec.longFlags)+len(spec.longWithArg)+len(spec.longOptionalArg))
			allLong = append(allLong, spec.longFlags...)
			allLong = append(allLong, spec.longWithArg...)
			allLong = append(allLong, spec.longOptionalArg...)
			matches := []string{}
			for _, option := range allLong {
				if option == name || strings.HasPrefix(option, name) {
					matches = append(matches, option)
				}
			}
			if len(matches) != 1 {
				return done(true)
			}
			option := matches[0]
			sawLong[option] = struct{}{}
			if containsString(spec.longFlags, option) {
				if hasInline {
					return done(true)
				}
				index++
			} else if containsString(spec.longWithArg, option) {
				value := inlineValue
				if !hasInline {
					if index+1 >= len(words) {
						return done(true)
					}
					value = words[index+1]
				}
				if option == spec.payloadLong && spec.payloadLong != "" {
					payloads = append(payloads, value)
				}
				if hasInline {
					index++
				} else {
					index += 2
				}
			} else {
				index++
			}
			continue
		}
		if len(arg) >= 2 && arg[0] == '-' && (isASCIIAlphaNum(arg[1])) {
			consumedNext := false
			for j := 1; j < len(arg); j++ {
				letter := string(arg[j])
				if strings.Contains(spec.shortFlags, letter) {
					sawShort[letter] = struct{}{}
					continue
				}
				if spec.shortOptionalAttach != "" && strings.Contains(spec.shortOptionalAttach, letter) {
					sawShort[letter] = struct{}{}
					break
				}
				if strings.Contains(spec.shortWithArg, letter) {
					sawShort[letter] = struct{}{}
					attached := arg[j+1:]
					value := attached
					if value == "" {
						if index+1 >= len(words) {
							return done(true)
						}
						value = words[index+1]
					}
					if letter == spec.payloadShort && spec.payloadShort != "" {
						payloads = append(payloads, value)
					}
					consumedNext = attached == ""
					break
				}
				return done(true)
			}
			if consumedNext {
				index += 2
			} else {
				index++
			}
			continue
		}
		break
	}
	return done(false)
}

func isASCIIAlphaNum(r byte) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
}

func suffixCandidates(words []string, from int) []string {
	candidates := []string{}
	for k := from; k < len(words); k++ {
		if strings.HasPrefix(words[k], "-") {
			continue
		}
		candidates = append(candidates, normalizeWords(words[k:])...)
	}
	return candidates
}

type normalizedWords struct {
	candidates []string
	innerTexts []string
}

func normalizeWords(words []string) []string {
	return normalizeWordsDetailed(words).candidates
}

func findExecWordCandidates(program string, rest []string) []string {
	if program != "find" && program != "fd" {
		return nil
	}
	var execFlags []string
	if program == "find" {
		execFlags = []string{"-exec", "-execdir", "-ok", "-okdir"}
	} else {
		execFlags = []string{"-x", "-X", "--exec", "--exec-batch"}
	}
	candidates := []string{}
	for k := 0; k < len(rest); k++ {
		if !containsString(execFlags, rest[k]) {
			continue
		}
		inner := []string{}
		for m := k + 1; m < len(rest); m++ {
			if rest[m] == ";" || rest[m] == "+" || rest[m] == "\\" {
				break
			}
			inner = append(inner, rest[m])
		}
		if len(inner) > 0 {
			candidates = append(candidates, normalizeWords(inner)...)
		}
	}
	return candidates
}

var (
	strippedBracedVarPattern = regexp.MustCompile(`\$\{[^}]*\}`)
	strippedNamedVarPattern  = regexp.MustCompile(`\$[A-Za-z_][A-Za-z0-9_]*`)
)

func strippedVariableProgram(program string) string {
	if !strings.Contains(program, "$") {
		return ""
	}
	stripped := strippedBracedVarPattern.ReplaceAllString(program, "")
	stripped = strippedNamedVarPattern.ReplaceAllString(stripped, "")
	stripped = strings.ReplaceAll(stripped, "$", "")
	if stripped != "" && stripped != program {
		return stripped
	}
	return ""
}

func redirectionOperator(word string) (targetInline bool, ok bool) {
	match := redirectionWordPattern.FindStringSubmatch(word)
	if match == nil {
		return false, false
	}
	rest := match[1]
	if strings.HasPrefix(rest, "(") {
		return false, false
	}
	return len(rest) > 0, true
}

func skipLeadingRedirections(words []string, start int) int {
	index := start
	for {
		advanced := false
		for index < len(words) {
			inline, ok := redirectionOperator(words[index])
			if !ok {
				break
			}
			if inline {
				index++
			} else {
				index += 2
			}
			advanced = true
		}
		if !advanced {
			return index
		}
		for index < len(words) && bashAssignmentPattern.MatchString(words[index]) {
			index++
		}
	}
}

func normalizeWordsDetailed(words []string) normalizedWords {
	extra := []string{}
	innerTexts := []string{}
	index := 0
	for {
		for index < len(words) {
			if _, kw := leadingKeywords[words[index]]; bashAssignmentPattern.MatchString(words[index]) || kw {
				index++
				continue
			}
			break
		}
		index = skipLeadingRedirections(words, index)
		if index < len(words) && functionDefWordPattern.MatchString(words[index]) {
			index++
			continue
		}
		if index < len(words) && words[index] == "function" && index+1 < len(words) {
			index += 2
			continue
		}
		if index >= len(words) {
			return normalizedWords{candidates: extra, innerTexts: innerTexts}
		}
		program := bashBaseName(leadingProgramPrefix.ReplaceAllString(words[index], ""))
		spec, ok := wrapperSpecs[program]
		if !ok {
			break
		}
		parsed := parseWrapperOptions(words, index+1, spec)
		if parsed.unknown {
			return normalizedWords{
				candidates: append(extra, suffixCandidates(words, index+1)...),
				innerTexts: innerTexts,
			}
		}
		for _, payload := range parsed.payloads {
			innerTexts = append(innerTexts, payload)
			for _, segment := range CommandSegments(payload) {
				extra = append(extra, NormalizeSegmentForDeny(segment)...)
			}
		}
		index = parsed.index
		skip := spec.skipOperands
		if spec.skipOperandUnlessShort != "" || spec.skipOperandUnlessLong != "" {
			_, sawShort := parsed.sawShort[spec.skipOperandUnlessShort]
			_, sawLong := parsed.sawLong[spec.skipOperandUnlessLong]
			if !sawShort && !sawLong {
				skip++
			}
		}
		index += skip
	}
	if index >= len(words) {
		return normalizedWords{candidates: extra, innerTexts: innerTexts}
	}
	program := bashBaseName(leadingProgramPrefix.ReplaceAllString(words[index], ""))
	rest := append([]string(nil), words[index+1:]...)
	if len(rest) > 0 {
		last := trimClosingParens(rest[len(rest)-1])
		if last != "" {
			rest[len(rest)-1] = last
		} else {
			rest = rest[:len(rest)-1]
		}
	}

	if _, isShell := shellPrograms[program]; isShell {
		cIndex := -1
		for i, word := range rest {
			if word == "-c" || shellCFlagPattern.MatchString(word) {
				cIndex = i
				break
			}
		}
		if cIndex >= 0 && cIndex+1 < len(rest) {
			innerTexts = append(innerTexts, rest[cIndex+1])
			candidates := append([]string(nil), extra...)
			for _, segment := range CommandSegments(rest[cIndex+1]) {
				candidates = append(candidates, NormalizeSegmentForDeny(segment)...)
			}
			return normalizedWords{candidates: candidates, innerTexts: innerTexts}
		}
		joined := append([]string{program}, rest...)
		return normalizedWords{candidates: append(extra, strings.Join(joined, " ")), innerTexts: innerTexts}
	}
	if program == "eval" {
		payload := strings.Join(rest, " ")
		innerTexts = append(innerTexts, payload)
		candidates := append([]string(nil), extra...)
		for _, segment := range CommandSegments(payload) {
			candidates = append(candidates, NormalizeSegmentForDeny(segment)...)
		}
		return normalizedWords{candidates: candidates, innerTexts: innerTexts}
	}
	candidates := append([]string(nil), extra...)
	candidates = append(candidates, strings.Join(append([]string{program}, rest...), " "))
	if program == "busybox" || program == "toybox" {
		if len(rest) > 0 {
			candidates = append(candidates, normalizeWords(rest)...)
		}
	}
	candidates = append(candidates, findExecWordCandidates(program, rest)...)
	if stripped := strippedVariableProgram(program); stripped != "" {
		candidates = append(candidates, strings.Join(append([]string{stripped}, rest...), " "))
	}
	return normalizedWords{candidates: candidates, innerTexts: innerTexts}
}

func trimClosingParens(word string) string {
	return strings.TrimRight(word, ")}")
}

func normalizeSegmentDetailed(segment string) normalizedWords {
	cleaned := expandUnquotedIfs(strings.ReplaceAll(segment, "\\\n", ""))
	return normalizeWordsDetailed(shellWords(strings.TrimSpace(cleaned)))
}

// NormalizeSegmentForDeny 把一个片段归一化为限制性匹配候选：去掉赋值、包装程序及其选项，取程序名基名。
func NormalizeSegmentForDeny(segment string) []string {
	cleaned := expandUnquotedIfs(strings.ReplaceAll(segment, "\\\n", ""))
	return normalizeWords(shellWords(strings.TrimSpace(cleaned)))
}

func embeddedCommands(segment string) []string {
	return scanShell(segment).embedded
}

func denyCandidates(command string) []string {
	candidates := []string{}
	seen := map[string]struct{}{}
	var collect func(text string, depth int)
	collect = func(text string, depth int) {
		if depth > 10 {
			return
		}
		if _, ok := seen[text]; ok {
			return
		}
		seen[text] = struct{}{}
		for _, segment := range CommandSegments(strings.ReplaceAll(text, "\\\n", "")) {
			normalized := normalizeSegmentDetailed(segment)
			candidates = append(candidates, segment)
			candidates = append(candidates, normalized.candidates...)
			for _, inner := range embeddedCommands(segment) {
				collect(inner, depth+1)
			}
			for _, innerText := range normalized.innerTexts {
				collect(innerText, depth+1)
			}
		}
	}
	collect(command, 0)
	return candidates
}

// IsCommandRiskyAlone 报告片段是否是必须整行授权才能覆盖的命令。
func IsCommandRiskyAlone(segment string) bool {
	candidates := append([]string{strings.TrimSpace(segment)}, NormalizeSegmentForDeny(segment)...)
	for _, candidate := range candidates {
		words := splitWordsTabs(strings.TrimSpace(candidate))
		if len(words) > 0 {
			words[0] = bashBaseName(words[0])
		}
		for _, entry := range neverByShape {
			if len(entry) > len(words) {
				continue
			}
			match := true
			for i, word := range entry {
				if words[i] != word {
					match = false
					break
				}
			}
			if match {
				return true
			}
		}
		if IsConfigDefinedGitSegment(candidate) {
			return true
		}
	}
	return false
}

func splitWordsTabs(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) })
}

// HasConfigDefinedGitCommand 报告命令行里是否有 git 调用的效果由配置决定。
func HasConfigDefinedGitCommand(command any) bool {
	text, ok := command.(string)
	if !ok {
		return false
	}
	for _, segment := range CommandSegments(text) {
		if IsConfigDefinedGitSegment(segment) {
			return true
		}
	}
	return false
}

var globRegexpCache sync.Map

func globToRegexp(pattern string) *regexp.Regexp {
	if cached, ok := globRegexpCache.Load(pattern); ok {
		return cached.(*regexp.Regexp)
	}
	var escaped strings.Builder
	for _, r := range pattern {
		if strings.ContainsRune(globSpecialChars, r) {
			escaped.WriteByte('\\')
		}
		escaped.WriteRune(r)
	}
	body := strings.ReplaceAll(escaped.String(), "*", ".*")
	body = strings.ReplaceAll(body, "?", ".")
	compiled := regexp.MustCompile("^" + body + "$")
	globRegexpCache.Store(pattern, compiled)
	return compiled
}

func prefixShapeMatches(segment, prefix string) bool {
	return segment == prefix || strings.HasPrefix(segment, prefix+" ") || strings.HasPrefix(segment, prefix+"\t")
}

func shapeMatches(segment, pattern string) bool {
	if match := prefixRulePattern.FindStringSubmatch(pattern); match != nil {
		return prefixShapeMatches(segment, strings.TrimRightFunc(match[1], unicode.IsSpace))
	}
	return globToRegexp(pattern).MatchString(segment)
}

var neverByShapePrograms = map[string]struct{}{
	"awk": {}, "gawk": {}, "mawk": {}, "nawk": {}, "perl": {}, "python": {}, "python2": {},
	"python3": {}, "node": {}, "nodejs": {}, "deno": {}, "bun": {}, "tsx": {}, "ts-node": {},
	"ruby": {}, "php": {}, "lua": {}, "Rscript": {}, "osascript": {}, "bash": {}, "sh": {},
	"zsh": {}, "dash": {}, "ksh": {}, "fish": {}, "csh": {}, "tcsh": {}, "powershell": {},
	"pwsh": {}, "cmd": {}, "eval": {}, "exec": {}, "xargs": {}, "env": {}, "timeout": {},
	"watch": {}, "script": {}, "busybox": {}, "toybox": {}, "less": {}, "more": {}, "most": {},
	"man": {},
}

var findWriteOrExecPredicates = []string{
	"-delete", "-exec", "-execdir", "-fls", "-fprint", "-fprint0", "-fprintf", "-ok", "-okdir",
}

var tarExecFlags = []string{
	"checkpoint-action", "info-script", "new-volume-script", "rsh-command", "to-command", "use-compress-program",
}

var gitMixedSubcommands = map[string]struct{}{
	"bisect": {}, "branch": {}, "bundle": {}, "config": {}, "notes": {}, "reflog": {},
	"remote": {}, "replace": {}, "sparse-checkout": {}, "stash": {}, "submodule": {},
	"symbolic-ref": {}, "tag": {}, "worktree": {},
}

var gitExecSubcommands = map[string]struct{}{
	"credential": {}, "daemon": {}, "hook": {}, "instaweb": {}, "maintenance": {}, "send-email": {},
}

func matchesLongFlag(arg string, flagNames []string) bool {
	if !strings.HasPrefix(arg, "--") || len(arg) <= 2 {
		return false
	}
	name := arg[2:]
	if idx := strings.IndexByte(name, '='); idx >= 0 {
		name = name[:idx]
	}
	for _, flag := range flagNames {
		if name == flag || strings.HasPrefix(flag, name) {
			return true
		}
	}
	return false
}

func shortClusterHas(arg string, letters string) bool {
	if len(arg) < 2 || arg[0] != '-' || !((arg[1] >= 'A' && arg[1] <= 'Z') || (arg[1] >= 'a' && arg[1] <= 'z')) {
		return false
	}
	for _, letter := range arg[1:] {
		if strings.ContainsRune(letters, letter) {
			return true
		}
	}
	return false
}

var gitGlobalValueFlagPattern = regexp.MustCompile(`^--(git-dir|work-tree|namespace|super-prefix|attr-source)=`)

func gitArgumentsUnsafe(args []string) bool {
	index := 0
	for index < len(args) {
		arg := args[index]
		if arg == "--" {
			index++
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			break
		}
		if arg == "-c" || strings.HasPrefix(arg, "-c") || matchesLongFlag(arg, []string{"config-env", "exec-path"}) {
			return true
		}
		switch arg {
		case "-C", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--attr-source":
			index += 2
			continue
		}
		if gitGlobalValueFlagPattern.MatchString(arg) || containsString([]string{
			"-p", "--paginate", "--no-pager", "--bare", "--literal-pathspecs",
			"--glob-pathspecs", "--noglob-pathspecs", "--icase-pathspecs",
			"--no-optional-locks", "--no-replace-objects", "--version", "--help", "-h",
		}, arg) {
			index++
			continue
		}
		return true
	}
	if index >= len(args) {
		return false
	}
	subcommand := args[index]
	rest := args[index+1:]
	if _, ok := gitExecSubcommands[subcommand]; ok {
		return true
	}
	if HasWriteOrExecFlag("git", rest) {
		return true
	}
	for _, arg := range rest {
		if matchesLongFlag(arg, []string{
			"upload-pack", "receive-pack", "exec", "output", "open-files-in-pager",
			"ext-diff", "textconv", "config-env", "lost-found",
		}) || strings.HasPrefix(arg, "ext::") {
			return true
		}
	}
	if subcommand == "grep" {
		for _, arg := range rest {
			if shortClusterHas(arg, "O") {
				return true
			}
		}
	}
	if subcommand == "archive" {
		for _, arg := range rest {
			if matchesLongFlag(arg, []string{"remote"}) {
				return true
			}
		}
	}
	if _, ok := gitMixedSubcommands[subcommand]; ok {
		return !IsReadOnlyGitArguments(subcommand, rest)
	}
	return false
}

func commandArgumentsUnsafe(words []string) bool {
	index := 0
	for index < len(words) && bashAssignmentPattern.MatchString(words[index]) {
		if IsDangerousEnvAssignment(words[index]) {
			return true
		}
		index++
	}
	for index < len(words) {
		if _, ok := leadingKeywords[words[index]]; ok {
			index++
			continue
		}
		break
	}
	if index >= len(words) {
		return false
	}
	program := bashBaseName(leadingProgramPrefix.ReplaceAllString(words[index], ""))
	args := words[index+1:]

	if _, ok := neverByShapePrograms[program]; ok {
		return true
	}
	if HasWriteOrExecFlag(program, args) {
		return true
	}
	switch program {
	case "find":
		for _, arg := range args {
			for _, predicate := range findWriteOrExecPredicates {
				if arg == predicate || strings.HasPrefix(arg, predicate) {
					return true
				}
			}
		}
		return false
	case "fd":
		for _, arg := range args {
			if matchesLongFlag(arg, []string{"exec", "exec-batch"}) || shortClusterHas(arg, "xX") {
				return true
			}
		}
		return false
	case "sort":
		for _, arg := range args {
			if matchesLongFlag(arg, []string{"output", "compress-program"}) || shortClusterHas(arg, "o") {
				return true
			}
		}
		return false
	case "sed":
		return !IsReadOnlySedArguments(args)
	case "uniq":
		return !IsReadOnlyUniqArguments(args)
	case "hostname":
		return !IsReadOnlyHostnameArguments(args)
	case "date":
		for _, arg := range args {
			if !strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "+") {
				return true
			}
		}
		return false
	case "rg":
		for _, arg := range args {
			if matchesLongFlag(arg, []string{"pre", "pre-glob", "hostname-bin", "search-zip"}) || shortClusterHas(arg, "z") {
				return true
			}
		}
		return false
	case "tar":
		for _, arg := range args {
			if matchesLongFlag(arg, tarExecFlags) || shortClusterHas(arg, "IF") {
				return true
			}
		}
		return false
	case "git":
		return gitArgumentsUnsafe(args)
	default:
		return false
	}
}

// HasUnsafeShapeArguments 报告片段参数是否带有形状规则无法回答的执行/写入副作用。
func HasUnsafeShapeArguments(segment string) bool {
	cleaned := expandUnquotedIfs(strings.ReplaceAll(segment, "\\\n", ""))
	if commandArgumentsUnsafe(shellWords(strings.TrimSpace(cleaned))) {
		return true
	}
	for _, candidate := range NormalizeSegmentForDeny(segment) {
		if commandArgumentsUnsafe(shellWords(candidate)) {
			return true
		}
	}
	return false
}

// BashCommandMatches 报告整条命令是否被规则覆盖；带通配符的形状规则要覆盖每个实际运行的分段。
func BashCommandMatches(command, pattern string) bool {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" || pattern == "" {
		return false
	}
	if !strings.Contains(pattern, "*") && !strings.Contains(pattern, "?") {
		return trimmed == pattern
	}
	segments := CommandSegments(trimmed)
	if len(segments) == 0 {
		return false
	}
	for _, segment := range segments {
		if hasEmbeddedCode(segment) || HasRedirection(segment) || IsCommandRiskyAlone(segment) || HasUnsafeShapeArguments(segment) {
			return false
		}
	}
	for _, segment := range segments {
		if !shapeMatches(segment, pattern) {
			return false
		}
	}
	return true
}

// BashCommandMatchesAnySegment 是 ask/exclude 的限制性匹配：任一分段（含归一化拼写）命中即触发。
func BashCommandMatchesAnySegment(command, pattern string) bool {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" || pattern == "" {
		return false
	}
	if !strings.Contains(pattern, "*") && !strings.Contains(pattern, "?") {
		if trimmed == pattern {
			return true
		}
		for _, candidate := range denyCandidates(trimmed) {
			if candidate == pattern {
				return true
			}
		}
		return false
	}
	for _, candidate := range denyCandidates(trimmed) {
		if shapeMatches(candidate, pattern) {
			return true
		}
	}
	return false
}
