// 附件存储与引用校验测试（对应 core/attachments/attachmentStore.vitest.ts）。
//
// 来源：core/attachments/attachmentStore.vitest.ts
package attachments

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

func setupAttachmentRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	// macOS 临时目录经 /var 符号链接，模块返回解析后的真实路径；测试 fixture 也用真实路径比较。
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	t.Setenv("TNT_ATTACHMENTS_DIR", root)
	SetAttachmentWorkspaceRoots(nil)
	return root
}

func storedFiles(root string) []string {
	out := []string{}
	entries, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	for _, shard := range entries {
		dir := filepath.Join(root, shard.Name())
		stat, err := os.Stat(dir)
		if err != nil || !stat.IsDir() {
			continue
		}
		children, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range children {
			out = append(out, filepath.Join(dir, entry.Name()))
		}
	}
	return out
}

func mustPut(t *testing.T, data []byte, opts PutAttachmentOptions) core.AttachmentRef {
	t.Helper()
	ref, err := PutAttachment(data, opts)
	if err != nil {
		t.Fatalf("PutAttachment failed: %v", err)
	}
	return ref
}

func TestAttachmentStoreHonoursEnv(t *testing.T) {
	root := setupAttachmentRoot(t)
	if got := GetAttachmentsRoot(); got != root {
		t.Fatalf("GetAttachmentsRoot() = %q, want %q", got, root)
	}
}

func TestAttachmentStoreRoundTripsAndDedupes(t *testing.T) {
	root := setupAttachmentRoot(t)
	data := []byte("fake-png-bytes")
	first := mustPut(t, data, PutAttachmentOptions{Mime: "image/png", Name: "a.png"})
	second := mustPut(t, data, PutAttachmentOptions{Mime: "image/png", Name: "b.png"})

	if first.Kind != "image" {
		t.Fatalf("first.Kind = %q, want image", first.Kind)
	}
	if !attachmentHashPattern.MatchString(first.Ref) {
		t.Fatalf("first.Ref = %q, want 64 hex", first.Ref)
	}
	if second.Ref != first.Ref {
		t.Fatalf("second.Ref = %q, want %q", second.Ref, first.Ref)
	}
	if first.Size != len(data) {
		t.Fatalf("first.Size = %d, want %d", first.Size, len(data))
	}

	files := storedFiles(root)
	if len(files) != 1 {
		t.Fatalf("stored files = %d, want 1", len(files))
	}
	wantSuffix := filepath.Join(first.Ref[:2], first.Ref+".png")
	if !strings.Contains(files[0], wantSuffix) {
		t.Fatalf("stored file %q does not contain %q", files[0], wantSuffix)
	}
	if got := ReadAttachment(first); !bytes.Equal(got, data) {
		t.Fatalf("ReadAttachment = %q, want %q", got, data)
	}
	if path, ok := AttachmentFilePath(first); !ok || path != files[0] {
		t.Fatalf("AttachmentFilePath = %q, %v, want %q", path, ok, files[0])
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(files[0])
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("file mode = %o, want 600", info.Mode().Perm())
		}
		dirInfo, err := os.Stat(filepath.Dir(files[0]))
		if err != nil {
			t.Fatal(err)
		}
		if dirInfo.Mode().Perm() != 0o700 {
			t.Fatalf("dir mode = %o, want 700", dirInfo.Mode().Perm())
		}
	}
}

func TestAttachmentStoreDedupesAcrossExtensions(t *testing.T) {
	root := setupAttachmentRoot(t)
	data := []byte("same-bytes")
	a := mustPut(t, data, PutAttachmentOptions{Mime: "image/png"})
	b := mustPut(t, data, PutAttachmentOptions{Mime: "application/octet-stream"})
	if b.Ref != a.Ref {
		t.Fatalf("b.Ref = %q, want %q", b.Ref, a.Ref)
	}
	if len(storedFiles(root)) != 1 {
		t.Fatalf("expected 1 stored file")
	}
	if got := ReadAttachment(b); !bytes.Equal(got, data) {
		t.Fatalf("ReadAttachment = %q, want %q", got, data)
	}
}

