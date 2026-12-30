// MCP OAuth 测试（移植自 vitest）。
//
// 来源：core/context/mcp/MCPOauth.vitest.ts
package mcp

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

type oauthFakeIDE struct {
	core.IDE
	externalURI string
	externalErr error
	openErr     error
	toasts      []string
}

func (f *oauthFakeIDE) OpenURL(ctx context.Context, url string) error { return f.openErr }

func (f *oauthFakeIDE) ShowToast(ctx context.Context, toastType core.ToastType, message string, otherParams ...any) (any, error) {
	f.toasts = append(f.toasts, message)
	return nil, nil
}

func (f *oauthFakeIDE) GetExternalURI(ctx context.Context, uri string) (string, error) {
	if f.externalErr != nil {
		return "", f.externalErr
	}
	if f.externalURI != "" {
		return f.externalURI, nil
	}
	return uri, nil
}

func TestGetOauthTokenMissing(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	ide := &oauthFakeIDE{}
	if token := GetOauthToken("https://test-server.com", ide); token != "" {
		t.Fatalf("token = %q, want empty", token)
	}
}

func TestGetOauthTokenStored(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	ide := &oauthFakeIDE{}
	globalContext := &util.GlobalContext{}
	if err := globalContext.Update("mcpOauthStorage", map[string]any{
		"https://test-server.com": map[string]any{
			"tokens": map[string]any{
				"access_token": "test-token-a",
				"token_type":   "Bearer",
			},
		},
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if token := GetOauthToken("https://test-server.com", ide); token != "test-token-a" {
		t.Fatalf("token = %q, want test-token-a", token)
	}
}

func TestGetOauthTokenIndependentServers(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	ide := &oauthFakeIDE{}
	globalContext := &util.GlobalContext{}
	if err := globalContext.Update("mcpOauthStorage", map[string]any{
		"https://server1.com": map[string]any{"tokens": map[string]any{"access_token": "test-token-a", "token_type": "Bearer"}},
		"https://server2.com": map[string]any{"tokens": map[string]any{"access_token": "test-token-b", "token_type": "Bearer"}},
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got := GetOauthToken("https://server1.com", ide); got != "test-token-a" {
		t.Fatalf("server1 = %q", got)
	}
	if got := GetOauthToken("https://server2.com", ide); got != "test-token-b" {
		t.Fatalf("server2 = %q", got)
	}
	if got := GetOauthToken("https://server3.com", ide); got != "" {
		t.Fatalf("server3 = %q, want empty", got)
	}
}

func TestPerformAuthCallsFlow(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	original := oauthFlow
	defer func() { oauthFlow = original }()
	var mu sync.Mutex
	var seen []string
	oauthFlow = func(ctx context.Context, provider *MCPConnectionOauthProvider, serverURL, authorizationCode string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if provider == nil {
			t.Errorf("provider is nil")
		}
		seen = append(seen, serverURL+":"+authorizationCode)
		return "AUTHORIZED", nil
	}
	ide := &oauthFakeIDE{}
	status, err := PerformAuth(context.Background(), "test-server", "https://test-server.com", ide)
	if err != nil {
		t.Fatalf("PerformAuth: %v", err)
	}
	if status != "AUTHORIZED" {
		t.Fatalf("status = %s", status)
	}
	if len(seen) != 1 || seen[0] != "https://test-server.com:" {
		t.Fatalf("flow calls = %v", seen)
	}
}

func TestRemoveMCPAuthClearsOnlyServer(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	ide := &oauthFakeIDE{}
	globalContext := &util.GlobalContext{}
	if err := globalContext.Update("mcpOauthStorage", map[string]any{
		"https://test-server.com": map[string]any{
			"tokens":            map[string]any{"access_token": "test-token-a", "token_type": "Bearer"},
			"clientInformation": map[string]any{"client_id": "test-client-id"},
			"codeVerifier":      "test-code-verifier",
		},
		"https://other-server.com": map[string]any{
			"tokens": map[string]any{"access_token": "test-token-b", "token_type": "Bearer"},
		},
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	RemoveMCPAuth("https://test-server.com", ide)
	updated, _ := globalContext.Get("mcpOauthStorage")
	storage, ok := updated.(map[string]any)
	if !ok {
		t.Fatalf("storage not map")
	}
	if _, exists := storage["https://test-server.com"]; exists {
		t.Fatalf("server entry should be cleared")
	}
	if _, exists := storage["https://other-server.com"]; !exists {
		t.Fatalf("other server must remain")
	}
}

func TestRemoveMCPAuthNonExistentServer(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	ide := &oauthFakeIDE{}
	globalContext := &util.GlobalContext{}
	if err := globalContext.Update("mcpOauthStorage", map[string]any{
		"https://other-server.com": map[string]any{
			"tokens": map[string]any{"access_token": "test-token-b", "token_type": "Bearer"},
		},
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	RemoveMCPAuth("https://test-server.com", ide)
	updated, _ := globalContext.Get("mcpOauthStorage")
	storage, _ := updated.(map[string]any)
	if _, exists := storage["https://other-server.com"]; !exists {
		t.Fatalf("other server must remain")
	}
}

func TestOauthRedirectURLUsesExternalURI(t *testing.T) {
	ide := &oauthFakeIDE{externalURI: "https://vscode.dev/redirect"}
	provider := NewMCPConnectionOauthProvider("https://test-server.com", ide)
	if got := provider.EnsureRedirectURL(); got != "https://vscode.dev/redirect" {
		t.Fatalf("redirect = %q, want external", got)
	}
	failingIDE := &oauthFakeIDE{externalErr: errors.New("Network error")}
	fallback := NewMCPConnectionOauthProvider("https://test-server.com", failingIDE)
	if got := fallback.EnsureRedirectURL(); got != "http://localhost:3000" {
		t.Fatalf("redirect = %q, want localhost fallback", got)
	}
	noExternal := &oauthFakeIDE{}
	plain := NewMCPConnectionOauthProvider("https://test-server.com", noExternal)
	if got := plain.EnsureRedirectURL(); got != "http://localhost:3000" {
		t.Fatalf("redirect = %q, want localhost", got)
	}
}

func TestPerformAuthConcurrent(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	original := oauthFlow
	defer func() { oauthFlow = original }()
	var count int
	var mu sync.Mutex
	oauthFlow = func(ctx context.Context, provider *MCPConnectionOauthProvider, serverURL, authorizationCode string) (string, error) {
		mu.Lock()
		count++
		mu.Unlock()
		return "AUTHORIZED", nil
	}
	ide := &oauthFakeIDE{}
	var wg sync.WaitGroup
	results := make([]string, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		results[0], _ = PerformAuth(context.Background(), "server-1-id", "https://server1.com", ide)
	}()
	go func() {
		defer wg.Done()
		results[1], _ = PerformAuth(context.Background(), "server-2-id", "https://server2.com", ide)
	}()
	wg.Wait()
	if results[0] != "AUTHORIZED" || results[1] != "AUTHORIZED" {
		t.Fatalf("results = %v", results)
	}
	if count != 2 {
		t.Fatalf("flow calls = %d, want 2", count)
	}
}

func TestPerformAuthCleansUpOnFailure(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	original := oauthFlow
	defer func() { oauthFlow = original }()
	calls := 0
	oauthFlow = func(ctx context.Context, provider *MCPConnectionOauthProvider, serverURL, authorizationCode string) (string, error) {
		calls++
		if calls == 2 {
			return "", errors.New("Auth failed")
		}
		return "AUTHORIZED", nil
	}
	ide := &oauthFakeIDE{}
	if _, err := PerformAuth(context.Background(), "test-server", "https://test-server.com", ide); err != nil {
		t.Fatalf("first auth: %v", err)
	}
	if _, err := PerformAuth(context.Background(), "test-server", "https://test-server.com", ide); err == nil || err.Error() != "Auth failed" {
		t.Fatalf("second auth err = %v", err)
	}
	if _, err := PerformAuth(context.Background(), "test-server", "https://test-server.com", ide); err != nil {
		t.Fatalf("third auth: %v", err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
}

func TestPerformAuthMissingServerURL(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	original := oauthFlow
	defer func() { oauthFlow = original }()
	called := false
	oauthFlow = func(ctx context.Context, provider *MCPConnectionOauthProvider, serverURL, authorizationCode string) (string, error) {
		called = true
		if serverURL != "" {
			t.Errorf("serverURL = %q, want empty", serverURL)
		}
		return "AUTHORIZED", nil
	}
	ide := &oauthFakeIDE{}
	if _, err := PerformAuth(context.Background(), "invalid-id", "", ide); err != nil {
		t.Fatalf("PerformAuth: %v", err)
	}
	if !called {
		t.Fatalf("flow was not called")
	}
}
