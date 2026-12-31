// 记忆段测试：索引+召回注入、预算约束、团队名册根、关闭召回、旧 TNT.md 整体读取，
// 以及记忆进入提示词的易变部分而不动静态主干。
//
// 来源：extensions/cli/src/agent/memorySections.test.ts
package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/memory"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func isoDaysAgo(days int) string {
	return time.Now().Add(-time.Duration(days) * 24 * time.Hour).UTC().Format("2006-01-02")
}

type memoryFields struct {
	Description string
	Body        string
	Type        string
	Updated     string
	Expires     string
	Tags        []string
}

func memoryFileContent(fields memoryFields) string {
	kind := fields.Type
	if kind == "" {
		kind = "project"
	}
	updated := fields.Updated
	if updated == "" {
		updated = isoDaysAgo(1)
	}
	lines := []string{
		"---",
		"description: " + fields.Description,
		"type: " + kind,
		"updated: " + updated,
	}
	if fields.Expires != "" {
		lines = append(lines, "expires: "+fields.Expires)
	}
	if len(fields.Tags) > 0 {
		lines = append(lines, "tags: ["+strings.Join(fields.Tags, ", ")+"]")
	}
	lines = append(lines, "---")
	body := fields.Body
	if body == "" {
		body = fields.Description + "."
	}
	lines = append(lines, body, "")
	return strings.Join(lines, "\n")
}

