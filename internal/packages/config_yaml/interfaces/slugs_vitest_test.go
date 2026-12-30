// 来源：packages/config-yaml/src/interfaces/slugs.vitest.ts
package interfaces

import (
	"reflect"
	"testing"
)

func TestEncodeDecodePackageSlug(t *testing.T) {
	slug := PackageSlug{OwnerSlug: "test-owner", PackageSlug: "test-package"}
	encoded := EncodePackageSlug(slug)
	if encoded != "test-owner/test-package" {
		t.Fatalf("encoded = %q", encoded)
	}
	if decoded := DecodePackageSlug(encoded); !reflect.DeepEqual(decoded, slug) {
		t.Fatalf("decoded = %#v", decoded)
	}
}

func TestEncodeDecodeFullSlug(t *testing.T) {
	slug := FullSlug{OwnerSlug: "test-owner", PackageSlug: "test-package", VersionSlug: "1.0.0"}
	encoded := EncodeFullSlug(slug)
	if encoded != "test-owner/test-package@1.0.0" {
		t.Fatalf("encoded = %q", encoded)
	}
	if decoded := DecodeFullSlug(encoded); !reflect.DeepEqual(decoded, slug) {
		t.Fatalf("decoded = %#v", decoded)
	}
}

func TestDecodeFullSlugDefaultsToLatest(t *testing.T) {
	decoded := DecodeFullSlug("test-owner/test-package")
	if decoded.VersionSlug != string(VirtualTagsLatest) {
		t.Fatalf("versionSlug = %q", decoded.VersionSlug)
	}
}

func TestEncodeDecodeFQSN(t *testing.T) {
	cases := []struct {
		name  string
		fqsn  FQSN
		value string
	}{
		{
			name: "single package",
			fqsn: FQSN{
				PackageSlugs: []PackageSlug{{OwnerSlug: "test-owner", PackageSlug: "test-package"}},
				SecretName:   "test-secret",
			},
			value: "test-owner/test-package/test-secret",
		},
		{
			name: "multiple packages",
			fqsn: FQSN{
				PackageSlugs: []PackageSlug{
					{OwnerSlug: "owner1", PackageSlug: "package1"},
					{OwnerSlug: "owner2", PackageSlug: "package2"},
				},
				SecretName: "test-secret",
			},
			value: "owner1/package1/owner2/package2/test-secret",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if encoded := EncodeFQSN(tc.fqsn); encoded != tc.value {
				t.Fatalf("encoded = %q", encoded)
			}
			decoded, err := DecodeFQSN(tc.value)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(decoded, tc.fqsn) {
				t.Fatalf("decoded = %#v", decoded)
			}
		})
	}
}

func TestDecodeFQSNInvalidFormat(t *testing.T) {
	_, err := DecodeFQSN("owner1/package1/owner2/test-secret")
	if err == nil || err.Error() != "Invalid FQSN format: package slug must have two parts" {
		t.Fatalf("err = %v", err)
	}
}

func TestPackageIdentifierEncodeDecode(t *testing.T) {
	t.Run("slug with version", func(t *testing.T) {
		id := SlugPackageIdentifier("test-owner", "test-package", "2.1.0")
		encoded, err := EncodePackageIdentifier(id)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if encoded != "test-owner/test-package@2.1.0" {
			t.Fatalf("encoded = %q", encoded)
		}
		decoded := DecodePackageIdentifier(encoded)
		if !reflect.DeepEqual(decoded, id) {
			t.Fatalf("decoded = %#v", decoded)
		}
	})

	t.Run("slug without version", func(t *testing.T) {
		decoded := DecodePackageIdentifier("test-owner/test-package")
		want := SlugPackageIdentifier("test-owner", "test-package", string(VirtualTagsLatest))
		if !reflect.DeepEqual(decoded, want) {
			t.Fatalf("decoded = %#v", decoded)
		}
	})

	t.Run("relative file path", func(t *testing.T) {
		id := FilePackageIdentifier("./path/to/package.yaml")
		encoded, err := EncodePackageIdentifier(id)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if encoded != "./path/to/package.yaml" {
			t.Fatalf("encoded = %q", encoded)
		}
		if decoded := DecodePackageIdentifier(encoded); !reflect.DeepEqual(decoded, id) {
			t.Fatalf("decoded = %#v", decoded)
		}
	})

	t.Run("absolute file path", func(t *testing.T) {
		id := FilePackageIdentifier("/absolute/path/to/package.yaml")
		encoded, err := EncodePackageIdentifier(id)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if encoded != "/absolute/path/to/package.yaml" {
			t.Fatalf("encoded = %q", encoded)
		}
		if decoded := DecodePackageIdentifier(encoded); !reflect.DeepEqual(decoded, id) {
			t.Fatalf("decoded = %#v", decoded)
		}
	})

	t.Run("file:// protocol", func(t *testing.T) {
		decoded := DecodePackageIdentifier("file:///path/to/package.yaml")
		want := FilePackageIdentifier("/path/to/package.yaml")
		if !reflect.DeepEqual(decoded, want) {
			t.Fatalf("decoded = %#v", decoded)
		}
	})

	t.Run("unknown uri type", func(t *testing.T) {
		_, err := EncodePackageIdentifier(PackageIdentifier{URIType: "invalid"})
		if err == nil || err.Error() != "Unknown URI type: invalid" {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("expands leading tilde when HOME available", func(t *testing.T) {
		t.Setenv("HOME", "/tmp/test-home")
		t.Setenv("USERPROFILE", "")
		decoded := DecodePackageIdentifier("~/package.yaml")
		want := FilePackageIdentifier("/tmp/test-home/package.yaml")
		if !reflect.DeepEqual(decoded, want) {
			t.Fatalf("decoded = %#v", decoded)
		}
	})

	t.Run("leaves leading tilde when no home directory", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		decoded := DecodePackageIdentifier("~/package.yaml")
		want := FilePackageIdentifier("~/package.yaml")
		if !reflect.DeepEqual(decoded, want) {
			t.Fatalf("decoded = %#v", decoded)
		}
	})
}
