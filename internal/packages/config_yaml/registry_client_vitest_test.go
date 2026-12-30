// RegistryClient 的移植测试：文件预读内容、file:// URL、绝对/相对路径与 rootPath 回退。
//
// 来源：packages/config-yaml/src/registryClient.vitest.ts
package config_yaml

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
)

func TestRegistryClientConstructor(t *testing.T) {
	client := NewRegistryClient(RegistryClientOptions{})
	if client == nil {
		t.Fatal("client should be defined")
	}
	rooted := NewRegistryClient(RegistryClientOptions{RootPath: "/test-path"})
	if rooted.rootPath != "/test-path" {
		t.Fatalf("rootPath=%q want /test-path", rooted.rootPath)
	}
}

func TestRegistryClientGetContent(t *testing.T) {
	tempDir := t.TempDir()
	testFilePath := filepath.Join(tempDir, "test-file.yaml")
	if err := os.WriteFile(testFilePath, []byte("file content"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("reads file uriType from path", func(t *testing.T) {
		client := NewRegistryClient(RegistryClientOptions{})
		got, err := client.GetContent(interfaces.PackageIdentifier{
			URIType: interfaces.URITypeFile,
			FileURI: testFilePath,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got != "file content" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("throws for slug uriType", func(t *testing.T) {
		client := NewRegistryClient(RegistryClientOptions{})
		_, err := client.GetContent(interfaces.PackageIdentifier{
			URIType:  interfaces.URITypeSlug,
			FullSlug: interfaces.FullSlug{OwnerSlug: "owner", PackageSlug: "package", VersionSlug: "1.0.0"},
		})
		if err == nil || err.Error() != "Slug-based package resolution is not supported" {
			t.Fatalf("err=%v", err)
		}
	})

	t.Run("throws for unknown uriType", func(t *testing.T) {
		client := NewRegistryClient(RegistryClientOptions{})
		_, err := client.GetContent(interfaces.PackageIdentifier{URIType: "unknown"})
		if err == nil || err.Error() != "Unknown package identifier type: unknown" {
			t.Fatalf("err=%v", err)
		}
	})

	t.Run("returns pre-read content without touching fs", func(t *testing.T) {
		client := NewRegistryClient(RegistryClientOptions{})
		content := "pre-read yaml content"
		got, err := client.GetContent(interfaces.PackageIdentifier{
			URIType: interfaces.URITypeFile,
			FileURI: "/nonexistent/path.yaml",
			Content: &content,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got != content {
			t.Fatalf("got %q", got)
		}
	})
}

func TestRegistryClientGetContentFromFilePath(t *testing.T) {
	tempDir := t.TempDir()
	absoluteFilePath := filepath.Join(tempDir, "absolute-path.yaml")
	if err := os.WriteFile(absoluteFilePath, []byte("absolute file content"), 0o644); err != nil {
		t.Fatal(err)
	}
	urlFilePath := filepath.Join(tempDir, "file-url-path.yaml")
	if err := os.WriteFile(urlFilePath, []byte("file:// file content"), 0o644); err != nil {
		t.Fatal(err)
	}
	fileURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(urlFilePath)}).String()

	subDir := filepath.Join(tempDir, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	relativeFilePath := filepath.Join("sub", "relative-path.yaml")
	if err := os.WriteFile(filepath.Join(tempDir, relativeFilePath), []byte("relative file content"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("reads absolute path directly", func(t *testing.T) {
		client := NewRegistryClient(RegistryClientOptions{})
		got, err := client.getContentFromFilePath(absoluteFilePath)
		if err != nil {
			t.Fatal(err)
		}
		if got != "absolute file content" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("reads local file url directly", func(t *testing.T) {
		client := NewRegistryClient(RegistryClientOptions{})
		got, err := client.getContentFromFilePath(fileURL)
		if err != nil {
			t.Fatal(err)
		}
		if got != "file:// file content" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("uses rootPath for relative paths", func(t *testing.T) {
		client := NewRegistryClient(RegistryClientOptions{RootPath: tempDir})
		got, err := client.getContentFromFilePath(relativeFilePath)
		if err != nil {
			t.Fatal(err)
		}
		if got != "relative file content" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("throws for relative path without rootPath", func(t *testing.T) {
		client := NewRegistryClient(RegistryClientOptions{})
		_, err := client.getContentFromFilePath("relative/path.yaml")
		if err == nil || err.Error() != "No rootPath provided for relative file path" {
			t.Fatalf("err=%v", err)
		}
	})

	t.Run("rejects path escaping rootPath", func(t *testing.T) {
		client := NewRegistryClient(RegistryClientOptions{RootPath: tempDir})
		_, err := client.getContentFromFilePath(filepath.Join("..", "escape.yaml"))
		if err == nil || !strings.Contains(err.Error(), "Package file path escapes the registry root") {
			t.Fatalf("err=%v", err)
		}
	})
}