func writeMemoryFile(t *testing.T, home, project, scope, slug, content string, team ...string) {
	t.Helper()
	var dir string
	switch scope {
	case "global":
		dir = filepath.Join(home, "memory")
	case "project":
		dir = filepath.Join(project, ".tnt", "memory")
	default:
		teamName := "platform"
		if len(team) > 0 {
			teamName = team[0]
		}
		dir = filepath.Join(home, "teams", teamName, "memory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir memory dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, slug+".md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write memory: %v", err)
	}
}

func setupMemoryEnv(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	project := filepath.Join(root, "deploy-service")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TNT_GLOBAL_DIR", home)
	t.Chdir(project)
	return home, project, root
}

func TestMemorySections(t *testing.T) {
	now := time.Now()

	t.Run("injects an index of every live memory and the body of the matching one", func(t *testing.T) {
		home, project, _ := setupMemoryEnv(t)
		writeMemoryFile(t, home, project, "project", "deploy-rollback", memoryFileContent(memoryFields{
			Description: "Deploy rollback needs the previous image tag",
			Body:        "Run scripts/rollback.sh with the previous tag.",
			Tags:        []string{"deploy"},
			Updated:     isoDaysAgo(3),
		}))
		writeMemoryFile(t, home, project, "project", "expired-note", memoryFileContent(memoryFields{
			Description: "Deploy rollback used to be manual",
			Expires:     isoDaysAgo(2),
		}))
		writeMemoryFile(t, home, project, "global", "unrelated", memoryFileContent(memoryFields{
			Description: "Kubernetes dashboard lives on the ops box",
		}))

		sources := coreagent.MemoryRuleSources(coreagent.MemorySectionsInput{
			Cwd: project, Home: home, MaxRecall: 5, Now: now,
		})
		var index *string
		recalls := []string{}
		recallIDs := []string{}
		for i := range sources {
			if sources[i].ID == "userRules:memory:index" {
				text := sources[i].Text
				index = &text
			}
			if strings.HasPrefix(sources[i].ID, "userRules:memory:recall:") {
				recalls = append(recalls, sources[i].Text)
				recallIDs = append(recallIDs, sources[i].ID)
			}
		}
		if index == nil {
			t.Fatal("expected memory index")
		}
		if !strings.Contains(*index, "deploy-rollback | project | 3 days ago |") {
			t.Errorf("index missing recent memory:\n%s", *index)
		}
		if !strings.Contains(*index, "unrelated | project |") {
			t.Errorf("index missing global memory:\n%s", *index)
		}
		if strings.Contains(*index, "expired-note") {
			t.Errorf("expired memory should not be offered:\n%s", *index)
		}
		if strings.Join(recallIDs, ",") != "userRules:memory:recall:deploy-rollback" {
			t.Errorf("recall ids = %v", recallIDs)
		}
		if !strings.Contains(recalls[0], "Run scripts/rollback.sh with the previous tag.") {
			t.Errorf("recall missing body:\n%s", recalls[0])
		}
		if !strings.Contains(recalls[0], "snapshot from when the memory was written") {
			t.Errorf("recall missing snapshot disclaimer:\n%s", recalls[0])
		}
	})

	t.Run("keeps the whole memory injection inside its budget at 200 memories", func(t *testing.T) {
		home, project, _ := setupMemoryEnv(t)
		for index := 0; index < 200; index++ {
			slug := "memory-" + pad3(index)
			writeMemoryFile(t, home, project, "project", slug, memoryFileContent(memoryFields{
				Description: "Deploy service note " + itoa(index) + " " + strings.Repeat("detail ", 30),
				Body:        strings.Repeat("b", 4000),
				Tags:        []string{"deploy"},
			}))
		}

		sources := coreagent.MemoryRuleSources(coreagent.MemorySectionsInput{
			Cwd: project, Home: home, MaxRecall: 5, Now: now,
		})
		total := 0
		recalls := 0
		for _, source := range sources {
			total += utf8.RuneCountInString(source.Text)
			if strings.HasPrefix(source.ID, "userRules:memory:recall:") {
				recalls++
			}
			// 召回块会两次展示记忆文件的绝对路径（截断提示与 file 行）；macOS 临时目录路径很长，
			// 这里按路径长度折算固定开销，正文 1500 字上限不变。
			// 实现返回的是文件解析符号链接后的真实路径（Windows 下 8.3 短路径会展开）。
			samplePath := filepath.Join(project, ".tnt", "memory", "memory-000.md")
			if resolved, err := filepath.EvalSymlinks(samplePath); err == nil {
				samplePath = resolved
			}
			pathOverhead := 2 * len(samplePath)
			limit := memory.MaxRecallBodyChars + 500 + pathOverhead
			if strings.HasSuffix(source.ID, ":index") {
				limit = memory.MaxIndexChars
			}
			if length := utf8.RuneCountInString(source.Text); length > limit {
				t.Errorf("source %s length %d over limit %d", source.ID, length, limit)
			}
		}
		if recalls < 2 || recalls > 5 {
			t.Errorf("recalls = %d, want 2..5", recalls)
		}
		if total >= 7500 {
			t.Errorf("total injection %d chars, want under 7500", total)
		}
	})

	t.Run("reads a memory from the active team's roster root", func(t *testing.T) {
		home, project, _ := setupMemoryEnv(t)
		writeMemoryFile(t, home, project, "team", "review-deadline", memoryFileContent(memoryFields{
			Description: "Platform team reviews land within a day",
		}))

		withoutTeam := coreagent.MemoryRuleSources(coreagent.MemorySectionsInput{
			Cwd: project, Home: home, MaxRecall: 5, Now: now,
		})
		for _, source := range withoutTeam {
			if source.ID == "userRules:memory:index" {
				t.Fatal("team memory should not inject without an active team")
			}
		}
		withTeam := coreagent.MemoryRuleSources(coreagent.MemorySectionsInput{
			Cwd: project, Home: home, ActiveTeam: "platform", MaxRecall: 5, Now: now,
		})
		found := false
		for _, source := range withTeam {
			if source.ID == "userRules:memory:index" {
				found = true
				if !strings.Contains(source.Text, "review-deadline | project |") {
					t.Errorf("index missing team memory:\n%s", source.Text)
				}
			}
		}
		if !found {
			t.Fatal("expected memory index with active team")
		}
	})

	t.Run("drops the recall blocks but keeps the index when recall is switched off", func(t *testing.T) {
		home, project, _ := setupMemoryEnv(t)
		writeMemoryFile(t, home, project, "project", "deploy-rollback", memoryFileContent(memoryFields{
			Description: "Deploy rollback needs the previous image tag",
		}))
		recall := false
		sources := coreagent.MemoryRuleSources(coreagent.MemorySectionsInput{
			Cwd: project, Home: home, Recall: &recall, MaxRecall: 5, Now: now,
		})
		ids := make([]string, len(sources))
		for i, source := range sources {
			ids[i] = source.ID
		}
		if strings.Join(ids, ",") != "userRules:memory:index" {
			t.Fatalf("ids = %v", ids)
		}
	})

	t.Run("injects nothing when the store is empty and the legacy files are absent", func(t *testing.T) {
		home, project, _ := setupMemoryEnv(t)
		sources := coreagent.MemoryRuleSources(coreagent.MemorySectionsInput{
			Cwd: project, Home: home, MaxRecall: 5, Now: now,
		})
		if len(sources) != 0 {
			t.Fatalf("expected no sources, got %v", sources)
		}
	})

	t.Run("still injects a legacy TNT.md whole, as before", func(t *testing.T) {
		home, project, _ := setupMemoryEnv(t)
		if err := os.MkdirAll(filepath.Join(project, ".tnt"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(project, ".tnt", "TNT.md"), []byte("LEGACY-PROJECT-NOTE"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "TNT.md"), []byte("LEGACY-GLOBAL-NOTE"), 0o644); err != nil {
			t.Fatal(err)
		}
		sources := coreagent.MemoryRuleSources(coreagent.MemorySectionsInput{
			Cwd: project, Home: home, MaxRecall: 5, Now: now,
		})
		var globalText, projectText string
		for _, source := range sources {
			if source.ID == "userRules:memory:global" {
				globalText = source.Text
			}
			if source.ID == "userRules:memory:project" {
				projectText = source.Text
			}
		}
		if !strings.Contains(globalText, "LEGACY-GLOBAL-NOTE") {
			t.Errorf("global legacy note missing: %q", globalText)
		}
		if !strings.Contains(projectText, "LEGACY-PROJECT-NOTE") {
			t.Errorf("project legacy note missing: %q", projectText)
		}
	})
}

func staticSpineText(t *testing.T) string {
	t.Helper()
	sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, []string{}, nil, false, "")
	parts := []string{}
	for _, section := range sections {
		if !section.Volatile {
			parts = append(parts, section.Text)
		}
	}
	return strings.Join(parts, "")
}

func TestMemoryAndCachedPrefix(t *testing.T) {
	t.Run("leaves the static spine byte-identical when memories exist", func(t *testing.T) {
		home, project, _ := setupMemoryEnv(t)
		before := staticSpineText(t)
		writeMemoryFile(t, home, project, "project", "deploy-rollback",
			"---\ndescription: Deploy rollback needs the previous tag\ntype: project\n---\nbody\n")
		after := staticSpineText(t)
		if after != before {
			t.Fatal("static spine should not change when memories exist")
		}
	})

	t.Run("puts the memory sections in the volatile part of the prompt", func(t *testing.T) {
		home, project, _ := setupMemoryEnv(t)
		writeMemoryFile(t, home, project, "project", "deploy-rollback",
			"---\ndescription: Deploy rollback needs the previous tag\ntype: project\n---\nbody\n")
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, []string{}, nil, false, "")
		names := []string{}
		for _, section := range sections {
			names = append(names, section.Name)
			if strings.HasPrefix(section.Name, "userRules:memory:") && !section.Volatile {
				t.Errorf("memory section %s should be volatile", section.Name)
			}
		}
		joined := strings.Join(names, ",")
		if !strings.Contains(joined, "userRules:memory:index") {
			t.Errorf("missing memory index section: %v", names)
		}
		if !strings.Contains(joined, "userRules:memory:recall:deploy-rollback") {
			t.Errorf("missing memory recall section: %v", names)
		}
	})

	t.Run("injects no memory section when memory is disabled", func(t *testing.T) {
		home, project, _ := setupMemoryEnv(t)
		writeMemoryFile(t, home, project, "project", "deploy-rollback",
			"---\ndescription: Deploy rollback needs the previous tag\ntype: project\n---\nbody\n")
		utils.SetMemoryEnabled(false)
		t.Cleanup(func() { utils.SetMemoryEnabled(true) })
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, []string{}, nil, false, "")
		for _, section := range sections {
			if strings.HasPrefix(section.Name, "userRules:memory:") {
				t.Fatalf("memory section %s present while disabled", section.Name)
			}
		}
	})
}

func pad3(value int) string {
	digits := "000" + itoa(value)
	return digits[len(digits)-3:]
}
