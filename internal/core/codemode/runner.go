// Code Mode（只读试点）：模型写一段短程序，用循环/分支/并发组合只读工具；
// 中间结果留在脚本变量里，只有返回值进入对话。执行完全复用 workflow 沙箱
// （worker 隔离、心跳看门狗、逃逸扫描、仅 JSON 边界）：`tools.*` 表面是宿主
// 生成的 prelude，其调用以 JSON 信封走沙箱的 agent() RPC 通道。宿主桥只接受
// 该信封里的白名单工具，直接 agent() 自由提示词会被拒绝而不是派生子代理。
// 权限检查由调用方在 dispatch 里按调用做；本模块负责上限、记账与错误信封。
//
// 来源：core/codemode/runner.ts
package codemode

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"
)

// CodeToolCallRecord 是一次工具调用记录。
type CodeToolCallRecord struct {
	Tool        string `json:"tool"`
	Ok          bool   `json:"ok"`
	Denied      bool   `json:"denied,omitempty"`
	ResultChars int    `json:"resultChars"`
	Error       string `json:"error,omitempty"`
}

// CodeModeMetrics 是一次脚本执行的度量。
type CodeModeMetrics struct {
	Success    bool  `json:"success"`
	DurationMs int64 `json:"durationMs"`
	Calls      int   `json:"calls"`
	Denied     int   `json:"denied"`
	Errors     int   `json:"errors"`
	// IntermediateChars 是运行时内工具结果产生的总字符数。
	IntermediateChars int `json:"intermediateChars"`
	// ReturnedChars 是真正返回给对话的字符数。
	ReturnedChars int `json:"returnedChars"`
	// FilterRatio = intermediateChars / returnedChars；>1 表示过滤节省了上下文。
	FilterRatio float64 `json:"filterRatio"`
}

// CodeModeResult 是脚本执行结果。
type CodeModeResult struct {
	Value   any                  `json:"value"`
	Logs    []string             `json:"logs"`
	Calls   []CodeToolCallRecord `json:"calls"`
	Metrics CodeModeMetrics      `json:"metrics"`
}

// CodeToolDispatch 是宿主提供的工具分发（含权限检查）。
type CodeToolDispatch func(tool string, args map[string]any, signal <-chan struct{}) (string, error)

// RunCodeScriptOptions 是运行脚本的选项。
type RunCodeScriptOptions struct {
	// Tools 是脚本可经 tools.<name> 调用的白名单工具名。
	Tools    []string
	Dispatch CodeToolDispatch
	Signal   <-chan struct{}
	MaxCalls *int
	// MaxDenied 是允许的拒绝次数上限（重试风暴保护）。
	MaxDenied      *int
	SyncTimeoutMs  *int
	WallTimeoutMs  *int
	MaxReturnChars *int
}

const envelopeMarker = "__tnt_code_tool__"

func toolPrelude(tools []string) string {
	entries := make([]string, len(tools))
	for i, name := range tools {
		quotedName, _ := json.Marshal(name)
		nameText := string(quotedName)
		entries[i] = nameText + ": async (args) => {" +
			` const reply = await __rawAgent(JSON.stringify({` + envelopeMarker + `:1,tool:` + nameText + `,args:args ?? {}}));` +
			` if (reply && reply.__codeError) { const e = new Error(reply.__codeError); e.name = reply.__codeErrorName || "Error"; throw e; }` +
			` return reply ? reply.text : ""; }`
	}
	// 冻结表面并隐藏原始通道以增加随手滥用的难度；真正的边界是宿主信封校验。
	return strings.Join([]string{
		"const __rawAgent = agent;",
		"const tools = Object.freeze({" + strings.Join(entries, ",\n") + "});",
		"globalThis.agent = undefined;",
	}, "\n")
}

// NamedError 是带 name 的错误（对应 JS 的 err.name，例如 PermissionDenied）。
type NamedError struct {
	Message string
	Name    string
}

func (e *NamedError) Error() string { return e.Message }

// CodeModeError 是脚本失败时附带领账结果的错误（对应 enriched.codeMode）。
type CodeModeError struct {
	Message  string
	Name     string
	CodeMode *CodeModeResult
}

func (e *CodeModeError) Error() string { return e.Message }

