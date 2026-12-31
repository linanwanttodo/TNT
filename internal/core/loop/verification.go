// 验证阶段：改过文件的一轮在自称完成前还欠什么。
// 模型改完文件后要跑项目自己声明的检查；这里的状态是纯投影——
// 项目声明的脚本与实际观察到的结果，循环、headless 与测试读同一份答案。
//
// 来源：core/loop/verification.ts
package loop

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/evidence"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// ToolRunOutcome 是工具运行非正常结束时的说明（对应 core/tools/types.ts）。
// shortcut: core/tools/types.ts（batch 11）未落盘，先镜像用到的最小字段。
type ToolRunOutcome struct {
	Status string
	Reason string
}

// CheckKind 是检查类型。
type CheckKind string

const (
	CheckKindTest      CheckKind = "test"
	CheckKindTypecheck CheckKind = "typecheck"
	CheckKindLint      CheckKind = "lint"
	CheckKindBuild     CheckKind = "build"
	CheckKindCustom    CheckKind = "custom"
)

// ProjectScript 是项目声明的包脚本。
type ProjectScript struct {
	Name string
	Body string
}

// ProjectCheck 是一项项目检查。
type ProjectCheck struct {
	ID   string
	Kind CheckKind
	// Command 是模型应运行的命令行。
	Command string
	// Script 是检查对应的包脚本（若项目声明了）。
	Script *ProjectScript
	// Required 检查阻止"已验证"结束；可选检查只汇报。
	Required bool
}

// CheckResult 是一次检查的结果。
type CheckResult struct {
	CheckID string
	OK      bool
	// Output 是输出短尾，用于失败信息。
	Output *string
}

var scriptChecks = []struct {
	name     string
	kind     CheckKind
	required bool
}{
	{"typecheck", CheckKindTypecheck, true},
	{"lint", CheckKindLint, true},
	{"test", CheckKindTest, true},
	{"build", CheckKindBuild, false},
}

// commandSeparator 把命令行拆成依次执行的部分。
var commandSeparator = regexp.MustCompile(`\s*(?:&&|\|\||[;|\n])\s*`)

// scriptRunner 返回项目所用包管理器的脚本运行命令；未声明时按 npm 处理。
func scriptRunner(packageManager string) string {
	name := strings.ToLower(strings.TrimSpace(strings.Split(packageManager, "@")[0]))
	switch name {
	case "pnpm":
		return "pnpm run"
	case "yarn":
		return "yarn"
	case "bun":
		return "bun run"
	default:
		return "npm run"
	}
}

// ProjectChecksFromScripts 返回项目通过包脚本声明的检查。
// 只做子脚本的项（test:unit）不算项目级检查：跑它验证得比 test 少。
func ProjectChecksFromScripts(scripts map[string]string, packageManager string) []ProjectCheck {
	if scripts == nil {
		return nil
	}
	runner := scriptRunner(packageManager)
	var checks []ProjectCheck
	for _, spec := range scriptChecks {
		body, ok := scripts[spec.name]
		if !ok || strings.TrimSpace(body) == "" {
			continue
		}
		checks = append(checks, ProjectCheck{
			ID:       "npm:" + spec.name,
			Kind:     spec.kind,
			Command:  runner + " " + spec.name,
			Script:   &ProjectScript{Name: spec.name, Body: strings.TrimSpace(body)},
			Required: spec.required,
		})
	}
	return checks
}

// CheckCommandLabel 返回要运行的命令，并带上它代表的脚本。
func CheckCommandLabel(check ProjectCheck) string {
	if check.Script == nil {
		return check.Command
	}
	body := strings.TrimSpace(check.Script.Body)
	if body == "" || len(commandSeparator.Split(body, -1)) > 1 {
		return check.Command
	}
	return body + " (" + check.Command + ")"
}

// IsProjectEditTool 判断工具名是否像会编辑项目文件。
func IsProjectEditTool(toolName string) bool {
	switch toolName {
	case "Edit", "MultiEdit", "Write", "ApplyPatch", "NotebookEdit", "Delete":
		return true
	}
	return false
}

