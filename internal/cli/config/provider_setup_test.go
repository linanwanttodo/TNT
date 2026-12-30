// providerSetup 的等价测试：协议表、配置生成、模型列表拉取、交互流程与可用模型检查。
//
// 来源：extensions/cli/src/config/providerSetup.test.ts
package config

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func fixtureKey(label string) string { return "fixture-" + label + "-key" }

func TestProviderSetupConfigGeneration(t *testing.T) {
	base := ProviderSetup{
		Protocol: "openai-chat-completions",
		APIBase:  "https://api.openai.com/v1",
		APIKey:   fixtureKey("test"),
		Model:    "gpt-4.1",
	}

	t.Run("offers protocol families and common direct providers", func(t *testing.T) {
		ids := make([]string, len(PROTOCOLS))
		for i, protocol := range PROTOCOLS {
			ids[i] = protocol.ID
		}
		wantIDs := []string{
			"openai-chat-completions",
			"openai-responses",
			"anthropic-messages",
			"google-generative-ai",
			"openai-compatible",
			"deepseek-global-preset",
			"zhipu-global-preset",
			"zhipu-cn-preset",
			"moonshot-cn-preset",
			"qwen-cn-preset",
			"siliconflow-cn-preset",
			"minimax-global-preset",
			"minimax-cn-preset",
			"xiaomi-mimo-cn-preset",
			"openrouter-global-preset",
			"opencode-zen-preset",
			"opencode-go-preset",
			"groq-global-preset",
			"together-global-preset",
			"fireworks-global-preset",
			"mistral-global-preset",
			"nebius-global-preset",
			"step-cn-preset",
			"baichuan-cn-preset",
			"zero-one-cn-preset",
		}
		if !reflect.DeepEqual(ids, wantIDs) {
			t.Fatalf("protocol order mismatch:\n got %v\nwant %v", ids, wantIDs)
		}
		for _, protocol := range PROTOCOLS {
			if protocol.Label == "" {
				t.Fatalf("protocol %s missing label", protocol.ID)
			}
		}
		if MapProtocolToProvider("deepseek-global-preset", "") != "anthropic" {
			t.Fatal("DeepSeek should map to anthropic")
		}
		if MapProtocolToProvider("zhipu-global-preset", "") != "anthropic" {
			t.Fatal("Zhipu global should map to anthropic")
		}
		if MapProtocolToProvider("zhipu-cn-preset", "") != "openai" {
			t.Fatal("Zhipu CN should map to openai")
		}
		if MapProtocolToProvider("moonshot-cn-preset", "") != "moonshot" {
			t.Fatal("Moonshot should keep its adapter")
		}
		if MapProtocolToProvider("opencode-zen-preset", "") != "opencode" ||
			MapProtocolToProvider("opencode-go-preset", "") != "opencode" {
			t.Fatal("OpenCode presets should map to opencode")
		}
	})

	t.Run("writes the OpenCode presets without requiring a key for the free tier", func(t *testing.T) {
		free := BuildConfigYAML(ProviderSetup{
			Protocol: "opencode-zen-preset",
			APIBase:  "https://opencode.ai/zen/v1",
			APIKey:   "",
			Model:    "big-pickle",
		})
		if strings.Contains(free, "apiKey:") {
			t.Fatalf("free tier should not include apiKey: %s", free)
		}
		login := BuildConfigYAML(ProviderSetup{
			Protocol: "opencode-go-preset",
			APIBase:  "https://opencode.ai/zen/go/v1",
			APIKey:   "login-token",
			Model:    "kimi-k3",
		})
		if !strings.Contains(login, `apiKey: "login-token"`) {
			t.Fatalf("login token missing: %s", login)
		}
	})

	t.Run("keeps vendor presets region-qualified and free of duplicate endpoints", func(t *testing.T) {
		var vendors []ProtocolOption
		for _, protocol := range PROTOCOLS {
			if strings.HasSuffix(protocol.ID, "-preset") {
				vendors = append(vendors, protocol)
			}
		}
		endpoints := map[string]struct{}{}
		ids := map[string]struct{}{}
		for _, protocol := range vendors {
			endpoints[strings.TrimRight(protocol.DefaultAPIBase, "/")] = struct{}{}
			ids[protocol.ID] = struct{}{}
		}
		if len(endpoints) != len(vendors) || len(ids) != len(vendors) {
			t.Fatalf("duplicate vendor endpoints or ids")
		}
		var minimax, zhipu []string
		labelPattern := regexp.MustCompile(` \((?:CN|Global)\)$`)
		for _, protocol := range vendors {
			if strings.Contains(protocol.ID, "minimax") {
				minimax = append(minimax, protocol.Label)
			}
			if strings.Contains(protocol.ID, "zhipu") {
				zhipu = append(zhipu, protocol.Label)
			}
			if !strings.HasPrefix(protocol.ID, "opencode-") && !labelPattern.MatchString(protocol.Label) {
				t.Fatalf("preset %s label should be region-qualified: %q", protocol.ID, protocol.Label)
			}
		}
		if !reflect.DeepEqual(minimax, []string{"MiniMax (Global)", "MiniMax (CN)"}) ||
			!reflect.DeepEqual(zhipu, []string{"Zhipu GLM (Global)", "Zhipu GLM (CN)"}) {
			t.Fatalf("unexpected region labels: minimax=%v zhipu=%v", minimax, zhipu)
		}
	})

	t.Run("offers Ollama and local models as the fifth protocol", func(t *testing.T) {
		ollama := PROTOCOLS[4]
		if ollama.DefaultAPIBase != "http://localhost:11434/v1/" || ollama.ExampleModel != "llama3.2" {
			t.Fatalf("unexpected ollama protocol: %+v", ollama)
		}
	})

	t.Run("maps an OpenAI-compatible protocol to the openai adapter provider", func(t *testing.T) {
		if MapProtocolToProvider("openai-compatible", "") != "openai" {
			t.Fatal("expected openai")
		}
		setup := base
		setup.Protocol = "openai-compatible"
		if !strings.Contains(BuildConfigYAML(setup), "provider: openai") {
			t.Fatal("expected provider: openai")
		}
	})

	t.Run("maps protocol choices to their adapter providers", func(t *testing.T) {
		setup := base
		setup.Protocol = "anthropic-messages"
		if !strings.Contains(BuildConfigYAML(setup), "provider: anthropic") {
			t.Fatal("expected provider: anthropic")
		}
		setup.Protocol = "google-generative-ai"
		if !strings.Contains(BuildConfigYAML(setup), "provider: gemini") {
			t.Fatal("expected provider: gemini")
		}
	})

	t.Run("marks OpenAI Responses protocol explicitly", func(t *testing.T) {
		setup := base
		setup.Protocol = "openai-responses"
		if !strings.Contains(BuildConfigYAML(setup), "useResponsesApi: true") {
			t.Fatal("expected useResponsesApi: true")
		}
	})

	t.Run("uses OpenAI completions for the DeepSeek endpoint and default model", func(t *testing.T) {
		yaml := BuildConfigYAML(ProviderSetup{
			Protocol: "openai-compatible",
			APIBase:  "https://api.deepseek.com/v1",
			APIKey:   fixtureKey("deepseek"),
			Model:    "",
		})
		if !strings.Contains(yaml, "provider: deepseek") ||
			!strings.Contains(yaml, `apiBase: "https://api.deepseek.com/"`) ||
			!strings.Contains(yaml, `model: "deepseek-chat"`) {
			t.Fatalf("unexpected DeepSeek config:\n%s", yaml)
		}
	})

	t.Run("keeps the vendor's path when listing models", func(t *testing.T) {
		var requested []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requested = append(requested, r.URL.Path)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"m-1"}]}`))
		}))
		defer server.Close()

		ids, err := FetchModelIDs(context.Background(), FetchModelIDsOptions{
			APIBase:    server.URL + "/api/v1",
			APIKey:     "probe",
			ModelsPath: "/api/v1/models",
		})
		if err != nil || !reflect.DeepEqual(ids, []string{"m-1"}) || requested[0] != "/api/v1/models" {
			t.Fatalf("unexpected first listing: ids=%v err=%v requested=%v", ids, err, requested)
		}
		ids, err = FetchModelIDs(context.Background(), FetchModelIDsOptions{
			APIBase: server.URL + "/v1",
			APIKey:  "probe",
		})
		if err != nil || !reflect.DeepEqual(ids, []string{"m-1"}) || requested[1] != "/v1/models" {
			t.Fatalf("unexpected second listing: ids=%v err=%v requested=%v", ids, err, requested)
		}
		ids, err = FetchModelIDs(context.Background(), FetchModelIDsOptions{
			APIBase: server.URL + "/v1/",
			APIKey:  "probe",
		})
		if err != nil || !reflect.DeepEqual(ids, []string{"m-1"}) || requested[2] != "/v1/models" {
			t.Fatalf("unexpected third listing: ids=%v err=%v requested=%v", ids, err, requested)
		}
	})

	t.Run("falls back to x-api-key when Bearer is refused", func(t *testing.T) {
		var headerSets []map[string]string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			headers := map[string]string{
				"Authorization": r.Header.Get("Authorization"),
				"x-api-key":     r.Header.Get("x-api-key"),
			}
			headerSets = append(headerSets, headers)
			if len(headerSets) == 1 {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte("unauthorized"))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"m-2"}]}`))
		}))
		defer server.Close()

		ids, err := FetchModelIDs(context.Background(), FetchModelIDsOptions{
			APIBase: server.URL + "/v1",
			APIKey:  "probe",
		})
		if err != nil || !reflect.DeepEqual(ids, []string{"m-2"}) {
			t.Fatalf("unexpected fallback result: ids=%v err=%v", ids, err)
		}
		if headerSets[0]["Authorization"] != "Bearer probe" || headerSets[1]["x-api-key"] != "probe" {
			t.Fatalf("unexpected header sets: %+v", headerSets)
		}
	})

	t.Run("writes a minimal config without roles, completion options or dead keys", func(t *testing.T) {
		yaml := BuildConfigYAML(base)
		for _, expected := range []string{
			"name: TNT", "provider: openai", `model: "gpt-4.1"`,
			`apiBase: "https://api.openai.com/v1"`,
			`apiKey: "` + fixtureKey("test") + `"`,
		} {
			if !strings.Contains(yaml, expected) {
				t.Fatalf("missing %q in config:\n%s", expected, yaml)
			}
		}
		for _, forbidden := range []string{"version:", "schema:", "roles:", "defaultCompletionOptions:"} {
			if strings.Contains(yaml, forbidden) {
				t.Fatalf("unexpected %q in config:\n%s", forbidden, yaml)
			}
		}
	})

	t.Run("omits apiBase when the custom endpoint supplies its own URL", func(t *testing.T) {
		setup := base
		setup.APIBase = ""
		if strings.Contains(BuildConfigYAML(setup), "apiBase:") {
			t.Fatal("apiBase should be omitted")
		}
	})

	t.Run("escapes quotes and backslashes in user-provided values", func(t *testing.T) {
		yaml := BuildConfigYAML(ProviderSetup{
			Protocol: "openai-compatible",
			APIBase:  "",
			APIKey:   `secret\key"quote`,
			Model:    `model"name\with\slashes`,
		})
		if !strings.Contains(yaml, `model: "model\"name\\with\\slashes"`) {
			t.Fatalf("escaping wrong:\n%s", yaml)
		}
	})

	t.Run("every protocol option has the fields the flow needs", func(t *testing.T) {
		for _, protocol := range PROTOCOLS {
			if protocol.ID == "" || protocol.Label == "" {
				t.Fatalf("protocol missing id/label: %+v", protocol)
			}
			if protocol.ContextLength <= 0 {
				t.Fatalf("protocol %s context length invalid", protocol.ID)
			}
			if protocol.MaxTokens != nil && *protocol.MaxTokens <= 0 {
				t.Fatalf("protocol %s max tokens invalid", protocol.ID)
			}
		}
	})
}

