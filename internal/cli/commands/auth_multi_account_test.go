// 本文件：auth 子命令的多账号切换与脱敏导出导入测试。
package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/auth"
)

func TestAuthCLIMultiAccountExportImportSwitch(t *testing.T) {
	isolateLightweightCLI(t)
	store, err := auth.LoadCredentials("")
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Add(auth.Credential{Provider: "anthropic", Label: "work", APIKey: "sk-work-secret"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Add(auth.Credential{Provider: "anthropic", Label: "home", APIKey: "sk-home-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(""); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := runLightweightCLI(t, RunAuthCLI, "list", "--json")
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut)
	}
	if strings.Contains(out, "sk-work-secret") || strings.Contains(out, "sk-home-secret") {
		t.Fatalf("列表泄漏密钥: %s", out)
	}
	var listed authListDocument
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatalf("parse list: %v", err)
	}
	if len(listed.Accounts) != 2 || !listed.Accounts[0].Active || listed.Accounts[1].Active {
		t.Fatalf("accounts = %+v", listed.Accounts)
	}

	code, out, errOut = runLightweightCLI(t, RunAuthCLI, "switch", "anthropic", second.ID)
	if code != 0 || !strings.Contains(out, second.ID) {
		t.Fatalf("switch code=%d out=%s err=%s", code, out, errOut)
	}
	reloaded, err := auth.LoadCredentials("")
	if err != nil {
		t.Fatal(err)
	}
	if active := reloaded.Active("anthropic"); active == nil || active.ID != second.ID {
		t.Fatalf("切换未持久化: %+v", active)
	}

	code, out, errOut = runLightweightCLI(t, RunAuthCLI, "export")
	if code != 0 {
		t.Fatalf("export code=%d err=%s", code, errOut)
	}
	if strings.Contains(out, "sk-work-secret") || strings.Contains(out, "sk-home-secret") {
		t.Fatalf("导出泄漏密钥: %s", out)
	}
	exportFile := filepath.Join(t.TempDir(), "creds.json")
	if err := os.WriteFile(exportFile, []byte(out), 0o600); err != nil {
		t.Fatal(err)
	}

	// 清空目标存储后导入，应恢复元数据且不恢复密钥、首条成为当前账号。
	if err := (&auth.CredentialStore{Credentials: []auth.Credential{{ID: first.ID}}}).Save(""); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = runLightweightCLI(t, RunAuthCLI, "import", exportFile)
	if code != 0 || !strings.Contains(out, "Imported 1") || !strings.Contains(out, "skipped 1") {
		t.Fatalf("import code=%d out=%s err=%s", code, out, errOut)
	}
	reloaded, err = auth.LoadCredentials("")
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Credentials) != 2 {
		t.Fatalf("导入后凭证数 = %d", len(reloaded.Credentials))
	}
	for _, cred := range reloaded.Credentials {
		if cred.APIKey != "" {
			t.Fatalf("导入不应带密钥: %+v", cred)
		}
	}
}
