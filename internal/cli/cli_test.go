package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/linanwanttodo/tnt/internal/version"
)

func TestRun(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		wantCode   int
		wantOut    string
		wantErr    string
		checkUsage bool
	}{
		{name: "no args prints help", args: nil, wantCode: 0, wantOut: "Usage:", checkUsage: true},
		{name: "--help", args: []string{"--help"}, wantCode: 0, wantOut: "Usage:"},
		{name: "-h", args: []string{"-h"}, wantCode: 0, wantOut: "Usage:"},
		{name: "help command", args: []string{"help"}, wantCode: 0, wantOut: "Usage:"},
		{name: "--version", args: []string{"--version"}, wantCode: 0, wantOut: "tnt " + version.Version},
		{name: "-v", args: []string{"-v"}, wantCode: 0, wantOut: "tnt " + version.Version},
		{name: "version command", args: []string{"version"}, wantCode: 0, wantOut: "tnt " + version.Version},
		{name: "unknown command", args: []string{"bogus"}, wantCode: 1, wantErr: `unknown command "bogus"`, checkUsage: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := Run(tc.args, &out, &errOut)
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d", code, tc.wantCode)
			}
			if !strings.Contains(out.String(), tc.wantOut) {
				t.Errorf("stdout = %q, want it to contain %q", out.String(), tc.wantOut)
			}
			if tc.wantErr != "" && !strings.Contains(errOut.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want it to contain %q", errOut.String(), tc.wantErr)
			}
			if tc.checkUsage && !strings.Contains(errOut.String()+out.String(), "Usage:") {
				t.Errorf("usage missing from output: out=%q err=%q", out.String(), errOut.String())
			}
		})
	}
}

func TestVersionDefault(t *testing.T) {
	if version.Version == "" {
		t.Fatal("version.Version must not be empty")
	}
}
