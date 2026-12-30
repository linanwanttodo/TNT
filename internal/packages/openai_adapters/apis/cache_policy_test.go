// 本文件：cache_policy.go 的单元测试（原 cachePolicy.test.ts 1:1 移植）。
package apis

import (
	"testing"
)

const (
	testMinute = int64(60 * 1000)
	testHour   = int64(60 * testMinute)
)

func TestParseCacheRetention(t *testing.T) {
	cases := []struct {
		raw  string
		want CacheRetention
	}{
		{"", CacheRetentionLong},
		{" SHORT ", CacheRetentionShort},
		{"none", CacheRetentionNone},
		{"nonsense", CacheRetentionLong},
	}
	for _, tc := range cases {
		if got := ParseCacheRetention(tc.raw); got != tc.want {
			t.Errorf("ParseCacheRetention(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestCacheRetentionFromEnv(t *testing.T) {
	t.Setenv(CacheRetentionEnv, "short")
	if got := CacheRetentionFromEnv(); got != CacheRetentionShort {
		t.Errorf("CacheRetentionFromEnv() = %q, want short", got)
	}
}

func TestParseCacheTtlMs(t *testing.T) {
	cases := []struct {
		name   string
		raw    any
		want   int64
		wantOK bool
	}{
		{"number ms", float64(3_600_000), testHour, true},
		{"string ms", "3600000", testHour, true},
		{"1h", "1h", testHour, true},
		{"30m", "30m", 30 * testMinute, true},
		{"90s", "90s", 90_000, true},
		{"1.5h", "1.5h", 90 * testMinute, true},
		{"empty", "", 0, false},
		{"nonsense", "soon", 0, false},
		{"zero", float64(0), 0, false},
		{"negative", float64(-5), 0, false},
	}
	for _, tc := range cases {
		got, ok := ParseCacheTtlMs(tc.raw)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("%s: ParseCacheTtlMs(%v) = (%d,%v), want (%d,%v)", tc.name, tc.raw, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestCacheTtlLabel(t *testing.T) {
	cases := []struct {
		ttl  int64
		want string
	}{
		{5 * testMinute, "5m"},
		{30 * testMinute, "30m"},
		{testHour, "1h"},
		{12 * testHour, "12h"},
	}
	for _, tc := range cases {
		if got := CacheTtlLabel(tc.ttl); got != tc.want {
			t.Errorf("CacheTtlLabel(%d) = %q, want %q", tc.ttl, got, tc.want)
		}
	}
}

func TestResolveCachePolicyAnthropicDefaults(t *testing.T) {
	p := ResolveCachePolicy("anthropic", "claude-sonnet", "", CachePolicyOptions{})
	if p.Mode != CacheModeExplicit || p.Retention != CacheRetentionLong || p.TtlMs != testHour ||
		p.RequestedTtlMs != testHour || p.MaxBreakpoints != 4 || !p.SupportsLongRetention {
		t.Fatalf("unexpected anthropic policy: %+v", p)
	}
	t.Setenv(CacheRetentionEnv, "short")
	if got := ResolveCachePolicy("anthropic", "claude-sonnet", "", CachePolicyOptions{}).TtlMs; got != 5*testMinute {
		t.Errorf("short retention ttl = %d, want 5m", got)
	}
}

func TestResolveCachePolicyClampsConfiguredTtl(t *testing.T) {
	t.Setenv(CacheTtlMsEnv, "1800000")
	if got := ResolveCachePolicy("anthropic", "claude-sonnet", "", CachePolicyOptions{}).TtlMs; got != 5*testMinute {
		t.Errorf("anthropic under one hour = %d, want 5m", got)
	}
	t.Setenv(CacheTtlEnv, "2h")
	t.Setenv(CacheTtlMsEnv, "")
	if got := ResolveCachePolicy("moonshot", "kimi-k3", "", CachePolicyOptions{}).TtlMs; got != testHour {
		t.Errorf("moonshot above max = %d, want 1h", got)
	}
	t.Setenv(CacheTtlEnv, "")
	if got := ResolveCachePolicy("dashscope", "qwen3-max", "", CachePolicyOptions{}).TtlMs; got != 5*testMinute {
		t.Errorf("dashscope = %d, want 5m", got)
	}
	if got := ResolveCachePolicy("zai", "glm-5", "", CachePolicyOptions{}).TtlMs; got != 5*testMinute {
		t.Errorf("zai = %d, want 5m", got)
	}
}

func TestResolveCachePolicyDeepSeek(t *testing.T) {
	p := ResolveCachePolicy("deepseek", "deepseek-reasoner", "", CachePolicyOptions{})
	if p.Mode != CacheModeImplicit || p.TtlMs != 24*testHour || p.MaxBreakpoints != 0 {
		t.Fatalf("unexpected deepseek policy: %+v", p)
	}
	t.Setenv(CacheTtlEnv, "5m")
	if got := ResolveCachePolicy("deepseek", "deepseek-chat", "", CachePolicyOptions{}).TtlMs; got != 24*testHour {
		t.Errorf("deepseek floor ttl = %d, want 24h", got)
	}
}

func TestResolveCachePolicyDeepSeekAnthropicEndpoint(t *testing.T) {
	p := ResolveCachePolicy("anthropic", "claude-sonnet", "https://api.deepseek.com/anthropic", CachePolicyOptions{})
	if p.Mode != CacheModeImplicit || p.TtlMs != 24*testHour {
		t.Fatalf("unexpected policy: %+v", p)
	}
}

func TestResolveCachePolicyOpenAI(t *testing.T) {
	explicit := ResolveCachePolicy("openai", "gpt-5.6-sol", "", CachePolicyOptions{})
	if explicit.Mode != CacheModeExplicit || explicit.TtlMs != 30*testMinute || explicit.MaxBreakpoints != 4 {
		t.Fatalf("unexpected explicit openai policy: %+v", explicit)
	}
	t.Setenv(CacheRetentionEnv, "long")
	if got := ResolveCachePolicy("openai", "gpt-6.1-sol", "", CachePolicyOptions{}).TtlMs; got != 12*testHour {
		t.Errorf("explicit long ttl = %d, want 12h", got)
	}
	t.Setenv(CacheRetentionEnv, "")
	t.Setenv(CacheTtlEnv, "12h")
	if got := ResolveCachePolicy("openai", "gpt-5.6-sol", "", CachePolicyOptions{}).TtlMs; got != 12*testHour {
		t.Errorf("configured 12h ttl = %d, want 12h", got)
	}
	t.Setenv(CacheTtlEnv, "1h")
	if got := ResolveCachePolicy("openai", "gpt-5.6-sol", "", CachePolicyOptions{}).TtlMs; got != 30*testMinute {
		t.Errorf("configured 1h ttl = %d, want 30m", got)
	}
	t.Setenv(CacheTtlEnv, "")
	implicit := ResolveCachePolicy("openai", "gpt-4o", "", CachePolicyOptions{})
	if implicit.Mode != CacheModeImplicit || implicit.MaxBreakpoints != 0 || implicit.TtlMs != 30*testMinute {
		t.Fatalf("unexpected implicit openai policy: %+v", implicit)
	}
}

func TestResolveCachePolicyMoonshotAndGemini(t *testing.T) {
	if got := ResolveCachePolicy("moonshot", "kimi-k3", "", CachePolicyOptions{}).TtlMs; got != testHour {
		t.Errorf("moonshot ttl = %d, want 1h", got)
	}
	t.Setenv(CacheRetentionEnv, "short")
	if got := ResolveCachePolicy("moonshot", "kimi-k3", "", CachePolicyOptions{}).TtlMs; got != 5*testMinute {
		t.Errorf("moonshot short ttl = %d, want 5m", got)
	}
	t.Setenv(CacheRetentionEnv, "")
	p := ResolveCachePolicy("gemini", "gemini-4-pro", "", CachePolicyOptions{})
	if p.Mode != CacheModeImplicit || p.TtlMs != testHour || p.MinTokens != 2048 {
		t.Fatalf("unexpected gemini policy: %+v", p)
	}
}

func TestResolveCachePolicyUnknownProvider(t *testing.T) {
	p := ResolveCachePolicy("acme", "acme-ultra-1", "", CachePolicyOptions{})
	if p.Mode != CacheModeImplicit || p.TtlMs != testHour {
		t.Fatalf("unexpected acme policy: %+v", p)
	}
	if got := ResolveCachePolicy("acme", "acme-ultra-1", "", CachePolicyOptions{TtlMs: 12 * testHour}).TtlMs; got != 12*testHour {
		t.Errorf("acme 12h option ttl = %d, want 12h", got)
	}
	if got := ResolveCachePolicy("anthropic", "claude-sonnet", "", CachePolicyOptions{Retention: CacheRetentionShort}).TtlMs; got != 5*testMinute {
		t.Errorf("anthropic short option ttl = %d, want 5m", got)
	}
}

func TestResolveCachePolicyNoCacheProviders(t *testing.T) {
	for _, provider := range []string{"ollama", "lmstudio", "vllm"} {
		if got := ResolveCachePolicy(provider, "local-model", "", CachePolicyOptions{}).Mode; got != CacheModeNone {
			t.Errorf("%s mode = %q, want none", provider, got)
		}
	}
}

func TestResolveCachePolicyRetentionNone(t *testing.T) {
	t.Setenv(CacheRetentionEnv, "none")
	for _, provider := range []string{"anthropic", "openai", "deepseek", "moonshot"} {
		p := ResolveCachePolicy(provider, "any-model", "", CachePolicyOptions{})
		if p.Mode != CacheModeNone || p.TtlMs != 0 || p.MaxBreakpoints != 0 {
			t.Errorf("%s policy = %+v, want none", provider, p)
		}
	}
}
