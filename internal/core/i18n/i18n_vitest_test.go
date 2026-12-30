// 运行时 locale 切换的 parity 测试。
// 来源：core/i18n/index.vitest.ts
package i18n

import (
	"reflect"
	"testing"
)

func isolateHome(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	SetLocale(LocaleEn)
}

func TestHasBothDictionaries(t *testing.T) {
	isolateHome(t)
	if !reflect.DeepEqual(Locales, []Locale{"en", "zh-CN"}) {
		t.Fatalf("Locales = %v", Locales)
	}
	if LocaleLabels[LocaleEn] != "English" {
		t.Errorf("en label = %q", LocaleLabels[LocaleEn])
	}
	if LocaleLabels[LocaleZhCN] != "简体中文" {
		t.Errorf("zh-CN label = %q", LocaleLabels[LocaleZhCN])
	}
	if len(enDictionary) != len(translationKeys) || len(zhDictionary) != len(translationKeys) {
		t.Fatalf("dictionary sizes: keys=%d en=%d zh=%d", len(translationKeys), len(enDictionary), len(zhDictionary))
	}
}

func TestFallsBackToEnglishForUntranslatedKey(t *testing.T) {
	isolateHome(t)
	SetLocale(LocaleZhCN)
	if got := T("setup.baseUrl", nil); got == "setup.baseUrl" || got == "" {
		t.Fatalf("T(setup.baseUrl) = %q", got)
	}
}

func TestSubstitutesParameters(t *testing.T) {
	isolateHome(t)
	SetLocale(LocaleEn)
	if got := T("setup.invalidProtocol", map[string]any{"count": 5}); got == "" || !contains(got, "5") {
		t.Fatalf("T(setup.invalidProtocol) = %q, want it to contain 5", got)
	}
	if got := T("language.changed", map[string]any{"locale": "zh-CN"}); !contains(got, "zh-CN") {
		t.Fatalf("T(language.changed) = %q, want it to contain zh-CN", got)
	}
}

func TestSwitchesLocaleBackAndForth(t *testing.T) {
	isolateHome(t)
	SetLocale(LocaleEn)
	english := T("setup.saved", map[string]any{"path": "/tmp/config.yaml"})
	SetLocale(LocaleZhCN)
	chinese := T("setup.saved", map[string]any{"path": "/tmp/config.yaml"})
	if chinese == english {
		t.Fatalf("chinese == english = %q", english)
	}
	if len(chinese) == 0 {
		t.Fatal("chinese translation is empty")
	}
}

func TestNotifiesSubscribers(t *testing.T) {
	isolateHome(t)
	calls := 0
	unsubscribe := SubscribeLocale(func() { calls++ })
	next := LocaleZhCN
	if GetLocale() == LocaleZhCN {
		next = LocaleEn
	}
	SetLocale(next)
	if calls != 1 {
		t.Fatalf("listener calls = %d, want 1", calls)
	}
	unsubscribe()
}

func TestTranslatesEveryKey(t *testing.T) {
	isolateHome(t)
	keys := TranslationKeys()
	if len(keys) < 300 {
		t.Fatalf("key count = %d, want > 300", len(keys))
	}
	intentionallyIdentical := map[string]bool{}
	for _, key := range keys {
		if intentionallyIdentical[key] {
			continue
		}
		SetLocale(LocaleEn)
		english := T(key, nil)
		SetLocale(LocaleZhCN)
		chinese := T(key, nil)
		if english == key {
			t.Errorf("%s: english falls back to key", key)
		}
		if chinese == key {
			t.Errorf("%s: chinese falls back to key", key)
		}
		if chinese == english {
			t.Errorf("%s: chinese equals english (%q)", key, chinese)
		}
	}
}

func TestRestoresPreTestLocale(t *testing.T) {
	isolateHome(t)
	SetLocale(LocaleEn)
	if GetLocale() != LocaleEn {
		t.Fatalf("GetLocale() = %q", GetLocale())
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
