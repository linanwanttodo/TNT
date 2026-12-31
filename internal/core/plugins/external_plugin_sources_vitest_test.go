// 测试外部插件来源适配器：目录 listing、官方目录缓存、去重与本地 ~/.claude 缓存读取。
//
// 来源：core/plugins/externalPluginSources.vitest.ts
package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func externalSourcesTestWriteJSON(t *testing.T, target string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestExternalPluginSourceAdapters(t *testing.T) {
	t.Run("converts a Claude directory listing into a github source", func(t *testing.T) {
		entry := EntryFromDirectoryListing(map[string]any{
			"name":    "Superpowers",
			"summary": "Core skills library",
			"release": map[string]any{"version": "6.4.2"},
			"source": map[string]any{
				"type": "directory",
				"repository": map[string]any{
					"url": "https://github.com/obra/superpowers",
				},
			},
		})
		if entry == nil {
			t.Fatalf("expected entry")
		}
		if entry.Name != "superpowers" || entry.DisplayName != "Superpowers" ||
			entry.Description != "Core skills library" || entry.Version != "6.4.2" ||
			entry.Source.Source != "github" || entry.Source.Repo != "obra/superpowers" {
			t.Fatalf("entry = %#v", entry)
		}
	})

	t.Run("rejects non-https and non-github sources", func(t *testing.T) {
		if entry := EntryFromDirectoryListing(map[string]any{
			"name": "local",
			"source": map[string]any{
				"repository": map[string]any{"url": "http://127.0.0.1/x/y"},
			},
		}); entry != nil {
			t.Fatalf("expected nil, got %#v", entry)
		}
		if entry := EntryFromDirectoryListing(map[string]any{
			"name": "ftp",
			"source": map[string]any{
				"repository": map[string]any{"url": "ftp://github.com/x/y"},
			},
		}); entry != nil {
			t.Fatalf("expected nil, got %#v", entry)
		}
	})

	t.Run("keeps an official catalogue entry with its icon", func(t *testing.T) {
		entry := EntryFromCatalogPlugin(map[string]any{
			"name":        "code-review",
			"description": "Reviews changes",
			"source":      map[string]any{"repo": "anthropics/claude-plugins-official"},
			"icon":        "review.png",
		}, "")
		if entry == nil {
			t.Fatalf("expected entry")
		}
		if entry.Name != "code-review" || entry.Icon != "review.png" || entry.PublisherType != "official" ||
			entry.Source.Source != "github" || entry.Source.Repo != "anthropics/claude-plugins-official" {
			t.Fatalf("entry = %#v", entry)
		}
	})

	t.Run("deduplicates by name and builds a shell catalogue", func(t *testing.T) {
		entries := UniqueEntries([]*MarketplacePluginEntry{
			EntryFromCatalogPlugin(map[string]any{"name": "a", "source": "https://github.com/x/a"}, ""),
			EntryFromCatalogPlugin(map[string]any{"name": "a", "source": "https://github.com/x/b"}, ""),
			EntryFromCatalogPlugin(map[string]any{"name": "b", "source": "https://github.com/x/b"}, ""),
		})
		if len(entries) != 2 || entries[0].Name != "a" || entries[1].Name != "b" {
			t.Fatalf("entries = %#v", entries)
		}
		catalog := ExternalSourceToCatalog(ExternalPluginSource{
			Name:          "claude-plugins-official",
			Description:   "official",
			Entries:       entries,
			PublisherType: "official",
		})
		if catalog == nil || catalog.Manifest == nil || len(catalog.Manifest.Plugins) != 2 {
			t.Fatalf("catalog = %#v", catalog)
		}
		if catalog.Record.InstallLocation != "claude-plugins-official" {
			t.Fatalf("installLocation = %q", catalog.Record.InstallLocation)
		}
	})

	t.Run("reads a local Claude cache layout into catalogues", func(t *testing.T) {
		root := t.TempDir()
		externalSourcesTestWriteJSON(t, filepath.Join(root, "plugin-catalog-cache.json"), map[string]any{
			"catalog": map[string]any{
				"plugins": map[string]any{
					"alpha": map[string]any{
						"name":        "alpha",
						"description": "official plugin",
						"source":      map[string]any{"repo": "anthropics/claude-plugins-official"},
					},
				},
			},
		})
		externalSourcesTestWriteJSON(t, filepath.Join(root, "plugin-directory-cache-v2.json"), map[string]any{
			"listings": []any{
				map[string]any{
					"name":    "Community Tool",
					"summary": "community plugin",
					"release": map[string]any{"version": "2.0.0"},
					"source": map[string]any{
						"type":       "directory",
						"repository": map[string]any{"url": "https://github.com/org/community-tool"},
					},
				},
			},
		})
		catalogs := ReadExternalCatalogs(root)
		names := make([]string, 0, len(catalogs))
		for _, catalog := range catalogs {
			names = append(names, catalog.Name)
		}
		if !containsString(names, "claude-plugins-official") || !containsString(names, "claude-plugin-directory") {
			t.Fatalf("names = %#v", names)
		}
		for _, catalog := range catalogs {
			if catalog.Name == "claude-plugin-directory" {
				if catalog.Manifest == nil || len(catalog.Manifest.Plugins) != 1 {
					t.Fatalf("directory catalog = %#v", catalog)
				}
				plugin := catalog.Manifest.Plugins[0]
				if plugin.Name != "community-tool" || plugin.Source.Source != "github" || plugin.Source.Repo != "org/community-tool" {
					t.Fatalf("plugin = %#v", plugin)
				}
			}
		}
	})
}
