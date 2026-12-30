// 记忆整合、蒸馏、journal 与撤销的单元测试（翻译自 core/memory/consolidate.vitest.ts）。
package memory

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func userMsg(text string) SessionMessage      { return SessionMessage{Role: "user", Text: text} }
func assistantMsg(text string) SessionMessage { return SessionMessage{Role: "assistant", Text: text} }

func TestExtractRuleCandidates(t *testing.T) {
	candidates := ExtractRuleCandidates([]SessionMessage{
		userMsg("Please remember that integration tests need the forks pool."),
		userMsg("记住：发布前先跑 pnpm build"),
	})
	descriptions := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		descriptions = append(descriptions, candidate.Description)
	}
	want := []string{"integration tests need the forks pool.", "发布前先跑 pnpm build"}
	if !reflect.DeepEqual(descriptions, want) {
		t.Errorf("descriptions = %v", descriptions)
	}

	rules := ExtractRuleCandidates([]SessionMessage{userMsg("Always use pnpm, never npm, in this repository.")})
	if len(rules) != 1 || rules[0].Type != MemoryTypeFeedback {
		t.Errorf("rule = %+v", rules)
	}
	preferences := ExtractRuleCandidates([]SessionMessage{userMsg("Remember that I prefer tabs over spaces.")})
	if len(preferences) != 1 || preferences[0].Type != MemoryTypeUser {
		t.Errorf("preference = %+v", preferences)
	}

	ignored := ExtractRuleCandidates([]SessionMessage{
		assistantMsg("Always use pnpm in this repository."),
		userMsg("Remember when we fixed the build?"),
		userMsg("```\nAlways use pnpm in this repository.\n```"),
		userMsg("Do you remember whether CI uses forks?"),
	})
	if len(ignored) != 0 {
		t.Errorf("expected none, got %+v", ignored)
	}
	if len(ExtractRuleCandidates([]SessionMessage{userMsg("I prefer tabs over spaces.")})) != 0 {
		t.Error("unprompted preference should not be extracted")
	}

	if got := SentencesOf("- one rule here. Another rule here."); !reflect.DeepEqual(got, []string{"one rule here.", "Another rule here."}) {
		t.Errorf("sentences = %v", got)
	}
}

func candidateOfDescription(description string) MemoryCandidate {
	return MemoryCandidate{Description: description, Body: description, Type: MemoryTypeProject, Tags: []string{}}
}

func existingHeader(slug, description string) MemoryHeader {
	return MemoryHeader{Slug: slug, Description: description}
}

func TestPlanConsolidationMerging(t *testing.T) {
	plan := PlanConsolidation(
		[]MemoryCandidate{candidateOfDescription("Integration tests need the forks pool")},
		[]MemoryHeader{existingHeader("forks-pool", "integration tests need the forks pool.")},
	)
	if len(plan.Writes) != 0 || len(plan.Skipped) != 1 {
		t.Errorf("plan = %+v", plan)
	}

	plan = PlanConsolidation(
		[]MemoryCandidate{candidateOfDescription("Integration tests need the forks pool for CI")},
		[]MemoryHeader{existingHeader("forks-pool", "Integration tests need the forks pool")},
	)
	if len(plan.Writes) != 1 {
		t.Fatalf("writes = %+v", plan.Writes)
	}
	write := plan.Writes[0]
	if write.Action != PlannedActionSupersede || write.Supersedes != "forks-pool" ||
		write.Slug != "integration-tests-need-the-forks-pool" {
		t.Errorf("write = %+v", write)
	}

	plan = PlanConsolidation(
		[]MemoryCandidate{candidateOfDescription("Use pnpm for install dependencies in this project")},
		[]MemoryHeader{existingHeader("use-pnpm-for-install-dependencies-in", "Use pnpm for install dependencies in this repo")},
	)
	if len(plan.Writes) != 1 || plan.Writes[0].Action != PlannedActionUpdate ||
		plan.Writes[0].Slug != "use-pnpm-for-install-dependencies-in" ||
		plan.Writes[0].Supersedes != "" {
		t.Errorf("update write = %+v", plan.Writes)
	}

	plan = PlanConsolidation(
		[]MemoryCandidate{candidateOfDescription("Use npm in published packages")},
		[]MemoryHeader{existingHeader("use-pnpm", "Use pnpm in this repository")},
	)
	if len(plan.Writes) != 1 || plan.Writes[0].Action != PlannedActionAdd {
		t.Errorf("single shared word should add: %+v", plan.Writes)
	}

	plan = PlanConsolidation([]MemoryCandidate{
		candidateOfDescription("Use pnpm in this repository"),
		candidateOfDescription("Use pnpm in this repository always"),
	}, nil)
	actions := make([]PlannedAction, 0, len(plan.Writes))
	slugs := make(map[string]struct{})
	for _, write := range plan.Writes {
		actions = append(actions, write.Action)
		slugs[write.Slug] = struct{}{}
	}
	if !reflect.DeepEqual(actions, []PlannedAction{PlannedActionAdd, PlannedActionSupersede}) {
		t.Errorf("actions = %v", actions)
	}
	if len(slugs) != 2 {
		t.Errorf("slugs should be distinct: %v", slugs)
	}

	if got := DescriptionSimilarity("vitest forks pool", "vitest forks pool"); got != 1 {
		t.Errorf("similarity identical = %v", got)
	}
	if got := DescriptionSimilarity("use pnpm", "use npm"); got != 0 {
		t.Errorf("similarity different = %v", got)
	}

	plan = PlanConsolidation(
		[]MemoryCandidate{candidateOfDescription("Always run vitest")},
		[]MemoryHeader{existingHeader("vitest", "Always run vitest with forks pool for memory")},
	)
	if len(plan.Writes) != 1 || plan.Writes[0].Action != PlannedActionAdd {
		t.Errorf("shorter restatement should add: %+v", plan.Writes)
	}
}