// FinalReadiness 是最终就绪判定未满足时报告给机读消费者的缺口。
type FinalReadiness struct {
	Attempts int      `json:"attempts,omitempty"`
	Missing  []string `json:"missing,omitempty"`
}

// VerificationState 记录一轮内是否编辑、计划中的检查与检查结果。
// 每次编辑与检查同时写进宿主证据账本（ledger），完成裁决只读账本，模型声明不能覆盖。
type VerificationState struct {
	changed bool
	planned []ProjectCheck
	results map[string]CheckResult
	ledger  *evidence.Ledger
}

// NewVerificationState 创建空的验证状态。
func NewVerificationState() *VerificationState {
	return &VerificationState{results: map[string]CheckResult{}, ledger: evidence.NewLedger()}
}

// Ledger 返回宿主证据账本。
func (s *VerificationState) Ledger() *evidence.Ledger {
	if s.ledger == nil {
		s.ledger = evidence.NewLedger()
	}
	return s.ledger
}

// CheckReceipt 把一条检查结果变成宿主回执：命令、成功与否与宿主分类都来自宿主观察。
func CheckReceipt(command string, succeeded bool, kind CommandResultKind) evidence.Receipt {
	classification := evidence.VerificationPassed
	if !succeeded || kind != CommandResultPass {
		classification = evidence.VerificationFailed
	}
	if kind == CommandResultPending {
		classification = evidence.VerificationNotRun
	}
	return evidence.Receipt{
		ToolName:     "Bash",
		Success:      succeeded && kind == CommandResultPass,
		Command:      strings.TrimSpace(command),
		Verification: classification,
	}
}

// NoteEdit 记录本轮改过项目文件：先前结果描述的是修改前的树，需重新验证。
func (s *VerificationState) NoteEdit() {
	s.changed = true
	s.results = map[string]CheckResult{}
	s.Ledger().Record(evidence.Receipt{ToolName: "Edit", Success: true, Mutation: true, Write: true})
}

// HasEdits 报告本轮是否改过文件。
func (s *VerificationState) HasEdits() bool { return s.changed }

// Plan 设置计划的检查清单。
func (s *VerificationState) Plan(checks []ProjectCheck) {
	s.planned = append([]ProjectCheck(nil), checks...)
	s.results = map[string]CheckResult{}
}

// Checks 返回计划的检查。
func (s *VerificationState) Checks() []ProjectCheck { return s.planned }

// Record 记录一项检查结果，并把宿主回执写进证据账本。
func (s *VerificationState) Record(result CheckResult) {
	s.results[result.CheckID] = result
	command := result.CheckID
	if check := s.CheckFor(result.CheckID); check != nil && check.Command != "" {
		command = check.Command
	}
	kind := CommandResultFail
	if result.OK {
		kind = CommandResultPass
	}
	s.Ledger().Record(CheckReceipt(command, result.OK, kind))
}

// Adjudicate 让宿主账本裁决本轮是否可宣称完成：模型只能声明，不能覆盖宿主回执。
// 被拒的完成声明累计进 false_completions，并落在 SessionLog 里。
func (s *VerificationState) Adjudicate(claim evidence.Claim) evidence.Result {
	result := s.Ledger().Adjudicate(claim)
	fields := map[string]any{
		"verdict":           string(result.Verdict),
		"claimed":           result.Claimed,
		"overridden":        result.Overridden,
		"false_completion":  result.FalseCompletion,
		"false_completions": s.Ledger().FalseCompletions(),
		"gaps":              len(result.Gaps),
	}
	if result.FalseCompletion {
		coreutil.SessionLog.Warn("Completion claim refused by host evidence", fields)
	} else {
		coreutil.SessionLog.Info("Completion adjudicated by host evidence", fields)
	}
	return result
}

// FalseCompletions 返回被宿主拒绝的模型完成声明次数。
func (s *VerificationState) FalseCompletions() int { return s.Ledger().FalseCompletions() }

// Pending 返回尚未上报结果的必需检查。
func (s *VerificationState) Pending() []ProjectCheck {
	var pending []ProjectCheck
	for _, check := range s.planned {
		if _, ok := s.results[check.ID]; check.Required && !ok {
			pending = append(pending, check)
		}
	}
	return pending
}

