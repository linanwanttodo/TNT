// suggestionSources 的单元测试，逐条对应 TS 的 suggestionSources.test.ts。
//
// 来源：extensions/cli/src/ui/suggestionSources.test.ts
package ui

import (
	"strings"
	"testing"
)

var testCommands = []CommandSuggestionSource{
	{Name: "help", Description: "Show help message"},
	{Name: "model", Description: "Switch the chat model"},
}

var testFiles = []FileSuggestionSource{
	{Path: "README.md"},
	{Path: "package.json"},
	{Path: "src/ui/UserInput.tsx"},
	{Path: "src/ui/FileSearchUI.tsx"},
	{Path: "docs/tui.md"},
}

var testAgents = []AgentSuggestionSource{
	{Name: "verification", Description: "Checks finished work"},
	{Name: "explore", Description: "Maps the codebase"},
}

var testMcpResources = []McpResourceSuggestionSource{
	{URI: "docs://readme", Name: "Project docs", Description: "Published documentation"},
}

func suggestionLabels(items []SuggestionItem) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Label)
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCommandSuggestions(t *testing.T) {
	items := CommandSuggestionItems(testCommands)
	if got := suggestionLabels(items); !equalStrings(got, []string{"/help", "/model"}) {
		t.Fatalf("labels = %v", got)
	}
	if items[0].InsertText != "/help" {
		t.Fatalf("insertText = %q", items[0].InsertText)
	}
	displays := make([]string, 0, len(items))
	for _, item := range items {
		if item.Kind != string(SuggestionKindCommand) {
			t.Fatalf("kind = %q", item.Kind)
		}
		displays = append(displays, SuggestionDisplay(item))
	}
	if !equalStrings(displays, []string{"/help", "/model"}) {
		t.Fatalf("displays = %v", displays)
	}

	if got := suggestionLabels(FilterSuggestionItems(items, "HELP")); !equalStrings(got, []string{"/help"}) {
		t.Fatalf("HELP filter = %v", got)
	}
	if got := suggestionLabels(FilterSuggestionItems(items, "chat model")); !equalStrings(got, []string{"/model"}) {
		t.Fatalf("chat model filter = %v", got)
	}
	if got := FilterSuggestionItems(items, "nothing"); len(got) != 0 {
		t.Fatalf("nothing filter = %v", got)
	}
}

func TestFileSuggestions(t *testing.T) {
	items := FileSuggestionItems(testFiles, "userinput")
	if len(items) != 1 {
		t.Fatalf("len = %d", len(items))
	}
	item := items[0]
	if item.Kind != string(SuggestionKindFile) || item.Label != "src/ui/UserInput.tsx" ||
		item.Description != "src/ui" || item.InsertText != "src/ui/UserInput.tsx" ||
		item.FilePath != "src/ui/UserInput.tsx" {
		t.Fatalf("item = %+v", item)
	}
	if got := SuggestionDisplay(item); got != "+ src/ui/UserInput.tsx" {
		t.Fatalf("display = %q", got)
	}

	top := TopLevelPathItems(testFiles)
	if got := suggestionLabels(top); !equalStrings(got, []string{"docs/", "src/", "package.json", "README.md"}) {
		t.Fatalf("top labels = %v", got)
	}
	if !top[0].IsDirectory || top[0].InsertText != "docs/" {
		t.Fatalf("top[0] = %+v", top[0])
	}

	matching := FileSuggestionItems(testFiles, "src/ui")
	if got := suggestionLabels(matching); !equalStrings(got, []string{"src/ui/UserInput.tsx", "src/ui/FileSearchUI.tsx"}) {
		t.Fatalf("src/ui labels = %v", got)
	}
}

func TestAgentSuggestions(t *testing.T) {
	items := AgentSuggestionItems(testAgents)
	if got := suggestionLabels(items); !equalStrings(got, []string{"verification", "explore"}) {
		t.Fatalf("labels = %v", got)
	}
	displays := []string{SuggestionDisplay(items[0]), SuggestionDisplay(items[1])}
	if !equalStrings(displays, []string{"* verification", "* explore"}) {
		t.Fatalf("displays = %v", displays)
	}
	if items[0].InsertText != "verification" {
		t.Fatalf("insertText = %q", items[0].InsertText)
	}

	sources := AgentSourcesFromModelState(&ModelStateForSuggestions{
		Model: map[string]any{"name": "session"},
		Assistant: &AssistantStateForSuggestions{Models: []*AssistantModelConfig{
			{
				Name:        "reviewer",
				Description: "Reviews changes",
				Roles:       []string{"subagent"},
				ChatOptions: &AssistantChatOptions{BaseSystemMessage: "review"},
			},
			{
				Name:        "chat-model",
				Roles:       []string{"chat"},
				ChatOptions: &AssistantChatOptions{BaseSystemMessage: "chat"},
			},
		}},
	})
	if len(sources) == 0 || sources[0] != (AgentSuggestionSource{Name: "reviewer", Description: "Reviews changes"}) {
		t.Fatalf("sources = %+v", sources)
	}
	names := make([]string, 0, len(sources))
	for _, source := range sources {
		names = append(names, source.Name)
	}
	if !strings.Contains(strings.Join(names, ","), "verification") {
		t.Fatalf("verification missing: %v", names)
	}
	for _, name := range names {
		if name == "chat-model" {
			t.Fatalf("chat-model must not be suggested: %v", names)
		}
	}

	if got := AgentSourcesFromModelState(&ModelStateForSuggestions{Assistant: &AssistantStateForSuggestions{Models: []*AssistantModelConfig{}}}); len(got) != 0 {
		t.Fatalf("no model should yield no agents: %+v", got)
	}
}

