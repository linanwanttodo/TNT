// 文件用途：Docker Model Runner provider（OpenAI 兼容端点 + 模型安装/列表，启动时确保 Model Runner 打开）。
// 来源：core/llm/llms/Docker.ts
package llms

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

var dockerModelMap = map[string]string{
	"llama3.3-70b":                     "ai/llama3.3:70B-Q4_K_M",
	"smollm2-360M-F4":                  "ai/smollm2:360M-Q4_K_M",
	"smollm2-360M-F16":                 "ai/ai/smollm2:360M-F16",
	"qwen2.5-7B-F16":                   "ai/qwen2.5:7B-F16",
	"qwen2.5-7B-F4":                    "ai/qwen2.5:7B-Q4_K_M",
	"phi4-14B-F16":                     "ai/phi4:14B-F16",
	"phi4-14B-F4":                      "ai/phi4:14B-Q4_K_M",
	"mistral-7B-F16":                   "ai/mistral:7B-F16",
	"mistral-7B-F4":                    "ai/mistral:7B-Q4_K_M",
	"mistral-nemo-12B":                 "ai/mistral-nemo:12B-Q4_K_M",
	"gemma3-4B-F16":                    "ai/gemma3:4B-F16",
	"gemma3-4B-F4":                     "ai/gemma3:4B-Q4_K_M",
	"llama3.2-3B-F16":                  "ai/llama3.2:3B-F16",
	"llama3.2-3B-F4":                   "ai/llama3.2:3B-Q4_K_M",
	"llama3.2-1B-F16":                  "ai/llama3.2:1B-F16",
	"llama3.2-1B-F8":                   "ai/llama3.2:1B-Q8_0",
	"qwq-32B-F16":                      "ai/qwq:32B-F16",
	"qwq-32B-F4":                       "ai/qwq:32B-Q4_K_M",
	"deepseek-r1-distill-llama-70B-F4": "ai/deepseek-r1-distill-llama:70B-Q4_K_M",
	"deepseek-r1-distill-llama-8B-F16": "ai/deepseek-r1-distill-llama:8B-F16",
	"deepseek-r1-distill-llama-8B-Q4":  "ai/deepseek-r1-distill-llama:8B-Q4_K_M",
}

var (
	dockerModelsBeingInstalled      = map[string]bool{}
	dockerModelsBeingInstalledMutex sync.Mutex
)

// Docker 是 Docker Model Runner provider，同时实现模型安装器能力。
type Docker struct {
	*OpenAI
}

// NewDocker 构造 Docker provider。
func NewDocker(options core.LLMOptions) *Docker {
	defaults := core.LLMOptions{
		APIBase: "http://localhost:12434/engines/v1/",
		Model:   "gemma3-4B-F4",
	}
	o := NewOpenAIWithDefaults("docker", defaults, options)
	// 该协议不是 OpenAI 兼容面，openai-adapters 没有适配器，不能声称可委托。
	o.UseOpenAIAdapterFor = []string{}
	if mapped, ok := dockerModelMap[o.Model]; ok {
		o.Model = mapped
	}
	d := &Docker{OpenAI: o}
	o.ListModelsFn = func(self *OpenAI, ctx context.Context) ([]string, error) {
		stdout, _, err := executeDockerCommand(ctx, []string{"model", "ls", "--format", "{{.Repository}}/{{.Tag}}"})
		if err != nil {
			fmt.Println("Failed to list Docker models:", err)
			fallback := make([]string, 0, len(dockerModelMap))
			for _, v := range dockerModelMap {
				fallback = append(fallback, v)
			}
			return fallback, nil
		}
		lines := strings.Split(stdout, "\n")
		models := make([]string, 0, len(lines))
		for _, line := range lines {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				models = append(models, trimmed)
			}
		}
		return models, nil
	}
	// 构造期异步确保 Model Runner 已启用，失败忽略（与 TS 一致）。
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if isDockerPortBound(ctx, 12434) {
			return
		}
		fmt.Println("Docker Model Runner not detected. Attempting to enable it...")
		if _, _, err := executeDockerCommand(ctx, []string{"desktop", "enable", "model-runner", "--tcp", "12434"}); err != nil {
			fmt.Println("Failed to enable Docker Model Runner:", err)
			return
		}
		fmt.Println("Docker Model Runner has been enabled on port 12434")
	}()
	return d
}

// isDockerPortBound 探测端口是否有服务监听（HEAD 请求，1s 超时）。
func isDockerPortBound(ctx context.Context, port int) bool {
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", fmt.Sprintf("localhost:%d", port))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// executeDockerCommand 以 argv 数组执行 docker 命令（不经过 shell，避免注入）。
func executeDockerCommand(ctx context.Context, args []string) (string, string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), stderr.String(), fmt.Errorf("Docker command failed with code %v: %s", cmd.ProcessState, stderr.String())
	}
	return stdout.String(), stderr.String(), nil
}

// InstallModel 拉取指定模型，并用进度回调报告开始/结束。
func (d *Docker) InstallModel(ctx context.Context, modelName string, progressReporter func(task string, increment, total float64)) (any, error) {
	targetModel := modelName
	if mapped, ok := dockerModelMap[modelName]; ok {
		targetModel = mapped
	}

	dockerModelsBeingInstalledMutex.Lock()
	if dockerModelsBeingInstalled[modelName] {
		dockerModelsBeingInstalledMutex.Unlock()
		return nil, fmt.Errorf("Model '%s' is already being installed.", modelName)
	}
	dockerModelsBeingInstalled[modelName] = true
	dockerModelsBeingInstalledMutex.Unlock()
	defer func() {
		dockerModelsBeingInstalledMutex.Lock()
		delete(dockerModelsBeingInstalled, modelName)
		dockerModelsBeingInstalledMutex.Unlock()
	}()

	if progressReporter != nil {
		progressReporter(fmt.Sprintf("Installing Docker model %s", targetModel), 0, 100)
	}
	stdout, stderr, err := executeDockerCommand(ctx, []string{"model", "pull", targetModel})
	if err != nil {
		fmt.Printf("Failed to install Docker model %s: %v\n", targetModel, err)
		return nil, fmt.Errorf("Failed to install Docker model %s: %s", targetModel, err.Error())
	}
	if progressReporter != nil {
		progressReporter(fmt.Sprintf("Docker model %s installed successfully", targetModel), 100, 100)
	}
	return map[string]any{"success": true, "stdout": stdout, "stderr": stderr}, nil
}

// IsInstallingModel 判断模型是否正在安装。
func (d *Docker) IsInstallingModel(_ context.Context, modelName string) (bool, error) {
	dockerModelsBeingInstalledMutex.Lock()
	defer dockerModelsBeingInstalledMutex.Unlock()
	return dockerModelsBeingInstalled[modelName], nil
}
