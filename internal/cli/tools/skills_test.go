// Skills 工具：目录描述、只读标志、预处理预览、读取技能内容/文件、分组目录与显式调用模式。
// 来源：extensions/cli/src/tools/skills.test.ts
package tools_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func writeSkill(t *testing.T, root, name, description, content string, extra map[string]string) string {
	t.Helper()
	dir := filepath.Join(root, ".tnt", "skills", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	frontmatter := "---\nname: " + name + "\ndescription: " + description + "\n"
	for key, value := range extra {
		frontmatter += key + ": " + value + "\n"
	}
	frontmatter += "---\n"
	skillFile := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(skillFile, []byte(frontmatter+content), 0o644); err != nil {
		t.Fatal(err)
	}
	return skillFile
}

func setupSkillsWorkspace(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	// 隔离全局技能目录。
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Chdir(root)
	return root
}

func runSkillTool(t *testing.T, tool tools.Tool, args map[string]any) (string, error) {
	t.Helper()
	result, err := tool.Run(args, nil)
	return tools.ToolResultContent(result), err
}

func TestSkillsTool(t *testing.T) {
	t.Run("lists skills and exposes read-only metadata", func(t *testing.T) {
		root := setupSkillsWorkspace(t)
		writeSkill(t, root, "test-skill", "A test skill", "Skill content here", nil)
		writeSkill(t, root, "skill-with-files", "Skill with extra files", "Another skill", nil)
		extra := filepath.Join(root, ".tnt", "skills", "skill-with-files", "file1.ts")
		if err := os.WriteFile(extra, []byte("export {}"), 0o644); err != nil {
			t.Fatal(err)
		}

		if !tools.SKILLS_TOOL_META.Readonly {
			t.Fatal("SKILLS_TOOL_META must be read-only")
		}
		tool := tools.SkillsTool()
		if !tool.Readonly {
			t.Fatal("offered Skills tool must be read-only")
		}
		for _, want := range []string{"test-skill", "skill-with-files"} {
			if !strings.Contains(tool.Description, want) {
				t.Fatalf("description missing %q", want)
			}
		}
		if !strings.HasPrefix(tool.Description, tools.SKILLS_INTRO) || !strings.Contains(tool.Description, "name: test-skill") {
			t.Fatalf("description must start with SKILLS_INTRO and list skills:\n%s", tool.Description)
		}
		for _, want := range []string{
			"Calling no skill is valid",
			"before applying the procedure",
			"do not create unrelated work or override",
			"while its content remains in context",
		} {
			if !strings.Contains(tool.Description, want) {
				t.Fatalf("description missing %q", want)
			}
		}
		if strings.Contains(tool.Description, "Read a skill before starting the task it describes") {
			t.Fatal("description must not require unconditional skill reads")
		}

		if tool.Preprocess == nil {
			t.Fatal("Skills tool must expose Preprocess")
		}
		preview, err := tool.Preprocess(map[string]any{"skill_name": "test-skill"})
		if err != nil {
			t.Fatal(err)
		}
		if len(preview.Preview) != 1 || preview.Preview[0].Type != "text" || preview.Preview[0].Content != "Reading skill: test-skill" {
			t.Fatalf("preview = %+v", preview.Preview)
		}

		content, err := runSkillTool(t, tool, map[string]any{"skill_name": "test-skill"})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"<skill_name>test-skill</skill_name>", "<skill_description>A test skill</skill_description>", "<skill_content>Skill content here</skill_content>"} {
			if !strings.Contains(content, want) {
				t.Fatalf("content missing %q:\n%s", want, content)
			}
		}
		withFiles, err := runSkillTool(t, tool, map[string]any{"skill_name": "skill-with-files"})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"<skill_files>", "file1.ts", "<other_instructions>"} {
			if !strings.Contains(withFiles, want) {
				t.Fatalf("content missing %q:\n%s", want, withFiles)
			}
		}
		_, err = runSkillTool(t, tool, map[string]any{"skill_name": "nonexistent"})
		var tntErr *util.TntError
		if !errors.As(err, &tntErr) || tntErr.Reason != util.TntErrorReasonSkillNotFound || !strings.Contains(err.Error(), "nonexistent") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("says so when the workspace has no skills", func(t *testing.T) {
		setupSkillsWorkspace(t)
		tool := tools.SkillsTool()
		if !strings.Contains(tool.Description, "No skills are installed") {
			t.Fatalf("description = %s", tool.Description)
		}
	})

	t.Run("folds descriptions into groups and expands them", func(t *testing.T) {
		root := setupSkillsWorkspace(t)
		for i := 0; i < 12; i++ {
			group := "code"
			groupDescription := "Coding skills"
			if i%2 == 0 {
				group = "docs"
				groupDescription = "Document skills"
			}
			writeSkill(t, root, "skill-"+itoa(i),
				"Long description for skill "+itoa(i)+" that should fold away",
				"Content "+itoa(i), map[string]string{
					"group":            group,
					"groupDescription": groupDescription,
				})
		}
		tool := tools.SkillsTool()
		for _, want := range []string{`- group "docs" (6 skills)`, "Document skills", "Members: skill-0"} {
			if !strings.Contains(tool.Description, want) {
				t.Fatalf("description missing %q:\n%s", want, tool.Description)
			}
		}
		if strings.Contains(tool.Description, "should fold away") {
			t.Fatal("grouped catalog must fold member descriptions")
		}
		expansion, err := runSkillTool(t, tool, map[string]any{"group": "code"})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`Skills in group "code":`, "name: skill-1", "Long description for skill 1"} {
			if !strings.Contains(expansion, want) {
				t.Fatalf("expansion missing %q:\n%s", want, expansion)
			}
		}
		content, err := runSkillTool(t, tool, map[string]any{"skill_name": "skill-1"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(content, "<skill_content>Content 1</skill_content>") {
			t.Fatalf("content = %s", content)
		}
		if _, err := runSkillTool(t, tool, map[string]any{"group": "nope"}); err == nil || !strings.Contains(err.Error(), "Available groups: code, docs") {
			t.Fatalf("err = %v", err)
		}
		if _, err := runSkillTool(t, tool, map[string]any{}); err == nil || !strings.Contains(err.Error(), "exactly one") {
			t.Fatalf("err = %v", err)
		}
		if _, err := runSkillTool(t, tool, map[string]any{"skill_name": "skill-1", "group": "code"}); err == nil || !strings.Contains(err.Error(), "exactly one") {
			t.Fatalf("err = %v", err)
		}
		t.Setenv("TNT_SKILL_GROUPS", "0")
		flat := tools.SkillsTool()
		if !strings.Contains(flat.Description, "name: skill-0") || !strings.Contains(flat.Description, "should fold away") {
			t.Fatalf("flat description = %s", flat.Description)
		}
	})

	t.Run("explicit-only skills are readable but hidden from the catalog", func(t *testing.T) {
		root := setupSkillsWorkspace(t)
		writeSkill(t, root, "test-skill", "A test skill", "Skill content here", nil)
		for i := 0; i < 10; i++ {
			writeSkill(t, root, "filler-"+itoa(i), "Filler description "+itoa(i), "Filler "+itoa(i), map[string]string{"group": "docs"})
		}
		explicitFile := writeSkill(t, root, "release-checklist", "Follow the release checklist", "Checklist content", map[string]string{
			"group":                    "docs",
			"groupDescription":         "Document skills",
			"disable-model-invocation": "true",
		})

		tool := tools.SkillsTool()
		if strings.Contains(tool.Description, "release-checklist") {
			t.Fatal("explicit-only skill must stay out of the catalog")
		}
		if !strings.Contains(tool.Description, `- group "docs" (10 skills)`) {
			t.Fatalf("description = %s", tool.Description)
		}
		content, err := runSkillTool(t, tool, map[string]any{"skill_name": "release-checklist"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(content, "<skill_content>Checklist content</skill_content>") {
			t.Fatalf("content = %s", content)
		}

		onlyDir := t.TempDir()
		os.RemoveAll(filepath.Join(onlyDir, ".tnt"))
		t.Chdir(onlyDir)
		onlyFile := filepath.Join(onlyDir, ".tnt", "skills", "release-checklist", "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(onlyFile), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(onlyFile, []byte("---\nname: release-checklist\ndescription: Follow the release checklist\ndisable-model-invocation: true\n---\nChecklist content"), 0o644); err != nil {
			t.Fatal(err)
		}
		tool = tools.SkillsTool()
		for _, want := range []string{"No skill is offered for automatic", "disable-model-invocation"} {
			if !strings.Contains(tool.Description, want) {
				t.Fatalf("description missing %q:\n%s", want, tool.Description)
			}
		}
		if strings.Contains(tool.Description, "No skills are installed") {
			t.Fatal("must not claim no skills are installed when an explicit-only skill exists")
		}

		utils.SetSkillEnabled(explicitFile, false)
		t.Chdir(root)
		tool = tools.SkillsTool()
		if _, err := runSkillTool(t, tool, map[string]any{"skill_name": "release-checklist"}); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("disabled skill err = %v", err)
		}
	})
}