// Failures 返回失败的必需检查结果。
func (s *VerificationState) Failures() []CheckResult {
	var failures []CheckResult
	for _, check := range s.planned {
		if !check.Required {
			continue
		}
		result, ok := s.results[check.ID]
		if ok && !result.OK {
			failures = append(failures, result)
		}
	}
	return failures
}

// Satisfied 报告改过文件的一轮是否没有未完成的必需检查。
func (s *VerificationState) Satisfied() bool {
	return !s.changed || (len(s.Pending()) == 0 && len(s.Failures()) == 0)
}

// CheckFor 按 id 返回计划的检查。
func (s *VerificationState) CheckFor(checkID string) *ProjectCheck {
	for i := range s.planned {
		if s.planned[i].ID == checkID {
			return &s.planned[i]
		}
	}
	return nil
}

// CommandFor 返回失败结果对应的检查命令。
func (s *VerificationState) CommandFor(checkID string) *string {
	check := s.CheckFor(checkID)
	if check == nil {
		return nil
	}
	cmd := check.Command
	return &cmd
}

// Reset 清空状态。
func (s *VerificationState) Reset() {
	s.changed = false
	s.planned = nil
	s.results = map[string]CheckResult{}
}

// VerificationPrompt 返回让模型回到验证环节的指令；已满足或项目没声明检查时返回 nil。
func VerificationPrompt(state *VerificationState) *string {
	if !state.HasEdits() || len(state.Checks()) == 0 {
		return nil
	}
	if failures := state.Failures(); len(failures) > 0 {
		lines := make([]string, 0, len(failures))
		for _, result := range failures {
			command := result.CheckID
			if check := state.CheckFor(result.CheckID); check != nil {
				command = CheckCommandLabel(*check)
			}
			line := "- " + command
			if result.Output != nil && *result.Output != "" {
				line += "\n" + *result.Output
			}
			lines = append(lines, line)
		}
		message := "Your changes do not pass the project's checks:\n" + strings.Join(lines, "\n") +
			"\nFix the failures, then run the checks again before answering."
		return &message
	}
	if pending := state.Pending(); len(pending) > 0 {
		lines := make([]string, 0, len(pending))
		for _, check := range pending {
			lines = append(lines, "- "+CheckCommandLabel(check))
		}
		message := "You changed project files but have not verified them. Run these checks and fix any failure before answering:\n" + strings.Join(lines, "\n")
		return &message
	}
	return nil
}

// ProjectChecksFromPackageJSON 从 package.json 形状的对象加载检查列表。
func ProjectChecksFromPackageJSON(packageJSON any) []ProjectCheck {
	manifest, ok := packageJSON.(map[string]any)
	if !ok || manifest == nil {
		return nil
	}
	rawScripts, ok := manifest["scripts"].(map[string]any)
	if !ok || rawScripts == nil {
		return nil
	}
	scripts := make(map[string]string, len(rawScripts))
	for name, body := range rawScripts {
		if text, ok := body.(string); ok {
			scripts[name] = text
		}
	}
	packageManager := ""
	if pm, ok := manifest["packageManager"].(string); ok {
		packageManager = pm
	}
	return ProjectChecksFromScripts(scripts, packageManager)
}

var flagsWithValue = map[string]bool{
	"-f": true, "--file": true, "--makefile": true, "-C": true, "--directory": true,
	"-o": true, "--old-file": true, "--assume-old": true, "-W": true, "--what-if": true,
	"--new-file": true, "-I": true, "--include-dir": true, "-j": true, "--jobs": true,
	"--config": true, "-Z": true, "--justfile": true, "-d": true, "--working-directory": true,
	"--set": true, "--dotenv-path": true, "--shell": true, "--shell-arg": true,
	"--chooser": true, "--command": true, "--color": true,
}

var packageFlagsWithValue = map[string]bool{
	"--prefix": true, "--workspace": true, "-w": true, "--registry": true, "--cache": true,
	"--tag": true, "--otp": true, "--loglevel": true, "--userconfig": true,
	"--globalconfig": true, "--filter": true, "-C": true, "--dir": true,
}

var runnerPrefixes = [][]string{
	{"npx"},
	{"bunx"},
	{"pnpm", "exec"},
	{"npm", "exec"},
	{"pnpm", "dlx"},
	{"yarn", "dlx"},
}