func TestParseDistilledMemories(t *testing.T) {
	parsed := ParseDistilledMemories("```json\n[{\"description\":\"CI uses the forks pool\",\"body\":\"Because threads OOM.\",\"type\":\"feedback\",\"tags\":[\"ci\"]}]\n```")
	want := []MemoryCandidate{{
		Description: "CI uses the forks pool",
		Body:        "Because threads OOM.",
		Type:        MemoryTypeFeedback,
		Tags:        []string{"ci"},
	}}
	if !reflect.DeepEqual(parsed, want) {
		t.Errorf("parsed = %+v", parsed)
	}

	parsed = ParseDistilledMemories(`[{"body":"no description"},{"description":"A durable fact about CI","type":"nonsense"}]`)
	if len(parsed) != 1 || parsed[0].Description != "A durable fact about CI" ||
		parsed[0].Body != "A durable fact about CI" || parsed[0].Type != MemoryTypeProject || len(parsed[0].Tags) == 0 {
		t.Errorf("parsed = %+v", parsed)
	}

	if got := ParseDistilledMemories("I could not find anything."); len(got) != 0 {
		t.Errorf("prose = %+v", got)
	}
	if got := ParseDistilledMemories("[not json]"); len(got) != 0 {
		t.Errorf("invalid = %+v", got)
	}

	system, user := BuildDistillPrompt(DistillPromptInput{
		Transcript: "User: always use pnpm",
		Existing:   []MemoryHeader{existingHeader("use-pnpm", "Use pnpm")},
	})
	if !strings.Contains(user, "- use-pnpm: Use pnpm") {
		t.Errorf("user prompt = %s", user)
	}
	if !strings.Contains(system, "JSON array") {
		t.Errorf("system prompt = %s", system)
	}
}

func TestTranscriptDigest(t *testing.T) {
	messages := []SessionMessage{
		userMsg("first message that is old"),
		assistantMsg("second message"),
		userMsg("third message"),
	}
	if got := TranscriptDigest(messages, TranscriptDigestOptions{MaxChars: 40}); got != "User: third message" {
		t.Errorf("digest = %q", got)
	}
	if got := TranscriptDigest(messages, TranscriptDigestOptions{MaxChars: 200}); !strings.Contains(got, "User: first message that is old") {
		t.Errorf("digest = %q", got)
	}
}

type consolidateFixture struct {
	root string
	home string
	cwd  string
}

func newConsolidateFixture(t *testing.T) *consolidateFixture {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	cwd := filepath.Join(root, "project")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	return &consolidateFixture{root: root, home: home, cwd: cwd}
}

func (f *consolidateFixture) projectLocation(t *testing.T) MemoryLocation {
	t.Helper()
	location, ok := FindLocation(MemoryLocations(MemoryLocationOptions{Home: f.home, Cwd: f.cwd}), MemoryScopeProject, "")
	if !ok {
		t.Fatal("project location not found")
	}
	return location
}

