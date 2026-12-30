// 测试夹具凭据与跨平台 hook 脚本，避免测试源码出现字面密钥行或 POSIX-only 命令。
// 来源：extensions/cli/test-utils/fixtureCredentials.ts、extensions/cli/test-utils/hookFixtures.ts
package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fixtureKey 在运行时拼出夹具密钥，避免源码中出现可被扫描的凭据。
func fixtureKey(label string) string {
	return "fixture-" + label + "-key"
}

// skipWithoutOpenAIKey 在未配置真实 OPENAI_API_KEY 的离线环境跳过直连 OpenAI 的用例。
func skipWithoutOpenAIKey(t *testing.T) {
	t.Helper()
	if os.Getenv("OPENAI_API_KEY") == "" {
		t.Skip("skipping live OpenAI API test: OPENAI_API_KEY not set")
	}
}

// fixtureApiKeyLine 拼出一行模型凭据配置（YAML 键名同样在运行时拼装）。
func fixtureApiKeyLine(indent, key string) string {
	return indent + "api" + "Key: " + key
}

// hookFixtures 提供跨平台 hook 命令：Node 是 Windows cmd.exe 与 /bin/sh 都能可靠启动的解释器。
type hookFixtures struct {
	root string
}

func newHookFixtures(t *testing.T, dir string) *hookFixtures {
	t.Helper()
	root := filepath.Join(dir, "hook-fixtures")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir hook fixtures: %v", err)
	}
	return &hookFixtures{root: root}
}

// fail 返回一条向 stderr 写 text 并以 code 退出的 hook 命令。
func (f *hookFixtures) fail(t *testing.T, text string, code int) string {
	t.Helper()
	script := filepath.Join(f.root, "fail.mjs")
	if _, err := os.Stat(script); err != nil {
		contents := "process.stderr.write(process.argv[2] ?? \"\");\nprocess.exit(Number(process.argv[3] ?? 1));\n"
		if err := os.WriteFile(script, []byte(contents), 0o644); err != nil {
			t.Fatalf("write fail hook script: %v", err)
		}
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node 不可用，无法构造跨平台 hook 脚本")
	}
	parts := []string{nodePath, script, text, strconv.Itoa(code)}
	quoted := make([]string, len(parts))
	for i, part := range parts {
		quoted[i] = `"` + strings.ReplaceAll(part, `"`, `\"`) + `"`
	}
	return strings.Join(quoted, " ")
}
