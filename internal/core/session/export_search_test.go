// 会话导出/导入（含脱敏）与本地 FTS 检索测试。
package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func setupSessionIsolation(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(t.TempDir(), "tnt"))
	t.Setenv("HOME", t.TempDir())
	SessionStoreSingleton.ReleaseAll()
	t.Cleanup(func() { SessionStoreSingleton.ReleaseAll() })
}

func createTestSession(t *testing.T, id, title string, messages []string) {
	t.Helper()
	history := make([]core.ChatHistoryItem, 0, len(messages))
	for i, text := range messages {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		history = append(history, core.ChatHistoryItem{
			Message: core.ChatMessage{Role: role, Content: text},
		})
	}
	session := core.Session{
		SessionID:          id,
		Title:              title,
		WorkspaceDirectory: "/work/project",
		History:            history,
	}
	if err := SessionStoreSingleton.EnsureSession(session, EnsureSessionOptions{PersistEmpty: true}); err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}
}

func TestSanitizeTextRedactsSecrets(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"sk key", "use sk-abcdefghijklmnopqrstuvwxyz123456", "use [REDACTED]"},
		{"github token", "token ghp_abcdefghijklmnopqrstuvwxyz0123456789", "token [REDACTED]"},
		{"bearer", "Authorization: Bearer abcdef1234567890", "Authorization: Bearer [REDACTED]"},
		{"password assignment", `password="hunter2"`, "password=[REDACTED]"},
		{"api key env line", "OPENAI_API_KEY=sk-live-abcdefghijklmnopqrstuv", "OPENAI_API_KEY=[REDACTED]"},
		{"plain text untouched", "the deploy pipeline runs nightly", "the deploy pipeline runs nightly"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeText(tc.in)
			if strings.Contains(got, "hunter2") || strings.Contains(got, "sk-") || strings.Contains(got, "abcdef1234567890") {
				t.Fatalf("secret leaked: %q", got)
			}
			if tc.want == tc.in {
				if got != tc.in {
					t.Fatalf("got %q, want %q", got, tc.in)
				}
				return
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	pem := "-----BEGIN RSA PRIVATE KEY-----\nMIIBOgIBAAJBAK\n-----END RSA PRIVATE KEY-----"
	if got := sanitizeText(pem); strings.Contains(got, "MIIBOgIBAAJBAK") {
		t.Fatalf("private key leaked: %q", got)
	}
}

func TestExportImportSessionRoundTripWithSanitize(t *testing.T) {
	setupSessionIsolation(t)
	createTestSession(t, "export-source", "Deploy Notes", []string{
		"deploy with password=hunter2 and token ghp_abcdefghijklmnopqrstuvwxyz0123456789",
		"部署流水线已经通过",
	})

	rawDoc, err := ExportSession("export-source", ExportSessionOptions{})
	if err != nil {
		t.Fatalf("ExportSession: %v", err)
	}
	if rawDoc.FormatVersion != sessionExportFormatVersion || len(rawDoc.History) != 2 {
		t.Fatalf("unexpected export: %+v", rawDoc)
	}
	if rawDoc.WorkspaceDirectory != "/work/project" {
		t.Fatalf("workspace = %q", rawDoc.WorkspaceDirectory)
	}
	plain, err := EncodeSessionExport(rawDoc)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if !strings.Contains(string(plain), "hunter2") {
		t.Fatalf("unsanitized export should keep original text")
	}

	sanitized, err := ExportSession("export-source", ExportSessionOptions{Sanitize: true})
	if err != nil {
		t.Fatalf("sanitized export: %v", err)
	}
	if !sanitized.Sanitized || sanitized.WorkspaceDirectory != "" {
		t.Fatalf("sanitized export metadata wrong: %+v", sanitized)
	}
	sanitizedJSON, err := EncodeSessionExport(sanitized)
	if err != nil {
		t.Fatalf("encode sanitized: %v", err)
	}
	for _, secret := range []string{"hunter2", "ghp_abcdefghijklmnopqrstuvwxyz0123456789", "/work/project"} {
		if strings.Contains(string(sanitizedJSON), secret) {
			t.Fatalf("sanitized export leaked %q", secret)
		}
	}

	meta, err := ImportSessionJSON(sanitizedJSON, ImportSessionOptions{})
	if err != nil {
		t.Fatalf("ImportSessionJSON: %v", err)
	}
	if meta.Title != "Deploy Notes" || meta.Source != SourceImport {
		t.Fatalf("imported meta = %+v", meta)
	}
	if meta.SessionID == "export-source" {
		t.Fatalf("import should not overwrite the exported session id")
	}
	loaded := SessionStoreSingleton.Load(meta.SessionID)
	if loaded == nil || len(loaded.Session.History) != 2 {
		t.Fatalf("imported session history missing: %+v", loaded)
	}
	if got := sessionSearchText(loaded.Session.History[1]); !strings.Contains(got, "部署流水线已经通过") {
		t.Fatalf("imported message text = %q", got)
	}
	exported, _ := json.Marshal(loaded.Session.History)
	if strings.Contains(string(exported), "hunter2") {
		t.Fatalf("imported history kept the secret")
	}

	if _, err := ImportSessionJSON(sanitizedJSON, ImportSessionOptions{SessionID: meta.SessionID}); err == nil {
		t.Fatal("importing over an existing session should fail")
	}

	preserved, err := ImportSessionJSON(plain, ImportSessionOptions{SessionID: "explicit-import-id"})
	if err != nil {
		t.Fatalf("explicit id import: %v", err)
	}
	if preserved.SessionID != "explicit-import-id" {
		t.Fatalf("explicit id = %q", preserved.SessionID)
	}

	if _, err := ImportSessionJSON([]byte(`{"formatVersion":99}`), ImportSessionOptions{}); err == nil {
		t.Fatal("unsupported format version should fail")
	}
}

func TestLocalSessionSearch(t *testing.T) {
	setupSessionIsolation(t)
	createTestSession(t, "search-a", "Deployment runbook", []string{
		"how to deploy the service to staging",
		"the deployment pipeline uses make release",
	})
	createTestSession(t, "search-b", "数据库迁移", []string{
		"升级数据库 schema 需要先备份",
		"迁移脚本放在 scripts/migrate.sh",
	})

	if err := BuildSessionSearchIndex(); err != nil {
		t.Fatalf("BuildSessionSearchIndex: %v", err)
	}
	hits, err := SearchSessions("deployment pipeline", 5)
	if err != nil {
		t.Fatalf("SearchSessions: %v", err)
	}
	if len(hits) == 0 || hits[0].SessionID != "search-a" {
		t.Fatalf("unexpected hits: %+v", hits)
	}
	if hits[0].Title != "Deployment runbook" || hits[0].Role == "" || hits[0].Snippet == "" {
		t.Fatalf("hit metadata missing: %+v", hits[0])
	}

	// 两个汉字的短查询走 LIKE 兜底，trigram 无法匹配。
	shortHits, err := SearchSessions("备份", 5)
	if err != nil {
		t.Fatalf("short query: %v", err)
	}
	if len(shortHits) != 1 || shortHits[0].SessionID != "search-b" {
		t.Fatalf("short query hits = %+v", shortHits)
	}

	// 增量刷新：同一会话追加消息后无需手动重建即可搜到。
	loaded := SessionStoreSingleton.Load("search-b")
	if loaded == nil {
		t.Fatal("search-b missing")
	}
	updated := loaded.Session
	updated.History = append(updated.History, core.ChatHistoryItem{
		Message: core.ChatMessage{Role: "assistant", Content: "回滚方案写在 docs/rollback.md"},
	})
	if err := SessionStoreSingleton.Sync(updated); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	incremental, err := SearchSessions("rollback", 5)
	if err != nil {
		t.Fatalf("incremental search: %v", err)
	}
	if len(incremental) != 1 || incremental[0].SessionID != "search-b" {
		t.Fatalf("incremental hits = %+v", incremental)
	}

	none, err := SearchSessions("zzzznomatchzzzz", 5)
	if err != nil {
		t.Fatalf("no-match search: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("expected no hits, got %+v", none)
	}
	if text := FormatSessionSearchHits("zzzznomatchzzzz", none); !strings.Contains(text, "No session messages matched") {
		t.Fatalf("empty text = %q", text)
	}
}

func TestSessionSearchToolUsesLocalIndex(t *testing.T) {
	setupSessionIsolation(t)
	createTestSession(t, "tool-session", "Tool Session", []string{"remember the octopus cipher"})
	result, err := tools.SessionSearchTool.Run(map[string]any{"query": "octopus cipher", "n": float64(3)}, nil)
	if err != nil {
		t.Fatalf("tool run: %v", err)
	}
	text, ok := result.(string)
	if !ok || !strings.Contains(text, "tool-session") {
		t.Fatalf("tool output = %#v", result)
	}
}

func TestSanitizeExportLeavesTranscriptAlone(t *testing.T) {
	setupSessionIsolation(t)
	createTestSession(t, "keep-secret", "Keep", []string{"secret value hunter2 stays on disk"})
	if _, err := ExportSession("keep-secret", ExportSessionOptions{Sanitize: true}); err != nil {
		t.Fatalf("sanitized export: %v", err)
	}
	data, err := os.ReadFile(GetTranscriptPath("keep-secret"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "hunter2") {
		t.Fatal("sanitized export must not modify the stored transcript")
	}
}
