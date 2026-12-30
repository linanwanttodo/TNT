// workflow 脚本沙箱：meta 提取、静态逃逸扫描，以及在独立 node 子进程内的
// `vm` 上下文里执行脚本。
//
// 为什么是子进程：`vm` 超时只约束第一段同步代码，`await agent(); while
// (true) {}` 会冻住宿主进程且取消回调无法运行。脚本因此跑在自己的进程里，
// 宿主只与它交换 JSON 字符串，所以同步死循环（或 getter/Proxy 陷阱）最多
// 卡住子进程。心跳看门狗在事件循环停转超过 syncTimeoutMs（默认 30s）时硬
// 终止子进程，可选墙钟上限与运行取消也会立刻终止它。子进程拿到空环境与内存
// 上限，即便沙箱被逃逸也继承不到宿主秘密。
//
// 隔离要点（与 TS 一致）：
//   - 上下文里是全新的内置对象，没有宿主全局：没有 process、require、
//     console、定时器、fetch、fs 或网络。
//   - `codeGeneration.strings` 关闭，context 内的 eval / Function 无法编译代码。
//   - 注入的全局由上下文内的 bootstrap 脚本定义，并在闭包里捕获桥对象；
//     脚本与宿主之间只交换在子进程里序列化的 JSON 字符串。
//   - parallel / pipeline 在 bootstrap 里实现，其语义（条目失败得到 null 并
//     记日志，取消时重新抛出）与旧宿主实现一致。
//   - 静态扫描额外提前拒绝明显的逃逸写法（require / process / import / eval /
//     Function / globalThis / .constructor / 定时器 …），给出清晰错误而不是
//     裸的 ReferenceError。这是纵深防御而非边界本身。
//
// 来源：core/workflow/sandbox.ts
package workflow

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// WorkflowSandboxBridge 是运行时提供给沙箱的宿主桥。
type WorkflowSandboxBridge struct {
	// Agent 的 prompt/opts 在宿主侧已解析；返回值由沙箱 JSON 编码后回传。
	// order 是按消息到达顺序分配的票号（从 0 开始），用于恢复脚本调用顺序。
	Agent func(prompt string, opts any, order int) (any, error)
	Phase func(title string)
	Log   func(message string)
	// ArgsJSON 是 JSON 编码后的 args，在上下文内解析；nil 表示无 args。
	ArgsJSON *string
	Budget   WorkflowScriptBudget
}

// WorkflowScriptBudget 是脚本可见的预算读数。
type WorkflowScriptBudget struct {
	TotalUsd    *float64
	TotalTokens *int
	// 每次 agent RPC 落定时读取并推给 worker，使 await 之后的
	// budget.spentUsd() 是最新的。
	SpentUsd    func() float64
	SpentTokens func() int
}

// ExecuteWorkflowScriptOptions 是沙箱执行选项。
type ExecuteWorkflowScriptOptions struct {
	// Signal 关闭时立即终止 worker（死循环也包含）。
	Signal <-chan struct{}
	// SyncTimeoutMs 是脚本阻塞线程而不让 worker 事件循环转动的上限，
	// 默认 30_000；await agent() 的等待不计入。
	SyncTimeoutMs int
	// WallTimeoutMs 是可选的整墙钟上限。
	WallTimeoutMs int
}

// WorkflowScriptTimeoutError 表示脚本因超时被硬终止。
type WorkflowScriptTimeoutError struct {
	Message string
}

func (e *WorkflowScriptTimeoutError) Error() string { return e.Message }

// ErrorName 对应 JS 错误名的判定。
func (e *WorkflowScriptTimeoutError) ErrorName() string { return "WorkflowScriptTimeoutError" }

/* ------------------------------------------------------------------ */
/* Meta 提取                                                           */
/* ------------------------------------------------------------------ */

var metaDeclaration = regexp.MustCompile(`export\s+const\s+meta\s*(?::\s*[\w<>\[\],\s|&.?]+?)?=\s*`)

type span struct {
	text string
	end  int
}

// scanBalancedObject 从 start（必须是 `{`）开始扫描成对的 `{...}`。
func scanBalancedObject(source string, start int) (span, bool) {
	depth := 0
	for i := start; i < len(source); {
		ch := source[i]
		next := byte(0)
		if i+1 < len(source) {
			next = source[i+1]
		}
		if ch == '/' && next == '/' {
			if nl := strings.IndexByte(source[i:], '\n'); nl == -1 {
				i = len(source)
			} else {
				i += nl
			}
			continue
		}
		if ch == '/' && next == '*' {
			close := strings.Index(source[i+2:], "*/")
			if close == -1 {
				return span{}, false
			}
			i += close + 4
			continue
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			after := skipString(source, i)
			if after == -1 {
				return span{}, false
			}
			i = after
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				return span{text: source[start : i+1], end: i + 1}, true
			}
		}
		i++
	}
	return span{}, false
}

// skipString 返回 start 处字符串结束后的下标；未闭合返回 -1。
func skipString(source string, start int) int {
	quote := source[start]
	for i := start + 1; i < len(source); {
		ch := source[i]
		if ch == '\\' {
			i += 2
			continue
		}
		if quote == '`' && ch == '$' && i+1 < len(source) && source[i+1] == '{' {
			// 模板插值：跳过成对表达式。
			depth := 1
			i += 2
			for i < len(source) && depth > 0 {
				c := source[i]
				if c == '"' || c == '\'' || c == '`' {
					after := skipString(source, i)
					if after == -1 {
						return -1
					}
					i = after
					continue
				}
				if c == '{' {
					depth++
				} else if c == '}' {
					depth--
				}
				i++
			}
			continue
		}
		if ch == quote {
			return i + 1
		}
		if quote != '`' && ch == '\n' {
			return -1
		}
		i++
	}
	return -1
}