func TestInteractiveProviderSetupFlow(t *testing.T) {
	withAnswers := func(t *testing.T, answers []string) (*int, func()) {
		t.Helper()
		previous := questionFunc
		count := 0
		questionFunc = func(prompt string) (string, error) {
			index := count
			count++
			if index >= len(answers) {
				return "", nil
			}
			return answers[index], nil
		}
		return &count, func() { questionFunc = previous }
	}

	t.Run("walks protocol -> url -> key -> model", func(t *testing.T) {
		count, restore := withAnswers(t, []string{
			"5",
			"http://localhost:8000/v1",
			fixtureKey("local"),
			"qwen2.5-coder",
		})
		defer restore()
		setup, err := RunProviderSetup()
		if err != nil {
			t.Fatal(err)
		}
		want := ProviderSetup{
			Protocol: "openai-compatible",
			APIBase:  "http://localhost:8000/v1",
			APIKey:   fixtureKey("local"),
			Model:    "qwen2.5-coder",
		}
		if setup != want {
			t.Fatalf("want %+v, got %+v", want, setup)
		}
		if *count != 4 {
			t.Fatalf("expected 4 questions, got %d", *count)
		}
	})

	t.Run("falls back to protocol default URL and model when left blank", func(t *testing.T) {
		_, restore := withAnswers(t, []string{
			"3",
			"",
			fixtureKey("anthropic"),
			"",
		})
		defer restore()
		setup, err := RunProviderSetup()
		if err != nil {
			t.Fatal(err)
		}
		if setup.Protocol != "anthropic-messages" || setup.APIBase != "https://api.anthropic.com/v1" ||
			setup.Model != "claude-sonnet-4-5" {
			t.Fatalf("unexpected setup: %+v", setup)
		}
	})

	t.Run("re-asks until a non-empty API key is given", func(t *testing.T) {
		count, restore := withAnswers(t, []string{
			"1",
			"",
			"   ",
			fixtureKey("real"),
			"gpt-4.1",
		})
		defer restore()
		setup, err := RunProviderSetup()
		if err != nil {
			t.Fatal(err)
		}
		if setup.APIKey != fixtureKey("real") {
			t.Fatalf("unexpected key: %q", setup.APIKey)
		}
		if *count != 5 {
			t.Fatalf("expected 5 questions, got %d", *count)
		}
	})

	t.Run("rejects an out-of-range protocol number", func(t *testing.T) {
		_, restore := withAnswers(t, []string{"99"})
		defer restore()
		if _, err := RunProviderSetup(); err == nil {
			t.Fatal("expected an error for out-of-range protocol")
		}
	})
}

