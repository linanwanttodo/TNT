// 本文件：AppendPathToUrlIfNotPresent 的路径补全测试。
package util

import "testing"

func TestAppendPathToUrlIfNotPresent(t *testing.T) {
	cases := []struct {
		urlString string
		path      string
		want      string
	}{
		{"http://localhost:11434", "v1", "http://localhost:11434/v1/"},
		{"http://localhost:11434/", "v1", "http://localhost:11434/v1/"},
		{"http://localhost:11434/v1/", "v1", "http://localhost:11434/v1/"},
		{"https://myhostv1/", "v1", "https://myhostv1/v1/"},
		{"https://test.com:123/ollama-server?x=1", "v1", "https://test.com:123/ollama-server/v1/?x=1"},
	}
	for _, tc := range cases {
		if got := AppendPathToUrlIfNotPresent(tc.urlString, tc.path); got != tc.want {
			t.Errorf("AppendPathToUrlIfNotPresent(%q, %q) = %q，期望 %q", tc.urlString, tc.path, got, tc.want)
		}
	}
}
