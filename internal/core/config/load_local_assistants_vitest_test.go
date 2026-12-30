// 本地定义文件发现（.tnt/assistants、.tnt/agents 的扩展名过滤）测试。
//
// 来源：core/config/loadLocalAssistants.vitest.ts
package config

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// fsTestIDE 是工作区落在临时目录的真实文件系统 IDE 桩。
type fsTestIDE struct {
	core.IDE
	root string
}

func (m *fsTestIDE) uriFor(relPath string) string {
	return util.LocalPathToUri(filepath.Join(m.root, filepath.FromSlash(relPath)))
}

func (m *fsTestIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return []string{util.LocalPathToUri(m.root)}, nil
}

func (m *fsTestIDE) FileExists(ctx context.Context, uri string) (bool, error) {
	_, err := os.Stat(util.LocalPathOrUriToPath(uri))
	return err == nil, nil
}

func (m *fsTestIDE) ReadFile(ctx context.Context, uri string) (string, error) {
	raw, err := os.ReadFile(util.LocalPathOrUriToPath(uri))
	return string(raw), err
}

func (m *fsTestIDE) ListDir(ctx context.Context, dirURI string) ([][2]any, error) {
	entries, err := os.ReadDir(util.LocalPathOrUriToPath(dirURI))
	if err != nil {
		return nil, err
	}
	result := make([][2]any, 0, len(entries))
	for _, entry := range entries {
		entryType := core.FileTypeFile
		if entry.IsDir() {
			entryType = core.FileTypeDirectory
		}
		result = append(result, [2]any{entry.Name(), int(entryType)})
	}
	return result, nil
}

func (m *fsTestIDE) writeFiles(t *testing.T, files map[string]string) {
	t.Helper()
	for relPath, content := range files {
		full := filepath.Join(m.root, filepath.FromSlash(relPath))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func newFSTestIDE(t *testing.T) *fsTestIDE {
	t.Helper()
	return &fsTestIDE{root: t.TempDir()}
}

func fileBasenames(files []DefinitionFile) []string {
	names := make([]string, 0, len(files))
	for _, file := range files {
		names = append(names, util.GetURIPathBasename(file.Path))
	}
	sort.Strings(names)
	return names
}

func assertContainsAll(t *testing.T, names []string, want ...string) {
	t.Helper()
	joined := strings.Join(names, ",")
	for _, item := range want {
		if !strings.Contains(","+joined+",", ","+item+",") {
			t.Fatalf("names = %v, missing %q", names, item)
		}
	}
}

func assertContainsNone(t *testing.T, names []string, forbidden ...string) {
	t.Helper()
	for _, name := range names {
		for _, banned := range forbidden {
			if name == banned {
				t.Fatalf("names = %v, must not contain %q", names, banned)
			}
		}
	}
}

func TestAssistantsGetAllDotTntDefinitionFiles(t *testing.T) {
	ide := newFSTestIDE(t)
	ide.writeFiles(t, map[string]string{
		".tnt/assistants/assistant1.yaml": "yaml content 1",
		".tnt/assistants/assistant2.yml":  "yaml content 2",
		".tnt/assistants/assistant3.md":   "markdown content 1",
		".tnt/assistants/assistant4.txt":  "txt content",
		".tnt/assistants/config.yaml":     "txt content",
		".tnt/assistants/config.yml":      "txt content",
	})

	t.Run("yaml only", func(t *testing.T) {
		result, err := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true, FileExtType: "yaml"}, "assistants")
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 4 {
			t.Fatalf("result = %d, want 4: %v", len(result), fileBasenames(result))
		}
		names := fileBasenames(result)
		assertContainsAll(t, names, "assistant1.yaml", "assistant2.yml", "config.yaml", "config.yml")
		assertContainsNone(t, names, "assistant3.md")
	})

	t.Run("markdown only", func(t *testing.T) {
		result, err := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true, FileExtType: "markdown"}, "assistants")
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 1 || fileBasenames(result)[0] != "assistant3.md" {
			t.Fatalf("result = %v", fileBasenames(result))
		}
	})

	t.Run("all supported files", func(t *testing.T) {
		result, err := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true}, "assistants")
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 5 {
			t.Fatalf("result = %d, want 5: %v", len(result), fileBasenames(result))
		}
		assertContainsAll(t, fileBasenames(result), "assistant1.yaml", "assistant2.yml", "config.yml", "config.yaml", "assistant3.md")
		assertContainsNone(t, fileBasenames(result), "assistant4.txt")
	})

	t.Run("respects includeWorkspace", func(t *testing.T) {
		off, err := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{FileExtType: "yaml"}, "assistants")
		if err != nil {
			t.Fatal(err)
		}
		if len(off) != 0 {
			t.Fatalf("off result = %d, want 0", len(off))
		}
	})

	t.Run("returns content", func(t *testing.T) {
		result, err := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true, FileExtType: "yaml"}, "assistants")
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range result {
			if strings.HasSuffix(file.Path, "assistant1.yaml") && file.Content != "yaml content 1" {
				t.Fatalf("content = %q", file.Content)
			}
		}
	})

	t.Run("filters extensions case sensitively", func(t *testing.T) {
		ide.writeFiles(t, map[string]string{
			".tnt/assistants/assistant5.YAML": "uppercase yaml",
			".tnt/assistants/assistant6.YML":  "uppercase yml",
			".tnt/assistants/assistant7.MD":   "uppercase md",
		})
		yamlResult, _ := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true, FileExtType: "yaml"}, "assistants")
		if len(yamlResult) != 4 {
			t.Fatalf("yaml result = %d, want 4: %v", len(yamlResult), fileBasenames(yamlResult))
		}
		assertContainsNone(t, fileBasenames(yamlResult), "assistant5.YAML")
		markdownResult, _ := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true, FileExtType: "markdown"}, "assistants")
		if len(markdownResult) != 1 {
			t.Fatalf("markdown result = %d, want 1", len(markdownResult))
		}
		assertContainsNone(t, fileBasenames(markdownResult), "assistant7.MD")
	})
}

