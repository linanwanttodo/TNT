// 记忆整合的文件侧：按计划写入、记录每次运行的 journal、撤销最近一次运行，
// 以及切换单条记忆的 expires 行（禁用=今天过期）。
//
// 来源：core/memory/consolidationStore.ts
package memory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ConsolidationWriteRecord 是运行记录里的一次写入。
type ConsolidationWriteRecord struct {
	Slug       string        `json:"slug"`
	Action     PlannedAction `json:"action"`
	Supersedes string        `json:"supersedes,omitempty"`
	// Previous 是被 update 覆盖前的文件内容，用于撤销。
	Previous *string `json:"previous,omitempty"`
}

// ConsolidationRun 是一次整合运行的 journal 记录。
type ConsolidationRun struct {
	ID        string                     `json:"id"`
	At        string                     `json:"at"`
	Trigger   string                     `json:"trigger"`
	Source    string                     `json:"source"`
	SessionID string                     `json:"sessionId,omitempty"`
	Dir       string                     `json:"dir"`
	Writes    []ConsolidationWriteRecord `json:"writes"`
	Skipped   int                        `json:"skipped"`
	Undone    bool                       `json:"undone,omitempty"`
}

// ModelCallCount 记录某天的模型调用次数。
type ModelCallCount struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

// ConsolidationState 是 journal 文件的根结构。
type ConsolidationState struct {
	Runs       []ConsolidationRun `json:"runs"`
	ModelCalls *ModelCallCount    `json:"modelCalls"`
}

const maxConsolidationRuns = 50

// ConsolidationStateFile 返回 journal 文件路径（位于全局目录旁）。
func ConsolidationStateFile(home string) string {
	return filepath.Join(home, "memory-consolidation.json")
}

func emptyConsolidationState() ConsolidationState {
	return ConsolidationState{Runs: []ConsolidationRun{}, ModelCalls: nil}
}

// ReadConsolidationState 读取 journal；文件损坏或缺失时返回空状态。
func ReadConsolidationState(file string) ConsolidationState {
	data, err := os.ReadFile(file)
	if err != nil {
		return emptyConsolidationState()
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return emptyConsolidationState()
	}
	state := emptyConsolidationState()
	if runsRaw, ok := raw["runs"]; ok {
		var runs []ConsolidationRun
		if err := json.Unmarshal(runsRaw, &runs); err == nil && runs != nil {
			state.Runs = runs
		}
	}
	if callsRaw, ok := raw["modelCalls"]; ok {
		var calls map[string]json.RawMessage
		if err := json.Unmarshal(callsRaw, &calls); err == nil && calls != nil {
			if dayRaw, ok := calls["day"]; ok {
				var day string
				if err := json.Unmarshal(dayRaw, &day); err == nil {
					var count int
					if countRaw, ok := calls["count"]; ok {
						_ = json.Unmarshal(countRaw, &count)
					}
					state.ModelCalls = &ModelCallCount{Day: day, Count: count}
				}
			}
		}
	}
	return state
}

func writeConsolidationState(file string, state ConsolidationState) {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return
	}
	// journal 写失败不能影响记忆写入本身。
	_ = os.WriteFile(file, append(data, '\n'), 0o644)
}

// ApplyOptions 是 ApplyConsolidationPlan 的选项。
type ApplyOptions struct {
	StateFile string
	Now       time.Time
	SessionID string
	Trigger   string
	Source    string
}

