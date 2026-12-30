// 静态系统提示词主干指纹测试：冻结四种形态下非易变段的字符数与 SHA-256 前缀。
// 只有 builder 标记为非易变的段参与摘要，所以插件输出风格、profile、plan 文本
// 和用户规则这些随会话变化的内容都不会进入摘要。
//
// 来源：extensions/cli/src/agent/systemPrefixFingerprint.test.ts
package agent_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

type frozenSpine struct {
	label  string
	names  string
	chars  int
	digest string
}

// 2026-12-24：base 提示词加入 Delegating work 段，四个形态全部移动。
var frozenSpineValues = []frozenSpine{
	{label: "tui", names: "base", chars: 17530, digest: "002ff00a5a5a500e"},
	{label: "tui-json", names: "base,jsonOutput", chars: 17946, digest: "1a89dca5f003905c"},
	{label: "headless", names: "base,headless", chars: 18037, digest: "058e86e1671267c7"},
	{label: "headless-json", names: "base,headless,jsonOutput", chars: 18453, digest: "23dca08ab20c6267"},
}

func pinStaticSpineEnv(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	project := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	t.Chdir(project)
	utils.SetMemoryEnabled(true)
}

func staticSpineOf(t *testing.T, label string, headless bool, format string) frozenSpine {
	t.Helper()
	var outputFormat *config.OutputFormat
	if format != "" {
		parsed := config.OutputFormat(format)
		outputFormat = &parsed
	}
	sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, outputFormat, headless, "")
	names := []string{}
	texts := []string{}
	for _, section := range sections {
		if section.Volatile {
			continue
		}
		names = append(names, section.Name)
		texts = append(texts, section.Text)
	}
	text := strings.Join(texts, "")
	sum := sha256.Sum256([]byte(text))
	runes := []rune(text)
	return frozenSpine{
		label:  label,
		names:  strings.Join(names, ","),
		chars:  len(runes),
		digest: hex.EncodeToString(sum[:])[:16],
	}
}

func currentSpine(t *testing.T) []frozenSpine {
	t.Helper()
	return []frozenSpine{
		staticSpineOf(t, "tui", false, ""),
		staticSpineOf(t, "tui-json", false, "json"),
		staticSpineOf(t, "headless", true, ""),
		staticSpineOf(t, "headless-json", true, "json"),
	}
}

func TestStaticSystemMessageSpine(t *testing.T) {
	t.Run("has not moved in any of the four shapes a run can ask for", func(t *testing.T) {
		pinStaticSpineEnv(t)
		current := currentSpine(t)
		for i, want := range frozenSpineValues {
			got := current[i]
			if got.label != want.label || got.names != want.names || got.chars != want.chars || got.digest != want.digest {
				t.Errorf("spine %s = %+v, want %+v", want.label, got, want)
			}
		}
	})

	t.Run("keeps every digested shape in the architecture doc", func(t *testing.T) {
		docPath := filepath.Join("..", "..", "..", "..", "ARCHITECTURE-tnt.md")
		doc, err := os.ReadFile(docPath)
		if err != nil {
			t.Skip("shortcut: ARCHITECTURE-tnt.md 未随 Go 仓库迁移，无法校验指纹记录；文档落盘后升级为硬断言")
		}
		pinStaticSpineEnv(t)
		for _, shape := range currentSpine(t) {
			if !strings.Contains(string(doc), shape.digest) {
				t.Errorf("architecture doc missing digest %s", shape.digest)
			}
		}
		if !strings.Contains(string(doc), fmt.Sprintf("%d characters", frozenSpineValues[0].chars)) {
			t.Errorf("architecture doc missing character count")
		}
	})

	t.Run("digests only what every session shares", func(t *testing.T) {
		pinStaticSpineEnv(t)
		shapes := currentSpine(t)
		allowed := map[string]struct{}{"base": {}, "headless": {}, "jsonOutput": {}}
		nameSet := map[string]struct{}{}
		for _, shape := range shapes {
			for _, name := range strings.Split(shape.names, ",") {
				if name == "" {
					continue
				}
				if _, ok := allowed[name]; !ok {
					t.Errorf("unexpected static section %s", name)
				}
			}
			nameSet[shape.names] = struct{}{}
		}
		if len(nameSet) != 4 {
			t.Errorf("expected 4 distinct shapes, got %d", len(nameSet))
		}
		if shapes[0].chars <= 4000 {
			t.Errorf("spine too short: %d", shapes[0].chars)
		}
		if !strings.Contains(","+shapes[0].names+",", ",base,") {
			t.Errorf("first shape should include base: %s", shapes[0].names)
		}
	})

	t.Run("says the same thing for plan and auto as for agent", func(t *testing.T) {
		pinStaticSpineEnv(t)
		agent := staticSpineOf(t, "tui", false, "")
		for _, mode := range []permissions.PermissionMode{permissions.PermissionModePlan, permissions.PermissionModeBypassPermissions} {
			sections := coreagent.BuildSystemMessageSections(mode, nil, nil, false, "")
			texts := []string{}
			for _, section := range sections {
				if !section.Volatile {
					texts = append(texts, section.Text)
				}
			}
			text := strings.Join(texts, "")
			if len([]rune(text)) != agent.chars {
				t.Errorf("mode %s static length = %d, want %d", mode, len([]rune(text)), agent.chars)
			}
			defaultSections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
			defaultTexts := []string{}
			for _, section := range defaultSections {
				if !section.Volatile {
					defaultTexts = append(defaultTexts, section.Text)
				}
			}
			if text != strings.Join(defaultTexts, "") {
				t.Errorf("mode %s static text differs from default", mode)
			}
		}
	})
}