func TestConsolidationWritesWithSource(t *testing.T) {
	f := newConsolidateFixture(t)
	plan := PlanConsolidation([]MemoryCandidate{{
		Description: "CI uses the forks pool",
		Body:        "CI uses the forks pool.",
		Type:        MemoryTypeFeedback,
		Tags:        []string{"ci"},
	}}, nil)
	run := ApplyConsolidationPlan(plan, f.projectLocation(t), ApplyOptions{
		StateFile: ConsolidationStateFile(f.home),
		SessionID: "abc123",
		Trigger:   "background",
		Source:    "rules",
		Now:       time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC),
	})
	if run == nil || len(run.Writes) != 1 || run.Writes[0].Slug != "ci-uses-the-forks-pool" {
		t.Fatalf("run = %+v", run)
	}
	file := filepath.Join(f.projectLocation(t).Dir, "ci-uses-the-forks-pool.md")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, "source: session:abc123") || !strings.Contains(content, "created: 2026-12-24") {
		t.Errorf("content = %s", content)
	}
	entry := ParseMemory(content, MemoryFileInput{FilePath: file, Scope: MemoryScopeProject, Bytes: int64(len(content))})
	if entry.Source != "session:abc123" {
		t.Errorf("source = %q", entry.Source)
	}
	scanned := ScanMemoryDirs([]MemoryLocation{f.projectLocation(t)}, ScanOptions{Today: "2026-12-24"})
	if len(scanned.Headers) == 0 || scanned.Headers[0].Source != "session:abc123" {
		t.Errorf("scanned = %+v", scanned.Headers)
	}
}

func TestConsolidationUndoAddedMemory(t *testing.T) {
	f := newConsolidateFixture(t)
	stateFile := ConsolidationStateFile(f.home)
	location := f.projectLocation(t)
	ApplyConsolidationPlan(PlanConsolidation([]MemoryCandidate{{
		Description: "A durable project convention",
		Body:        "A durable project convention.",
		Type:        MemoryTypeProject,
		Tags:        []string{},
	}}, nil), location, ApplyOptions{StateFile: stateFile, Trigger: "manual", Source: "rules"})
	undone := UndoLastConsolidation(stateFile)
	if undone == nil || !undone.Undone {
		t.Fatalf("undo = %+v", undone)
	}
	if _, err := os.Stat(filepath.Join(location.Dir, "a-durable-project-convention.md")); !os.IsNotExist(err) {
		t.Error("active file should be gone")
	}
	if _, err := os.Stat(filepath.Join(location.Dir, "archive", "a-durable-project-convention.md")); err != nil {
		t.Error("archived file should exist")
	}
	if UndoLastConsolidation(stateFile) != nil {
		t.Error("second undo should be nil")
	}
}

func TestConsolidationUndoUpdateRestoresPrevious(t *testing.T) {
	f := newConsolidateFixture(t)
	stateFile := ConsolidationStateFile(f.home)
	location := f.projectLocation(t)
	if err := os.MkdirAll(location.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(location.Dir, "use-pnpm-for-install-dependencies-in.md")
	original := "---\ndescription: Use pnpm for install dependencies in this repo\ntype: feedback\ncreated: 2026-12-01\nupdated: 2026-12-01\n---\nUse pnpm for install dependencies in this repo\n"
	if err := os.WriteFile(file, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	ApplyConsolidationPlan(PlanConsolidation([]MemoryCandidate{{
		Description: "Use pnpm for install dependencies in this project",
		Body:        "Use pnpm for install dependencies in this project.",
		Type:        MemoryTypeFeedback,
		Tags:        []string{},
	}}, []MemoryHeader{existingHeader("use-pnpm-for-install-dependencies-in", "Use pnpm for install dependencies in this repo")}),
		location, ApplyOptions{StateFile: stateFile, Trigger: "manual", Source: "rules"})
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), "this project") || !strings.Contains(string(data), "created: 2026-12-01") {
		t.Errorf("updated content = %s", data)
	}
	UndoLastConsolidation(stateFile)
	data, _ = os.ReadFile(file)
	if string(data) != original {
		t.Errorf("restored content = %q", string(data))
	}
}