type metaStatement struct {
	literal string
	start   int
	end     int
}

func findMetaStatement(script string) (metaStatement, bool) {
	loc := metaDeclaration.FindStringIndex(script)
	if loc == nil {
		return metaStatement{}, false
	}
	objectStart := loc[1]
	if objectStart >= len(script) || script[objectStart] != '{' {
		return metaStatement{}, false
	}
	balanced, ok := scanBalancedObject(script, objectStart)
	if !ok {
		return metaStatement{}, false
	}
	end := balanced.end
	// 吞掉尾部的一个分号（以及它之前的水平空白）。
	probe := end
	for probe < len(script) && (script[probe] == ' ' || script[probe] == '\t') {
		probe++
	}
	if probe < len(script) && script[probe] == ';' {
		end = probe + 1
	}
	return metaStatement{literal: balanced.text, start: loc[0], end: end}, true
}

/* 安全字面量解析：只接受 JSON 风格字面量，不执行任何东西。 */

type literalParser struct {
	source string
	pos    int
}

func (p *literalParser) parse() (any, error) {
	value, err := p.parseValue()
	if err != nil {
		return nil, err
	}
	p.skipTrivia()
	if p.pos != len(p.source) {
		return nil, errors.New("trailing content after literal")
	}
	return value, nil
}

func (p *literalParser) skipTrivia() {
	for p.pos < len(p.source) {
		ch := p.source[p.pos]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			p.pos++
			continue
		}
		if ch == '/' && p.pos+1 < len(p.source) && p.source[p.pos+1] == '/' {
			if nl := strings.IndexByte(p.source[p.pos:], '\n'); nl == -1 {
				p.pos = len(p.source)
			} else {
				p.pos += nl
			}
			continue
		}
		if ch == '/' && p.pos+1 < len(p.source) && p.source[p.pos+1] == '*' {
			close := strings.Index(p.source[p.pos+2:], "*/")
			if close == -1 {
				p.pos = len(p.source)
				return
			}
			p.pos += close + 4
			continue
		}
		return
	}
}

func (p *literalParser) expect(ch byte) error {
	p.skipTrivia()
	if p.pos >= len(p.source) || p.source[p.pos] != ch {
		return fmt.Errorf("expected %q at %d", string(ch), p.pos)
	}
	p.pos++
	return nil
}

func (p *literalParser) parseValue() (any, error) {
	p.skipTrivia()
	if p.pos >= len(p.source) {
		return nil, fmt.Errorf("non-literal value at %d", p.pos)
	}
	ch := p.source[p.pos]
	switch {
	case ch == '{':
		return p.parseObject()
	case ch == '[':
		return p.parseArray()
	case ch == '"' || ch == '\'' || ch == '`':
		return p.parseString()
	case ch == '-' || ch == '.' || (ch >= '0' && ch <= '9'):
		return p.parseNumber()
	}
	for _, word := range []struct {
		text  string
		value any
	}{
		{"true", true}, {"false", false}, {"null", nil}, {"undefined", nil},
	} {
		if strings.HasPrefix(p.source[p.pos:], word.text) {
			after := p.pos + len(word.text)
			if after >= len(p.source) || !isIdentChar(p.source[after]) {
				p.pos = after
				return word.value, nil
			}
		}
	}
	return nil, fmt.Errorf("non-literal value at %d", p.pos)
}

func isIdentChar(ch byte) bool {
	return ch == '_' || ch == '$' || (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
}

func (p *literalParser) parseObject() (any, error) {
	if err := p.expect('{'); err != nil {
		return nil, err
	}
	out := map[string]any{}
	p.skipTrivia()
	if p.pos < len(p.source) && p.source[p.pos] == '}' {
		p.pos++
		return out, nil
	}
	for {
		p.skipTrivia()
		if p.pos >= len(p.source) {
			return nil, fmt.Errorf("invalid object key at %d", p.pos)
		}
		ch := p.source[p.pos]
		var key string
		if ch == '"' || ch == '\'' || ch == '`' {
			parsed, err := p.parseString()
			if err != nil {
				return nil, err
			}
			key = parsed
		} else {
			start := p.pos
			if !isIdentStart(ch) {
				return nil, fmt.Errorf("invalid object key at %d", p.pos)
			}
			p.pos++
			for p.pos < len(p.source) && isIdentChar(p.source[p.pos]) {
				p.pos++
			}
			key = p.source[start:p.pos]
		}
		if err := p.expect(':'); err != nil {
			return nil, err
		}
		value, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		out[key] = value
		p.skipTrivia()
		if p.pos < len(p.source) && p.source[p.pos] == ',' {
			p.pos++
			p.skipTrivia()
			if p.pos < len(p.source) && p.source[p.pos] == '}' {
				p.pos++
				return out, nil
			}
			continue
		}
		if err := p.expect('}'); err != nil {
			return nil, err
		}
		return out, nil
	}
}

func isIdentStart(ch byte) bool {
	return ch == '_' || ch == '$' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
}

func (p *literalParser) parseArray() (any, error) {
	if err := p.expect('['); err != nil {
		return nil, err
	}
	out := []any{}
	p.skipTrivia()
	if p.pos < len(p.source) && p.source[p.pos] == ']' {
		p.pos++
		return out, nil
	}
	for {
		value, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		out = append(out, value)
		p.skipTrivia()
		if p.pos < len(p.source) && p.source[p.pos] == ',' {
			p.pos++
			p.skipTrivia()
			if p.pos < len(p.source) && p.source[p.pos] == ']' {
				p.pos++
				return out, nil
			}
			continue
		}
		if err := p.expect(']'); err != nil {
			return nil, err
		}
		return out, nil
	}
}

var escapeReplacer = regexp.MustCompile(`\\(.)`)

func (p *literalParser) parseString() (string, error) {
	start := p.pos
	end := skipString(p.source, start)
	if end == -1 {
		return "", errors.New("unterminated string")
	}
	raw := p.source[start:end]
	p.pos = end
	quote := raw[0]
	body := raw[1 : len(raw)-1]
	if quote == '`' && strings.Contains(body, "${") {
		return "", errors.New("template interpolation is not a literal")
	}
	if quote == '"' {
		var decoded string
		if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
			return "", err
		}
		return decoded, nil
	}
	return escapeReplacer.ReplaceAllStringFunc(body, func(match string) string {
		esc := match[1]
		switch esc {
		case 'n':
			return "\n"
		case 't':
			return "\t"
		case 'r':
			return "\r"
		default:
			return string(esc)
		}
	}), nil
}

