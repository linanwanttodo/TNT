// ACP MCP 服务器映射测试。
//
// 来源：extensions/cli/src/acp/mcp.test.ts
package acp

import (
	"reflect"
	"testing"
)

func TestACPMcpServerMapping(t *testing.T) {
	t.Run("maps a stdio server and its name/value env list", func(t *testing.T) {
		server := ACPMcpServer{
			Name:    "local",
			Command: "node",
			Args:    []string{"server.mjs"},
			Env:     []ACPNameValue{{Name: "TOKEN", Value: "secret"}},
		}
		got := ToMcpServerConfig(server)
		if got.Name != "local" || got.Command != "node" || !reflect.DeepEqual(got.Args, []string{"server.mjs"}) {
			t.Fatalf("unexpected config: %+v", got)
		}
		if !reflect.DeepEqual(got.Env, map[string]string{"TOKEN": "secret"}) {
			t.Fatalf("env = %+v", got.Env)
		}
	})

	t.Run("maps HTTP and SSE servers with their header list", func(t *testing.T) {
		httpServer := ACPMcpServer{
			Name:    "remote",
			Type:    "http",
			URL:     "https://example.test/mcp",
			Headers: []ACPNameValue{{Name: "X-Key", Value: "value"}},
		}
		sseServer := httpServer
		sseServer.Type = "sse"

		gotHTTP := ToMcpServerConfig(httpServer)
		if gotHTTP.Name != "remote" || gotHTTP.URL != "https://example.test/mcp" || gotHTTP.Type != "streamable-http" {
			t.Fatalf("unexpected HTTP config: %+v", gotHTTP)
		}
		if gotHTTP.RequestOptions == nil || !reflect.DeepEqual(gotHTTP.RequestOptions.Headers, map[string]string{"X-Key": "value"}) {
			t.Fatalf("headers = %+v", gotHTTP.RequestOptions)
		}
		if gotSSE := ToMcpServerConfig(sseServer); gotSSE.Type != "sse" {
			t.Fatalf("SSE type = %s", gotSSE.Type)
		}
	})
}
