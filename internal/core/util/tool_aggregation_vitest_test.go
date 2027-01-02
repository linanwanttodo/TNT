// 工具调用聚合测试。
//
// 来源：core/util/toolAggregation.vitest.ts
package util

import (
	"reflect"
	"testing"
)

func aggCall(name string, status ...string) AggregatableToolCall {
	s := "done"
	if len(status) > 0 {
		s = status[0]
	}
	return AggregatableToolCall{
		Status:   s,
		ToolCall: AggregatableToolCallInfo{Function: &AggregatableToolFunction{Name: name}},
	}
}

func aggCalls(name string, count int, status ...string) []AggregatableToolCall {
	out := make([]AggregatableToolCall, count)
	for i := range out {
		out[i] = aggCall(name, status...)
	}
	return out
}

func TestCategorizeToolName(t *testing.T) {
	coreNames := map[string]ToolCategory{
		"read_file":               ToolCategoryRead,
		"read_file_range":         ToolCategoryRead,
		"ls":                      ToolCategoryList,
		"grep_search":             ToolCategorySearch,
		"file_glob_search":        ToolCategorySearch,
		"run_terminal_command":    ToolCategoryShell,
		"single_find_and_replace": ToolCategoryEdit,
		"create_new_file":         ToolCategoryEdit,
	}
	for name, want := range coreNames {
		if got := CategorizeToolName(name); got != want {
			t.Errorf("CategorizeToolName(%q) = %q, want %q", name, got, want)
		}
	}
	cliNames := map[string]ToolCategory{
		"Read": ToolCategoryRead, "List": ToolCategoryList, "Search": ToolCategorySearch,
		"Glob": ToolCategorySearch, "Bash": ToolCategoryShell, "Edit": ToolCategoryEdit,
		"Write": ToolCategoryEdit, "ApplyPatch": ToolCategoryEdit,
	}
	for name, want := range cliNames {
		if got := CategorizeToolName(name); got != want {
			t.Errorf("CategorizeToolName(%q) = %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"mcp__server__do_thing", "Subagent", "", "undefined"} {
		if got := CategorizeToolName(name); got != ToolCategoryOther {
			t.Errorf("CategorizeToolName(%q) = %q, want other", name, got)
		}
	}
}

func TestAggregateToolCalls(t *testing.T) {
	states := []AggregatableToolCall{aggCall("read_file"), aggCall("ls")}
	states = append(states, aggCalls("run_terminal_command", 19)...)
	states = append(states, aggCall("run_terminal_command", "errored"))
	aggregate := AggregateToolCalls(states)
	if aggregate.Total != 22 || aggregate.Failed != 1 || aggregate.Active != 0 {
		t.Errorf("aggregate = %+v", aggregate)
	}
	want := []ToolCategoryCount{
		{Category: ToolCategoryRead, Count: 1, Failed: 0},
		{Category: ToolCategoryList, Count: 1, Failed: 0},
		{Category: ToolCategoryShell, Count: 20, Failed: 1},
	}
	if !reflect.DeepEqual(aggregate.Categories, want) {
		t.Errorf("categories = %+v, want %+v", aggregate.Categories, want)
	}
}

func TestAggregateToolCallsActiveAndCanceled(t *testing.T) {
	aggregate := AggregateToolCalls([]AggregatableToolCall{
		aggCall("Bash", "calling"),
		aggCall("Bash", "generated"),
		aggCall("Read", "generating"),
		aggCall("Read", "canceled"),
		aggCall("Read", "done"),
	})
	if aggregate.Active != 3 || aggregate.Canceled != 1 || aggregate.Failed != 0 {
		t.Errorf("aggregate = %+v", aggregate)
	}
}

func TestFormatToolAggregateMatchesReferenceLine(t *testing.T) {
	states := []AggregatableToolCall{aggCall("read_file"), aggCall("ls")}
	states = append(states, aggCalls("run_terminal_command", 19)...)
	states = append(states, aggCall("run_terminal_command", "errored"))
	aggregate := AggregateToolCalls(states)
	got := FormatToolAggregate(aggregate, FormatToolAggregateOptions{
		HasThinking: true,
		ThinkingMs:  int64Ptr(3*60_000 + 36_000),
	})
	want := "Thought for 3m 36s, read 1 file, listed 1 directory, ran 20 shell commands · 1 failed"
	if got != want {
		t.Errorf("got = %q, want %q", got, want)
	}
}

func TestFormatToolAggregateSearchRun(t *testing.T) {
	states := []AggregatableToolCall{aggCall("grep_search")}
	states = append(states, aggCalls("Bash", 8)...)
	aggregate := AggregateToolCalls(states)
	if got := FormatToolAggregate(aggregate, FormatToolAggregateOptions{
		HasThinking: true,
		ThinkingMs:  int64Ptr(2*60_000 + 11_000),
	}); got != "Thought for 2m 11s, searched for 1 pattern, ran 8 shell commands" {
		t.Errorf("with thinking = %q", got)
	}
	if got := FormatToolAggregate(aggregate, FormatToolAggregateOptions{}); got != "Searched for 1 pattern, ran 8 shell commands" {
		t.Errorf("without thinking = %q", got)
	}
}

func TestFormatToolAggregatePresentTenseWhileActive(t *testing.T) {
	states := aggCalls("Bash", 3)
	states = append(states, aggCall("Bash", "calling"), aggCall("Read", "generating"))
	aggregate := AggregateToolCalls(states)
	if got := FormatToolAggregate(aggregate, FormatToolAggregateOptions{}); got != "Running 4 shell commands, reading 1 file" {
		t.Errorf("got = %q", got)
	}
}

func TestFormatToolAggregateFailurePart(t *testing.T) {
	parts := FormatToolAggregateParts(AggregateToolCalls([]AggregatableToolCall{
		aggCall("Bash"), aggCall("Bash", "errored"),
	}), FormatToolAggregateOptions{})
	want := []ToolAggregatePart{
		{Kind: "category", Text: "Ran 2 shell commands"},
		{Kind: "failed", Text: "1 failed"},
	}
	if !reflect.DeepEqual(parts, want) {
		t.Errorf("parts = %+v, want %+v", parts, want)
	}
}

func TestFormatToolAggregateThinkingUnknownDuration(t *testing.T) {
	aggregate := AggregateToolCalls([]AggregatableToolCall{aggCall("Read")})
	if got := FormatToolAggregate(aggregate, FormatToolAggregateOptions{HasThinking: true}); got != "Thought, read 1 file" {
		t.Errorf("unknown duration = %q", got)
	}
	if got := FormatToolAggregate(aggregate, FormatToolAggregateOptions{
		ThinkingActive: true,
		ThinkingMs:     int64Ptr(4200),
	}); got != "Thinking for 4s, read 1 file" {
		t.Errorf("active thinking = %q", got)
	}
}

func TestFormatToolAggregateOtherToolsQualifiedWhenMixed(t *testing.T) {
	if got := FormatToolAggregate(AggregateToolCalls(aggCalls("Fetch", 2)), FormatToolAggregateOptions{}); got != "Called 2 tools" {
		t.Errorf("alone = %q", got)
	}
	states := append([]AggregatableToolCall{aggCall("Read")}, aggCalls("Fetch", 2)...)
	if got := FormatToolAggregate(AggregateToolCalls(states), FormatToolAggregateOptions{}); got != "Read 1 file, called 2 other tools" {
		t.Errorf("mixed = %q", got)
	}
}

func TestFormatToolAggregateChinese(t *testing.T) {
	states := []AggregatableToolCall{aggCall("read_file")}
	states = append(states, aggCalls("Bash", 2)...)
	states = append(states, aggCall("Bash", "errored"))
	got := FormatToolAggregate(AggregateToolCalls(states), FormatToolAggregateOptions{
		Locale:      "zh",
		HasThinking: true,
		ThinkingMs:  int64Ptr(65_000),
	})
	want := "Thought for 1m 5s，读取了 1 个文件，运行了 3 条命令 · 1 个失败"
	if got != want {
		t.Errorf("got = %q, want %q", got, want)
	}
}

func TestFormatThinkingDuration(t *testing.T) {
	cases := []struct {
		ms     int64
		locale string
		want   string
	}{
		{400, "", "1s"},
		{0, "", "1s"},
		{3200, "", "3s"},
		{45_000, "", "45s"},
		{216_000, "", "3m 36s"},
		{3_720_000, "", "1h 2m"},
		{216_000, "zh", "3分36秒"},
	}
	for _, tc := range cases {
		if got := FormatThinkingDuration(tc.ms, tc.locale); got != tc.want {
			t.Errorf("FormatThinkingDuration(%d, %q) = %q, want %q", tc.ms, tc.locale, got, tc.want)
		}
	}
}

func segmentEntry(opts ...func(*ToolSegmentEntry)) ToolSegmentEntry {
	entry := ToolSegmentEntry{Role: "assistant"}
	for _, opt := range opts {
		opt(&entry)
	}
	return entry
}

func entryRole(role string) func(*ToolSegmentEntry) {
	return func(e *ToolSegmentEntry) { e.Role = role }
}
func entryText() func(*ToolSegmentEntry) { return func(e *ToolSegmentEntry) { e.HasText = true } }
func entryToolCount(count int) func(*ToolSegmentEntry) {
	return func(e *ToolSegmentEntry) { e.ToolCount = count }
}
func entryThinking(ms *int64) func(*ToolSegmentEntry) {
	return func(e *ToolSegmentEntry) {
		e.HasThinking = true
		e.ThinkingMs = ms
	}
}
func entryThinkingStart(at int64) func(*ToolSegmentEntry) {
	return func(e *ToolSegmentEntry) {
		e.HasThinking = true
		e.ThinkingStartAt = int64Ptr(at)
	}
}

func TestSegmentToolEntriesMergesThinkingAndToolSteps(t *testing.T) {
	blocks := SegmentToolEntries([]ToolSegmentEntry{
		segmentEntry(entryRole("user"), entryText()),
		segmentEntry(entryText()),
		segmentEntry(entryThinking(int64Ptr(216_000)), entryToolCount(2)),
		segmentEntry(entryRole("tool")),
		segmentEntry(entryToolCount(20)),
		segmentEntry(entryRole("tool")),
		segmentEntry(entryText()),
	})
	want := []TranscriptBlock{
		{Type: "entry", Index: 0},
		{Type: "entry", Index: 1},
		{Type: "segment", Indexes: []int{2, 3, 4, 5}, HasThinking: true, ThinkingMs: int64Ptr(216_000), ToolCount: 22},
		{Type: "entry", Index: 6},
	}
	if !reflect.DeepEqual(blocks, want) {
		t.Errorf("blocks = %+v\nwant %+v", blocks, want)
	}
}

func TestSegmentToolEntriesSplitsOnAssistantText(t *testing.T) {
	blocks := SegmentToolEntries([]ToolSegmentEntry{
		segmentEntry(entryToolCount(3)),
		segmentEntry(entryToolCount(2)),
		segmentEntry(entryText()),
		segmentEntry(entryToolCount(1)),
		segmentEntry(entryToolCount(4)),
	})
	types := make([]string, len(blocks))
	for i, block := range blocks {
		types[i] = block.Type
	}
	if !reflect.DeepEqual(types, []string{"segment", "entry", "segment"}) {
		t.Errorf("types = %v", types)
	}
}

func TestSegmentToolEntriesSplitsOnFreshThinking(t *testing.T) {
	blocks := SegmentToolEntries([]ToolSegmentEntry{
		segmentEntry(entryThinking(int64Ptr(1000)), entryToolCount(5)),
		segmentEntry(entryToolCount(2)),
		segmentEntry(entryThinking(int64Ptr(2000)), entryToolCount(1)),
		segmentEntry(entryToolCount(3)),
	})
	want := []TranscriptBlock{
		{Type: "segment", Indexes: []int{0, 1}, HasThinking: true, ThinkingMs: int64Ptr(1000), ToolCount: 7},
		{Type: "segment", Indexes: []int{2, 3}, HasThinking: true, ThinkingMs: int64Ptr(2000), ToolCount: 4},
	}
	if !reflect.DeepEqual(blocks, want) {
		t.Errorf("blocks = %+v\nwant %+v", blocks, want)
	}
}

func TestSegmentToolEntriesAbsorbsStandaloneThinking(t *testing.T) {
	blocks := SegmentToolEntries([]ToolSegmentEntry{
		segmentEntry(entryRole("thinking"), entryThinking(nil)),
		segmentEntry(entryToolCount(2)),
		segmentEntry(entryToolCount(1)),
	})
	want := []TranscriptBlock{
		{Type: "segment", Indexes: []int{0, 1, 2}, HasThinking: true, ToolCount: 3},
	}
	if !reflect.DeepEqual(blocks, want) {
		t.Errorf("blocks = %+v\nwant %+v", blocks, want)
	}
}

func TestSegmentToolEntriesLoneStepsStayEntries(t *testing.T) {
	blocks := SegmentToolEntries([]ToolSegmentEntry{segmentEntry(entryToolCount(4))})
	if !reflect.DeepEqual(blocks, []TranscriptBlock{{Type: "entry", Index: 0}}) {
		t.Errorf("lone tool = %+v", blocks)
	}
	blocks = SegmentToolEntries([]ToolSegmentEntry{segmentEntry(entryThinking(nil), entryToolCount(4))})
	if !reflect.DeepEqual(blocks, []TranscriptBlock{{Type: "entry", Index: 0}}) {
		t.Errorf("lone thinking+tool = %+v", blocks)
	}
	blocks = SegmentToolEntries([]ToolSegmentEntry{segmentEntry(entryRole("thinking"), entryThinking(nil))})
	if !reflect.DeepEqual(blocks, []TranscriptBlock{{Type: "entry", Index: 0}}) {
		t.Errorf("lone thinking = %+v", blocks)
	}
}

func TestSegmentToolEntriesDoesNotAbsorbVisibleText(t *testing.T) {
	blocks := SegmentToolEntries([]ToolSegmentEntry{
		segmentEntry(entryToolCount(2)),
		segmentEntry(entryText(), entryToolCount(3)),
		segmentEntry(entryToolCount(2)),
		segmentEntry(entryToolCount(2)),
	})
	types := make([]string, len(blocks))
	for i, block := range blocks {
		types[i] = block.Type
	}
	if !reflect.DeepEqual(types, []string{"entry", "entry", "segment"}) {
		t.Errorf("types = %v", types)
	}
}

func TestSegmentToolEntriesCarriesLiveThinkingStart(t *testing.T) {
	blocks := SegmentToolEntries([]ToolSegmentEntry{
		segmentEntry(entryThinkingStart(1234), entryToolCount(1)),
		segmentEntry(entryToolCount(1)),
	})
	if len(blocks) == 0 || blocks[0].Type != "segment" ||
		blocks[0].ThinkingStartAt == nil || *blocks[0].ThinkingStartAt != 1234 ||
		blocks[0].ThinkingMs != nil {
		t.Errorf("blocks = %+v", blocks)
	}
}