var numberLiteral = regexp.MustCompile(`^-?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?`)

func (p *literalParser) parseNumber() (any, error) {
	match := numberLiteral.FindString(p.source[p.pos:])
	if match == "" {
		return nil, fmt.Errorf("invalid number at %d", p.pos)
	}
	p.pos += len(match)
	var value float64
	if _, err := fmt.Sscanf(match, "%g", &value); err != nil {
		return nil, fmt.Errorf("invalid number at %d", p.pos)
	}
	return value, nil
}

func toWorkflowMeta(value any) *WorkflowMeta {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	name, ok := record["name"].(string)
	if !ok || len(name) == 0 {
		return nil
	}
	meta := &WorkflowMeta{Name: name}
	if description, exists := record["description"]; exists {
		text, ok := description.(string)
		if !ok {
			return nil
		}
		meta.Description = text
	}
	if phases, exists := record["phases"]; exists {
		list, ok := phases.([]any)
		if !ok {
			return nil
		}
		names := make([]string, len(list))
		for index, entry := range list {
			text, ok := entry.(string)
			if !ok {
				return nil
			}
			names[index] = text
		}
		meta.Phases = names
	}
	return meta
}

// ParseWorkflowMeta 从脚本里解析 `export const meta = {...}`。字面量由安全
// 解析器求值（只允许对象 / 数组 / 字符串 / 数字 / 布尔 / null——没有标识符、
// 调用或插值）。缺失或非法时返回 nil。
func ParseWorkflowMeta(script string) *WorkflowMeta {
	statement, ok := findMetaStatement(script)
	if !ok {
		return nil
	}
	parser := &literalParser{source: statement.literal}
	value, err := parser.parse()
	if err != nil {
		return nil
	}
	return toWorkflowMeta(value)
}

// StripWorkflowMeta 去掉 `export const meta = {...};` 语句，让函数体能执行。
func StripWorkflowMeta(script string) string {
	statement, ok := findMetaStatement(script)
	if !ok {
		return script
	}
	return script[:statement.start] + script[statement.end:]
}

/* ------------------------------------------------------------------ */
/* 静态逃逸扫描                                                        */
/* ------------------------------------------------------------------ */

// blankTemplateLiteral 把模板字面量的文本抹成空白，但保留 `${...}` 插值
// （真实代码）可见；返回字面量结束后的下标。
func blankTemplateLiteral(source string, out []byte, start int, blank func(from, to int)) int {
	j := start + 1
	segmentStart := start
	for j < len(source) {
		if source[j] == '\\' {
			j += 2
			continue
		}
		if source[j] == '$' && j+1 < len(source) && source[j+1] == '{' {
			blank(segmentStart, j)
			depth := 1
			k := j + 2
			for k < len(source) && depth > 0 {
				c := source[k]
				if c == '"' || c == '\'' || c == '`' {
					after := skipString(source, k)
					if after == -1 {
						k = len(source)
					} else {
						k = after
					}
					continue
				}
				if c == '{' {
					depth++
				} else if c == '}' {
					depth--
				}
				k++
			}
			inner := blankNonCode(source[j+2 : k-1])
			for m := 0; m < len(inner) && j+2+m < len(out); m++ {
				out[j+2+m] = inner[m]
			}
			j = k
			segmentStart = k
			continue
		}
		if source[j] == '`' {
			j++
			break
		}
		j++
	}
	blank(segmentStart, j)
	return j
}

