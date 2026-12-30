// 文件说明：DefaultApi 的自检测试，用 httptest 验证路径/查询参数/认证头/JSON 互转。
// 来源：packages/sdk/typescript/api/src/apis/DefaultApi.ts（TS 侧无对应测试）
package apis

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/sdk/api"
	"github.com/linanwanttodo/TNT/internal/packages/sdk/api/models"
)

func newTestAPI(t *testing.T, handler http.HandlerFunc) (*DefaultApi, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	cfg := api.NewConfiguration(api.ConfigurationParameters{
		BasePath: srv.URL,
		AccessToken: func(name string, scopes []string) (string, error) {
			return "secret", nil
		},
	})
	return NewDefaultApi(cfg), srv
}

func TestGetAssistantRequiredFields(t *testing.T) {
	a := NewDefaultApi(nil)
	if _, err := a.GetAssistant(context.Background(), GetAssistantRequest{}); err == nil {
		t.Fatal("expected RequiredError")
	} else {
		re, ok := err.(*api.RequiredError)
		if !ok || re.Field != "ownerSlug" {
			t.Fatalf("err = %v", err)
		}
	}
	if _, err := a.GetAssistant(context.Background(), GetAssistantRequest{OwnerSlug: "o"}); err == nil {
		t.Fatal("expected RequiredError")
	} else if re, ok := err.(*api.RequiredError); !ok || re.Field != "packageSlug" {
		t.Fatalf("err = %v", err)
	}
}

func TestGetAssistant(t *testing.T) {
	var gotURI, gotAuth string
	a, srv := newTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		gotURI = r.URL.RequestURI()
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"configResult":{"config":{"name":"x"},"configLoadInterrupted":false},"ownerSlug":"o","packageSlug":"p","iconUrl":"https://icon","useOnPremProxy":true}`))
	})
	defer srv.Close()
	resp, err := a.GetAssistant(context.Background(), GetAssistantRequest{
		OwnerSlug:      "my org",
		PackageSlug:    "pkg",
		AlwaysUseProxy: GetAssistantAlwaysUseProxyEnumTrue,
		OrganizationID: "org1",
	})
	if err != nil {
		t.Fatalf("GetAssistant error: %v", err)
	}
	if gotURI != "/ide/get-assistant/my%20org/pkg?alwaysUseProxy=true&organizationId=org1" {
		t.Errorf("uri = %q", gotURI)
	}
	if gotAuth != "Bearer secret" {
		t.Errorf("auth = %q", gotAuth)
	}
	if resp.OwnerSlug != "o" || resp.PackageSlug != "p" || resp.IconURL == nil || *resp.IconURL != "https://icon" {
		t.Errorf("resp = %+v", resp)
	}
	if resp.UseOnPremProxy == nil || !*resp.UseOnPremProxy {
		t.Errorf("useOnPremProxy = %v", resp.UseOnPremProxy)
	}
	if resp.ConfigResult.ConfigLoadInterrupted {
		t.Errorf("configLoadInterrupted should be false")
	}
}

func TestGetModelsAddOnCheckoutUrl(t *testing.T) {
	var gotURI string
	a, srv := newTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		gotURI = r.URL.RequestURI()
		_, _ = w.Write([]byte(`{"url":"https://stripe.example/checkout"}`))
	})
	defer srv.Close()
	resp, err := a.GetModelsAddOnCheckoutUrl(context.Background(), GetModelsAddOnCheckoutUrlRequest{
		ProfileID:       "prof",
		VscodeURIScheme: "vscode",
	})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if resp.URL != "https://stripe.example/checkout" {
		t.Errorf("url = %q", resp.URL)
	}
	if gotURI != "/ide/get-models-add-on-checkout-url?profile_id=prof&vscode_uri_scheme=vscode" {
		t.Errorf("uri = %q", gotURI)
	}
}

func TestGetPolicy(t *testing.T) {
	a, srv := newTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"policy":{"a":1},"orgSlug":"acme"}`))
	})
	defer srv.Close()
	resp, err := a.GetPolicy(context.Background())
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if resp.OrgSlug == nil || *resp.OrgSlug != "acme" {
		t.Errorf("orgSlug = %v", resp.OrgSlug)
	}
}

func TestListAssistantFullSlugs429(t *testing.T) {
	a, srv := newTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"disabled"}`))
	})
	defer srv.Close()
	if err := a.ListAssistantFullSlugs(context.Background()); err == nil {
		t.Fatal("expected ResponseError")
	} else if _, ok := err.(*api.ResponseError); !ok {
		t.Fatalf("err = %T", err)
	}
}

func TestListAssistants(t *testing.T) {
	var gotURI string
	a, srv := newTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		gotURI = r.URL.RequestURI()
		_, _ = w.Write([]byte(`[{"configResult":{"config":null,"configLoadInterrupted":true,"errors":["e1"]},"ownerSlug":"o","packageSlug":"p"}]`))
	})
	defer srv.Close()
	resp, err := a.ListAssistants(context.Background(), ListAssistantsRequest{OrganizationID: "org9"})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(resp) != 1 || resp[0].OwnerSlug != "o" {
		t.Fatalf("resp = %+v", resp)
	}
	if !resp[0].ConfigResult.ConfigLoadInterrupted || len(resp[0].ConfigResult.Errors) != 1 {
		t.Errorf("configResult = %+v", resp[0].ConfigResult)
	}
	if gotURI != "/ide/list-assistants?organizationId=org9" {
		t.Errorf("uri = %q", gotURI)
	}
}

func TestSyncSecretsRequiresRequest(t *testing.T) {
	a := NewDefaultApi(nil)
	if _, err := a.SyncSecretsRaw(context.Background(), SyncSecretsOperationRequest{}); err == nil {
		t.Fatal("expected RequiredError")
	} else if re, ok := err.(*api.RequiredError); !ok || re.Field != "syncSecretsRequest" {
		t.Fatalf("err = %v", err)
	}
}

func TestSyncSecrets(t *testing.T) {
	var gotBody map[string]any
	var gotContentType string
	a, srv := newTestAPI(t, func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`[{"fqsn":"a","value":"v"}]`))
	})
	defer srv.Close()
	orgID := "org1"
	resp, err := a.SyncSecrets(context.Background(), SyncSecretsOperationRequest{
		SyncSecretsRequest: &models.SyncSecretsRequest{Fqsns: []any{"a"}, OrgScopeID: &orgID},
	})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(resp) != 1 {
		t.Fatalf("resp = %+v", resp)
	}
	if gotContentType != "application/json" {
		t.Errorf("content type = %q", gotContentType)
	}
	if gotBody["orgScopeId"] != "org1" {
		t.Errorf("body = %v", gotBody)
	}
}

func TestWithMiddlewareKeepsDefaultApiType(t *testing.T) {
	a := NewDefaultApi(nil)
	next := a.WithMiddleware(api.Middleware{})
	if next == a {
		t.Fatal("WithMiddleware must clone")
	}
	if next.BaseAPI == a.BaseAPI {
		t.Fatal("WithMiddleware must clone BaseAPI")
	}
	if !strings.HasPrefix(a.Configuration().BasePath(), "http://") {
		t.Errorf("basePath = %q", a.Configuration().BasePath())
	}
}
