// 文件说明：测试 Hub 会话导出与导入的数据拷贝、编号生成及持久化行为。
package hub

import (
	"testing"
)

// TestExportImportSession 验证导出包与导入会话之间的字段、轮次及附件元数据保持一致。
func TestExportImportSession(t *testing.T) {
	h := newTestHub(t)

	// 先导入一个带附件的会话，再导出验证往返结果。
	original := SessionExport{
		Version: SessionBundleVersion,
		Session: SessionSummary{Title: "往返会话", Repo: "demo", Agent: "claude-code", Model: "claude-opus-5-5"},
		Turns: []Turn{
			{ID: "u1", Role: "user", Text: "你好", CreatedAt: 100, Attachments: []TurnAttachment{{ID: "att-1"}}},
			{ID: "a1", Role: "assistant", Text: "你好！", CreatedAt: 200},
		},
		Attachments: []TurnAttachment{{ID: "att-1", Name: "a.txt", Mime: "text/plain", Size: 3, Sha256: "deadbeef"}},
	}
	created, err := h.ImportSession(original)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if created.ID == original.Session.ID || created.ID == "" {
		t.Fatalf("imported id = %q", created.ID)
	}
	if len(created.Turns) != 2 || created.Turns[0].Attachments[0].Name != "a.txt" {
		t.Fatalf("imported turns = %+v", created.Turns)
	}

	exported, ok := h.ExportSession(created.ID)
	if !ok {
		t.Fatalf("export missing session %s", created.ID)
	}
	if exported.Session.Title != "往返会话" || len(exported.Turns) != 2 {
		t.Fatalf("exported = %+v", exported)
	}
	if len(exported.Attachments) != 1 || exported.Attachments[0].Sha256 != "deadbeef" {
		t.Fatalf("exported attachments = %+v", exported.Attachments)
	}

	// 再次导入同一导出包应生成新的会话，而不是覆盖已有会话。
	again, err := h.ImportSession(exported)
	if err != nil {
		t.Fatalf("re-import: %v", err)
	}
	if again.ID == created.ID {
		t.Fatalf("re-import reused id %s", again.ID)
	}
	if _, ok := h.ExportSession("does-not-exist"); ok {
		t.Fatalf("export unknown session should fail")
	}
}