// WorkflowScriptBudget 是沙箱桥的预算回调。
type WorkflowScriptBudget struct {
	TotalUSD    *float64
	TotalTokens *int
	SpentUSD    func() float64
	SpentTokens func() int
}

// WorkflowScriptBridge 是 core/workflow/sandbox.ts 中桥接对象的最小等价物。
type WorkflowScriptBridge struct {
	Agent    func(prompt string) (any, error)
	Phase    func(title string)
	Log      func(message string)
	ArgsJSON *string
	Budget   WorkflowScriptBudget
}

// ExecuteWorkflowScriptOptions 是沙箱执行选项。
type ExecuteWorkflowScriptOptions struct {
	Signal        <-chan struct{}
	SyncTimeoutMs int
	WallTimeoutMs int
}

// executeWorkflowScriptFn 指向核心 workflow 沙箱。
// shortcut: core/workflow/sandbox.ts 尚未落盘（batch 15.2），先保留注入点；
// 落盘后替换为 workflow.ExecuteWorkflowScript。
var executeWorkflowScriptFn func(scriptBody string, bridge WorkflowScriptBridge, options ExecuteWorkflowScriptOptions) (any, error)

// SetWorkflowScriptExecutor 注入 workflow 沙箱执行器（测试或后续接线使用）。
func SetWorkflowScriptExecutor(fn func(scriptBody string, bridge WorkflowScriptBridge, options ExecuteWorkflowScriptOptions) (any, error)) {
	executeWorkflowScriptFn = fn
}

type codeModeRun struct {
	mu                sync.Mutex
	options           RunCodeScriptOptions
	allowlist         map[string]struct{}
	maxCalls          int
	maxDenied         int
	cutoffMessage     string
	calls             []CodeToolCallRecord
	logs              []string
	denied            int
	deniedCapReached  bool
	reservedCalls     int
	intermediateChars int
	started           time.Time
}

type refuseError struct {
	message any
	name    string
}

func (r *codeModeRun) refuse(isDirect bool, message, name string) (any, error) {
	if isDirect {
		return nil, &NamedError{Message: message, Name: name}
	}
	return map[string]any{"__codeError": message, "__codeErrorName": name}, nil
}