var segmentWhitespace = regexp.MustCompile(`\s+`)
var envAssignmentRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
var quoteTrimRe = regexp.MustCompile(`^["']|["']$`)
var binaryStripDirRe = regexp.MustCompile(`^.*[\\/]`)
var binaryExtensionRe = regexp.MustCompile(`(?i)\.(?:cmd|exe)$`)

func segmentTokens(segment string) []string {
	parts := segmentWhitespace.Split(strings.TrimSpace(segment), -1)
	tokens := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		tokens = append(tokens, quoteTrimRe.ReplaceAllString(part, ""))
	}
	return tokens
}

func skipEnvAssignments(tokens []string) int {
	index := 0
	for index < len(tokens) && envAssignmentRe.MatchString(tokens[index]) {
		index++
	}
	return index
}

func normalizeBinary(token string) string {
	token = binaryStripDirRe.ReplaceAllString(token, "")
	token = binaryExtensionRe.ReplaceAllString(token, "")
	return strings.ToLower(token)
}

func nextPositional(tokens []string, start int) *string {
	index := start
	for index < len(tokens) {
		token := tokens[index]
		if !strings.HasPrefix(token, "-") && !strings.HasPrefix(token, "+") {
			v := token
			return &v
		}
		hasInlineValue := strings.Contains(token, "=")
		if !hasInlineValue && flagsWithValue[token] {
			index += 2
		} else {
			index++
		}
	}
	return nil
}

func nextNamed(tokens []string, start int, flags map[string]bool) (token *string, next int) {
	index := start
	for index < len(tokens) {
		t := tokens[index]
		if !strings.HasPrefix(t, "-") {
			v := t
			return &v, index + 1
		}
		hasInlineValue := strings.Contains(t, "=")
		if !hasInlineValue && flags[t] {
			index += 2
		} else {
			index++
		}
	}
	return nil, index
}

func stripRunnerPrefix(tokens []string) []string {
	index := skipEnvAssignments(tokens)
	for {
		matched := -1
		for pi, prefix := range runnerPrefixes {
			ok := true
			for offset, word := range prefix {
				pos := index + offset
				tok := ""
				if pos < len(tokens) {
					tok = tokens[pos]
				}
				if normalizeBinary(tok) != word {
					ok = false
					break
				}
			}
			if ok {
				matched = pi
				break
			}
		}
		if matched < 0 {
			break
		}
		index += len(runnerPrefixes[matched])
		for index < len(tokens) && strings.HasPrefix(tokens[index], "-") {
			index++
		}
	}
	if index > len(tokens) {
		index = len(tokens)
	}
	return tokens[index:]
}

func scriptNameRunInSegment(segment string) *string {
	tokens := segmentTokens(segment)
	index := skipEnvAssignments(tokens)
	binary := ""
	if index < len(tokens) {
		binary = normalizeBinary(tokens[index])
	}
	index++
	switch binary {
	case "npm":
		subcommand, next := nextNamed(tokens, index, packageFlagsWithValue)
		index = next
		if subcommand != nil && (*subcommand == "run" || *subcommand == "run-script") {
			script, _ := nextNamed(tokens, index, packageFlagsWithValue)
			return script
		}
		if subcommand != nil && (*subcommand == "test" || *subcommand == "t" || *subcommand == "tst") {
			v := "test"
			return &v
		}
		return nil
	case "pnpm", "yarn", "bun":
		subcommand, next := nextNamed(tokens, index, packageFlagsWithValue)
		index = next
		if subcommand != nil && (*subcommand == "run" || *subcommand == "run-script") {
			script, _ := nextNamed(tokens, index, packageFlagsWithValue)
			return script
		}
		return subcommand
	}
	return nil
}

func segmentRunsCommand(segment string, command string) bool {
	expected := segmentTokens(command)
	if len(expected) == 0 {
		return false
	}
	tokens := segmentTokens(segment)
	start := skipEnvAssignments(tokens)
	if start >= len(tokens) {
		return false
	}
	binary := tokens[start]
	if normalizeBinary(binary) != normalizeBinary(expected[0]) {
		return false
	}
	if len(expected) < 2 {
		return true
	}
	positional := nextPositional(tokens, start+1)
	return positional != nil && *positional == expected[1]
}