// ApplyConsolidationPlan 把计划写入一个记忆目录并记录 journal。
// 计划没有写任何文件时返回 nil。
func ApplyConsolidationPlan(plan ConsolidationPlan, location MemoryLocation, options ApplyOptions) *ConsolidationRun {
	if len(plan.Writes) == 0 {
		return nil
	}
	now := options.Now
	if now.IsZero() {
		now = time.Now()
	}
	source := ""
	if options.SessionID != "" {
		source = "session:" + options.SessionID
	}
	writes := make([]ConsolidationWriteRecord, 0, len(plan.Writes))

	if err := os.MkdirAll(location.Dir, 0o755); err != nil {
		return nil
	}

	for _, write := range plan.Writes {
		filePath := MemoryFilePath(location, write.Slug)
		var previous *string
		created := ""
		if write.Action == PlannedActionUpdate {
			if data, err := os.ReadFile(filePath); err == nil {
				content := string(data)
				previous = &content
				entry := ParseMemory(content, MemoryFileInput{
					FilePath: filePath,
					Scope:    location.Scope,
					MtimeMs:  0,
					Bytes:    int64(len([]rune(content))),
				})
				created = entry.Created
			}
		}
		supersedes := []string{}
		if write.Supersedes != "" {
			supersedes = []string{write.Supersedes}
		}
		formatted := FormatMemoryFile(NewMemory{
			Description: write.Candidate.Description,
			Body:        write.Candidate.Body,
			Type:        write.Candidate.Type,
			Tags:        write.Candidate.Tags,
			Supersedes:  supersedes,
			Source:      source,
			Created:     created,
			Now:         now,
		})
		if formatted.Content == nil {
			continue
		}
		if err := os.WriteFile(filePath, []byte(*formatted.Content), 0o644); err != nil {
			continue
		}
		record := ConsolidationWriteRecord{
			Slug:   write.Slug,
			Action: write.Action,
		}
		if write.Supersedes != "" {
			record.Supersedes = write.Supersedes
		}
		if previous != nil {
			record.Previous = previous
		}
		writes = append(writes, record)
	}

	if len(writes) == 0 {
		return nil
	}

	run := ConsolidationRun{
		ID:        "run-" + strconv.FormatInt(now.UnixMilli(), 10) + "-" + strconv.Itoa(len(writes)),
		At:        now.UTC().Format("2006-01-02T15:04:05.000Z"),
		Trigger:   options.Trigger,
		Source:    options.Source,
		SessionID: options.SessionID,
		Dir:       location.Dir,
		Writes:    writes,
		Skipped:   len(plan.Skipped),
	}
	state := ReadConsolidationState(options.StateFile)
	state.Runs = append(state.Runs, run)
	if len(state.Runs) > maxConsolidationRuns {
		state.Runs = state.Runs[len(state.Runs)-maxConsolidationRuns:]
	}
	writeConsolidationState(options.StateFile, state)
	return &run
}

func archiveFile(filePath string) (string, bool) {
	targetDir := filepath.Join(filepath.Dir(filePath), ArchiveDir)
	name := filepath.Base(filePath)
	stem := mdSuffixRe.ReplaceAllString(name, "")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", false
	}
	target := filepath.Join(targetDir, name)
	for suffix := 2; ; suffix++ {
		if _, err := os.Stat(target); os.IsNotExist(err) {
			break
		}
		target = filepath.Join(targetDir, stem+"-"+strconv.Itoa(suffix)+".md")
	}
	if err := os.Rename(filePath, target); err != nil {
		return "", false
	}
	return target, true
}

// restoreArchivedMemory 把 archive/ 里的某 slug 备份移回活跃目录。
func restoreArchivedMemory(dir, slug string) bool {
	activePath := filepath.Join(dir, slug+".md")
	if _, err := os.Stat(activePath); err == nil {
		return true
	}
	archiveDir := filepath.Join(dir, ArchiveDir)
	entries, err := os.ReadDir(archiveDir)
	if err != nil {
		return false
	}
	pattern := regexp.MustCompile(`^` + regexp.QuoteMeta(slug) + `-\d+$`)
	matches := make([]string, 0)
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".md") {
			continue
		}
		stem := mdSuffixRe.ReplaceAllString(name, "")
		if stem == slug || pattern.MatchString(stem) {
			matches = append(matches, filepath.Join(archiveDir, name))
		}
	}
	if len(matches) == 0 {
		return false
	}
	// 最新的归档优先恢复。
	sort.SliceStable(matches, func(i, j int) bool {
		left, errLeft := os.Stat(matches[i])
		right, errRight := os.Stat(matches[j])
		if errLeft != nil || errRight != nil {
			return false
		}
		return right.ModTime().After(left.ModTime())
	})
	if err := os.Rename(matches[0], activePath); err != nil {
		return false
	}
	return true
}