func (r *codeModeRun) handleAgentPrompt(prompt string) (any, error) {
	var envelope map[string]any
	if parsed, err := parseJSONValue(prompt); err == nil {
		if object, ok := parsed.(map[string]any); ok {
			envelope = object
		}
	}
	isDirect := true
	if envelope != nil {
		if marker, ok := envelope[envelopeMarker].(float64); ok && marker == 1 {
			isDirect = false
		}
	}
	tool := "(direct agent)"
	if !isDirect {
		tool, _ = envelope["tool"].(string)
	}
	args := map[string]any{}
	if !isDirect {
		if rawArgs, ok := envelope["args"].(map[string]any); ok {
			args = rawArgs
		}
	}

	r.mu.Lock()
	// 两个上限都在分发/记账前生效；同步预留槽位避免并发 parallel() 越界。
	if r.deniedCapReached {
		r.mu.Unlock()
		return r.refuse(isDirect, r.cutoffMessage, "PermissionDenied")
	}
	if r.reservedCalls >= r.maxCalls {
		r.mu.Unlock()
		return r.refuse(isDirect, "Code script exceeded "+itoa(r.maxCalls)+" tool calls", "CallLimitExceeded")
	}

	if isDirect || !containsTool(r.allowlist, tool) {
		if r.denied >= r.maxDenied {
			r.deniedCapReached = true
			r.mu.Unlock()
			return r.refuse(isDirect, r.cutoffMessage, "PermissionDenied")
		}
		r.reservedCalls++
		message := "direct agent() calls are not available in Code scripts; use tools.*"
		errorText := message
		if !isDirect {
			message = `tool "` + tool + `" is not in the read-only Code pilot set (` + joinAllowlist(r.allowlist, r.options.Tools) + `)`
			errorText = "not in read-only pilot set"
		}
		r.denied++
		if r.denied >= r.maxDenied {
			r.deniedCapReached = true
		}
		r.calls = append(r.calls, CodeToolCallRecord{
			Tool: tool, Ok: false, Denied: true, ResultChars: 0, Error: errorText,
		})
		name := "PermissionDenied"
		if isDirect {
			name = "Error"
		}
		r.mu.Unlock()
		return r.refuse(isDirect, message, name)
	}

	r.reservedCalls++
	dispatch := r.options.Dispatch
	signal := r.options.Signal
	r.mu.Unlock()

	if dispatch == nil {
		r.mu.Lock()
		r.calls = append(r.calls, CodeToolCallRecord{
			Tool: tool, Ok: false, ResultChars: 0, Error: "tool dispatch is not configured",
		})
		r.mu.Unlock()
		return r.refuse(isDirect, "tool dispatch is not configured", "ToolError")
	}
	text, err := dispatch(tool, args, signal)
	if err == nil {
		r.mu.Lock()
		r.intermediateChars += len(text)
		r.calls = append(r.calls, CodeToolCallRecord{Tool: tool, Ok: true, ResultChars: len(text)})
		r.mu.Unlock()
		return map[string]any{"text": text}, nil
	}
	message := err.Error()
	var named *NamedError
	isDenied := errors.As(err, &named) && named.Name == "PermissionDenied"
	r.mu.Lock()
	defer r.mu.Unlock()
	if isDenied && (r.deniedCapReached || r.denied >= r.maxDenied) {
		r.deniedCapReached = true
		r.calls = append(r.calls, CodeToolCallRecord{
			Tool: tool, Ok: false, ResultChars: 0, Error: r.cutoffMessage,
		})
		return map[string]any{"__codeError": r.cutoffMessage, "__codeErrorName": "PermissionDenied"}, nil
	}
	if isDenied {
		r.denied++
		if r.denied >= r.maxDenied {
			r.deniedCapReached = true
		}
	}
	r.calls = append(r.calls, CodeToolCallRecord{
		Tool: tool, Ok: false, Denied: isDenied, ResultChars: 0, Error: message,
	})
	errorName := "ToolError"
	if isDenied {
		errorName = "PermissionDenied"
	}
	return map[string]any{"__codeError": message, "__codeErrorName": errorName}, nil
}

func containsTool(allowlist map[string]struct{}, tool string) bool {
	_, ok := allowlist[tool]
	return ok
}

func joinAllowlist(allowlist map[string]struct{}, order []string) string {
	parts := make([]string, 0, len(order))
	for _, name := range order {
		if _, ok := allowlist[name]; ok {
			parts = append(parts, name)
		}
	}
	return strings.Join(parts, ", ")
}

func itoa(value int) string {
	data, _ := json.Marshal(value)
	return string(data)
}

func parseJSONValue(raw string) (any, error) {
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, err
	}
	return parsed, nil
}

func (r *codeModeRun) finish(value any, success bool) CodeModeResult {
	returnedChars := 0
	if text, ok := value.(string); ok {
		returnedChars = len(text)
	} else if value != nil {
		if data, err := json.Marshal(value); err == nil {
			returnedChars = len(data)
		}
	}
	errorCount := 0
	for _, call := range r.calls {
		if !call.Ok && !call.Denied {
			errorCount++
		}
	}
	filterRatio := float64(r.intermediateChars)
	if returnedChars > 0 {
		filterRatio = math.Round((float64(r.intermediateChars)/float64(returnedChars))*100) / 100
	}
	logs := r.logs
	if logs == nil {
		logs = []string{}
	}
	calls := r.calls
	if calls == nil {
		calls = []CodeToolCallRecord{}
	}
	return CodeModeResult{
		Value: value,
		Logs:  logs,
		Calls: calls,
		Metrics: CodeModeMetrics{
			Success:           success,
			DurationMs:        time.Since(r.started).Milliseconds(),
			Calls:             len(r.calls),
			Denied:            r.denied,
			Errors:            errorCount,
			IntermediateChars: r.intermediateChars,
			ReturnedChars:     returnedChars,
			FilterRatio:       filterRatio,
		},
	}
}

