// 来源：core/storage/storage.vitest.ts
package storage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, root, rel string, bytes int, mtime *int64) string {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(strings.Repeat("x", bytes)), 0o644); err != nil {
		t.Fatal(err)
	}
	if mtime != nil {
		when := time.UnixMilli(*mtime)
		if err := os.Chtimes(full, when, when); err != nil {
			t.Fatal(err)
		}
	}
	return full
}

func int64Ptr(value int64) *int64 { return &value }

func TestStorageLayoutAndUsage(t *testing.T) {
	root := t.TempDir()

	cases := []struct {
		input string
		want  StorageCategoryID
	}{
		{"sessions/a/session.jsonl", CategorySessions},
		{"trash/old", CategorySessions},
		{"index/index.sqlite", CategoryIndex},
		{"cache/tool-output/x.txt", CategoryCache},
		{"logs/core.log", CategoryLogs},
		{"models/voice/m.bin", CategoryModels},
		{"plugins/cache/p/x.js", CategoryPlugins},
		{"settings.json", CategoryConfig},
		{"config.yaml.bak-1", CategoryConfig},
		{"cli/package/dist/tnt.js", CategoryInstall},
		{"mystery.bin", CategoryOther},
		{".utils/voice-models/m", CategoryModels},
		{".utils/esbuild", CategoryCache},
		{".utils", ""},
	}
	for _, tc := range cases {
		if got := ClassifyRelativePath(tc.input); got != tc.want {
			t.Errorf("ClassifyRelativePath(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}

	writeFile(t, root, "sessions/a/session.jsonl", 100, nil)
	writeFile(t, root, "index/index.sqlite", 200, nil)
	writeFile(t, root, "cache/tool-output/o.txt", 50, nil)
	writeFile(t, root, "logs/core.log", 25, nil)
	writeFile(t, root, "models/voice/m.bin", 400, nil)
	writeFile(t, root, "settings.json", 10, nil)
	writeFile(t, root, "unknown.bin", 7, nil)

	report := CollectStorageUsage(root, CollectStorageUsageOptions{Env: map[string]string{}})
	byID := map[StorageCategoryID]StorageCategoryUsage{}
	for _, category := range report.Categories {
		byID[category.ID] = category
	}
	if byID[CategorySessions].SizeBytes != 100 || byID[CategoryIndex].SizeBytes != 200 ||
		byID[CategoryCache].SizeBytes != 50 || byID[CategoryLogs].SizeBytes != 25 ||
		byID[CategoryModels].SizeBytes != 400 || byID[CategoryConfig].SizeBytes != 10 ||
		byID[CategoryOther].SizeBytes != 7 {
		t.Errorf("unexpected category sizes: %+v", byID)
	}
	if report.TotalBytes != 792 {
		t.Errorf("totalBytes = %d, want 792", report.TotalBytes)
	}
	if byID[CategoryIndex].MaxBytes == nil || *byID[CategoryIndex].MaxBytes != DefaultIndexMaxBytes {
		t.Errorf("index maxBytes = %v, want %d", byID[CategoryIndex].MaxBytes, DefaultIndexMaxBytes)
	}
	if byID[CategoryCache].MaxBytes == nil || *byID[CategoryCache].MaxBytes != DefaultCacheMaxBytes {
		t.Errorf("cache maxBytes = %v, want %d", byID[CategoryCache].MaxBytes, DefaultCacheMaxBytes)
	}
	wantConfig := []string{filepath.Join(root, "settings.json"), filepath.Join(root, "config.yaml")}
	if len(report.ConfigFiles) != 2 || report.ConfigFiles[0] != wantConfig[0] || report.ConfigFiles[1] != wantConfig[1] {
		t.Errorf("configFiles = %v, want %v", report.ConfigFiles, wantConfig)
	}
	if len(report.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", report.Warnings)
	}

	writeFile(t, root, "index/index.sqlite", 500, nil)
	writeFile(t, root, "cache/x", 500, nil)
	warnReport := CollectStorageUsage(root, CollectStorageUsageOptions{Env: map[string]string{}, Limits: &StorageLimits{IndexMaxBytes: 100, CacheMaxBytes: 100}})
	hasIndex, hasCache := false, false
	for _, warning := range warnReport.Warnings {
		if strings.HasPrefix(warning, "Index uses") {
			hasIndex = true
		}
		if strings.HasPrefix(warning, "Cache uses") {
			hasCache = true
		}
	}
	if !hasIndex || !hasCache {
		t.Errorf("warnings = %v, want index and cache warnings", warnReport.Warnings)
	}
}

func TestLegacyStorageMigration(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ".utils/voice-models/m.bin", 10, nil)
	writeFile(t, root, ".utils/esbuild", 5, nil)
	writeFile(t, root, "repo-map/abc.json", 4, nil)
	writeFile(t, root, "tool-output/t.txt", 3, nil)

	first := MigrateLegacyStorage(root)
	if len(first.Errors) != 0 {
		t.Fatalf("errors = %v", first.Errors)
	}
	got := make([]string, 0, len(first.Moved))
	for _, move := range first.Moved {
		got = append(got, move.To)
	}
	sortStrings(got)
	want := []string{"cache/tool-output", "cache/utils", "index/repo-map", "models/voice"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("moved = %v, want %v", got, want)
	}
	for _, rel := range []string{"models/voice/m.bin", "cache/utils/esbuild", "index/repo-map/abc.json", "cache/tool-output/t.txt"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Errorf("expected %s to exist", rel)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".utils")); err == nil {
		t.Errorf(".utils should be gone")
	}
	second := MigrateLegacyStorage(root)
	if len(second.Moved) != 0 {
		t.Errorf("second moved = %v, want empty", second.Moved)
	}

	root2 := t.TempDir()
	writeFile(t, root2, "models/voice/new.bin", 1, nil)
	writeFile(t, root2, ".utils/voice-models/old.bin", 1, nil)
	result := MigrateLegacyStorage(root2)
	if len(result.Moved) != 0 {
		t.Errorf("moved = %v, want empty", result.Moved)
	}
	if len(result.Skipped) == 0 {
		t.Errorf("expected skipped entries")
	}
	if _, err := os.Stat(filepath.Join(root2, ".utils/voice-models/old.bin")); err != nil {
		t.Errorf("old.bin should remain readable")
	}

	root3 := t.TempDir()
	writeFile(t, root3, ".utils/voice-models/old.bin", 1, nil)
	if got := StorageVoiceModelsDir(root3, true); got != filepath.Join(root3, ".utils", "voice-models") {
		t.Errorf("voice dir = %s", got)
	}
	writeFile(t, root3, "models/voice/new.bin", 1, nil)
	if got := StorageVoiceModelsDir(root3, true); got != filepath.Join(root3, "models", "voice") {
		t.Errorf("voice dir = %s", got)
	}
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

func TestStorageLimits(t *testing.T) {
	root := t.TempDir()
	initial := ResolveStorageLimits(root, map[string]string{})
	if initial.Limits.IndexMaxBytes != DefaultIndexMaxBytes || initial.Limits.CacheMaxBytes != DefaultCacheMaxBytes {
		t.Errorf("initial limits = %+v", initial.Limits)
	}
	if initial.Sources.Index != LimitSourceDefault || initial.Sources.Cache != LimitSourceDefault {
		t.Errorf("initial sources = %+v", initial.Sources)
	}

	settings := map[string]any{"storage": map[string]any{"indexMaxBytes": "100MiB", "cacheMaxBytes": 1024 * 1024}}
	payload, _ := json.Marshal(settings)
	if err := os.WriteFile(filepath.Join(root, "settings.json"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	fromSettings := ResolveStorageLimits(root, map[string]string{})
	if fromSettings.Limits.IndexMaxBytes != 100*1024*1024 || fromSettings.Limits.CacheMaxBytes != 1024*1024 {
		t.Errorf("settings limits = %+v", fromSettings.Limits)
	}
	if fromSettings.Sources.Index != LimitSourceSettings || fromSettings.Sources.Cache != LimitSourceSettings {
		t.Errorf("settings sources = %+v", fromSettings.Sources)
	}

	fromEnv := ResolveStorageLimits(root, map[string]string{"TNT_INDEX_MAX_BYTES": "2048"})
	if fromEnv.Limits.IndexMaxBytes != 2048 || fromEnv.Limits.CacheMaxBytes != 1024*1024 || fromEnv.Sources.Index != LimitSourceEnv {
		t.Errorf("env limits = %+v sources=%+v", fromEnv.Limits, fromEnv.Sources)
	}

	invalid := ResolveStorageLimits(t.TempDir(), map[string]string{"TNT_INDEX_MAX_BYTES": "lots"})
	if invalid.Limits.IndexMaxBytes != DefaultIndexMaxBytes || len(invalid.Errors) != 1 {
		t.Errorf("invalid limits = %+v errors=%v", invalid.Limits, invalid.Errors)
	}
}

func TestStorageCaps(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "cache/old.bin", 60, int64Ptr(1000))
	writeFile(t, root, "cache/mid.bin", 60, int64Ptr(2000))
	writeFile(t, root, "cache/new.bin", 60, int64Ptr(3000))
	report := EnforceStorageCaps(root, EnforceStorageCapsOptions{Env: map[string]string{}, Limits: &StorageLimits{IndexMaxBytes: 1000, CacheMaxBytes: 100}})
	got := []string{}
	for _, action := range report.Actions {
		got = append(got, action.RelativePath)
	}
	if strings.Join(got, ",") != "cache/old.bin,cache/mid.bin" {
		t.Errorf("actions = %v", got)
	}
	if report.After.CacheBytes > 100 {
		t.Errorf("after cacheBytes = %d", report.After.CacheBytes)
	}
	if _, err := os.Stat(filepath.Join(root, "cache/new.bin")); err != nil {
		t.Errorf("new.bin should exist")
	}
	if _, err := os.Stat(filepath.Join(root, "cache/old.bin")); err == nil {
		t.Errorf("old.bin should be removed")
	}

	root2 := t.TempDir()
	writeFile(t, root2, "index/autocompleteCache.sqlite", 60, nil)
	writeFile(t, root2, "index/docs.sqlite", 60, nil)
	writeFile(t, root2, "index/index.sqlite", 100, nil)
	writeFile(t, root2, "index/repo-map/a.json", 40, nil)
	report2 := EnforceStorageCaps(root2, EnforceStorageCapsOptions{Env: map[string]string{}, Limits: &StorageLimits{IndexMaxBytes: 150, CacheMaxBytes: 1000}})
	if report2.Degraded {
		t.Errorf("should not degrade")
	}
	for _, action := range report2.Actions {
		if action.Reason != CapReasonIndexCache {
			t.Errorf("action reason = %s, want index-cache", action.Reason)
		}
	}
	if _, err := os.Stat(filepath.Join(root2, "index/index.sqlite")); err != nil {
		t.Errorf("code index should remain")
	}
	if report2.After.IndexBytes > 150 {
		t.Errorf("after indexBytes = %d", report2.After.IndexBytes)
	}

	root3 := t.TempDir()
	writeFile(t, root3, "index/index.sqlite", 200, nil)
	writeFile(t, root3, "index/index.sqlite-wal", 20, nil)
	report3 := EnforceStorageCaps(root3, EnforceStorageCapsOptions{Env: map[string]string{}, Limits: &StorageLimits{IndexMaxBytes: 100, CacheMaxBytes: 1000}})
	if !report3.Degraded {
		t.Errorf("should degrade")
	}
	if _, err := os.Stat(filepath.Join(root3, "index/index.sqlite")); err == nil {
		t.Errorf("code index should be dropped")
	}
	if _, err := os.Stat(filepath.Join(root3, "index/index.sqlite-wal")); err == nil {
		t.Errorf("wal should be dropped")
	}
	foundDropped := false
	for _, warning := range report3.Warnings {
		if strings.Contains(warning, "dropped") {
			foundDropped = true
		}
	}
	if !foundDropped {
		t.Errorf("warnings = %v, want dropped notice", report3.Warnings)
	}

	root4 := t.TempDir()
	writeFile(t, root4, "cache/a.bin", 200, nil)
	report4 := EnforceStorageCaps(root4, EnforceStorageCapsOptions{Env: map[string]string{}, Limits: &StorageLimits{IndexMaxBytes: 1000, CacheMaxBytes: 50}, DryRun: true})
	if len(report4.Actions) != 1 {
		t.Errorf("actions = %d, want 1", len(report4.Actions))
	}
	if _, err := os.Stat(filepath.Join(root4, "cache/a.bin")); err != nil {
		t.Errorf("dry run must not delete")
	}

	root5 := t.TempDir()
	writeFile(t, root5, "cache/a.bin", 200, nil)
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC).UnixMilli()
	env := map[string]string{"TNT_CACHE_MAX_BYTES": "50"}
	first := MaybeEnforceStorageCaps(root5, EnforceStorageCapsOptions{Env: env}, now)
	if !first.Ran || first.Report == nil || len(first.Report.Actions) != 1 {
		t.Errorf("first = %+v", first)
	}
	second := MaybeEnforceStorageCaps(root5, EnforceStorageCapsOptions{Env: env}, now+1000)
	if second.Ran || second.Reason != "not-due" {
		t.Errorf("second = %+v", second)
	}
	disabledEnv := map[string]string{"TNT_CACHE_MAX_BYTES": "50", "TNT_STORAGE_CAPS": "off"}
	disabled := MaybeEnforceStorageCaps(root5, EnforceStorageCapsOptions{Env: disabledEnv}, now+2*24*60*60*1000)
	if disabled.Reason != "disabled" {
		t.Errorf("disabled = %+v", disabled)
	}
}

func TestStorageCategoryDeletion(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "cache/a.bin", 100, nil)
	writeFile(t, root, "logs/l.log", 50, nil)
	writeFile(t, root, "settings.json", 10, nil)
	result := DeleteStorageCategory(root, CategoryCache)
	if result.FreedBytes != 100 {
		t.Errorf("freed = %d, want 100", result.FreedBytes)
	}
	if _, err := os.Stat(filepath.Join(root, "cache")); err == nil {
		t.Errorf("cache dir should be gone")
	}
	if _, err := os.Stat(filepath.Join(root, "logs/l.log")); err != nil {
		t.Errorf("logs should remain")
	}
	if _, err := os.Stat(filepath.Join(root, "settings.json")); err != nil {
		t.Errorf("settings should remain")
	}

	root2 := t.TempDir()
	writeFile(t, root2, ".utils/voice-models/m.bin", 100, nil)
	writeFile(t, root2, ".utils/esbuild", 50, nil)
	result2 := DeleteStorageCategory(root2, CategoryCache)
	if result2.FreedBytes != 50 {
		t.Errorf("freed = %d, want 50", result2.FreedBytes)
	}
	if _, err := os.Stat(filepath.Join(root2, ".utils/voice-models/m.bin")); err != nil {
		t.Errorf("models should remain")
	}
	if _, err := os.Stat(filepath.Join(root2, ".utils/esbuild")); err == nil {
		t.Errorf("esbuild should be gone")
	}

	root3 := t.TempDir()
	writeFile(t, root3, "cli/package/bin", 10, nil)
	if len(DeleteStorageCategory(root3, CategoryInstall).Errors) == 0 {
		t.Errorf("install should be rejected")
	}
	if len(DeleteStorageCategory(root3, CategoryOther).Errors) == 0 {
		t.Errorf("other should be rejected")
	}
	if len(DeleteStorageCategories(root3, []StorageCategoryID{CategoryInstall}).Errors) == 0 {
		t.Errorf("install batch should be rejected")
	}
	if _, err := os.Stat(filepath.Join(root3, "cli/package/bin")); err != nil {
		t.Errorf("install should remain")
	}

	root4 := t.TempDir()
	writeFile(t, root4, "sessions/a", 10, nil)
	writeFile(t, root4, "settings.json", 1, nil)
	writeFile(t, root4, "unknown.bin", 5, nil)
	writeFile(t, root4, "cli/program", 10, nil)
	result4 := DeleteAllDeletableCategories(root4)
	if result4.FreedBytes != 11 {
		t.Errorf("freed = %d, want 11", result4.FreedBytes)
	}
	if _, err := os.Stat(filepath.Join(root4, "other.bin")); err == nil {
		t.Errorf("other.bin should not exist")
	}
	if _, err := os.Stat(filepath.Join(root4, "unknown.bin")); err != nil {
		t.Errorf("unknown.bin should remain")
	}
	if _, err := os.Stat(filepath.Join(root4, "cli/program")); err != nil {
		t.Errorf("cli/program should remain")
	}
}

func TestUninstall(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, ".tnt")
	home := filepath.Join(tmp, "home")
	installDir := filepath.Join(root, "cli", "package")
	binLink := filepath.Join(home, ".local", "bin", "tnt")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(installDir, "tnt.js"), []byte("//"), 0o644)
	_ = os.MkdirAll(filepath.Dir(binLink), 0o755)
	_ = os.WriteFile(binLink, []byte("#!/usr/bin/env node"), 0o644)
	_ = os.MkdirAll(filepath.Join(root, "sessions"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "sessions", "s.jsonl"), []byte("chat"), 0o644)

	plan := PlanUninstall(UninstallOptions{Root: root, Home: home, Platform: "linux", Env: map[string]string{}})
	if len(plan.InstallDirs) == 0 || !plan.InstallDirs[0].Exists {
		t.Errorf("installDirs = %+v", plan.InstallDirs)
	}
	if len(plan.BinLinks) == 0 || !plan.BinLinks[0].Exists {
		t.Errorf("binLinks = %+v", plan.BinLinks)
	}
	if plan.Purge {
		t.Errorf("purge should be false")
	}
	result := RunUninstall(plan, false)
	if len(result.Errors) != 0 {
		t.Errorf("errors = %v", result.Errors)
	}
	if _, err := os.Stat(filepath.Join(root, "cli")); err == nil {
		t.Errorf("cli should be removed")
	}
	if _, err := os.Stat(binLink); err == nil {
		t.Errorf("bin link should be removed")
	}
	if _, err := os.Stat(filepath.Join(root, "sessions", "s.jsonl")); err != nil {
		t.Errorf("sessions should be kept")
	}
	if result.KeptDataBytes != 4 {
		t.Errorf("keptDataBytes = %d, want 4", result.KeptDataBytes)
	}

	tmp2 := t.TempDir()
	root2 := filepath.Join(tmp2, ".tnt")
	home2 := filepath.Join(tmp2, "home")
	_ = os.MkdirAll(filepath.Join(root2, "cli", "package"), 0o755)
	_ = os.WriteFile(filepath.Join(root2, "settings.json"), []byte("{}"), 0o644)
	_ = os.MkdirAll(filepath.Join(root2, "sessions"), 0o755)
	_ = os.WriteFile(filepath.Join(root2, "sessions", "s.jsonl"), []byte("chat"), 0o644)
	plan2 := PlanUninstall(UninstallOptions{Root: root2, Home: home2, Platform: "linux", Env: map[string]string{}, Purge: true})
	if plan2.DataBytes <= 0 {
		t.Errorf("dataBytes = %d", plan2.DataBytes)
	}
	result2 := RunUninstall(plan2, false)
	if len(result2.Errors) != 0 {
		t.Errorf("errors = %v", result2.Errors)
	}
	if _, err := os.Stat(root2); err == nil {
		t.Errorf("root should be gone")
	}

	tmp3 := t.TempDir()
	root3 := filepath.Join(tmp3, ".tnt")
	home3 := filepath.Join(tmp3, "home")
	localAppData := filepath.Join(home3, "AppData", "Local")
	installDir3 := filepath.Join(localAppData, "tnt", "cli")
	_ = os.MkdirAll(installDir3, 0o755)
	plan3 := PlanUninstall(UninstallOptions{Root: root3, Home: home3, Platform: "win32", Env: map[string]string{"LOCALAPPDATA": localAppData}})
	if len(plan3.InstallDirs) == 0 || plan3.InstallDirs[0].Path != installDir3 || !plan3.InstallDirs[0].Exists {
		t.Errorf("installDirs = %+v", plan3.InstallDirs)
	}
}