func TestCheckHasAcceptableModel(t *testing.T) {
	write := func(t *testing.T, dir, content string) string {
		t.Helper()
		file := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}

	t.Run("no file is no model", func(t *testing.T) {
		if CheckHasAcceptableModel(filepath.Join(t.TempDir(), "missing.yaml")) {
			t.Fatal("missing file should have no model")
		}
	})

	t.Run("a commented example does not count", func(t *testing.T) {
		file := write(t, t.TempDir(), "# provider: openai\nname: TNT\n")
		if CheckHasAcceptableModel(file) {
			t.Fatal("commented example should not count")
		}
	})

	t.Run("an entry without a provider does not count", func(t *testing.T) {
		file := write(t, t.TempDir(), "name: TNT\nmodels:\n  - name: gpt-4o\n")
		if CheckHasAcceptableModel(file) {
			t.Fatal("entry without provider should not count")
		}
	})

	t.Run("a declared provider counts", func(t *testing.T) {
		file := write(t, t.TempDir(), "name: TNT\nmodels:\n  - name: gpt-4o\n    provider: openai\n")
		if !CheckHasAcceptableModel(file) {
			t.Fatal("entry with provider should count")
		}
	})
}

func TestFetchModelIDsErrorWhenAllAttemptsFail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("unauthorized"))
	}))
	defer server.Close()
	_, err := FetchModelIDs(context.Background(), FetchModelIDsOptions{
		APIBase: server.URL + "/v1",
		APIKey:  "bad",
	})
	if err == nil || !strings.Contains(err.Error(), "Could not list models at") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestFetchModelIDsEmptyResponseIsNotANetworkFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := json.Marshal(map[string]any{"data": []any{}})
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	ids, err := FetchModelIDs(context.Background(), FetchModelIDsOptions{
		APIBase: server.URL + "/v1",
		APIKey:  "ok",
	})
	if err != nil || len(ids) != 0 {
		t.Fatalf("expected empty list, got ids=%v err=%v", ids, err)
	}
}