// RunCodeScript 执行一段 Code Mode 脚本。
func RunCodeScript(script string, options RunCodeScriptOptions) (CodeModeResult, error) {
	run := &codeModeRun{
		options:   options,
		allowlist: map[string]struct{}{},
		maxCalls:  100,
		maxDenied: 3,
		started:   time.Now(),
	}
	for _, tool := range options.Tools {
		run.allowlist[tool] = struct{}{}
	}
	if options.MaxCalls != nil {
		run.maxCalls = *options.MaxCalls
	}
	if options.MaxDenied != nil {
		run.maxDenied = *options.MaxDenied
	}
	maxReturnChars := 16000
	if options.MaxReturnChars != nil {
		maxReturnChars = *options.MaxReturnChars
	}
	run.cutoffMessage = "Code script cut off after " + itoa(run.maxDenied) + " denied calls"

	if scanError := ScanWorkflowScript(script); scanError != "" {
		return CodeModeResult{}, errors.New("Code script rejected: " + scanError)
	}

	syncTimeoutMs := 10000
	if options.SyncTimeoutMs != nil {
		syncTimeoutMs = *options.SyncTimeoutMs
	}
	wallTimeoutMs := 120000
	if options.WallTimeoutMs != nil {
		wallTimeoutMs = *options.WallTimeoutMs
	}

	if executeWorkflowScriptFn == nil {
		run.calls = []CodeToolCallRecord{}
		result := run.finish(nil, false)
		return CodeModeResult{}, &CodeModeError{
			Message:  "Code script failed: workflow sandbox is not available",
			Name:     "Error",
			CodeMode: &result,
		}
	}

	bridge := WorkflowScriptBridge{
		Agent: run.handleAgentPrompt,
		Phase: func(title string) {},
		Log: func(message string) {
			if len(run.logs) < 100 {
				runes := []rune(message)
				if len(runes) > 500 {
					message = string(runes[:500])
				}
				run.logs = append(run.logs, message)
			}
		},
		ArgsJSON: nil,
		Budget: WorkflowScriptBudget{
			SpentUSD:    func() float64 { return 0 },
			SpentTokens: func() int { return 0 },
		},
	}

	value, err := executeWorkflowScriptFn(
		toolPrelude(options.Tools)+"\n"+script,
		bridge,
		ExecuteWorkflowScriptOptions{
			Signal:        options.Signal,
			SyncTimeoutMs: syncTimeoutMs,
			WallTimeoutMs: wallTimeoutMs,
		},
	)
	if err != nil {
		message := err.Error()
		name := "Error"
		var named *NamedError
		if errors.As(err, &named) && named.Name != "" {
			name = named.Name
		}
		completedLines := make([]string, len(run.calls))
		for i, call := range run.calls {
			status := "ok"
			if !call.Ok {
				status = "error"
				if call.Denied {
					status = "denied"
				}
			}
			completedLines[i] = itoa(i+1) + ". " + call.Tool + " " + status + " (" + itoa(call.ResultChars) + " chars)"
		}
		completed := strings.Join(completedLines, "\n")
		enriched := "Code script failed: " + message
		if completed != "" {
			enriched += "\nCompleted calls:\n" + completed
		} else {
			enriched += "\nNo tool calls completed."
		}
		if len(run.logs) > 0 {
			enriched += "\nScript logs:\n" + strings.Join(run.logs, "\n")
		}
		result := run.finish(nil, false)
		return CodeModeResult{}, &CodeModeError{Message: enriched, Name: name, CodeMode: &result}
	}

	serialized := ""
	hasSerialized := false
	if text, ok := value.(string); ok {
		serialized = text
		hasSerialized = true
	} else if value != nil {
		if data, err := json.Marshal(value); err == nil {
			serialized = string(data)
			hasSerialized = true
		}
	}
	if hasSerialized && len(serialized) > maxReturnChars {
		truncated := serialized[:maxReturnChars] +
			"\n[Code result truncated: " + itoa(len(serialized)) +
			" chars total, return a compact synthesis instead]"
		return run.finish(truncated, true), nil
	}
	return run.finish(value, true), nil
}

// ---------------------------------------------------------------------------
// 静态逃逸扫描：从 core/workflow/sandbox.ts 移植的最小副本。
// shortcut: workflow/sandbox.ts（batch 15.2）落盘后改用 workflow.ScanWorkflowScript。
// ---------------------------------------------------------------------------