func TestAttachmentStoreDefaultsKindAndExt(t *testing.T) {
	setupAttachmentRoot(t)
	pdf := mustPut(t, []byte("%PDF"), PutAttachmentOptions{Mime: "application/pdf", Name: "doc.whatever"})
	if pdf.Kind != "file" {
		t.Fatalf("pdf.Kind = %q, want file", pdf.Kind)
	}
	path, ok := AttachmentFilePath(pdf)
	if !ok || !strings.HasSuffix(path, ".pdf") {
		t.Fatalf("pdf path = %q, %v, want .pdf suffix", path, ok)
	}
	weird := mustPut(t, []byte("x"), PutAttachmentOptions{Mime: "application/x-custom-thing", Name: "thing.weird-ext!"})
	path, _ = AttachmentFilePath(weird)
	base := filepath.Base(path)
	if !regexp.MustCompile(`^[a-f0-9]{64}\.[a-z0-9]+$`).MatchString(base) {
		t.Fatalf("weird basename = %q", base)
	}
}

func TestAttachmentStoreTooLarge(t *testing.T) {
	setupAttachmentRoot(t)
	bigImage := make([]byte, MaxImageAttachmentBytes+1)
	_, err := PutAttachment(bigImage, PutAttachmentOptions{Mime: "image/png"})
	var tooLarge *AttachmentTooLargeError
	if !errors.As(err, &tooLarge) {
		t.Fatalf("expected AttachmentTooLargeError, got %v", err)
	}
	if tooLarge.Size != MaxImageAttachmentBytes+1 {
		t.Fatalf("size = %d", tooLarge.Size)
	}
	if tooLarge.Limit != MaxImageAttachmentBytes {
		t.Fatalf("limit = %d", tooLarge.Limit)
	}
	if tooLarge.Kind != "image" {
		t.Fatalf("kind = %q", tooLarge.Kind)
	}
	if !strings.Contains(tooLarge.Error(), "10 MB") {
		t.Fatalf("message = %q, want 10 MB", tooLarge.Error())
	}

	bigFile := make([]byte, MaxFileAttachmentBytes+1)
	_, err = PutAttachment(bigFile, PutAttachmentOptions{Mime: "application/pdf"})
	if err == nil || !regexp.MustCompile("25 MB").MatchString(err.Error()) {
		t.Fatalf("expected 25 MB error, got %v", err)
	}
}

func TestAttachmentStoreDataURLs(t *testing.T) {
	setupAttachmentRoot(t)
	data := []byte("hello")
	ref := PutAttachmentDataURL("data:image/png;base64,"+encodeBase64(data), &PutAttachmentOptions{Name: "hi.png"})
	if ref == nil {
		t.Fatal("expected ref")
	}
	if ref.Kind != "image" {
		t.Fatalf("kind = %q", ref.Kind)
	}
	if ref.Name != "hi.png" {
		t.Fatalf("name = %q", ref.Name)
	}
	if got := ReadAttachment(*ref); !bytes.Equal(got, data) {
		t.Fatalf("ReadAttachment = %q", got)
	}
	for _, invalid := range []string{
		"https://example.com/a.png",
		"tnt-attachment://abc",
		"data:text/plain,%ZZ",
	} {
		if got := PutAttachmentDataURL(invalid, nil); got != nil {
			t.Fatalf("PutAttachmentDataURL(%q) = %+v, want nil", invalid, got)
		}
	}
}

func encodeBase64(data []byte) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var b strings.Builder
	for i := 0; i < len(data); i += 3 {
		var chunk [3]byte
		n := copy(chunk[:], data[i:])
		b.WriteByte(alphabet[chunk[0]>>2])
		b.WriteByte(alphabet[(chunk[0]&0x03)<<4|chunk[1]>>4])
		if n > 1 {
			b.WriteByte(alphabet[(chunk[1]&0x0f)<<2|chunk[2]>>6])
		} else {
			b.WriteByte('=')
		}
		if n > 2 {
			b.WriteByte(alphabet[chunk[2]&0x3f])
		} else {
			b.WriteByte('=')
		}
	}
	return b.String()
}

