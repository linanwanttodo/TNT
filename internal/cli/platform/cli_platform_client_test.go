// 来源：extensions/cli/src/platform/CLIPlatformClient.test.ts
package platform

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	coreplatform "github.com/linanwanttodo/TNT/internal/core/platform"
)

type fakeAPI struct {
	results  []*coreplatform.SecretResult
	err      error
	calls    int
	requests []coreplatform.SyncSecretsRequest
}

func (f *fakeAPI) SyncSecrets(_ context.Context, request coreplatform.SyncSecretsRequest) ([]*coreplatform.SecretResult, error) {
	f.calls++
	f.requests = append(f.requests, request)
	if f.err != nil {
		return nil, f.err
	}
	return f.results, nil
}

func isolateEnv(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Chdir(t.TempDir())
}

func strPtr(s string) *string { return &s }

func fqsn(owner, pkg, secret string) coreplatform.FQSN {
	return coreplatform.FQSN{
		PackageSlugs: []coreplatform.PackageSlug{{OwnerSlug: owner, PackageSlug: pkg}},
		SecretName:   secret,
	}
}

func TestDoesNotCallAPIWithoutAccessToken(t *testing.T) {
	isolateEnv(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	api := &fakeAPI{}
	client := coreplatform.NewCLIPlatformClient(strPtr("org-123"), api, nil)
	results := client.ResolveFQSNs(context.Background(), []coreplatform.FQSN{fqsn("anthropic", "claude-sonnet", "ANTHROPIC_API_KEY")})
	if api.calls != 0 {
		t.Fatalf("api calls = %d, want 0", api.calls)
	}
	if len(results) != 1 || results[0] != nil {
		t.Fatalf("results = %v, want [nil]", results)
	}
}

func TestEmptyInput(t *testing.T) {
	isolateEnv(t)
	api := &fakeAPI{}
	client := coreplatform.NewCLIPlatformClient(nil, api, strPtr("test-token"))
	results := client.ResolveFQSNs(context.Background(), nil)
	if len(results) != 0 || api.calls != 0 {
		t.Fatalf("results=%v calls=%d", results, api.calls)
	}
}

func TestPrioritizesLocalEnvOverAPI(t *testing.T) {
	isolateEnv(t)
	t.Setenv("ANTHROPIC_API_KEY", "local-api-key")
	api := &fakeAPI{}
	client := coreplatform.NewCLIPlatformClient(strPtr("org-123"), api, strPtr("test-token"))
	results := client.ResolveFQSNs(context.Background(), []coreplatform.FQSN{fqsn("anthropic", "claude-sonnet", "ANTHROPIC_API_KEY")})
	if api.calls != 0 {
		t.Fatalf("api calls = %d, want 0", api.calls)
	}
	if len(results) != 1 || results[0] == nil || !results[0].Found || results[0].Value != "local-api-key" {
		t.Fatalf("results = %+v", results)
	}
	if results[0].SecretLocation.SecretType != coreplatform.SecretTypeLocalEnv || results[0].SecretLocation.SecretName != "ANTHROPIC_API_KEY" {
		t.Errorf("secretLocation = %+v", results[0].SecretLocation)
	}
}

func TestFallsBackToAPI(t *testing.T) {
	isolateEnv(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	f := fqsn("anthropic", "claude-sonnet", "ANTHROPIC_API_KEY")
	apiResult := &coreplatform.SecretResult{
		Found: true,
		FQSN:  f,
		Value: "api-secret-value",
		SecretLocation: coreplatform.SecretLocation{
			SecretType: coreplatform.SecretTypeUser,
			UserSlug:   "testuser",
			SecretName: "ANTHROPIC_API_KEY",
		},
	}
	api := &fakeAPI{results: []*coreplatform.SecretResult{apiResult}}
	client := coreplatform.NewCLIPlatformClient(strPtr("org-123"), api, strPtr("test-token"))
	results := client.ResolveFQSNs(context.Background(), []coreplatform.FQSN{f})
	if api.calls != 1 {
		t.Fatalf("api calls = %d, want 1", api.calls)
	}
	request := api.requests[0]
	if len(request.FQSNS) != 1 || request.FQSNS[0].SecretName != "ANTHROPIC_API_KEY" || request.OrgScopeID == nil || *request.OrgScopeID != "org-123" {
		t.Errorf("request = %+v", request)
	}
	if len(results) != 1 || !reflect.DeepEqual(results[0], apiResult) {
		t.Fatalf("results = %+v, want %+v", results, apiResult)
	}
}

func TestKeepsModelsAddOnWithoutValue(t *testing.T) {
	cases := []struct {
		name      string
		org       *string
		fqsn      coreplatform.FQSN
		blockSlug coreplatform.PackageSlug
	}{
		{"anthropic", strPtr("org-123"), fqsn("anthropic", "claude-sonnet", "ANTHROPIC_API_KEY"), coreplatform.PackageSlug{OwnerSlug: "anthropic", PackageSlug: "claude-sonnet"}},
		{"openai", nil, fqsn("openai", "gpt-4", "OPENAI_API_KEY"), coreplatform.PackageSlug{OwnerSlug: "openai", PackageSlug: "gpt-4"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolateEnv(t)
			t.Setenv(tc.fqsn.SecretName, "")
			block := tc.blockSlug
			apiResult := &coreplatform.SecretResult{
				Found: true,
				FQSN:  tc.fqsn,
				SecretLocation: coreplatform.SecretLocation{
					SecretType: coreplatform.SecretTypeModelsAddOn,
					BlockSlug:  &block,
					SecretName: tc.fqsn.SecretName,
				},
			}
			api := &fakeAPI{results: []*coreplatform.SecretResult{apiResult}}
			client := coreplatform.NewCLIPlatformClient(tc.org, api, strPtr("test-token"))
			results := client.ResolveFQSNs(context.Background(), []coreplatform.FQSN{tc.fqsn})
			if len(results) != 1 || results[0] == nil || results[0].SecretLocation.SecretType != coreplatform.SecretTypeModelsAddOn || results[0].Value != "" {
				t.Fatalf("results = %+v", results)
			}
		})
	}
}

func TestHandlesMixedResults(t *testing.T) {
	isolateEnv(t)
	fqsn1 := fqsn("anthropic", "claude-sonnet", "ANTHROPIC_API_KEY")
	fqsn2 := fqsn("openai", "gpt-4", "OPENAI_API_KEY")
	t.Setenv("ANTHROPIC_API_KEY", "local-anthropic-key")
	t.Setenv("OPENAI_API_KEY", "")
	block := coreplatform.PackageSlug{OwnerSlug: "openai", PackageSlug: "gpt-4"}
	apiResult := &coreplatform.SecretResult{
		Found: true,
		FQSN:  fqsn2,
		SecretLocation: coreplatform.SecretLocation{
			SecretType: coreplatform.SecretTypeModelsAddOn,
			BlockSlug:  &block,
			SecretName: "OPENAI_API_KEY",
		},
	}
	api := &fakeAPI{results: []*coreplatform.SecretResult{apiResult}}
	client := coreplatform.NewCLIPlatformClient(strPtr("org-123"), api, strPtr("test-token"))
	results := client.ResolveFQSNs(context.Background(), []coreplatform.FQSN{fqsn1, fqsn2})
	if api.calls != 1 || len(api.requests[0].FQSNS) != 1 || api.requests[0].FQSNS[0].SecretName != "OPENAI_API_KEY" {
		t.Fatalf("api requests = %+v", api.requests)
	}
	if len(results) != 2 || results[0] == nil || results[0].Value != "local-anthropic-key" {
		t.Fatalf("results[0] = %+v", results[0])
	}
	if results[1] == nil || results[1].SecretLocation.SecretType != coreplatform.SecretTypeModelsAddOn {
		t.Fatalf("results[1] = %+v", results[1])
	}
}

func TestHandlesAPIErrorsGracefully(t *testing.T) {
	isolateEnv(t)
	api := &fakeAPI{err: errors.New("Network error")}
	client := coreplatform.NewCLIPlatformClient(nil, api, strPtr("test-token"))
	results := client.ResolveFQSNs(context.Background(), []coreplatform.FQSN{fqsn("test", "model", "API_KEY")})
	if len(results) != 1 || results[0] != nil {
		t.Fatalf("results = %v", results)
	}
}

func TestDoesNotCallAPIWhenAllFoundLocally(t *testing.T) {
	isolateEnv(t)
	t.Setenv("SECRET_1", "value1")
	t.Setenv("SECRET_2", "value2")
	api := &fakeAPI{}
	client := coreplatform.NewCLIPlatformClient(nil, api, strPtr("test-token"))
	f1 := coreplatform.FQSN{SecretName: "SECRET_1"}
	f2 := coreplatform.FQSN{SecretName: "SECRET_2"}
	results := client.ResolveFQSNs(context.Background(), []coreplatform.FQSN{f1, f2})
	if api.calls != 0 {
		t.Fatalf("api calls = %d, want 0", api.calls)
	}
	if len(results) != 2 || results[0].Value != "value1" || results[1].Value != "value2" {
		t.Fatalf("results = %+v", results)
	}
}

func TestNotFoundResultsDropped(t *testing.T) {
	isolateEnv(t)
	f := fqsn("unknown", "model", "UNKNOWN_KEY")
	apiResult := &coreplatform.SecretResult{
		Found: false,
		FQSN:  f,
		SecretLocation: coreplatform.SecretLocation{
			SecretType: coreplatform.SecretTypeNotFound,
			SecretName: "UNKNOWN_KEY",
		},
	}
	api := &fakeAPI{results: []*coreplatform.SecretResult{apiResult}}
	client := coreplatform.NewCLIPlatformClient(nil, api, strPtr("test-token"))
	results := client.ResolveFQSNs(context.Background(), []coreplatform.FQSN{f})
	if len(results) != 1 || results[0] != nil {
		t.Fatalf("results = %v, want nil", results)
	}
}

func TestResolvesProcessEnvForFileBasedFQSN(t *testing.T) {
	isolateEnv(t)
	t.Setenv("ANTHROPIC_API_KEY", "my-local-api-key")
	api := &fakeAPI{}
	f := fqsn("", "", "ANTHROPIC_API_KEY")
	client := coreplatform.NewCLIPlatformClient(nil, api, strPtr("test-token"))
	results := client.ResolveFQSNs(context.Background(), []coreplatform.FQSN{f})
	if api.calls != 0 {
		t.Fatalf("api calls = %d, want 0", api.calls)
	}
	if len(results) != 1 || results[0] == nil || results[0].Value != "my-local-api-key" ||
		len(results[0].FQSN.PackageSlugs) != 1 || results[0].FQSN.PackageSlugs[0].OwnerSlug != "" {
		t.Fatalf("results = %+v", results)
	}
}

func TestFallsBackToAPIForFileBasedFQSN(t *testing.T) {
	isolateEnv(t)
	t.Setenv("OPENAI_API_KEY", "")
	f := fqsn("", "", "OPENAI_API_KEY")
	block := coreplatform.PackageSlug{OwnerSlug: "", PackageSlug: ""}
	apiResult := &coreplatform.SecretResult{
		Found: true,
		FQSN:  f,
		SecretLocation: coreplatform.SecretLocation{
			SecretType: coreplatform.SecretTypeModelsAddOn,
			BlockSlug:  &block,
			SecretName: "OPENAI_API_KEY",
		},
	}
	api := &fakeAPI{results: []*coreplatform.SecretResult{apiResult}}
	client := coreplatform.NewCLIPlatformClient(strPtr("org-123"), api, strPtr("test-token"))
	results := client.ResolveFQSNs(context.Background(), []coreplatform.FQSN{f})
	if api.calls != 1 || len(api.requests[0].FQSNS) != 1 {
		t.Fatalf("api requests = %+v", api.requests)
	}
	if len(results) != 1 || !reflect.DeepEqual(results[0], apiResult) {
		t.Fatalf("results = %+v", results)
	}
}

func TestReadsEnvFileFromGlobalDir(t *testing.T) {
	isolateEnv(t)
	globalDir := os.Getenv("TNT_GLOBAL_DIR")
	if err := os.WriteFile(filepath.Join(globalDir, ".env"), []byte("DOTENV_SECRET=from-file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOTENV_SECRET", "")
	api := &fakeAPI{}
	client := coreplatform.NewCLIPlatformClient(nil, api, strPtr("test-token"))
	results := client.ResolveFQSNs(context.Background(), []coreplatform.FQSN{{SecretName: "DOTENV_SECRET"}})
	if api.calls != 0 || len(results) != 1 || results[0] == nil || results[0].Value != "from-file" {
		t.Fatalf("results = %+v", results)
	}
}