func TestConsolidationUndoRestoresSuperseded(t *testing.T) {
	f := newConsolidateFixture(t)
	stateFile := ConsolidationStateFile(f.home)
	location := f.projectLocation(t)
	if err := os.MkdirAll(location.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldPath := filepath.Join(location.Dir, "forks-pool.md")
	if err := os.WriteFile(oldPath, []byte("---\ndescription: Integration tests need the forks pool\ntype: project\nupdated: 2026-12-01\n---\nOld body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ApplyConsolidationPlan(PlanConsolidation([]MemoryCandidate{{
		Description: "Integration tests need the forks pool for CI",
		Body:        "New body",
		Type:        MemoryTypeProject,
		Tags:        []string{},
	}}, []MemoryHeader{existingHeader("forks-pool", "Integration tests need the forks pool")}),
		location, ApplyOptions{StateFile: stateFile, Trigger: "manual", Source: "rules"})
	archiveDir := filepath.Join(location.Dir, "archive")
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(oldPath, filepath.Join(archiveDir, "forks-pool.md")); err != nil {
		t.Fatal(err)
	}
	undone := UndoLastConsolidation(stateFile)
	if undone == nil || !undone.Undone {
		t.Fatalf("undo = %+v", undone)
	}
	data, err := os.ReadFile(oldPath)
	if err != nil || !strings.Contains(string(data), "Old body") {
		t.Errorf("restored = %q err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(location.Dir, "integration-tests-need-the-forks-pool.md")); !os.IsNotExist(err) {
		t.Error("new file should be archived")
	}
}

func TestConsolidationUndoFailsKeepsRunOpen(t *testing.T) {
	f := newConsolidateFixture(t)
	stateFile := ConsolidationStateFile(f.home)
	location := f.projectLocation(t)
	if err := os.MkdirAll(location.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldPath := filepath.Join(location.Dir, "forks-pool.md")
	if err := os.WriteFile(oldPath, []byte("---\ndescription: Integration tests need the forks pool\ntype: project\nupdated: 2026-12-01\n---\nOld body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ApplyConsolidationPlan(PlanConsolidation([]MemoryCandidate{{
		Description: "Integration tests need the forks pool for CI",
		Body:        "New body",
		Type:        MemoryTypeProject,
		Tags:        []string{},
	}}, []MemoryHeader{existingHeader("forks-pool", "Integration tests need the forks pool")}),
		location, ApplyOptions{StateFile: stateFile, Trigger: "manual", Source: "rules"})
	if err := os.Remove(oldPath); err != nil {
		t.Fatal(err)
	}
	if UndoLastConsolidation(stateFile) != nil {
		t.Error("undo should fail when superseded memory cannot be restored")
	}
	state := ReadConsolidationState(stateFile)
	if len(state.Runs) == 0 || state.Runs[0].Undone {
		t.Errorf("run should remain open: %+v", state.Runs)
	}
}

func TestConsolidationModelCallsAndExpires(t *testing.T) {
	f := newConsolidateFixture(t)
	stateFile := ConsolidationStateFile(f.home)
	if got := ModelCallsOn(stateFile, "2026-12-24"); got != 0 {
		t.Errorf("initial calls = %d", got)
	}
	RecordModelCall(stateFile, "2026-12-24")
	RecordModelCall(stateFile, "2026-12-24")
	if got := ModelCallsOn(stateFile, "2026-12-24"); got != 2 {
		t.Errorf("calls = %d", got)
	}
	if got := ModelCallsOn(stateFile, "2026-12-25"); got != 0 {
		t.Errorf("other day calls = %d", got)
	}
	state := ReadConsolidationState(stateFile)
	if state.ModelCalls == nil || state.ModelCalls.Day != "2026-12-24" || state.ModelCalls.Count != 2 {
		t.Errorf("model calls = %+v", state.ModelCalls)
	}

	source := "---\ndescription: A note\ntype: project\nupdated: 2026-12-01\n---\nBody\n"
	disabled := SetMemoryExpires(source, strPtr("2026-12-24"))
	if !strings.Contains(disabled, "expires: 2026-12-24") {
		t.Errorf("disabled = %s", disabled)
	}
	if got := SetMemoryExpires(disabled, nil); got != source {
		t.Errorf("enabled round trip = %q", got)
	}
	if got := SetMemoryExpires("no frontmatter", strPtr("2026-12-24")); !strings.Contains(got, "---\nexpires: 2026-12-24\n---") {
		t.Errorf("no frontmatter = %q", got)
	}

	crlf := "---\r\ndescription: A note\r\ntype: project\r\n---\r\nBody\r\n"
	crlfDisabled := SetMemoryExpires(crlf, strPtr("2026-12-24"))
	if !strings.Contains(crlfDisabled, "expires: 2026-12-24") {
		t.Errorf("crlf disabled = %q", crlfDisabled)
	}
	if got := SetMemoryExpires(crlfDisabled, nil); got != crlf {
		t.Errorf("crlf round trip = %q", got)
	}

	empty := "---\n---\nBody\n"
	if got := SetMemoryExpires(empty, strPtr("2026-12-24")); got != "---\nexpires: 2026-12-24\n---\nBody\n" {
		t.Errorf("empty frontmatter = %q", got)
	}
}

func strPtr(value string) *string { return &value }
