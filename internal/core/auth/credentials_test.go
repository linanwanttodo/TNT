// 本文件：多账号凭证的增删、切换、持久化与脱敏导出导入测试。
package auth

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCredentialStoreMultiAccountSwitch(t *testing.T) {
	store := &CredentialStore{}
	first, err := store.Add(Credential{Provider: "anthropic", Label: "work", APIKey: "sk-work-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if !first.Active {
		t.Fatal("首个凭证应成为当前账号")
	}
	second, err := store.Add(Credential{Provider: "anthropic", Label: "personal", APIKey: "sk-home-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Active {
		t.Fatal("第二条凭证不应自动激活")
	}
	if got := len(store.List("anthropic")); got != 2 {
		t.Fatalf("anthropic 凭证数 = %d", got)
	}
	if active := store.Active("anthropic"); active == nil || active.ID != first.ID {
		t.Fatalf("当前账号 = %+v", active)
	}
	if err := store.Switch("anthropic", second.ID); err != nil {
		t.Fatal(err)
	}
	if active := store.Active("anthropic"); active == nil || active.ID != second.ID {
		t.Fatalf("切换后当前账号 = %+v", active)
	}
	if err := store.Switch("anthropic", "missing"); err == nil {
		t.Fatal("不存在的凭证应报错")
	}

	// 删除当前账号后自动提升同 provider 的下一条。
	if err := store.Remove(second.ID); err != nil {
		t.Fatal(err)
	}
	if active := store.Active("anthropic"); active == nil || active.ID != first.ID {
		t.Fatalf("删除后当前账号 = %+v", active)
	}

	if _, err := store.Add(Credential{Provider: "openai", APIKey: "sk-oai"}); err != nil {
		t.Fatal(err)
	}
	if active := store.Active("openai"); active == nil || active.ID == "" {
		t.Fatal("openai 应有当前账号")
	}
}

func TestCredentialExportImportOmitsSecrets(t *testing.T) {
	source := &CredentialStore{}
	if _, err := source.Add(Credential{
		Provider: "anthropic", Type: CredentialTypeOAuth, Label: "work",
		Email: "dev@example.com", AccessToken: "access-secret", RefreshToken: "refresh-secret",
	}); err != nil {
		t.Fatal(err)
	}
	exported := source.Export("")
	if len(exported) != 1 {
		t.Fatalf("导出数量 = %d", len(exported))
	}
	if exported[0].Email != "dev@example.com" || !exported[0].Active {
		t.Fatalf("导出元数据不完整: %+v", exported[0])
	}
	// 元数据类型没有密钥字段，序列化后的导出内容也不应包含任何密钥文本。
	encoded, err := json.Marshal(exported)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"access-secret", "refresh-secret"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("导出泄漏密钥: %s", encoded)
		}
	}

	// 目标端已有 anthropic 当前账号时，不覆盖目标端选择。
	target := &CredentialStore{}
	existing, err := target.Add(Credential{Provider: "anthropic", Label: "target", APIKey: "sk-target"})
	if err != nil {
		t.Fatal(err)
	}
	added, skipped := target.Import(exported)
	if added != 1 || skipped != 0 {
		t.Fatalf("导入结果 added=%d skipped=%d", added, skipped)
	}
	imported := target.List("anthropic")
	if len(imported) != 2 {
		t.Fatalf("目标凭证数 = %d", len(imported))
	}
	active := target.Active("anthropic")
	if active == nil || active.ID != existing.ID {
		t.Fatalf("导入不应改变目标当前选择: %+v", active)
	}
	if active.APIKey != "sk-target" || active.AccessToken != "" {
		t.Fatalf("导入凭证不应携带密钥: %+v", active)
	}

	// 重复导入按 id 跳过。
	added, skipped = target.Import(exported)
	if added != 0 || skipped != 1 {
		t.Fatalf("重复导入结果 added=%d skipped=%d", added, skipped)
	}
}

func TestCredentialStoreSaveLoad(t *testing.T) {
	home := t.TempDir()
	store := &CredentialStore{}
	if _, err := store.Add(Credential{Provider: "openai", Label: "main", APIKey: "sk-save"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(home); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadCredentials(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Credentials) != 1 || loaded.Credentials[0].APIKey != "sk-save" || !loaded.Credentials[0].Active {
		t.Fatalf("加载结果不符: %+v", loaded.Credentials)
	}

	empty, err := LoadCredentials(t.TempDir())
	if err != nil || len(empty.Credentials) != 0 {
		t.Fatalf("空目录应返回空存储: %+v err=%v", empty, err)
	}
}
