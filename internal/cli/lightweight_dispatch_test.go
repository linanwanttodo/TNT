// 薄壳机读子命令（session/models/stats/debug/auth）的分发冒烟测试。
package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

func TestLightweightSubcommandsJSON(t *testing.T) {
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	cases := []struct {
		name string
		args []string
	}{
		{name: "models", args: []string{"models", "--json"}},
		{name: "session list", args: []string{"session", "list", "--json"}},
		{name: "stats", args: []string{"stats", "--json"}},
		{name: "debug paths", args: []string{"debug", "paths", "--json"}},
		{name: "debug config", args: []string{"debug", "config", "--json"}},
		{name: "debug agents", args: []string{"debug", "agents", "--json"}},
		{name: "auth list", args: []string{"auth", "list", "--json"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			original := os.Stdout
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatalf("pipe: %v", err)
			}
			os.Stdout = writer
			// Windows 的管道缓冲很小，必须边跑边读，否则写满后 Run 会卡住。
			done := make(chan []byte, 1)
			go func() {
				data, _ := io.ReadAll(reader)
				done <- data
			}()
			code := Run(tc.args, &out, &errOut)
			_ = writer.Close()
			os.Stdout = original
			piped := <-done
			_ = reader.Close()
			if code != 0 {
				t.Fatalf("exit code = %d, stderr = %s", code, errOut.String())
			}
			text := out.String()
			if strings.TrimSpace(text) == "" {
				text = string(piped)
			}
			if !json.Valid([]byte(strings.TrimSpace(text))) {
				t.Fatalf("stdout is not JSON: %q", text)
			}
		})
	}
}
