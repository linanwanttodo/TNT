// 配置加载不变量守护测试：加载器保持本地文件优先且拒绝 slug / 网络默认配置。
//
// 来源：extensions/cli/src/config/configLoadingDoc.test.ts
package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func readLoaderSource(t *testing.T) string {
	t.Helper()
	// test 运行在 internal/cli/config 目录；加载器位于 internal/core/config/loader.go。
	path := filepath.Join("..", "..", "core", "config", "loader.go")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read loader: %v", err)
	}
	return string(data)
}

func TestConfigLoadingDocAgreesWithLoader(t *testing.T) {
	loader := readLoaderSource(t)

	t.Run("loader exists with determineConfigSource", func(t *testing.T) {
		if len(loader) == 0 || !strings.Contains(loader, "determineConfigSource") {
			t.Fatal("loader must contain determineConfigSource")
		}
	})

	t.Run("no slug or network default left in loader", func(t *testing.T) {
		if regexp.MustCompile(`saved-uri|remote-default-config`).MatchString(loader) {
			t.Fatal("loader still mentions saved-uri or remote-default-config")
		}
		if regexp.MustCompile(`getAssistant\(`).MatchString(loader) {
			t.Fatal("loader must not call getAssistant")
		}
		if !strings.Contains(loader, `i18n.T("config.slugRemoved"`) {
			t.Fatal("loader must refuse slugs with config.slugRemoved")
		}
	})

	t.Run("documents model selection where code implements it", func(t *testing.T) {
		if !strings.Contains(loader, "readSelectedModelName") && !strings.Contains(loader, "ReadSelectedModelName") {
			t.Fatal("loader must read the selected model name")
		}
	})

	// TS 版本还校验 extensions/cli/spec/config-loading.md 与 useModelSelector/ModelService；
	// Go 仓库没有这份 CLI spec 页面（见 TNT-180 报告），这里只校验代码侧不变量。
}
