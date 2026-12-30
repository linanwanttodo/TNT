// Ollama 本地模型服务探测、启动与远程 manifest 信息读取。
//
// 来源：core/util/ollamaHelper.ts
package util

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ModelInfo 是 Ollama 远程模型的体积与摘要。
type ModelInfo struct {
	ID     string `json:"id"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

// IsOllamaInstalled 检测 ollama 命令是否在 PATH 中。
func IsOllamaInstalled() bool {
	_, err := exec.LookPath("ollama")
	return err == nil
}

// StartLocalOllama 按平台尝试启动 Ollama，失败时通过 toast 报错。
func StartLocalOllama(ctx context.Context, ide core.IDE) (any, error) {
	var startCommand string
	switch runtime.GOOS {
	case "darwin":
		startCommand = "open -a Ollama.app\n"
	case "windows":
		startCommand = "& \"ollama app.exe\"\n"
	default:
		executable, err := os.Executable()
		baseDir := "."
		if err == nil {
			baseDir = filepath.Dir(executable)
		}
		startScriptPath, err := filepath.Abs(filepath.Join(baseDir, "start_ollama.sh"))
		if err != nil {
			startScriptPath = filepath.Join(baseDir, "start_ollama.sh")
		}
		exists, err := ide.FileExists(ctx, "file:"+startScriptPath)
		if err != nil {
			return nil, err
		}
		if exists {
			startCommand = fmt.Sprintf("set -e && chmod +x %s && %s\n", startScriptPath, startScriptPath)
			fmt.Printf("Ollama Linux startup script at : %s\n", startScriptPath)
		} else {
			return ide.ShowToast(ctx, "error", fmt.Sprintf("Cannot start Ollama: could not find %s!", startScriptPath))
		}
	}
	if startCommand != "" {
		return nil, ide.RunCommand(ctx, startCommand, &core.TerminalOptions{
			ReuseTerminal: true,
			TerminalName:  "Start Ollama",
		})
	}
	return nil, nil
}

// GetRemoteModelInfo 读取 Ollama registry 的 manifest 并计算模型总体积与 sha256 摘要；
// 网络或解析失败返回 nil（只记录日志，不向调用方抛错）。
func GetRemoteModelInfo(ctx context.Context, modelID string) *ModelInfo {
	start := time.Now()
	parts := strings.SplitN(modelID, ":", 2)
	modelName := parts[0]
	tag := "latest"
	if len(parts) > 1 && parts[1] != "" {
		tag = parts[1]
	}
	url := fmt.Sprintf("https://registry.ollama.ai/v2/library/%s/manifests/%s", modelName, tag)

	requestCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, url, nil)
	if err != nil {
		fmt.Printf("Error fetching or parsing model info: %v\n", err)
		return nil
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Printf("Error fetching or parsing model info: %v\n", err)
		return nil
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		fmt.Printf("Error fetching or parsing model info: Failed to fetch the model page: %s\n", response.Status)
		fmt.Printf("Fetched remote information for %s in %d ms\n", modelID, time.Since(start).Milliseconds())
		return nil
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		fmt.Printf("Error fetching or parsing model info: %v\n", err)
		return nil
	}

	hash := sha256.Sum256(body)
	manifest := struct {
		Config struct {
			Size int64 `json:"size"`
		} `json:"config"`
		Layers []struct {
			Size int64 `json:"size"`
		} `json:"layers"`
	}{}
	if err := json.Unmarshal(body, &manifest); err != nil {
		fmt.Printf("Error fetching or parsing model info: %v\n", err)
		return nil
	}
	modelSize := manifest.Config.Size
	for _, layer := range manifest.Layers {
		modelSize += layer.Size
	}
	fmt.Printf("Fetched remote information for %s in %d ms\n", modelID, time.Since(start).Milliseconds())
	return &ModelInfo{
		ID:     modelID,
		Size:   modelSize,
		Digest: hex.EncodeToString(hash[:]),
	}
}
