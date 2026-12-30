// 文件用途：core/ssh/session.ts 的单元测试：把本地工作区路径映射到远端根，
// 并拒绝穿越与根外的绝对路径。
// 来源：core/ssh/session.vitest.ts
package ssh

import (
	"path"
	"strings"
	"testing"
)

func activateTestSession(t *testing.T, remoteRoot string) *fakeSshRuntime {
	t.Helper()
	runtime := installFakeSsh(t)
	master, err := NewSshMaster(SshMasterOptions{Destination: "testhost", SSHBinary: runtime.Bin})
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	SetActiveSshSession(&ActiveSshSession{
		Destination:    "testhost",
		Master:         master,
		LocalCwd:       "/Users/dev/project",
		RemoteCwd:      remoteRoot,
		RemoteRoot:     remoteRoot,
		NoPersist:      true,
		LocalForwards:  []string{},
		RemoteForwards: []string{},
	})
	t.Cleanup(func() {
		ClearActiveSshSession()
		runtime.Cleanup()
	})
	return runtime
}

func TestRemoteToolPathMapsLocalWorkspacePaths(t *testing.T) {
	activateTestSession(t, "/srv/project")
	cases := []struct {
		arg  string
		want string
	}{
		{"", "/srv/project"},
		{"src/a.ts", "/srv/project/src/a.ts"},
		{"/srv/project/src", "/srv/project/src"},
	}
	for _, tc := range cases {
		got, err := RemoteToolPath(tc.arg)
		if err != nil {
			t.Fatalf("remoteToolPath(%q): %v", tc.arg, err)
		}
		if got != tc.want {
			t.Errorf("remoteToolPath(%q) = %q, want %q", tc.arg, got, tc.want)
		}
	}
}

func TestRemoteToolPathRefusesTraversal(t *testing.T) {
	activateTestSession(t, "/srv/project")
	for _, bad := range []string{"../../../etc", "/etc", "src/../../../etc"} {
		if _, err := RemoteToolPath(bad); err == nil || !strings.Contains(strings.ToLower(err.Error()), "outside the ssh workspace root") {
			t.Errorf("remoteToolPath(%q) error = %v", bad, err)
		}
	}
	got, err := RemoteToolPath("src/../lib")
	if err != nil {
		t.Fatalf("remoteToolPath(src/../lib): %v", err)
	}
	if want := path.Join("/srv/project", "lib"); got != want {
		t.Errorf("remoteToolPath(src/../lib) = %q, want %q", got, want)
	}
}