// segmentRunsScriptBody 判断段是否执行脚本正文的一段。
// 脚本原词必须在前且顺序一致，之后只允许 flag，因此 `vitest run unit` 不算 `vitest run`，
// 而 `vitest run --coverage` 算。
func segmentRunsScriptBody(segment string, body string) bool {
	expected := stripRunnerPrefix(segmentTokens(body))
	if len(expected) == 0 {
		return false
	}
	actual := stripRunnerPrefix(segmentTokens(segment))
	if len(actual) < len(expected) {
		return false
	}
	for index := range expected {
		want := expected[index]
		got := actual[index]
		if index == 0 {
			if normalizeBinary(got) != normalizeBinary(want) {
				return false
			}
		} else if got != want {
			return false
		}
	}
	for _, token := range actual[len(expected):] {
		if !strings.HasPrefix(token, "-") {
			return false
		}
	}
	return true
}

// commandRunsScriptBody 要求脚本里的每个命令段都被执行到（多个命令用 && 串联时缺一不可）。
func commandRunsScriptBody(segments []string, body string) bool {
	parts := commandSeparator.Split(body, -1)
	trimmed := make([]string, 0, len(parts))
	for _, part := range parts {
		if t := strings.TrimSpace(part); t != "" {
			trimmed = append(trimmed, t)
		}
	}
	if len(trimmed) == 0 {
		return false
	}
	for _, part := range trimmed {
		found := false
		for _, segment := range segments {
			if segmentRunsScriptBody(segment, part) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// MatchProjectChecks 返回 shell 命令实际跑到的计划检查。
func MatchProjectChecks(command string, checks []ProjectCheck) []ProjectCheck {
	if strings.TrimSpace(command) == "" || len(checks) == 0 {
		return nil
	}
	matched := map[string]bool{}
	rawSegments := commandSeparator.Split(command, -1)
	segments := make([]string, 0, len(rawSegments))
	for _, segment := range rawSegments {
		if t := strings.TrimSpace(segment); t != "" {
			segments = append(segments, t)
		}
	}
	for _, check := range checks {
		if check.Script == nil {
			continue
		}
		if commandRunsScriptBody(segments, check.Script.Body) {
			matched[check.ID] = true
		}
	}
	for _, segment := range segments {
		if script := scriptNameRunInSegment(segment); script != nil {
			matched["npm:"+*script] = true
		}
		for _, check := range checks {
			if check.Script == nil && segmentRunsCommand(segment, check.Command) {
				matched[check.ID] = true
			}
		}
	}
	var out []ProjectCheck
	for _, check := range checks {
		if matched[check.ID] {
			out = append(out, check)
		}
	}
	return out
}

// exitCodePrefix 是终端工具附在失败命令输出前的非零退出码前缀。
var exitCodePrefix = regexp.MustCompile(`^Exit code [1-9]\d*(?:\r?\n|$)`)

// failedCommandPrefix 是一次性执行路径（无持久 shell）在带标准错误时输出的失败前缀。
var failedCommandPrefix = regexp.MustCompile(`^Error \(exit code [1-9]\d*\): the command failed\.(?:\r?\n|$)`)

var failedOutputMarkers = []struct {
	pattern *regexp.Regexp
	reason  string
}{
	{regexp.MustCompile(`^\[Command timed out after .*\]$`), "the command timed out before it reported a result"},
	{regexp.MustCompile(`^\[Command stopped: .*\]$`), "the command was stopped before it reported a result"},
	{regexp.MustCompile(`^\[Command not started: .*\]$`), "the command did not start"},
	{regexp.MustCompile(`^Terminated by signal \S+\.$`), "the command was terminated by a signal"},
	{regexp.MustCompile(`^\[Shell session closed\.\]$`), "the shell session closed before the command reported a result"},
	{regexp.MustCompile(`^\[Shell session ended: .*\]$`), "the shell session ended before the command reported a result"},
	{regexp.MustCompile(`^Not executed: .*$`), "the command did not run"},
}

var backgroundOutputMarkers = []*regexp.Regexp{
	regexp.MustCompile(`^Command started in background\. Job ID: `),
	regexp.MustCompile(`^Command moved to background\. Job ID: `),
	regexp.MustCompile(`^Failed to move to background \(job limit reached\)\.`),
}

var trailingNotes = []*regexp.Regexp{
	regexp.MustCompile(`^\[Output truncated: .*\]$`),
	regexp.MustCompile(`^\(Note: output limit reduced due to \d+ parallel tool calls\..*\)$`),
}

var newlineSplitRe = regexp.MustCompile(`\r?\n`)

func lastOutputLine(output string) *string {
	lines := newlineSplitRe.Split(strings.TrimSpace(output), -1)
	for len(lines) > 0 {
		line := strings.TrimSpace(lines[len(lines)-1])
		drop := line == ""
		if !drop {
			for _, note := range trailingNotes {
				if note.MatchString(line) {
					drop = true
					break
				}
			}
		}
		if drop {
			lines = lines[:len(lines)-1]
			continue
		}
		return &line
	}
	return nil
}

func backgroundOutput(output string) bool {
	firstLines := newlineSplitRe.Split(strings.TrimLeft(output, " \t\r\n"), 2)
	first := ""
	if len(firstLines) > 0 {
		first = strings.TrimSpace(firstLines[0])
	}
	for _, marker := range backgroundOutputMarkers {
		if marker.MatchString(first) {
			return true
		}
	}
	return false
}

// CommandResultKind 是终端命令结果分类。
type CommandResultKind string

const (
	CommandResultPass    CommandResultKind = "pass"
	CommandResultFail    CommandResultKind = "fail"
	CommandResultPending CommandResultKind = "pending"
)

// CommandResult 是终端命令输出的分类结果。
type CommandResult struct {
	Kind   CommandResultKind
	Reason *string
}

// BashOutputFailed 判断持久 shell 的非零退出前缀输出是否算失败检查。
func BashOutputFailed(output *string) bool {
	return CommandResultFor(output, nil).Kind == CommandResultFail
}

// CommandResultFor 读取终端命令的结果（来自报告与文本输出）。
func CommandResultFor(output *string, outcome *ToolRunOutcome) CommandResult {
	if outcome != nil {
		if outcome.Status == "background" {
			reason := outcome.Reason
			return CommandResult{Kind: CommandResultPending, Reason: &reason}
		}
		reason := outcome.Reason
		return CommandResult{Kind: CommandResultFail, Reason: &reason}
	}
	text := ""
	if output != nil {
		text = *output
	}
	if backgroundOutput(text) {
		reason := "the command was started in the background and has not reported a result yet"
		return CommandResult{Kind: CommandResultPending, Reason: &reason}
	}
	if output != nil && (exitCodePrefix.MatchString(text) || failedCommandPrefix.MatchString(text)) {
		return CommandResult{Kind: CommandResultFail}
	}
	if line := lastOutputLine(text); line != nil {
		for _, entry := range failedOutputMarkers {
			if entry.pattern.MatchString(*line) {
				reason := entry.reason
				return CommandResult{Kind: CommandResultFail, Reason: &reason}
			}
		}
	}
	return CommandResult{Kind: CommandResultPass}
}

// CheckOutputExcerpt 保留检查失败输出的可读尾部（默认 800 字符）。
func CheckOutputExcerpt(output *string, maxChars ...int) *string {
	if output == nil {
		return nil
	}
	text := strings.TrimSpace(*output)
	if text == "" {
		return nil
	}
	limit := 800
	if len(maxChars) > 0 {
		limit = maxChars[0]
	}
	r := []rune(text)
	if len(r) <= limit {
		return &text
	}
	excerpt := "..." + string(r[len(r)-limit:])
	return &excerpt
}

// FailureOutput 返回重试提示里展示的失败内容：原因在前，原因对应输出的尾部在后。
func FailureOutput(output *string, reason *string) *string {
	excerpt := CheckOutputExcerpt(output)
	if reason == nil || *reason == "" {
		return excerpt
	}
	if excerpt == nil {
		r := *reason
		return &r
	}
	combined := *reason + "\n" + *excerpt
	return &combined
}
