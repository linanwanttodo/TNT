// MCP 服务器定义文件（mcp.json）：读多层配置、合并同名服务器，
// 以及原子的启用/禁用/移除编辑（所有声明层一起改，失败回滚）。
//
// 来源：core/mcp/mcpConfig.ts
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func defaultMcpCwd(cwd string) string {
	if cwd != "" {
		return cwd
	}
	return util.WorkspaceRoot(context.Background())
}

// McpJSONPaths 返回参与加载的 mcp.json 路径：用户文件最先，
// 只有在项目被信任时才加入 .tnt/mcp.json 与兼容的 .mcp.json。
func McpJSONPaths(cwd string) []string {
	cwd = defaultMcpCwd(cwd)
	files := []string{filepath.Join(util.Env.ContinueHome(), "mcp.json")}
	if settings.IsProjectTrusted(cwd, util.GlobalDir("")) {
		files = append(files, filepath.Join(cwd, ".tnt", "mcp.json"))
		files = append(files, filepath.Join(cwd, ".mcp.json"))
	}
	return files
}

// ReadMcpJSONFile 读取一个 mcp.json 的 mcpServers 对象；缺失、非法或无 mcpServers 返回 nil。
func ReadMcpJSONFile(file string) map[string]any {
	if _, err := os.Stat(file); err != nil {
		return nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		util.SessionLog.Warn("Failed to load mcp.json", map[string]any{"error": err.Error(), "path": file})
		return nil
	}
	parsed, err := util.ParseJSONWithLimits[any](string(data), util.JsonParseLimits{})
	if err != nil {
		util.SessionLog.Warn("Failed to load mcp.json", map[string]any{"error": err.Error(), "path": file})
		return nil
	}
	object, ok := parsed.(map[string]any)
	if !ok || object == nil {
		util.SessionLog.Warn("Invalid mcp.json structure", map[string]any{"path": file})
		return nil
	}
	servers, ok := object["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		util.SessionLog.Warn("mcp.json has no mcpServers object", map[string]any{"path": file})
		return nil
	}
	return servers
}

// LoadMcpJSONServers 合并所有配置的服务器，后读文件的同名条目覆盖先读的；
// disabled:true 的条目默认不返回（文件里保留，/mcp enable 可恢复）。
func LoadMcpJSONServers(cwd string, includeDisabled ...bool) []map[string]any {
	cwd = defaultMcpCwd(cwd)
	merged := make(map[string]map[string]any)
	for _, file := range McpJSONPaths(cwd) {
		servers := ReadMcpJSONFile(file)
		if servers == nil {
			continue
		}
		for name, config := range servers {
			configMap, ok := config.(map[string]any)
			if !ok || configMap == nil {
				util.SessionLog.Warn("Ignoring a non-object MCP server entry", map[string]any{"file": file, "name": name})
				continue
			}
			next := make(map[string]any, len(configMap)+1)
			for key, value := range configMap {
				next[key] = value
			}
			next["name"] = name
			merged[name] = next
		}
	}
	names := make([]string, 0, len(merged))
	for name := range merged {
		names = append(names, name)
	}
	sort.Strings(names)
	include := len(includeDisabled) > 0 && includeDisabled[0]
	servers := make([]map[string]any, 0, len(names))
	for _, name := range names {
		server := merged[name]
		if !include && server["disabled"] == true {
			continue
		}
		servers = append(servers, server)
	}
	return servers
}

// McpServerEditResult 是编辑 mcp.json 的结果。
type McpServerEditResult struct {
	Status string
	Path   string
}

func writableMcpJSONPaths(cwd string) map[string]struct{} {
	writable := make(map[string]struct{})
	for _, file := range McpJSONPaths(cwd) {
		if filepath.Base(file) != ".mcp.json" {
			writable[file] = struct{}{}
		}
	}
	return writable
}