// UndoLastConsolidation 撤销最近一次尚未撤销且写过文件的运行。
// 新建的记忆移入 archive；被 update 的文件恢复 previous；被 supersede 的记忆从归档移回。
// 只有全部文件操作成功才标记 undone，失败可重试。
func UndoLastConsolidation(stateFile string) *ConsolidationRun {
	state := ReadConsolidationState(stateFile)
	index := -1
	for cursor := len(state.Runs) - 1; cursor >= 0; cursor-- {
		if !state.Runs[cursor].Undone && len(state.Runs[cursor].Writes) > 0 {
			index = cursor
			break
		}
	}
	if index < 0 {
		return nil
	}
	run := state.Runs[index]

	failed := false
	for _, write := range run.Writes {
		filePath := filepath.Join(run.Dir, write.Slug+".md")
		if write.Action == PlannedActionUpdate && write.Previous != nil {
			if err := os.WriteFile(filePath, []byte(*write.Previous), 0o644); err != nil {
				failed = true
			}
		} else if _, err := os.Stat(filePath); err == nil {
			if _, ok := archiveFile(filePath); !ok {
				failed = true
			}
		}
		if write.Supersedes != "" && !restoreArchivedMemory(run.Dir, write.Supersedes) {
			failed = true
		}
	}
	if failed {
		return nil
	}

	undone := run
	undone.Undone = true
	state.Runs[index] = undone
	writeConsolidationState(stateFile, state)
	return &undone
}

// ModelCallsOn 返回某天的模型调用次数。
func ModelCallsOn(stateFile, day string) int {
	calls := ReadConsolidationState(stateFile).ModelCalls
	if calls != nil && calls.Day == day {
		return calls.Count
	}
	return 0
}

// RecordModelCall 给某天增加一次模型调用计数。
func RecordModelCall(stateFile, day string) {
	state := ReadConsolidationState(stateFile)
	count := 1
	if state.ModelCalls != nil && state.ModelCalls.Day == day {
		count = state.ModelCalls.Count + 1
	}
	state.ModelCalls = &ModelCallCount{Day: day, Count: count}
	writeConsolidationState(stateFile, state)
}

var (
	expiresLineRe    = regexp.MustCompile(`^expires\s*:`)
	frontmatterEndRe = regexp.MustCompile(`^---\s*$`)
	crlfLineRe       = regexp.MustCompile(`\r?\n`)
)

// SetMemoryExpires 设置或清除记忆文件的 expires 行；expires 为 nil 表示清除。
// 禁用一条记忆就是让它今天过期，保留行本身方便启用时原样清除。
func SetMemoryExpires(content string, expires *string) string {
	eol := "\n"
	if strings.Contains(content, "\r\n") {
		eol = "\r\n"
	}
	if !strings.HasPrefix(content, "---"+eol) {
		if expires == nil {
			return content
		}
		return "---" + eol + "expires: " + *expires + eol + "---" + eol + content
	}
	lines := crlfLineRe.Split(content, -1)
	closeIndex := -1
	for index := 1; index < len(lines); index++ {
		if frontmatterEndRe.MatchString(lines[index]) {
			closeIndex = index
			break
		}
	}
	if closeIndex < 0 {
		return content
	}
	head := make([]string, 0, closeIndex-1)
	for _, line := range lines[1:closeIndex] {
		if !expiresLineRe.MatchString(line) {
			head = append(head, line)
		}
	}
	if expires != nil {
		head = append(head, "expires: "+*expires)
	}
	result := make([]string, 0, len(head)+len(lines)-closeIndex+1)
	result = append(result, "---")
	result = append(result, head...)
	result = append(result, lines[closeIndex:]...)
	return strings.Join(result, eol)
}

// SetMemoryDisabled 禁用或启用一条记忆；返回文件路径，失败返回空串。
func SetMemoryDisabled(header MemoryHeader, disabled bool, today string) string {
	data, err := os.ReadFile(header.FilePath)
	if err != nil {
		return ""
	}
	var expires *string
	if disabled {
		expires = &today
	}
	if err := os.WriteFile(header.FilePath, []byte(SetMemoryExpires(string(data), expires)), 0o644); err != nil {
		return ""
	}
	return header.FilePath
}