func TestMcpResourceSuggestions(t *testing.T) {
	items := McpSuggestionItems(testMcpResources)
	if len(items) != 1 {
		t.Fatalf("len = %d", len(items))
	}
	item := items[0]
	if item.Kind != string(SuggestionKindMCP) || item.Label != "Project docs" || item.InsertText != "docs://readme" {
		t.Fatalf("item = %+v", item)
	}
	if got := SuggestionDisplay(item); got != "◇ Project docs" {
		t.Fatalf("display = %q", got)
	}

	fromState := McpResourcesFromState(map[string]any{"resources": testMcpResources})
	if len(fromState) != 1 || fromState[0] != testMcpResources[0] {
		t.Fatalf("from state = %+v", fromState)
	}
	if got := McpResourcesFromState(map[string]any{"tools": []any{}}); len(got) != 0 {
		t.Fatalf("tools state = %+v", got)
	}
	if got := McpResourcesFromState(nil); len(got) != 0 {
		t.Fatalf("nil state = %+v", got)
	}
}

func TestUnifiedSuggestionList(t *testing.T) {
	merged := MergeSuggestionGroups(
		FileSuggestionItems(testFiles, "ui/"),
		AgentSuggestionItems(testAgents),
		McpSuggestionItems(testMcpResources),
	)
	kinds := make([]string, 0, len(merged))
	displays := make([]string, 0, len(merged))
	for _, item := range merged {
		kinds = append(kinds, item.Kind)
		displays = append(displays, SuggestionDisplay(item))
	}
	wantKinds := []string{"file", "file", "agent", "agent", "mcp"}
	if !equalStrings(kinds, wantKinds) {
		t.Fatalf("kinds = %v", kinds)
	}
	wantDisplays := []string{
		"+ src/ui/UserInput.tsx",
		"+ src/ui/FileSearchUI.tsx",
		"* verification",
		"* explore",
		"◇ Project docs",
	}
	if !equalStrings(displays, wantDisplays) {
		t.Fatalf("displays = %v", displays)
	}
	if SuggestionIcons[SuggestionKindCommand] != "" || SuggestionIcons[SuggestionKindFile] != "+" ||
		SuggestionIcons[SuggestionKindAgent] != "*" || SuggestionIcons[SuggestionKindMCP] != "◇" {
		t.Fatalf("icons = %+v", SuggestionIcons)
	}
}

func TestSlidingSuggestionWindow(t *testing.T) {
	items := make([]SuggestionItem, 0, 8)
	for i := 0; i < 8; i++ {
		label := "/c" + itoa(i)
		items = append(items, SuggestionItem{
			Kind:        string(SuggestionKindCommand),
			Key:         "command:c" + itoa(i),
			Label:       label,
			Description: "",
			InsertText:  label,
		})
	}
	if got := suggestionLabels(VisibleSuggestionWindow(items, 0, 0)); !equalStrings(got, []string{"/c0", "/c1", "/c2", "/c3", "/c4"}) {
		t.Fatalf("window 0 = %v", got)
	}
	if got := suggestionLabels(VisibleSuggestionWindow(items, 6, 0)); !equalStrings(got, []string{"/c2", "/c3", "/c4", "/c5", "/c6"}) {
		t.Fatalf("window 6 = %v", got)
	}
	if got := len(VisibleSuggestionWindow(items, 7, 0)); got != MaxVisibleSuggestions {
		t.Fatalf("window 7 len = %d", got)
	}
	if WindowStart(8, 0, 0) != 0 || WindowStart(8, 7, 0) != 3 || WindowStart(3, 2, 0) != 0 {
		t.Fatalf("windowStart = %d %d %d", WindowStart(8, 0, 0), WindowStart(8, 7, 0), WindowStart(3, 2, 0))
	}
}