// blankNonCode 抹掉字符串 / 模板文本 / 注释 / 正则内容，避免标识符扫描被
// 文案误伤，同时保留模板插值里的真实代码。
func blankNonCode(source string) string {
	out := []byte(source)
	blank := func(from, to int) {
		for i := from; i < to && i < len(out); i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	lastSignificant := byte(0)
	isRegexPrefix := func(ch byte) bool {
		if ch == 0 {
			return true
		}
		return strings.IndexByte("(,=:[!&|?{};+-*%<>^~", ch) != -1
	}
	for i := 0; i < len(source); {
		ch := source[i]
		next := byte(0)
		if i+1 < len(source) {
			next = source[i+1]
		}
		if ch == '/' && next == '/' {
			end := len(source)
			if nl := strings.IndexByte(source[i:], '\n'); nl != -1 {
				end = i + nl
			}
			blank(i, end)
			i = end
			continue
		}
		if ch == '/' && next == '*' {
			end := len(source)
			if close := strings.Index(source[i+2:], "*/"); close != -1 {
				end = i + 2 + close + 2
			}
			blank(i, end)
			i = end
			continue
		}
		if ch == '"' || ch == '\'' {
			end := skipString(source, i)
			stop := end
			if stop == -1 {
				stop = len(source)
			}
			blank(i, stop)
			i = stop
			lastSignificant = '"'
			continue
		}
		if ch == '`' {
			i = blankTemplateLiteral(source, out, i, blank)
			lastSignificant = '"'
			continue
		}
		if ch == '/' && isRegexPrefix(lastSignificant) {
			j := i + 1
			inClass := false
			for j < len(source) {
				c := source[j]
				if c == '\\' {
					j += 2
					continue
				}
				if c == '[' {
					inClass = true
				} else if c == ']' {
					inClass = false
				} else if c == '/' && !inClass {
					j++
					break
				} else if c == '\n' {
					break
				}
				j++
			}
			for j < len(source) && ((source[j] >= 'a' && source[j] <= 'z') || (source[j] >= 'A' && source[j] <= 'Z')) {
				j++
			}
			blank(i, j)
			i = j
			lastSignificant = '"'
			continue
		}
		if ch != ' ' && ch != '\t' && ch != '\n' && ch != '\r' {
			lastSignificant = ch
		}
		i++
	}
	return string(out)
}

var forbiddenIdentifiers = []string{
	"require",
	"process",
	"eval",
	"Function",
	"globalThis",
	"Buffer",
	"__dirname",
	"__filename",
	"setTimeout",
	"setInterval",
	"setImmediate",
	"importScripts",
}

var (
	importCallPattern = regexp.MustCompile(`import\s*\(`)
	importStmtPattern = regexp.MustCompile(`import\s+[\w*{]`)
	exportPattern     = regexp.MustCompile(`export\b`)
	dotConstructor    = regexp.MustCompile(`\.\s*constructor\b`)
	dotProto          = regexp.MustCompile(`\.\s*__proto__\b`)
)

func isWordOrDotDollar(ch byte) bool {
	return isIdentChar(ch) || ch == '.'
}

// containsOutsideIdent 在 code 里找匹配，且匹配不能紧跟标识符字符或 `.`。
// （对应 TS 里 RE2 不支持的 (?<![\w$.]) 负向后顾。）
func containsOutsideIdent(code string, pattern *regexp.Regexp) bool {
	for _, loc := range pattern.FindAllStringIndex(code, -1) {
		if loc[0] > 0 && isWordOrDotDollar(code[loc[0]-1]) {
			continue
		}
		return true
	}
	return false
}

var bracketConstructorPatterns = func() []*regexp.Regexp {
	patterns := make([]*regexp.Regexp, 0, 6)
	for _, prop := range []string{"constructor", "__proto__"} {
		for _, quote := range []string{`"`, `'`, "`"} {
			patterns = append(patterns, regexp.MustCompile(`\[\s*`+regexp.QuoteMeta(quote)+prop+regexp.QuoteMeta(quote)+`\s*\]`))
		}
	}
	return patterns
}()

// ScanWorkflowScript 扫描（已剥掉 meta 的）脚本正文里的明显沙箱逃逸；
// 被拒绝时返回错误消息，干净时返回空串。
func ScanWorkflowScript(scriptBody string) string {
	for _, pattern := range bracketConstructorPatterns {
		if pattern.MatchString(scriptBody) {
			return `forbidden property access "constructor"/"__proto__"`
		}
	}
	code := blankNonCode(scriptBody)
	if containsOutsideIdent(code, importCallPattern) {
		return "dynamic import() is not available in workflow scripts"
	}
	if containsOutsideIdent(code, importStmtPattern) {
		return "import statements are not available in workflow scripts"
	}
	if containsOutsideIdent(code, exportPattern) {
		return "export statements are not available in workflow scripts (only export const meta)"
	}
	if dotConstructor.MatchString(code) || dotProto.MatchString(code) {
		return `forbidden property access "constructor"/"__proto__"`
	}
	for _, identifier := range forbiddenIdentifiers {
		pattern := regexp.MustCompile(`\b` + identifier + `\b`)
		if containsOutsideIdent(code, pattern) {
			return `forbidden identifier "` + identifier + `" in workflow script`
		}
	}
	return ""
}

/* ------------------------------------------------------------------ */
/* 执行（node 子进程）                                                 */
/* ------------------------------------------------------------------ */

const (
	defaultSyncTimeoutMs       = 30_000
	maxAgentOptsJSONChars      = 1_000_000
	maxAgentResultJSONChars    = 16_000_000
	maxScriptResultJSONChars   = 16_000_000
	maxLogMessageChars         = 4_000
	maxPhaseTitleChars         = 200
	workflowWorkerSourceGoFile = "tnt-workflow-worker.js"
)

// workflowBootstrap 在 vm 上下文内部求值：定义脚本全局并把子进程侧的桥
// 捕获进闭包。所有跨宿主的取值都在这里（子进程内）校验/序列化，所以脚本
// 对象里的 getter/Proxy 陷阱最多卡住子进程。
const workflowBootstrap = `
"use strict";
(() => {
  const host = globalThis.__workflowHost;
  delete globalThis.__workflowHost;
  delete globalThis.console;
  delete globalThis.Atomics;
  delete globalThis.SharedArrayBuffer;
  delete globalThis.WebAssembly;

  const MAX_DEPTH = 32;
  const MAX_OPTS_CHARS = 1000000;
  const MAX_LOG_CHARS = 4000;
  const MAX_PHASE_CHARS = 200;
  const MAX_LOGS = 1000;
  const MAX_PHASES = 1000;

  const stringifyLimited = (value) => {
    const ancestors = [];
    return JSON.stringify(value, function (key, val) {
      while (ancestors.length > 0 && ancestors[ancestors.length - 1] !== this) {
        ancestors.pop();
      }
      if (val !== null && typeof val === "object") {
        if (ancestors.includes(val)) {
          throw new TypeError("circular structure is not JSON-serializable");
        }
        ancestors.push(val);
        if (ancestors.length > MAX_DEPTH) {
          throw new TypeError(
            "value nested deeper than " + MAX_DEPTH + " levels is not allowed",
          );
        }
      }
      return val;
    });
  };

  const rethrow = (error) => {
    const wrapped = new Error(
      error && error.message ? String(error.message) : String(error),
    );
    if (error && error.name) {
      wrapped.name = String(error.name);
    }
    throw wrapped;
  };

  globalThis.agent = async (prompt, opts) => {
    if (typeof prompt !== "string") {
      throw new TypeError("agent(prompt, opts): prompt must be a string");
    }
    let optsJson;
    if (opts !== undefined && opts !== null) {
      if (typeof opts !== "object" || Array.isArray(opts)) {
        throw new TypeError("agent(prompt, opts): opts must be an object");
      }
      for (const field of ["agentType", "model", "label", "phase", "isolation"]) {
        if (opts[field] !== undefined && typeof opts[field] !== "string") {
          throw new TypeError("agent opts." + field + " must be a string");
        }
      }
      if (opts.retries !== undefined && typeof opts.retries !== "number") {
        throw new TypeError("agent opts.retries must be a number");
      }
      try {
        optsJson = stringifyLimited(opts);
      } catch (error) {
        throw new TypeError(
          "agent opts must be JSON-serializable: " +
            (error && error.message ? error.message : String(error)),
        );
      }
      if (optsJson === undefined || optsJson.length > MAX_OPTS_CHARS) {
        throw new TypeError(
          "agent opts must be JSON-serializable and under " +
            MAX_OPTS_CHARS +
            " characters",
        );
      }
    }
    try {
      const json = await host.agent(prompt, optsJson);
      return json === undefined ? undefined : JSON.parse(json);
    } catch (error) {
      rethrow(error);
    }
  };

  const isCancellation = (error) =>
    host.isCancelled() || (error && error.name === "AbortError");

  globalThis.parallel = async (thunks) => {
    if (!Array.isArray(thunks)) {
      throw new TypeError("parallel(thunks): thunks must be an array");
    }
    for (const thunk of thunks) {
      if (typeof thunk !== "function") {
        throw new TypeError("parallel(thunks): every item must be a function");
      }
    }
    return Promise.all(
      thunks.map(async (thunk, index) => {
        try {
          return await thunk();
        } catch (error) {
          if (isCancellation(error)) {
            throw error;
          }
          globalThis.log(
            "parallel item " +
              index +
              " failed: " +
              (error && error.message ? error.message : String(error)),
          );
          return null;
        }
      }),
    );
  };

  globalThis.pipeline = async (items, ...stages) => {
    if (!Array.isArray(items)) {
      throw new TypeError("pipeline(items, ...stages): items must be an array");
    }
    for (const stage of stages) {
      if (typeof stage !== "function") {
        throw new TypeError(
          "pipeline(items, ...stages): every stage must be a function",
        );
      }
    }
    return Promise.all(
      items.map(async (item, index) => {
        let prev = item;
        for (const stage of stages) {
          try {
            prev = await stage(prev, item, index);
          } catch (error) {
            if (isCancellation(error)) {
              throw error;
            }
            globalThis.log(
              "pipeline item " +
                index +
                " failed: " +
                (error && error.message ? error.message : String(error)),
            );
            return null;
          }
        }
        return prev;
      }),
    );
  };

  let phaseCount = 0;
  globalThis.phase = (title) => {
    if (typeof title !== "string") {
      throw new TypeError("phase(title): title must be a string");
    }
    if (phaseCount >= MAX_PHASES) {
      return;
    }
    phaseCount++;
    host.phase(title.slice(0, MAX_PHASE_CHARS));
  };

  let logCount = 0;
  globalThis.log = (message) => {
    if (logCount > MAX_LOGS) {
      return;
    }
    logCount++;
    if (logCount > MAX_LOGS) {
      host.log("[workflow logs truncated at " + MAX_LOGS + " entries]");
      return;
    }
    let text;
    if (typeof message === "string") {
      text = message;
    } else {
      try {
        text = stringifyLimited(message);
        if (text === undefined) {
          text = String(message);
        }
      } catch {
        text = "[unserializable log message]";
      }
    }
    host.log(text.slice(0, MAX_LOG_CHARS));
  };

  globalThis.args =
    host.argsJson === undefined ? undefined : JSON.parse(host.argsJson);
  globalThis.budget = Object.freeze({
    totalUsd: host.budget.totalUsd,
    totalTokens: host.budget.totalTokens,
    spentUsd: () => host.budget.spentUsd(),
    spentTokens: () => host.budget.spentTokens(),
    remainingUsd: () =>
      host.budget.totalUsd === undefined
        ? undefined
        : host.budget.totalUsd - host.budget.spentUsd(),
  });
})();
`

// workflowWorkerSource 是子进程入口。它保持自包含：只 require node 内置模块，
// 通过 stdin/stdout 每行一个 JSON 与宿主通话（取代 TS 里的 worker_threads）。
const workflowWorkerSource = `"use strict";
const vm = require("node:vm");

let config = null;

process.on("unhandledRejection", () => {});

let cancelled = false;
let spentUsd = 0;
let spentTokens = 0;
let nextId = 1;
const pending = new Map();

const send = (msg) => {
  try {
    process.stdout.write(JSON.stringify(msg) + "\n");
  } catch {
    // stdout closed: host already ended the run.
  }
};

function handleMessage(msg) {
  if (!msg || typeof msg !== "object") return;
  if (msg.type === "agent-result") {
    const entry = pending.get(msg.id);
    if (!entry) return;
    pending.delete(msg.id);
    if (msg.ok) {
      entry.resolve(msg.json);
    } else {
      const error = new Error(msg.message || "agent dispatch failed");
      error.name = msg.name || "Error";
      entry.reject(error);
    }
  } else if (msg.type === "budget") {
    spentUsd = msg.spentUsd;
    spentTokens = msg.spentTokens;
  } else if (msg.type === "cancelled") {
    cancelled = true;
  }
}

let buffer = "";
process.stdin.setEncoding("utf8");
process.stdin.on("data", (chunk) => {
  buffer += chunk;
  let index;
  while ((index = buffer.indexOf("\n")) !== -1) {
    const line = buffer.slice(0, index);
    buffer = buffer.slice(index + 1);
    if (!line.trim()) continue;
    let msg;
    try {
      msg = JSON.parse(line);
    } catch {
      continue;
    }
    if (config === null) {
      if (msg && msg.type === "init") start(msg);
      continue;
    }
    handleMessage(msg);
  }
});

function findUnserializable(value, path, seen, depth, state) {
  if (value === undefined || value === null) return undefined;
  const kind = typeof value;
  if (kind === "string" || kind === "boolean") return undefined;
  if (kind === "number") {
    return Number.isFinite(value)
      ? undefined
      : path + ": non-finite number is not JSON-serializable";
  }
  if (kind !== "object") {
    return path + ": " + kind + " is not JSON-serializable";
  }
  if (depth > 100) return path + ": nested deeper than 100 levels";
  state.nodes++;
  if (state.nodes > 100000) return path + ": more than 100000 nodes";
  if (seen.has(value)) {
    return path + ": circular reference is not JSON-serializable";
  }
  seen.add(value);
  try {
    if (Array.isArray(value)) {
      for (let i = 0; i < value.length; i++) {
        const problem = findUnserializable(
          value[i], path + "[" + i + "]", seen, depth + 1, state,
        );
        if (problem) return problem;
      }
      return undefined;
    }
    const proto = Object.getPrototypeOf(value);
    const isPlain =
      proto === null ||
      (typeof proto === "object" &&
        proto !== null &&
        Object.getPrototypeOf(proto) === null);
    if (!isPlain) return path + ": only plain objects are JSON-serializable";
    const entries = Object.entries(value);
    for (let i = 0; i < entries.length; i++) {
      const problem = findUnserializable(
        entries[i][1], path + "." + entries[i][0], seen, depth + 1, state,
      );
      if (problem) return problem;
    }
    return undefined;
  } finally {
    seen.delete(value);
  }
}

function start(cfg) {
  config = cfg;
  const bridge = {
    agent: (prompt, optsJson) =>
      new Promise((resolve, reject) => {
        const id = nextId++;
        pending.set(id, { resolve, reject });
        send({ type: "agent", id, prompt, optsJson });
      }),
    phase: (title) => send({ type: "phase", title }),
    log: (message) => send({ type: "log", message }),
    isCancelled: () => cancelled,
    argsJson: cfg.argsJson,
    budget: {
      totalUsd: cfg.budgetTotalUsd,
      totalTokens: cfg.budgetTotalTokens,
      spentUsd: () => spentUsd,
      spentTokens: () => spentTokens,
    },
  };

  setInterval(() => {
    send({ type: "heartbeat" });
  }, cfg.heartbeatMs);

  (async () => {
    try {
      const sandbox = Object.create(null);
      const context = vm.createContext(sandbox, {
        name: "tnt-workflow",
        codeGeneration: { strings: false, wasm: false },
      });
      sandbox.__workflowHost = bridge;
      new vm.Script(cfg.bootstrap, {
        filename: "workflow-bootstrap.js",
      }).runInContext(context);
      delete sandbox.__workflowHost;

      const wrapped = "(async () => {\n" + cfg.scriptBody + "\n})()";
      const compiled = new vm.Script(wrapped, { filename: "workflow.js" });
      const result = compiled.runInContext(context, {
        timeout: cfg.syncTimeoutMs,
      });
      const value = await result;
      if (value === undefined) {
        send({ type: "result" });
        return;
      }
      const problem = findUnserializable(value, "result", new Set(), 0, {
        nodes: 0,
      });
      if (problem) {
        throw new Error("workflow result is not serializable: " + problem);
      }
      const json = JSON.stringify(value);
      if (json === undefined || json.length > cfg.maxResultChars) {
        throw new Error(
          "workflow result is not serializable: exceeds " +
            cfg.maxResultChars +
            " characters",
        );
      }
      send({ type: "result", json });
    } catch (error) {
      send({
        type: "error",
        name: error && error.name ? String(error.name) : "Error",
        message: String(
          error && error.message ? error.message : error,
        ).slice(0, 4000),
      });
    }
  })();
}
`

type workerInitMessage struct {
	Type              string   `json:"type"`
	ScriptBody        string   `json:"scriptBody"`
	Bootstrap         string   `json:"bootstrap"`
	ArgsJSON          *string  `json:"argsJson,omitempty"`
	BudgetTotalUsd    *float64 `json:"budgetTotalUsd,omitempty"`
	BudgetTotalTokens *int     `json:"budgetTotalTokens,omitempty"`
	SyncTimeoutMs     int      `json:"syncTimeoutMs"`
	HeartbeatMs       int      `json:"heartbeatMs"`
	MaxResultChars    int      `json:"maxResultChars"`
}

type workerMessage struct {
	Type        string   `json:"type"`
	ID          any      `json:"id"`
	Prompt      *string  `json:"prompt"`
	OptsJSON    *string  `json:"optsJson"`
	Title       string   `json:"title"`
	Message     string   `json:"message"`
	Name        string   `json:"name"`
	JSON        *string  `json:"json"`
	SpentUsd    *float64 `json:"spentUsd"`
	SpentTokens *int     `json:"spentTokens"`
}

func positiveMs(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func isClosedChannel(ch <-chan struct{}) bool {
	if ch == nil {
		return false
	}
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func sliceChars(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

var vmTimeoutPattern = regexp.MustCompile(`^Script execution timed out after \d+ms$`)

// ExecuteWorkflowScript 在全新的 vm 上下文（独立子进程）里执行脚本正文
// （meta 已剥掉），只注入 workflow 全局。返回脚本的返回值（已在子进程里
// JSON 往返，是宿主的普通值）。
//
// 一旦落定，子进程总会被终止：完成、出错、取消、同步/看门狗超时、墙钟
// 超时都一样。因此脚本里任何位置的同步死循环都无法冻住或拖住宿主。
func ExecuteWorkflowScript(scriptBody string, bridge WorkflowSandboxBridge, options ExecuteWorkflowScriptOptions) (any, error) {
	syncTimeoutMs := positiveMs(options.SyncTimeoutMs, defaultSyncTimeoutMs)
	wallTimeoutMs := 0
	if options.WallTimeoutMs != 0 {
		wallTimeoutMs = positiveMs(options.WallTimeoutMs, defaultSyncTimeoutMs)
	}
	heartbeatMs := minInt(500, maxInt(25, syncTimeoutMs/4))

	if isClosedChannel(options.Signal) {
		return nil, &WorkflowCancelledError{Message: "workflow run cancelled"}
	}

	nodePath, err := exec.LookPath("node")
	if err != nil {
		return nil, fmt.Errorf("workflow script worker failed: node is unavailable: %v", err)
	}
	tempDir, err := os.MkdirTemp("", "tnt-workflow-")
	if err != nil {
		return nil, fmt.Errorf("workflow script worker failed: %v", err)
	}
	defer os.RemoveAll(tempDir)
	workerFile := filepath.Join(tempDir, workflowWorkerSourceGoFile)
	if err := os.WriteFile(workerFile, []byte(workflowWorkerSource), 0o600); err != nil {
		return nil, fmt.Errorf("workflow script worker failed: %v", err)
	}

	cmd := exec.Command(nodePath, workerFile)
	// 不继承宿主环境变量：沙箱逃逸也拿不到秘密与宿主开关。
	cmd.Env = []string{}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("workflow script worker failed: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("workflow script worker failed: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("workflow script worker failed: %v", err)
	}

	var writeMu sync.Mutex
	writeMessage := func(message any) {
		data, err := json.Marshal(message)
		if err != nil {
			return
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_, _ = stdin.Write(append(data, '\n'))
	}

	var settled atomic.Bool
	type resultBox struct {
		value any
		err   error
	}
	outcome := make(chan resultBox, 1)
	finish := func(value any, err error) {
		if settled.CompareAndSwap(false, true) {
			_ = cmd.Process.Kill()
			outcome <- resultBox{value: value, err: err}
		}
	}
	isSettled := func() bool { return settled.Load() }

	var lastHeartbeat atomic.Int64
	lastHeartbeat.Store(time.Now().UnixMilli())

	messages := make(chan workerMessage, 64)
	agentMessageCount := 0
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer close(messages)
		reader := bufio.NewReaderSize(stdout, 1<<20)
		for {
			line, readErr := reader.ReadBytes('\n')
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				var message workerMessage
				if json.Unmarshal(trimmed, &message) == nil {
					if message.Type == "heartbeat" {
						lastHeartbeat.Store(time.Now().UnixMilli())
						continue
					}
					if isSettled() {
						continue
					}
					messages <- message
				}
			}
			if readErr != nil {
				return
			}
		}
	}()

	initMessage := workerInitMessage{
		Type:           "init",
		ScriptBody:     scriptBody,
		Bootstrap:      workflowBootstrap,
		ArgsJSON:       bridge.ArgsJSON,
		SyncTimeoutMs:  syncTimeoutMs,
		HeartbeatMs:    heartbeatMs,
		MaxResultChars: maxScriptResultJSONChars,
	}
	initMessage.BudgetTotalUsd = bridge.Budget.TotalUsd
	initMessage.BudgetTotalTokens = bridge.Budget.TotalTokens
	writeMessage(initMessage)

	tickInterval := time.Duration(minInt(250, maxInt(25, syncTimeoutMs/4))) * time.Millisecond
	watchdog := time.NewTicker(tickInterval)
	defer watchdog.Stop()
	var wallTimer *time.Timer
	var wallC <-chan time.Time
	if wallTimeoutMs != 0 {
		wallTimer = time.NewTimer(time.Duration(wallTimeoutMs) * time.Millisecond)
		defer wallTimer.Stop()
		wallC = wallTimer.C
	}

	errName := func(err error) string {
		var named interface{ ErrorName() string }
		if errors.As(err, &named) {
			return named.ErrorName()
		}
		return "Error"
	}

	reply := func(id any, ok bool, payload map[string]any) {
		// 先发预算：postMessage 的顺序保证 worker 的 spent 缓存在脚本恢复前
		// 已是最新。
		spentUsd := 0.0
		spentTokens := 0
		if bridge.Budget.SpentUsd != nil {
			spentUsd = bridge.Budget.SpentUsd()
		}
		if bridge.Budget.SpentTokens != nil {
			spentTokens = bridge.Budget.SpentTokens()
		}
		writeMessage(map[string]any{
			"type":        "budget",
			"spentUsd":    spentUsd,
			"spentTokens": spentTokens,
		})
		message := map[string]any{"type": "agent-result", "id": id, "ok": ok}
		for key, value := range payload {
			message[key] = value
		}
		writeMessage(message)
	}

	for {
		select {
		case box := <-outcome:
			<-readerDone
			_ = cmd.Wait()
			return box.value, box.err
		case <-options.Signal:
			writeMessage(map[string]any{"type": "cancelled"})
			finish(nil, &WorkflowCancelledError{Message: "workflow run cancelled"})
		case <-wallC:
			finish(nil, &WorkflowScriptTimeoutError{Message: fmt.Sprintf(
				"workflow script exceeded its %dms wall-clock limit and was terminated",
				wallTimeoutMs,
			)})
		case <-watchdog.C:
			if time.Now().UnixMilli()-lastHeartbeat.Load() > int64(syncTimeoutMs) {
				finish(nil, &WorkflowScriptTimeoutError{Message: fmt.Sprintf(
					"workflow script blocked its thread for over %dms (synchronous infinite loop?) and was terminated",
					syncTimeoutMs,
				)})
			}
		case message, ok := <-messages:
			if !ok {
				waitErr := cmd.Wait()
				code := 0
				if waitErr != nil {
					var exitErr *exec.ExitError
					if errors.As(waitErr, &exitErr) {
						code = exitErr.ExitCode()
					} else {
						code = 1
					}
				}
				finish(nil, fmt.Errorf("workflow script worker exited unexpectedly (code %d)", code))
				continue
			}
			switch message.Type {
			case "phase":
				if bridge.Phase != nil {
					bridge.Phase(sliceChars(message.Title, maxPhaseTitleChars))
				}
			case "log":
				if bridge.Log != nil {
					bridge.Log(sliceChars(message.Message, maxLogMessageChars))
				}
			case "agent":
				agentOrder := agentMessageCount
				agentMessageCount++
				prompt := message.Prompt
				optsJSON := message.OptsJSON
				if prompt == nil || (optsJSON != nil && len(*optsJSON) > maxAgentOptsJSONChars) {
					reply(message.ID, false, map[string]any{
						"name":    "TypeError",
						"message": "agent(prompt, opts): invalid prompt or opts",
					})
					continue
				}
				var opts any
				if optsJSON != nil {
					var parsed any
					if err := json.Unmarshal([]byte(*optsJSON), &parsed); err != nil {
						reply(message.ID, false, map[string]any{
							"name":    "TypeError",
							"message": "agent opts must be JSON-serializable",
						})
						continue
					}
					opts = parsed
				}
				go func(id any, prompt string, opts any, order int) {
					value, callErr := bridge.Agent(prompt, opts, order)
					if callErr != nil {
						reply(id, false, map[string]any{
							"name":    errName(callErr),
							"message": sliceChars(callErr.Error(), 4000),
						})
						return
					}
					if value == nil {
						reply(id, true, nil)
						return
					}
					data, marshalErr := json.Marshal(value)
					if marshalErr != nil || len(data) > maxAgentResultJSONChars {
						reply(id, false, map[string]any{
							"name":    "Error",
							"message": "agent result is not JSON-serializable or too large",
						})
						return
					}
					text := string(data)
					reply(id, true, map[string]any{"json": text})
				}(message.ID, *prompt, opts, agentOrder)
			case "result":
				if message.JSON == nil {
					finish(nil, nil)
					continue
				}
				if len(*message.JSON) > maxScriptResultJSONChars {
					finish(nil, errors.New("workflow result is not serializable: too large"))
					continue
				}
				var value any
				if err := json.Unmarshal([]byte(*message.JSON), &value); err != nil {
					finish(nil, errors.New("workflow result is not serializable"))
					continue
				}
				finish(value, nil)
			case "error":
				rawMessage := "workflow script failed"
				if message.Message != "" {
					rawMessage = sliceChars(message.Message, 4000)
				}
				if vmTimeoutPattern.MatchString(rawMessage) {
					finish(nil, &WorkflowScriptTimeoutError{Message: fmt.Sprintf(
						"workflow script blocked its thread for over %dms (synchronous infinite loop?) and was terminated",
						syncTimeoutMs,
					)})
					continue
				}
				name := message.Name
				if name == "" {
					name = "Error"
				}
				if name == "AbortError" {
					finish(nil, &WorkflowCancelledError{Message: rawMessage})
					continue
				}
				finish(nil, &ScriptExecutionError{Message: rawMessage, Name: name})
			}
		}
	}
}

// ScriptExecutionError 是脚本抛出的错误的宿主侧表示（保留 JS 错误名）。
type ScriptExecutionError struct {
	Message string
	Name    string
}

func (e *ScriptExecutionError) Error() string { return e.Message }

// ErrorName 对应 JS 错误的 name。
func (e *ScriptExecutionError) ErrorName() string {
	if e.Name == "" {
		return "Error"
	}
	return e.Name
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
