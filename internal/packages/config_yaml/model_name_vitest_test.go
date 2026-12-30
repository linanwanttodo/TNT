// 来源：packages/config-yaml/src/modelName.vitest.ts
package config_yaml

import (
	"reflect"
	"testing"
)

func TestParseProxyModelName(t *testing.T) {
	t.Run("basic model name", func(t *testing.T) {
		result, err := ParseProxyModelName("owner/package/provider/model")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := ProxyModelName{OwnerSlug: "owner", PackageSlug: "package", Provider: "provider", Model: "model"}
		if !reflect.DeepEqual(result, want) {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("model with slashes", func(t *testing.T) {
		result, err := ParseProxyModelName("owner/package/provider/model/with/slashes")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := ProxyModelName{OwnerSlug: "owner", PackageSlug: "package", Provider: "provider", Model: "model/with/slashes"}
		if !reflect.DeepEqual(result, want) {
			t.Fatalf("result = %#v", result)
		}
	})

	for _, input := range []string{"owner/package", "owner/package/provider", ""} {
		t.Run("invalid "+input, func(t *testing.T) {
			_, err := ParseProxyModelName(input)
			if err == nil || err.Error() != "Invalid model format" {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
