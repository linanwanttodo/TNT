// stdin 读取的测试，对照 extensions/cli/src/utils/stdin.test.ts；用可替换的 IO 钩子模拟 TTY 和读取结果。
//
// 来源：extensions/cli/src/utils/stdin.test.ts
package utils

import (
	"errors"
	"os"
	"testing"
)

// 清掉会影响判定的环境变量，测试结束后恢复原值。
func clearStdinEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"NODE_ENV", "VITEST", "TNT_TEST", "JEST_WORKER_ID", "CI", "FORCE_NO_TTY"} {
		old, ok := os.LookupEnv(key)
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
		key, old, ok := key, old, ok
		t.Cleanup(func() {
			if ok {
				os.Setenv(key, old)
			} else {
				os.Unsetenv(key)
			}
		})
	}
}

func stubStdin(t *testing.T, isTTY bool, data string, err error) *bool {
	t.Helper()
	prevTTY, prevRead := stdinIsTTY, readStdinAll
	called := false
	stdinIsTTY = func() bool { return isTTY }
	readStdinAll = func() (string, error) {
		called = true
		return data, err
	}
	t.Cleanup(func() {
		stdinIsTTY, readStdinAll = prevTTY, prevRead
	})
	return &called
}

func TestReadStdinSync(t *testing.T) {
	cases := []struct {
		name     string
		setup    func(t *testing.T)
		isTTY    bool
		data     string
		readErr  error
		wantOK   bool
		wantText string
	}{
		{
			name:  "NODE_ENV=test returns unavailable",
			setup: func(t *testing.T) { t.Setenv("NODE_ENV", "test") },
		},
		{
			name:  "TNT_TEST=true returns unavailable",
			setup: func(t *testing.T) { t.Setenv("TNT_TEST", "true") },
		},
		{
			name:  "VITEST=true returns unavailable",
			setup: func(t *testing.T) { t.Setenv("VITEST", "true") },
		},
		{
			name:  "JEST_WORKER_ID set returns unavailable",
			setup: func(t *testing.T) { t.Setenv("JEST_WORKER_ID", "1") },
		},
		{
			name:  "TTY returns unavailable",
			isTTY: true,
		},
		{
			name:     "piped input is read",
			isTTY:    false,
			data:     "test input data",
			wantOK:   true,
			wantText: "test input data",
		},
		{
			name:    "read error returns unavailable",
			isTTY:   false,
			readErr: errors.New("EAGAIN: resource temporarily unavailable"),
		},
		{
			name:     "piped input is trimmed",
			isTTY:    false,
			data:     "  test input with whitespace  \n",
			wantOK:   true,
			wantText: "test input with whitespace",
		},
		{
			name:     "piped input without trailing newline",
			isTTY:    false,
			data:     "undefined tty test",
			wantOK:   true,
			wantText: "undefined tty test",
		},
		{
			name:  "CI with TTY returns unavailable",
			isTTY: true,
			setup: func(t *testing.T) { t.Setenv("CI", "true") },
		},
		{
			name:  "FORCE_NO_TTY returns unavailable",
			isTTY: false,
			data:  "should not be read",
			setup: func(t *testing.T) { t.Setenv("FORCE_NO_TTY", "true") },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearStdinEnv(t)
			if tc.setup != nil {
				tc.setup(t)
			}
			stubStdin(t, tc.isTTY, tc.data, tc.readErr)
			got, ok := ReadStdinSync()
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if got != tc.wantText {
				t.Errorf("text = %q, want %q", got, tc.wantText)
			}
		})
	}
}

func TestReadStdinSyncDoesNotPanic(t *testing.T) {
	// 无论环境如何都不应抛错/崩溃
	clearStdinEnv(t)
	stubStdin(t, false, "", nil)
	if _, ok := ReadStdinSync(); !ok {
		t.Fatal("expected empty piped input to still be readable")
	}
}