func TestAttachmentStoreRefForPath(t *testing.T) {
	root := setupAttachmentRoot(t)
	filePath := filepath.Join(root, "notes.md")
	if err := os.WriteFile(filePath, []byte("# hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 实现会解析符号链接/Windows 短路径，fixture 也取真实路径比较。
	if real, err := filepath.EvalSymlinks(filePath); err == nil {
		filePath = real
	}
	before := len(storedFiles(root))

	ref, err := AttachmentRefForPath(filePath)
	if err != nil {
		t.Fatal(err)
	}
	if ref.Path != filePath {
		t.Fatalf("ref.Path = %q, want %q", ref.Path, filePath)
	}
	if !attachmentHashPattern.MatchString(ref.Ref) {
		t.Fatalf("ref.Ref = %q", ref.Ref)
	}
	if ref.Kind != "file" || ref.Mime != "text/markdown" || ref.Name != "notes.md" || ref.Size != 4 {
		t.Fatalf("unexpected ref: %+v", ref)
	}
	if len(storedFiles(root)) != before {
		t.Fatalf("path ref should not copy into the store")
	}
	if got := ReadAttachment(ref); string(got) != "# hi" {
		t.Fatalf("ReadAttachment = %q", got)
	}
	if path, ok := AttachmentFilePath(ref); !ok || path != filePath {
		t.Fatalf("AttachmentFilePath = %q, %v", path, ok)
	}
}

func TestAttachmentStoreRefForPathTooLarge(t *testing.T) {
	root := setupAttachmentRoot(t)
	filePath := filepath.Join(root, "big.png")
	if err := os.WriteFile(filePath, make([]byte, MaxImageAttachmentBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := AttachmentRefForPath(filePath)
	var tooLarge *AttachmentTooLargeError
	if !errors.As(err, &tooLarge) {
		t.Fatalf("expected AttachmentTooLargeError, got %v", err)
	}
}

func TestAttachmentStoreMissingReturnsNil(t *testing.T) {
	root := setupAttachmentRoot(t)
	missing := core.AttachmentRef{Kind: "image", Ref: strings.Repeat("a", 64), Mime: "image/png", Size: 3}
	if ReadAttachment(missing) != nil {
		t.Fatal("expected nil bytes")
	}
	if _, ok := AttachmentFilePath(missing); ok {
		t.Fatal("expected no path")
	}
	if ReadAttachment(core.AttachmentRef{Kind: "file", Path: filepath.Join(root, "nope.txt"), Mime: "text/plain", Size: 1}) != nil {
		t.Fatal("expected nil bytes")
	}
}

func TestAttachmentStoreURIs(t *testing.T) {
	hash := strings.Repeat("b", 64)
	if got := AttachmentURI(hash); got != "tnt-attachment://"+hash {
		t.Fatalf("AttachmentURI = %q", got)
	}
	if got := ParseAttachmentURI(AttachmentURI(hash)); got != hash {
		t.Fatalf("ParseAttachmentURI = %q, want %q", got, hash)
	}
	if ParseAttachmentURI("data:image/png;base64,xx") != "" {
		t.Fatal("expected empty for data URL")
	}
	if ParseAttachmentURI("tnt-attachment://not-a-hash") != "" {
		t.Fatal("expected empty for invalid hash")
	}
}

func TestCollectAttachmentRefsFromNestedJSON(t *testing.T) {
	h1 := strings.Repeat("c", 64)
	h2 := strings.Repeat("d", 64)
	value := map[string]any{
		"history": []any{
			map[string]any{
				"message": map[string]any{
					"content": []any{
						map[string]any{"type": "attachment", "attachment": map[string]any{"kind": "image", "ref": h1}},
						map[string]any{"type": "text", "text": "see tnt-attachment://" + h2 + " please"},
					},
				},
				"editorState": map[string]any{
					"content": []any{
						map[string]any{"type": "image", "attrs": map[string]any{"src": "tnt-attachment://" + h1}},
					},
				},
			},
		},
	}
	want := map[string]struct{}{h1: {}, h2: {}}
	if got := CollectAttachmentRefs(value); !reflect.DeepEqual(got, want) {
		t.Fatalf("CollectAttachmentRefs = %v, want %v", got, want)
	}
	if got := CollectAttachmentRefs(nil); len(got) != 0 {
		t.Fatalf("CollectAttachmentRefs(nil) = %v", got)
	}
	if got := CollectAttachmentRefs("plain"); len(got) != 0 {
		t.Fatalf("CollectAttachmentRefs(plain) = %v", got)
	}
}

func TestPruneAttachmentsExpiredReferencedFresh(t *testing.T) {
	root := setupAttachmentRoot(t)
	expired := mustPut(t, []byte("expired"), PutAttachmentOptions{Mime: "image/png"})
	referenced := mustPut(t, []byte("referenced"), PutAttachmentOptions{Mime: "image/png"})
	fresh := mustPut(t, []byte("fresh"), PutAttachmentOptions{Mime: "image/png"})
	ageFile(t, expired, 100)
	ageFile(t, referenced, 100)

	result := PruneAttachments(&PruneOptions{
		MaxAgeDays: 90,
		Referenced: map[string]struct{}{referenced.Ref: {}},
	})
	if result.Removed != 1 {
		t.Fatalf("removed = %d, want 1", result.Removed)
	}
	if result.BytesFreed != int64(len("expired")) {
		t.Fatalf("bytesFreed = %d", result.BytesFreed)
	}
	if ReadAttachment(expired) != nil {
		t.Fatal("expired should be gone")
	}
	if ReadAttachment(referenced) == nil {
		t.Fatal("referenced should remain")
	}
	if ReadAttachment(fresh) == nil {
		t.Fatal("fresh should remain")
	}
	expiredShard := filepath.Join(root, expired.Ref[:2])
	if expired.Ref[:2] != referenced.Ref[:2] && expired.Ref[:2] != fresh.Ref[:2] {
		if _, err := os.Stat(expiredShard); err == nil {
			t.Fatalf("expired shard %q should be removed", expiredShard)
		}
	}
}

func ageFile(t *testing.T, ref core.AttachmentRef, days int) {
	t.Helper()
	path, ok := AttachmentFilePath(ref)
	if !ok {
		t.Fatalf("AttachmentFilePath failed for %+v", ref)
	}
	when := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

func TestPruneAttachmentsDefaultsAndMissingRoot(t *testing.T) {
	root := setupAttachmentRoot(t)
	ref := mustPut(t, []byte("old"), PutAttachmentOptions{Mime: "image/png"})
	ageFile(t, ref, 91)
	if result := PruneAttachments(nil); result.Removed != 1 {
		t.Fatalf("removed = %d, want 1", result.Removed)
	}
	t.Setenv("TNT_ATTACHMENTS_DIR", filepath.Join(root, "does-not-exist"))
	result := PruneAttachments(nil)
	if result.Removed != 0 || result.BytesFreed != 0 {
		t.Fatalf("result = %+v, want zero", result)
	}
}

func TestReadAttachmentRefusesOversizeAndUnvalidatedPaths(t *testing.T) {
	root := setupAttachmentRoot(t)
	big := filepath.Join(root, "big.png")
	if err := os.WriteFile(big, make([]byte, MaxImageAttachmentBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if ReadAttachment(core.AttachmentRef{Kind: "image", Path: big, Mime: "image/png", Size: MaxImageAttachmentBytes + 1}) != nil {
		t.Fatal("expected nil for oversize file")
	}

	secret := filepath.Join(root, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ReadAttachment(core.AttachmentRef{Kind: "file", Path: "secret.txt", Mime: "text/plain", Size: 6}) != nil {
		t.Fatal("expected nil for relative path")
	}
	stored := mustPut(t, []byte("stored"), PutAttachmentOptions{Mime: "text/plain"})
	crafted := stored
	crafted.Path = secret
	if got := string(ReadAttachment(crafted)); got != "stored" {
		t.Fatalf("ReadAttachment = %q, want stored", got)
	}
}

func TestMaybePruneAttachmentsPrunesAndThrottles(t *testing.T) {
	root := setupAttachmentRoot(t)
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)

	referenced := mustPut(t, []byte("keep me"), PutAttachmentOptions{Mime: "image/png"})
	orphan := mustPut(t, []byte("drop me"), PutAttachmentOptions{Mime: "image/png"})
	sessions := filepath.Join(globalDir, "sessions")
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"ref": referenced.Ref})
	if err := os.WriteFile(filepath.Join(sessions, "s1.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-100 * 24 * time.Hour)
	for _, file := range storedFiles(root) {
		_ = os.Chtimes(file, old, old)
	}
	_ = os.Remove(filepath.Join(root, pruneStateFileName))

	first, err := MaybePruneAttachments(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Ran {
		t.Fatal("first run should have run")
	}
	if first.Removed != 1 {
		t.Fatalf("first.removed = %d, want 1", first.Removed)
	}
	if got := string(ReadAttachment(referenced)); got != "keep me" {
		t.Fatalf("referenced = %q", got)
	}
	if ReadAttachment(orphan) != nil {
		t.Fatal("orphan should be pruned")
	}

	second, err := MaybePruneAttachments(nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.Ran {
		t.Fatal("second run should be throttled")
	}
}

func TestPathRefValidationOutsideRootsRefused(t *testing.T) {
	root := setupAttachmentRoot(t)
	workspace := t.TempDir()
	outside := t.TempDir()
	SetAttachmentWorkspaceRoots([]string{workspace})
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("top secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	crafted := core.AttachmentRef{Kind: "file", Path: secret, Mime: "text/plain", Size: 10}
	if ReadAttachment(crafted) != nil {
		t.Fatal("outside path should be refused")
	}
	if _, ok := AttachmentFilePath(crafted); ok {
		t.Fatal("outside path should have no file path")
	}

	inWorkspace := filepath.Join(workspace, "notes.txt")
	if err := os.WriteFile(inWorkspace, []byte("workspace notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	crafted.Path = inWorkspace
	if got := string(ReadAttachment(crafted)); got != "workspace notes" {
		t.Fatalf("workspace read = %q", got)
	}
	inStore := filepath.Join(root, "loose.txt")
	if err := os.WriteFile(inStore, []byte("store notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	crafted.Path = inStore
	if got := string(ReadAttachment(crafted)); got != "store notes" {
		t.Fatalf("store read = %q", got)
	}
}

func TestSymlinksCannotSmuggleOutsideFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows (matches TS skip)")
	}
	setupAttachmentRoot(t)
	workspace := t.TempDir()
	outside := t.TempDir()
	SetAttachmentWorkspaceRoots([]string{workspace})
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("top secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(workspace, "innocent.txt")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	if ReadAttachment(core.AttachmentRef{Kind: "file", Path: link, Mime: "text/plain", Size: 10}) != nil {
		t.Fatal("symlinked outside file should be refused")
	}
	traversal := filepath.Join(workspace, "..", filepath.Base(outside), "secret.txt")
	if ReadAttachment(core.AttachmentRef{Kind: "file", Path: traversal, Mime: "text/plain", Size: 10}) != nil {
		t.Fatal("traversal outside workspace should be refused")
	}
}

func TestUserAttachedOutsideFileReadsViaHashMatch(t *testing.T) {
	setupAttachmentRoot(t)
	workspace := t.TempDir()
	outside := t.TempDir()
	SetAttachmentWorkspaceRoots([]string{workspace})
	photo := filepath.Join(outside, "photo.txt")
	if err := os.WriteFile(photo, []byte("attached bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	ref, err := AttachmentRefForPath(photo)
	if err != nil {
		t.Fatal(err)
	}
	if !attachmentHashPattern.MatchString(ref.Ref) {
		t.Fatalf("ref.Ref = %q", ref.Ref)
	}
	if got := string(ReadAttachment(ref)); got != "attached bytes" {
		t.Fatalf("ReadAttachment = %q", got)
	}
	realPhoto, err := filepath.EvalSymlinks(photo)
	if err != nil {
		t.Fatal(err)
	}
	realPhoto, _ = filepath.Abs(realPhoto)
	if path, ok := AttachmentFilePath(ref); !ok || path != realPhoto {
		t.Fatalf("AttachmentFilePath = %q, %v, want %q", path, ok, realPhoto)
	}

	crafted := ref
	crafted.Ref = strings.Repeat("e", 64)
	if ReadAttachment(crafted) != nil {
		t.Fatal("mismatched hash should be refused")
	}
	other := mustPut(t, []byte("other"), PutAttachmentOptions{Mime: "text/plain"})
	crafted.Ref = other.Ref
	if got := string(ReadAttachment(crafted)); got != "other" {
		t.Fatalf("stored hash resolves to store bytes, got %q", got)
	}
	crafted.Ref = "not-a-hash"
	if ReadAttachment(crafted) != nil {
		t.Fatal("non-hash ref applies path-only rules")
	}

	if err := os.WriteFile(photo, []byte("swapped bytes!"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ReadAttachment(ref) != nil {
		t.Fatal("changed file must not serve new bytes under old hash")
	}
	if _, ok := AttachmentFilePath(ref); ok {
		t.Fatal("changed file must not resolve")
	}
}

func TestMismatchedHashRefusedInsideWorkspace(t *testing.T) {
	setupAttachmentRoot(t)
	workspace := t.TempDir()
	SetAttachmentWorkspaceRoots([]string{workspace})
	file := filepath.Join(workspace, "doc.txt")
	if err := os.WriteFile(file, []byte("real content"), 0o644); err != nil {
		t.Fatal(err)
	}
	ref := core.AttachmentRef{Kind: "file", Ref: strings.Repeat("e", 64), Path: file, Mime: "text/plain", Size: 12}
	if ReadAttachment(ref) != nil {
		t.Fatal("mismatched hash must be refused even inside workspace")
	}
}

func TestRegisteredRootsAuthoritativeOverCwdFallback(t *testing.T) {
	setupAttachmentRoot(t)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	inCwd := filepath.Join(cwd, ".tnt-attach-cwd-test-"+t.Name()+".txt")
	if err := os.WriteFile(inCwd, []byte("cwd file"), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(inCwd)

	hashless := core.AttachmentRef{Kind: "file", Path: inCwd, Mime: "text/plain", Size: 8}
	SetAttachmentWorkspaceRoots(nil)
	if got := string(ReadAttachment(hashless)); got != "cwd file" {
		t.Fatalf("cwd fallback read = %q", got)
	}
	SetAttachmentWorkspaceRoots([]string{})
	if ReadAttachment(hashless) != nil {
		t.Fatal("registered empty roots must not widen to cwd")
	}
}

func TestPruneScansSessionsOver64MB(t *testing.T) {
	root := setupAttachmentRoot(t)
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)

	referenced := mustPut(t, []byte("keep me"), PutAttachmentOptions{Mime: "image/png"})
	orphan := mustPut(t, []byte("drop me"), PutAttachmentOptions{Mime: "image/png"})
	sessions := filepath.Join(globalDir, "sessions")
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		t.Fatal(err)
	}
	filler := bytes.Repeat([]byte("x"), 65*1024*1024)
	refJSON, _ := json.Marshal(map[string]any{"ref": referenced.Ref})
	big := append(append([]byte{}, filler...), refJSON...)
	if err := os.WriteFile(filepath.Join(sessions, "big.json"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	boundary := append(bytes.Repeat([]byte("y"), 1024*1024-10), []byte(orphan.Ref)...)
	if err := os.WriteFile(filepath.Join(sessions, "boundary.json"), boundary, 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-100 * 24 * time.Hour)
	for _, file := range storedFiles(root) {
		_ = os.Chtimes(file, old, old)
	}
	_ = os.Remove(filepath.Join(root, pruneStateFileName))

	result, err := MaybePruneAttachments(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.SkippedSessions) != 0 {
		t.Fatalf("skipped = %v, want none", result.SkippedSessions)
	}
	if !result.Ran {
		t.Fatal("expected ran")
	}
	if result.Removed != 0 {
		t.Fatalf("removed = %d, want 0", result.Removed)
	}
	if got := string(ReadAttachment(referenced)); got != "keep me" {
		t.Fatalf("referenced = %q", got)
	}
	if got := string(ReadAttachment(orphan)); got != "drop me" {
		t.Fatalf("orphan = %q (found via straddling chunk boundary)", got)
	}
}

func TestPruneReportsSkippedSessions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("dangling symlink creation needs POSIX (matches TS skip)")
	}
	root := setupAttachmentRoot(t)
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)

	orphan := mustPut(t, []byte("drop me"), PutAttachmentOptions{Mime: "image/png"})
	sessions := filepath.Join(globalDir, "sessions")
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(sessions, "gone.json")
	if err := os.Symlink(filepath.Join(sessions, "no-such-target"), dangling); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-100 * 24 * time.Hour)
	for _, file := range storedFiles(root) {
		_ = os.Chtimes(file, old, old)
	}
	_ = os.Remove(filepath.Join(root, pruneStateFileName))

	result, err := MaybePruneAttachments(nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Ran {
		t.Fatal("expected ran=false when sessions were skipped")
	}
	if result.Removed != 0 {
		t.Fatalf("removed = %d, want 0", result.Removed)
	}
	if !reflect.DeepEqual(result.SkippedSessions, []string{dangling}) {
		t.Fatalf("skipped = %v, want [%s]", result.SkippedSessions, dangling)
	}
	if got := string(ReadAttachment(orphan)); got != "drop me" {
		t.Fatalf("orphan should not be pruned blind, got %q", got)
	}
	raw, err := os.ReadFile(filepath.Join(root, pruneStateFileName))
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		SkippedSessions []string `json:"skippedSessions"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(state.SkippedSessions, []string{dangling}) {
		t.Fatalf("state skippedSessions = %v", state.SkippedSessions)
	}
}