// editMcpServer 重写每个声明了该服务器的可写文件；整份文档原子写入。
// 所有新内容先算好再写，任一写入失败会回滚已写文件，避免半编辑栈在下一次加载时复活服务器。
func editMcpServer(name, cwd string, edit func(servers map[string]any)) (McpServerEditResult, error) {
	cwd = defaultMcpCwd(cwd)
	declaring := make([]string, 0)
	for _, file := range McpJSONPaths(cwd) {
		servers := ReadMcpJSONFile(file)
		if servers == nil {
			continue
		}
		if _, ok := servers[name]; ok {
			declaring = append(declaring, file)
		}
	}
	if len(declaring) == 0 {
		return McpServerEditResult{Status: "missing"}, nil
	}

	writable := writableMcpJSONPaths(cwd)
	// .mcp.json 优先级高于所有可写文件；它声明该服务器时任何可写编辑都不会生效。
	for _, file := range declaring {
		if _, ok := writable[file]; !ok {
			return McpServerEditResult{Status: "read-only", Path: file}, nil
		}
	}

	type plannedEdit struct {
		target   string
		original string
		next     string
	}
	planned := make([]plannedEdit, 0, len(declaring))
	for _, target := range declaring {
		data, err := os.ReadFile(target)
		if err != nil {
			return McpServerEditResult{}, err
		}
		original := string(data)
		document, err := util.ParseJSONWithLimits[map[string]any](original, util.JsonParseLimits{})
		if err != nil {
			return McpServerEditResult{}, err
		}
		servers, _ := document["mcpServers"].(map[string]any)
		if servers == nil {
			servers = map[string]any{}
		} else {
			copied := make(map[string]any, len(servers))
			for key, value := range servers {
				copied[key] = value
			}
			servers = copied
		}
		edit(servers)
		document["mcpServers"] = servers
		encoded, err := json.MarshalIndent(document, "", "  ")
		if err != nil {
			return McpServerEditResult{}, err
		}
		planned = append(planned, plannedEdit{target: target, original: original, next: string(encoded) + "\n"})
	}

	written := make([]plannedEdit, 0, len(planned))
	for _, plan := range planned {
		if err := util.WriteFileAtomically(plan.target, plan.next); err != nil {
			for index := len(written) - 1; index >= 0; index-- {
				_ = util.WriteFileAtomically(written[index].target, written[index].original)
			}
			return McpServerEditResult{}, fmt.Errorf("failed to write %s: %w", plan.target, err)
		}
		written = append(written, plan)
	}
	return McpServerEditResult{Status: "done", Path: declaring[len(declaring)-1]}, nil
}

// AddMcpServer 把新服务器写入用户 mcp.json；同名服务器已存在时返回 status "exists"。
func AddMcpServer(name string, config map[string]any, cwd string) (McpServerEditResult, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return McpServerEditResult{}, fmt.Errorf("MCP server name is required")
	}
	cwd = defaultMcpCwd(cwd)
	file := McpJSONPaths(cwd)[0]
	for _, existing := range LoadMcpJSONServers(cwd, true) {
		if existingName, _ := existing["name"].(string); existingName == name {
			return McpServerEditResult{Status: "exists", Path: file}, nil
		}
	}
	document := map[string]any{}
	if data, err := os.ReadFile(file); err == nil {
		parsed, parseErr := util.ParseJSONWithLimits[any](string(data), util.JsonParseLimits{})
		if parseErr != nil {
			return McpServerEditResult{}, fmt.Errorf("failed to parse %s: %w", file, parseErr)
		}
		parsedMap, ok := parsed.(map[string]any)
		if !ok || parsedMap == nil {
			return McpServerEditResult{}, fmt.Errorf("%s is not a JSON object", file)
		}
		document = parsedMap
	}
	servers, _ := document["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	} else {
		copied := make(map[string]any, len(servers)+1)
		for key, value := range servers {
			copied[key] = value
		}
		servers = copied
	}
	entry := make(map[string]any, len(config))
	for key, value := range config {
		if key == "name" {
			continue
		}
		entry[key] = value
	}
	servers[name] = entry
	document["mcpServers"] = servers
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return McpServerEditResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return McpServerEditResult{}, err
	}
	if err := util.WriteFileAtomically(file, string(encoded)+"\n"); err != nil {
		return McpServerEditResult{}, fmt.Errorf("failed to write %s: %w", file, err)
	}
	return McpServerEditResult{Status: "done", Path: file}, nil
}

// RemoveMcpServer 从声明该服务器的可写 mcp.json 中移除它。
func RemoveMcpServer(name, cwd string) (McpServerEditResult, error) {
	return editMcpServer(name, cwd, func(servers map[string]any) {
		delete(servers, name)
	})
}

// SetMcpServerDisabled 标记服务器禁用（或清除标记）；启用时删除键而不是写 disabled:false。
func SetMcpServerDisabled(name string, disabled bool, cwd string) (McpServerEditResult, error) {
	return editMcpServer(name, cwd, func(servers map[string]any) {
		entry, ok := servers[name].(map[string]any)
		if !ok || entry == nil {
			return
		}
		next := make(map[string]any, len(entry)+1)
		for key, value := range entry {
			next[key] = value
		}
		if disabled {
			next["disabled"] = true
		} else {
			delete(next, "disabled")
		}
		servers[name] = next
	})
}
