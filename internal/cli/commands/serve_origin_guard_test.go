// serve 浏览器来源守卫测试：跨站 Origin 与 DNS 重绑定 Host 会被拒绝。
//
// 来源：extensions/cli/src/commands/serveOriginGuard.test.ts
package commands

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func runOriginGuardCase(t *testing.T, boundHost string, host string, origin string) (bool, bool) {
	t.Helper()
	nextCalled := false
	guard := AttachBrowserOriginGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	}), 4123, boundHost)
	req := &http.Request{Header: http.Header{}, Host: host}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	recorder := httptest.NewRecorder()
	guard.ServeHTTP(recorder, req)
	return recorder.Code == http.StatusForbidden, nextCalled
}

func TestServeOriginGuardLetsPlainAPIClientThrough(t *testing.T) {
	forbidden, next := runOriginGuardCase(t, "", "", "")
	if forbidden || !next {
		t.Fatalf("forbidden = %v, next = %v; want allowed", forbidden, next)
	}
}

func TestServeOriginGuardLetsLoopbackOriginAndHostThrough(t *testing.T) {
	forbidden, next := runOriginGuardCase(t, "", "127.0.0.1:4123", "http://localhost:4123")
	if forbidden || !next {
		t.Fatalf("forbidden = %v, next = %v; want allowed", forbidden, next)
	}
}

func TestServeOriginGuardRejectsCrossSiteOrigin(t *testing.T) {
	forbidden, next := runOriginGuardCase(t, "", "", "http://evil.example")
	if !forbidden || next {
		t.Fatalf("forbidden = %v, next = %v; want rejected", forbidden, next)
	}
}

func TestServeOriginGuardRejectsReboundHostOnLoopbackBind(t *testing.T) {
	forbidden, next := runOriginGuardCase(t, "", "attacker.example:4123", "")
	if !forbidden || next {
		t.Fatalf("forbidden = %v, next = %v; want rejected", forbidden, next)
	}
}

func TestServeOriginGuardRelaxesHostCheckOnRealInterfaceBind(t *testing.T) {
	forbidden, next := runOriginGuardCase(t, "0.0.0.0", "workspace.lan:4123", "")
	if forbidden || !next {
		t.Fatalf("forbidden = %v, next = %v; want allowed", forbidden, next)
	}
}

func TestServeOriginGuardStillRejectsCrossSiteOriginOnExposedBind(t *testing.T) {
	forbidden, next := runOriginGuardCase(t, "0.0.0.0", "", "http://evil.example")
	if !forbidden || next {
		t.Fatalf("forbidden = %v, next = %v; want rejected", forbidden, next)
	}
}