func TestAssistantsEmptyAndMissingDirectory(t *testing.T) {
	t.Run("no matching files", func(t *testing.T) {
		ide := newFSTestIDE(t)
		ide.writeFiles(t, map[string]string{
			".tnt/assistants/nonmatch1.txt":  "txt content",
			".tnt/assistants/nonmatch2.json": "json content",
		})
		result, err := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true, FileExtType: "yaml"}, "assistants")
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 0 {
			t.Fatalf("result = %d, want 0", len(result))
		}
	})
	t.Run("missing directory", func(t *testing.T) {
		ide := newFSTestIDE(t)
		result, err := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true, FileExtType: "yaml"}, "assistants")
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 0 {
			t.Fatalf("result = %d, want 0", len(result))
		}
	})
}

func TestAgentsGetAllDotTntDefinitionFiles(t *testing.T) {
	ide := newFSTestIDE(t)
	ide.writeFiles(t, map[string]string{
		".tnt/agents/agent1.yaml": "yaml content 1",
		".tnt/agents/agent2.yml":  "yaml content 2",
		".tnt/agents/agent3.md":   "markdown content 1",
		".tnt/agents/agent4.txt":  "txt content",
	})

	t.Run("yaml only", func(t *testing.T) {
		result, err := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true, FileExtType: "yaml"}, "agents")
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 2 {
			t.Fatalf("result = %d, want 2: %v", len(result), fileBasenames(result))
		}
		assertContainsAll(t, fileBasenames(result), "agent1.yaml", "agent2.yml")
		assertContainsNone(t, fileBasenames(result), "agent3.md")
	})

	t.Run("markdown only", func(t *testing.T) {
		result, err := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true, FileExtType: "markdown"}, "agents")
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 1 || fileBasenames(result)[0] != "agent3.md" {
			t.Fatalf("result = %v", fileBasenames(result))
		}
	})

	t.Run("all supported files", func(t *testing.T) {
		result, err := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true}, "agents")
		if err != nil {
			t.Fatal(err)
		}
		if len(result) != 3 {
			t.Fatalf("result = %d, want 3: %v", len(result), fileBasenames(result))
		}
		assertContainsAll(t, fileBasenames(result), "agent1.yaml", "agent2.yml", "agent3.md")
		assertContainsNone(t, fileBasenames(result), "agent4.txt")
	})

	t.Run("case sensitive extensions", func(t *testing.T) {
		ide.writeFiles(t, map[string]string{
			".tnt/agents/agent5.YAML": "uppercase yaml",
			".tnt/agents/agent6.YML":  "uppercase yml",
			".tnt/agents/agent7.MD":   "uppercase md",
		})
		yamlResult, _ := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true, FileExtType: "yaml"}, "agents")
		if len(yamlResult) != 2 {
			t.Fatalf("yaml result = %d, want 2", len(yamlResult))
		}
		assertContainsNone(t, fileBasenames(yamlResult), "agent5.YAML")
		markdownResult, _ := GetAllDotTntDefinitionFiles(context.Background(), ide, LoadAssistantFilesOptions{IncludeWorkspace: true, FileExtType: "markdown"}, "agents")
		if len(markdownResult) != 1 {
			t.Fatalf("markdown result = %d, want 1", len(markdownResult))
		}
		assertContainsNone(t, fileBasenames(markdownResult), "agent7.MD")
	})
}