var forbiddenIdentifiers = []string{
	"require", "process", "eval", "Function", "globalThis", "Buffer",
	"__dirname", "__filename", "setTimeout", "setInterval", "setImmediate",
	"importScripts",
}

var (
	bracketConstructorPattern  = regexp.MustCompile("\\[\\s*(?:'constructor'|\"constructor\"|`constructor`|'__proto__'|\"__proto__\"|`__proto__`)\\s*\\]")
	dotConstructorPattern      = regexp.MustCompile(`\.\s*constructor\b|\.\s*__proto__\b`)
	importCallPattern          = regexp.MustCompile(`import\s*\(`)
	importStatementPattern     = regexp.MustCompile(`import\s+[\w*{]`)
	exportPattern              = regexp.MustCompile(`export\b`)
	forbiddenIdentifierRegexes = func() []*regexp.Regexp {
		compiled := make([]*regexp.Regexp, len(forbiddenIdentifiers))
		for i, identifier := range forbiddenIdentifiers {
			compiled[i] = regexp.MustCompile(`\b` + regexp.QuoteMeta(identifier) + `\b`)
		}
		return compiled
	}()
)

func skipString(source string, start int) int {
	quote := source[start]
	i := start + 1
	for i < len(source) {
		ch := source[i]
		if ch == '\\' {
			i += 2
			continue
		}
		if quote == '`' && ch == '$' && i+1 < len(source) && source[i+1] == '{' {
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

func blankNonCode(source string) string {
	out := []byte(source)
	blank := func(from, to int) {
		for i := from; i < to && i < len(out); i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	blankTemplateLiteral := func(start int) int {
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
				innerEnd := k - 1
				if innerEnd < j+2 {
					innerEnd = j + 2
				}
				inner := blankNonCode(source[j+2 : innerEnd])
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

	i := 0
	lastSignificant := byte(0)
	for i < len(source) {
		ch := source[i]
		var next byte
		if i+1 < len(source) {
			next = source[i+1]
		}
		if ch == '/' && next == '/' {
			end := strings.IndexByte(source[i:], '\n')
			if end == -1 {
				end = len(source)
			} else {
				end += i
			}
			blank(i, end)
			i = end
			continue
		}
		if ch == '/' && next == '*' {
			closeIdx := strings.Index(source[i+2:], "*/")
			end := len(source)
			if closeIdx != -1 {
				end = i + 2 + closeIdx + 2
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
			i = blankTemplateLiteral(i)
			lastSignificant = '"'
			continue
		}
		if ch == '/' && (lastSignificant == 0 || strings.ContainsRune("(,=:[!&|?{};+-*%<>^~", rune(lastSignificant))) {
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

func hasForbiddenPrefixBefore(code string, index int) bool {
	if index <= 0 {
		return false
	}
	prev := code[index-1]
	return prev == '_' || prev == '$' || prev == '.' ||
		(prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9')
}

func findUnprefixed(code string, pattern *regexp.Regexp) bool {
	for _, loc := range pattern.FindAllStringIndex(code, -1) {
		if !hasForbiddenPrefixBefore(code, loc[0]) {
			return true
		}
	}
	return false
}

// ScanWorkflowScript 扫描脚本正文是否存在明显沙箱逃逸；返回错误文案或空串。
func ScanWorkflowScript(scriptBody string) string {
	if bracketConstructorPattern.MatchString(scriptBody) {
		return `forbidden property access "constructor"/"__proto__"`
	}
	code := blankNonCode(scriptBody)
	if findUnprefixed(code, importCallPattern) {
		return "dynamic import() is not available in workflow scripts"
	}
	if findUnprefixed(code, importStatementPattern) {
		return "import statements are not available in workflow scripts"
	}
	if findUnprefixed(code, exportPattern) {
		return "export statements are not available in workflow scripts (only export const meta)"
	}
	if dotConstructorPattern.MatchString(code) {
		return `forbidden property access "constructor"/"__proto__"`
	}
	for i, identifier := range forbiddenIdentifiers {
		if findUnprefixed(code, forbiddenIdentifierRegexes[i]) {
			return `forbidden identifier "` + identifier + `" in workflow script`
		}
	}
	return ""
}
