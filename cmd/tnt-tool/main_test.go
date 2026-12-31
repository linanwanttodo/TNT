// 文件说明：命令行工具的冒烟测试，覆盖备份、恢复、用户导出与统计输出。
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tntstore "github.com/linanwanttodo/TNT/internal/server/store"
)

// setupDataDir 在临时目录中准备带用户数据与普通文件的测试数据目录。
func setupDataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	db, err := tntstore.Open(dir)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	// 写入两个测试账号，包含中文名与安装标识。
	users := []tntstore.User{
		{
			Email:           "alice@example.com",
			Name:            "爱丽丝",
			PasswordHash:    "hash1",
			Plan:            "Pro",
			Verified:        true,
			InstallationIDs: []string{"inst-a", "inst-b"},
			CreatedAt:       1700000000,
		},
		{
			Email:        "bob@example.com",
			Name:         "Bob",
			PasswordHash: "hash2",
			Plan:         "Free",
			Disabled:     true,
			CreatedAt:    1700000100,
		},
	}
	if err := db.SaveUsers(users); err != nil {
		t.Fatalf("保存用户失败: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("关闭数据库失败: %v", err)
	}
	// 额外写入普通数据文件，验证数据目录整体备份。
	if err := os.WriteFile(filepath.Join(dir, "sessions.json"), []byte("{\"sessions\":[]}\n"), 0o600); err != nil {
		t.Fatalf("写入 sessions.json 失败: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "workspace"), 0o755); err != nil {
		t.Fatalf("创建工作区目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workspace", "note.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatalf("写入工作区文件失败: %v", err)
	}
	return dir
}

// TestBackupRestore 验证备份归档与恢复到新数据目录的完整流程。
func TestBackupRestore(t *testing.T) {
	dataDir := setupDataDir(t)
	outDir := t.TempDir()
	archive, err := runBackup(dataDir, outDir)
	if err != nil {
		t.Fatalf("备份失败: %v", err)
	}
	if !strings.HasSuffix(archive, ".tar.gz") {
		t.Fatalf("归档文件名不符合预期: %s", archive)
	}
	if info, err := os.Stat(archive); err != nil || info.Size() == 0 {
		t.Fatalf("归档文件无效: %v", err)
	}
	// 恢复到新的空目录并校验数据。
	restored := filepath.Join(t.TempDir(), "restored-data")
	if err := runRestore(archive, restored, false); err != nil {
		t.Fatalf("恢复失败: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(restored, "sessions.json")); err != nil || string(b) != "{\"sessions\":[]}\n" {
		t.Fatalf("恢复后的 sessions.json 不正确: %q, %v", string(b), err)
	}
	if b, err := os.ReadFile(filepath.Join(restored, "workspace", "note.txt")); err != nil || string(b) != "hello" {
		t.Fatalf("恢复后的工作区文件不正确: %q, %v", string(b), err)
	}
	db, err := tntstore.Open(restored)
	if err != nil {
		t.Fatalf("打开恢复后的数据库失败: %v", err)
	}
	users, err := db.ListUsers()
	if err != nil {
		t.Fatalf("读取恢复后的用户失败: %v", err)
	}
	// Windows 上必须先关闭 SQLite 句柄，后面 -force 恢复才能重命名旧数据目录。
	_ = db.Close()
	if len(users) != 2 || users[0].Email != "alice@example.com" || users[1].Email != "bob@example.com" {
		t.Fatalf("恢复后的用户不符合预期: %+v", users)
	}
	// 非空目录未加 force 时应拒绝覆盖。
	if err := runRestore(archive, restored, false); err == nil {
		t.Fatal("恢复非空目录未加 -force 时应报错")
	}
	// 加 force 后恢复成功，并保留旧目录。
	if err := runRestore(archive, restored, true); err != nil {
		t.Fatalf("带 -force 恢复失败: %v", err)
	}
	matches, err := filepath.Glob(restored + ".pre-restore-*")
	if err != nil || len(matches) == 0 {
		t.Fatalf("未保留恢复前的旧数据目录: %v, %v", matches, err)
	}
}

// TestExtractArchiveRejectsTraversal 验证归档路径穿越会被拒绝。
func TestExtractArchiveRejectsTraversal(t *testing.T) {
	// 构造一个包含 ../ 路径的 tar.gz 归档。
	archive := filepath.Join(t.TempDir(), "bad.tar.gz")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	hdr := &tar.Header{Name: "../escape.txt", Mode: 0o600, Size: 3}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("bad")); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()
	if err := extractArchive(archive, t.TempDir()); err == nil {
		t.Fatal("包含路径穿越的归档应被拒绝")
	}
}

// TestExportUsers 验证用户 CSV 导出内容。
func TestExportUsers(t *testing.T) {
	dataDir := setupDataDir(t)
	out := filepath.Join(t.TempDir(), "users.csv")
	if err := runExportUsers(dataDir, out); err != nil {
		t.Fatalf("导出用户失败: %v", err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatalf("解析 CSV 失败: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("CSV 行数应为 3（表头 + 2 用户），实际 %d", len(records))
	}
	if strings.Join(records[0], ",") != "email,name,plan,disabled,verified,created_at,created_at_iso,installation_ids" {
		t.Fatalf("表头不符合预期: %v", records[0])
	}
	if records[1][0] != "alice@example.com" || records[1][1] != "爱丽丝" || records[1][2] != "Pro" || records[1][7] != "inst-a;inst-b" {
		t.Fatalf("第一行用户数据不符合预期: %v", records[1])
	}
	if records[2][0] != "bob@example.com" || records[2][3] != "true" {
		t.Fatalf("第二行用户数据不符合预期: %v", records[2])
	}
}

// TestStatsOutput 验证统计输出包含关键计数。
func TestStatsOutput(t *testing.T) {
	dataDir := setupDataDir(t)
	var buf bytes.Buffer
	if err := runStats(dataDir, &buf); err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"用户: 2", "schema 版本:", "数据目录占用:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("统计输出缺少 %q:\n%s", want, out)
		}
	}
}
