// 来源：packages/config-yaml/src/interfaces/SecretResult.vitest.ts
package interfaces

import (
	"reflect"
	"testing"
)

func TestSecretLocationEncodeDecode(t *testing.T) {
	t.Run("organization secret location", func(t *testing.T) {
		location := SecretLocation{
			SecretType: SecretTypeOrganization,
			OrgSlug:    "test-org",
			SecretName: "secret1",
		}
		encoded, err := EncodeSecretLocation(location)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if encoded != "organization:test-org/secret1" {
			t.Fatalf("encoded = %q", encoded)
		}
		decoded, err := DecodeSecretLocation(encoded)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(decoded, location) {
			t.Fatalf("decoded = %#v", decoded)
		}
	})

	t.Run("package secret location", func(t *testing.T) {
		slug := PackageSlug{OwnerSlug: "test-org", PackageSlug: "test-package"}
		location := SecretLocation{
			SecretType:  SecretTypePackage,
			PackageSlug: &slug,
			SecretName:  "secret1",
		}
		encoded, err := EncodeSecretLocation(location)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if encoded != "package:test-org/test-package/secret1" {
			t.Fatalf("encoded = %q", encoded)
		}
		decoded, err := DecodeSecretLocation(encoded)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(decoded, location) {
			t.Fatalf("decoded = %#v", decoded)
		}
	})
}
