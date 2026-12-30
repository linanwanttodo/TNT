// 来源：packages/config-yaml/src/load/merge.vitest.ts
package load

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func f64(v float64) *float64 { return &v }
func boolp(v bool) *bool     { return &v }
func strp(v string) *string  { return &v }

func TestMergeConfigYamlRequestOptions(t *testing.T) {
	t.Run("both undefined", func(t *testing.T) {
		if result := MergeConfigYamlRequestOptions(nil, nil); result != nil {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("base undefined returns global", func(t *testing.T) {
		global := &schemas.RequestOptions{
			Timeout:   f64(5000),
			VerifySsl: boolp(true),
			Headers:   map[string]string{"Authorization": "Bearer token"},
		}
		result := MergeConfigYamlRequestOptions(nil, global)
		if !reflect.DeepEqual(result, global) {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("global undefined returns base", func(t *testing.T) {
		base := &schemas.RequestOptions{
			Timeout:   f64(3000),
			VerifySsl: boolp(false),
			Headers:   map[string]string{"X-Custom": "value"},
		}
		result := MergeConfigYamlRequestOptions(base, nil)
		if !reflect.DeepEqual(result, base) {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("merges headers", func(t *testing.T) {
		base := &schemas.RequestOptions{Headers: map[string]string{"X-Base": "base-value", "X-Common": "base-common"}}
		global := &schemas.RequestOptions{Headers: map[string]string{"X-Global": "global-value", "X-Common": "global-common"}}
		result := MergeConfigYamlRequestOptions(base, global)
		want := map[string]string{
			"X-Global": "global-value",
			"X-Common": "base-common",
			"X-Base":   "base-value",
		}
		if !reflect.DeepEqual(result.Headers, want) {
			t.Fatalf("headers = %#v", result.Headers)
		}
	})

	t.Run("base overrides simple values", func(t *testing.T) {
		base := &schemas.RequestOptions{
			Timeout:   f64(3000),
			VerifySsl: boolp(false),
			Proxy:     strp("http://base-proxy.com"),
		}
		global := &schemas.RequestOptions{
			Timeout:      f64(5000),
			VerifySsl:    boolp(true),
			Proxy:        strp("http://global-proxy.com"),
			CABundlePath: "/path/to/ca",
		}
		result := MergeConfigYamlRequestOptions(base, global)
		if *result.Timeout != 3000 || *result.VerifySsl != false || *result.Proxy != "http://base-proxy.com" || result.CABundlePath != "/path/to/ca" || result.Headers != nil {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("noProxy base overrides", func(t *testing.T) {
		base := &schemas.RequestOptions{NoProxy: []string{"localhost", "127.0.0.1"}}
		global := &schemas.RequestOptions{NoProxy: []string{"192.168.1.1", "example.com"}}
		result := MergeConfigYamlRequestOptions(base, global)
		if !reflect.DeepEqual(result.NoProxy, []string{"localhost", "127.0.0.1"}) {
			t.Fatalf("noProxy = %#v", result.NoProxy)
		}
	})

	t.Run("extraBodyProperties base overrides", func(t *testing.T) {
		base := &schemas.RequestOptions{ExtraBodyProperties: map[string]any{"baseProp": "baseValue", "common": "base"}}
		global := &schemas.RequestOptions{ExtraBodyProperties: map[string]any{"globalProp": "globalValue", "common": "global"}}
		result := MergeConfigYamlRequestOptions(base, global)
		want := map[string]any{"baseProp": "baseValue", "common": "base"}
		if !reflect.DeepEqual(result.ExtraBodyProperties, want) {
			t.Fatalf("extraBodyProperties = %#v", result.ExtraBodyProperties)
		}
	})

	t.Run("clientCertificate base overrides", func(t *testing.T) {
		base := &schemas.RequestOptions{ClientCertificate: &schemas.ClientCertificateOptions{Cert: "base-cert", Key: "base-key", Passphrase: strp("base-pass")}}
		global := &schemas.RequestOptions{ClientCertificate: &schemas.ClientCertificateOptions{Cert: "global-cert", Key: "global-key"}}
		result := MergeConfigYamlRequestOptions(base, global)
		want := &schemas.ClientCertificateOptions{Cert: "base-cert", Key: "base-key", Passphrase: strp("base-pass")}
		if !reflect.DeepEqual(result.ClientCertificate, want) {
			t.Fatalf("clientCertificate = %#v", result.ClientCertificate)
		}
	})

	t.Run("empty headers yield nil", func(t *testing.T) {
		base := &schemas.RequestOptions{Headers: map[string]string{}, Timeout: f64(1000)}
		global := &schemas.RequestOptions{Headers: map[string]string{}, VerifySsl: boolp(true)}
		result := MergeConfigYamlRequestOptions(base, global)
		if result.Headers != nil || *result.Timeout != 1000 || *result.VerifySsl != true {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("caBundlePath string", func(t *testing.T) {
		base := &schemas.RequestOptions{CABundlePath: "/base/ca.pem"}
		global := &schemas.RequestOptions{CABundlePath: "/global/ca.pem"}
		result := MergeConfigYamlRequestOptions(base, global)
		if result.CABundlePath != "/base/ca.pem" {
			t.Fatalf("caBundlePath = %#v", result.CABundlePath)
		}
	})

	t.Run("caBundlePath array", func(t *testing.T) {
		base := &schemas.RequestOptions{CABundlePath: []any{"/base/ca1.pem", "/base/ca2.pem"}}
		global := &schemas.RequestOptions{CABundlePath: []any{"/global/ca.pem"}}
		result := MergeConfigYamlRequestOptions(base, global)
		if !reflect.DeepEqual(result.CABundlePath, []any{"/base/ca1.pem", "/base/ca2.pem"}) {
			t.Fatalf("caBundlePath = %#v", result.CABundlePath)
		}
	})

	t.Run("preserves fields from both", func(t *testing.T) {
		base := &schemas.RequestOptions{Timeout: f64(3000), Headers: map[string]string{"X-Base": "value"}, NoProxy: []string{"localhost"}}
		global := &schemas.RequestOptions{VerifySsl: boolp(true), Proxy: strp("http://proxy.com"), CABundlePath: "/ca.pem"}
		result := MergeConfigYamlRequestOptions(base, global)
		if *result.Timeout != 3000 || *result.VerifySsl != true || *result.Proxy != "http://proxy.com" || result.CABundlePath != "/ca.pem" || !reflect.DeepEqual(result.Headers, map[string]string{"X-Base": "value"}) || !reflect.DeepEqual(result.NoProxy, []string{"localhost"}) {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("complex header merging", func(t *testing.T) {
		base := &schemas.RequestOptions{Headers: map[string]string{
			"Authorization":   "Bearer base-token",
			"X-Custom-Header": "base-custom",
			"Content-Type":    "application/json",
		}}
		global := &schemas.RequestOptions{Headers: map[string]string{
			"Authorization":   "Bearer global-token",
			"X-Global-Header": "global-value",
			"Accept-Language": "en-US",
		}}
		result := MergeConfigYamlRequestOptions(base, global)
		want := map[string]string{
			"Authorization":   "Bearer base-token",
			"X-Global-Header": "global-value",
			"Accept-Language": "en-US",
			"X-Custom-Header": "base-custom",
			"Content-Type":    "application/json",
		}
		if !reflect.DeepEqual(result.Headers, want) {
			t.Fatalf("headers = %#v", result.Headers)
		}
	})

	t.Run("all possible fields", func(t *testing.T) {
		base := &schemas.RequestOptions{
			Timeout:             f64(1000),
			VerifySsl:           boolp(false),
			CABundlePath:        []any{"/base/ca.pem"},
			Proxy:               strp("http://base-proxy.com"),
			Headers:             map[string]string{"X-Base": "base"},
			ExtraBodyProperties: map[string]any{"baseProp": true},
			NoProxy:             []string{"base.local"},
			ClientCertificate:   &schemas.ClientCertificateOptions{Cert: "base-cert", Key: "base-key"},
		}
		global := &schemas.RequestOptions{
			Timeout:             f64(2000),
			VerifySsl:           boolp(true),
			CABundlePath:        []any{"/global/ca.pem"},
			Proxy:               strp("http://global-proxy.com"),
			Headers:             map[string]string{"X-Global": "global"},
			ExtraBodyProperties: map[string]any{"globalProp": false},
			NoProxy:             []string{"global.local"},
			ClientCertificate:   &schemas.ClientCertificateOptions{Cert: "global-cert", Key: "global-key"},
		}
		result := MergeConfigYamlRequestOptions(base, global)
		if *result.Timeout != 1000 || *result.VerifySsl != false ||
			!reflect.DeepEqual(result.CABundlePath, []any{"/base/ca.pem"}) ||
			*result.Proxy != "http://base-proxy.com" ||
			!reflect.DeepEqual(result.Headers, map[string]string{"X-Global": "global", "X-Base": "base"}) ||
			!reflect.DeepEqual(result.ExtraBodyProperties, map[string]any{"baseProp": true}) ||
			!reflect.DeepEqual(result.NoProxy, []string{"base.local"}) ||
			!reflect.DeepEqual(result.ClientCertificate, &schemas.ClientCertificateOptions{Cert: "base-cert", Key: "base-key"}) {
			t.Fatalf("result = %#v", result)
		}
	})
}
