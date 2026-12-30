// 会话路径与 id 校验的 parity 测试。
// 来源：extensions/cli/src/session/paths.test.ts
package session

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func isInvalidSessionID(err error) bool {
	var typed *coresession.InvalidSessionIDError
	return errors.As(err, &typed)
}

func TestSessionIDValidation(t *testing.T) {
	t.Run("accepts the id shapes the CLI produces", func(t *testing.T) {
		for _, id := range []string{"b14c0a71-1f43-4a5e-9c2d-0e8f1a2b3c4d", "b14c0a71-1f43:9c2d", "sess_01"} {
			if err := coresession.AssertSessionID(id); err != nil {
				t.Fatalf("AssertSessionID(%q) = %v, want nil", id, err)
			}
		}
	})

	t.Run("rejects bad ids", func(t *testing.T) {
		badIDs := []string{
			"relative/escape",
			"back\\slash",
			"..",
			".",
			"../..",
			"../../etc/passwd",
			"",
			"id with space",
			"id;rm -rf",
			strings.Repeat("a", 129),
		}
		for _, bad := range badIDs {
			if err := coresession.AssertSessionID(bad); !isInvalidSessionID(err) {
				t.Fatalf("AssertSessionID(%q) = %v, want InvalidSessionIDError", bad, err)
			}
		}
	})
}

func TestFsSessionName(t *testing.T) {
	t.Run("keeps a plain id unchanged", func(t *testing.T) {
		name, err := coresession.FsSessionName("b14c0a71")
		if err != nil || name != "b14c0a71" {
			t.Fatalf("FsSessionName = %q, %v", name, err)
		}
	})

	t.Run("sanitises the delegated colon shape and pins it with a hash", func(t *testing.T) {
		name, err := coresession.FsSessionName("parent:9c2d")
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`^parent_9c2d-[0-9a-f]{8}$`).MatchString(name) {
			t.Fatalf("name = %q", name)
		}
		again, _ := coresession.FsSessionName("parent:9c2d")
		if name != again {
			t.Fatalf("FsSessionName not deterministic: %q vs %q", name, again)
		}
	})

	t.Run("caps an over-long id to a prefix plus its hash", func(t *testing.T) {
		name, err := coresession.FsSessionName(strings.Repeat("a", 120))
		if err != nil {
			t.Fatal(err)
		}
		parts := strings.Split(name, "-")
		hash := parts[len(parts)-1]
		want := strings.Repeat("a", 96) + "-" + hash
		if name != want {
			t.Fatalf("name = %q, want %q", name, want)
		}
		if !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(hash) {
			t.Fatalf("hash = %q", hash)
		}
	})
}

func TestSessionPaths(t *testing.T) {
	t.Run("place every artifact under the id's own root in the sessions dir", func(t *testing.T) {
		id := "b14c0a71"
		sessionsDir := coresession.GetSessionDir()
		name, _ := coresession.FsSessionName(id)
		expectedRoot := filepath.Join(sessionsDir, name)

		if got := coresession.GetSessionRoot(id); got != expectedRoot {
			t.Fatalf("GetSessionRoot = %q, want %q", got, expectedRoot)
		}
		if got := coresession.GetTranscriptPath(id); got != filepath.Join(expectedRoot, "session.jsonl") {
			t.Fatalf("GetTranscriptPath = %q", got)
		}
		if got := filepath.Base(coresession.GetLegacySessionPath(id)); got != id+".json" {
			t.Fatalf("legacy base = %q", got)
		}
		// A traversal attempt is rejected before any join: Go 侧校验入口返回错误。
		if _, err := coresession.FsSessionName("../../escape"); !isInvalidSessionID(err) {
			t.Fatalf("FsSessionName traversal = %v, want InvalidSessionIDError", err)
		}
		if err := coresession.AssertSessionID("../../escape"); !isInvalidSessionID(err) {
			t.Fatalf("AssertSessionID traversal = %v, want InvalidSessionIDError", err)
		}
	})

	t.Run("keeps the transcript file name fixed", func(t *testing.T) {
		if got := filepath.Base(coresession.GetTranscriptPath("b14c0a71")); got != "session.jsonl" {
			t.Fatalf("basename = %q", got)
		}
	})

	t.Run("prefers TNT_GLOBAL_DIR over the test-mode home anchor", func(t *testing.T) {
		overrideRoot := filepath.Join(t.TempDir(), "fixture-override-root")
		t.Setenv("TNT_GLOBAL_DIR", overrideRoot)
		t.Setenv("TNT_TEST", "true")
		t.Setenv("HOME", "/nonexistent-operator-home")
		absRoot, _ := filepath.Abs(overrideRoot)
		if got := coresession.GetSessionDir(); got != filepath.Join(absRoot, "sessions") {
			t.Fatalf("GetSessionDir = %q, want %q", got, filepath.Join(absRoot, "sessions"))
		}
	})
}

func TestSessionPathsStayInsideSessionsDir(t *testing.T) {
	t.Run("rejects a traversal-shaped session id before it reaches a path", func(t *testing.T) {
		for _, bad := range []string{"../escape", "..", "a/../b"} {
			if err := coresession.AssertSessionID(bad); !isInvalidSessionID(err) {
				t.Fatalf("AssertSessionID(%q) = %v", bad, err)
			}
		}
		if err := coresession.AssertSessionID("../escape"); !isInvalidSessionID(err) {
			t.Fatalf("AssertSessionID = %v", err)
		}
		// ensureSessionScopedDir 在 Go 侧通过校验后拼接；越界 id 必须在校验入口被拒绝。
		if _, err := coresession.FsSessionName("../escape"); !isInvalidSessionID(err) {
			t.Fatalf("FsSessionName = %v", err)
		}
	})

	t.Run("anchors every artifact under the sessions directory", func(t *testing.T) {
		id := "b14c0a71"
		sessionsDir, _ := filepath.Abs(coresession.GetSessionDir())
		for _, candidate := range []string{
			coresession.GetSessionRoot(id),
			coresession.GetTranscriptPath(id),
			coresession.GetLegacySessionPath(id),
			coresession.EnsureSessionScopedDir("tool-results", id),
		} {
			abs, _ := filepath.Abs(candidate)
			relative, err := filepath.Rel(sessionsDir, abs)
			if err != nil {
				t.Fatalf("Rel(%q, %q) = %v", sessionsDir, abs, err)
			}
			if strings.HasPrefix(relative, "..") || filepath.IsAbs(relative) {
				t.Fatalf("%q escapes sessions dir %q (rel %q)", candidate, sessionsDir, relative)
			}
		}
	})
}