func TestStorageSessionFiles(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "sessions/cli-1/session.jsonl", 120, nil)
	metaPayload, _ := json.Marshal(map[string]any{
		"sessionId": "cli-1",
		"title":     "CLI chat",
		"updatedAt": "2026-12-20T10:00:00.000Z",
	})
	_ = os.WriteFile(filepath.Join(root, "sessions", "cli-1", "meta.json"), metaPayload, 0o644)
	writeFile(t, root, "sessions/vs-1.json", 60, nil)
	indexPayload, _ := json.Marshal([]map[string]any{{"sessionId": "vs-1", "title": "VS chat", "dateCreated": "1700000000000"}})
	_ = os.WriteFile(filepath.Join(root, "sessions", "sessions.json"), indexPayload, 0o644)

	sessions := ListStorageSessions(root, 0)
	if len(sessions) != 2 {
		t.Fatalf("sessions = %+v, want 2", sessions)
	}
	var cliInfo, vsInfo *StorageSessionInfo
	for i := range sessions {
		if sessions[i].ID == "cli-1" {
			cliInfo = &sessions[i]
		}
		if sessions[i].ID == "vs-1" {
			vsInfo = &sessions[i]
		}
	}
	if cliInfo == nil || cliInfo.Kind != "cli-dir" || cliInfo.Title != "CLI chat" || cliInfo.SizeBytes <= 120 {
		t.Errorf("cli info = %+v", cliInfo)
	}
	if vsInfo == nil || vsInfo.Kind != "vscode-file" || vsInfo.Title != "VS chat" || vsInfo.SizeBytes != 60 {
		t.Errorf("vs info = %+v", vsInfo)
	}

	root2 := t.TempDir()
	writeFile(t, root2, "sessions/vs-1.json", 60, nil)
	writeFile(t, root2, "sessions/keep.json", 10, nil)
	index2, _ := json.Marshal([]map[string]any{{"sessionId": "vs-1"}, {"sessionId": "keep"}})
	_ = os.WriteFile(filepath.Join(root2, "sessions", "sessions.json"), index2, 0o644)
	now := int64(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC).UnixMilli())
	result := DeleteStorageSession(root2, DeleteStorageSessionTarget{ID: "vs-1", Kind: "vscode-file"}, now)
	if !result.OK {
		t.Errorf("result = %+v", result)
	}
	if _, err := os.Stat(filepath.Join(root2, "sessions/vs-1.json")); err == nil {
		t.Errorf("vs-1.json should be moved")
	}
	if _, err := os.Stat(result.TrashedTo); err != nil {
		t.Errorf("trashed file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root2, "sessions/keep.json")); err != nil {
		t.Errorf("keep.json should remain")
	}
	indexRead, _ := os.ReadFile(filepath.Join(root2, "sessions", "sessions.json"))
	var rows []map[string]any
	_ = json.Unmarshal(indexRead, &rows)
	if len(rows) != 1 || rows[0]["sessionId"] != "keep" {
		t.Errorf("index = %v", rows)
	}

	root3 := t.TempDir()
	writeFile(t, root3, "sessions/busy/session.jsonl", 10, nil)
	lockPayload, _ := json.Marshal(map[string]any{"pid": os.Getpid()})
	_ = os.WriteFile(filepath.Join(root3, "sessions", "busy", "lock"), lockPayload, 0o644)
	trashed := DeleteStorageSession(root3, DeleteStorageSessionTarget{ID: "busy"}, 0)
	if trashed.OK || !strings.Contains(trashed.Error, "open in another process") {
		t.Errorf("trashed = %+v", trashed)
	}
	if _, err := os.Stat(filepath.Join(root3, "sessions", "busy", "session.jsonl")); err != nil {
		t.Errorf("busy session should remain")
	}
	missing := DeleteStorageSession(root3, DeleteStorageSessionTarget{ID: "nope"}, 0)
	if missing.OK || !strings.Contains(missing.Error, "not found") {
		t.Errorf("missing = %+v", missing)
	}
}
