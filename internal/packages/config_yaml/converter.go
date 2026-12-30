// 把旧版 config.json（config-types）转换为 config.yaml 结构。
//
// 来源：packages/config-yaml/src/converter.ts
package config_yaml

import (
	"encoding/json"

	config_types "github.com/linanwanttodo/TNT/internal/packages/config_types"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// viaJSON 把强类型结构转成 map 形态，保持配置键名。
func viaJSON(value any) any {
	if value == nil {
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil
	}
	return out
}

func convertModel(m config_types.ModelDescription, roles []string) map[string]any {
	out := map[string]any{
		"name":     m.Title,
		"provider": m.Provider,
		"model":    m.Model,
		"roles":    roles,
	}
	if m.APIKey != nil {
		out["apiKey"] = *m.APIKey
	}
	if m.APIBase != nil {
		out["apiBase"] = *m.APIBase
	}
	if m.RequestOptions != nil {
		out["requestOptions"] = viaJSON(m.RequestOptions)
	}
	if m.CompletionOptions != nil {
		out["defaultCompletionOptions"] = viaJSON(m.CompletionOptions)
	}
	return out
}

func convertEmbeddingsProvider(m config_types.EmbeddingsProvider) map[string]any {
	model := ""
	if m.Model != nil {
		model = *m.Model
	}
	out := map[string]any{
		"name":     "Embeddings Model",
		"provider": m.Provider,
		"model":    model,
		"roles":    []string{"embed"},
	}
	if m.APIKey != nil {
		out["apiKey"] = *m.APIKey
	}
	if m.APIBase != nil {
		out["apiBase"] = *m.APIBase
	}
	return out
}

func paramString(params map[string]any, key string) (string, bool) {
	if params == nil {
		return "", false
	}
	value, ok := params[key].(string)
	if !ok {
		return "", false
	}
	return value, true
}

func convertReranker(m config_types.Reranker) map[string]any {
	model, _ := paramString(m.Params, "model")
	out := map[string]any{
		"name":     "Reranker",
		"provider": m.Name,
		"model":    model,
		"roles":    []string{"rerank"},
	}
	if apiKey, ok := paramString(m.Params, "apiKey"); ok {
		out["apiKey"] = apiKey
	}
	if apiBase, ok := paramString(m.Params, "apiBase"); ok {
		out["apiBase"] = apiBase
	}
	return out
}

func withFromContextProvider(contextProvider config_types.ContextProvider) map[string]any {
	params := contextProvider.Params
	setIf := func(out map[string]any, outKey, paramKey string) {
		if value, ok := paramString(params, paramKey); ok {
			out[outKey] = value
		}
	}
	switch contextProvider.Name {
	case "greptile":
		out := map[string]any{}
		if value, ok := paramString(params, "GithubToken"); ok {
			out["GITHUB_TOKEN"] = value
		} else {
			out["GITHUB_TOKEN"] = ""
		}
		if value, ok := paramString(params, "GreptileToken"); ok {
			out["GREPTILE_TOKEN"] = value
		} else {
			out["GREPTILE_TOKEN"] = ""
		}
		return out
	case "jira":
		out := map[string]any{}
		if value, ok := paramString(params, "JiraToken"); ok {
			out["JIRA_TOKEN"] = value
		} else {
			out["JIRA_TOKEN"] = ""
		}
		setIf(out, "JIRA_API_VERSION", "JiraEmail")
		if value, ok := paramString(params, "JiraDomain"); ok {
			out["JIRA_DOMAIN"] = value
		} else {
			out["JIRA_DOMAIN"] = ""
		}
		return out
	case "postgres":
		out := map[string]any{}
		setIf(out, "POSTGRES_HOST", "host")
		setIf(out, "POSTGRES_PORT", "port")
		setIf(out, "POSTGRES_USER", "user")
		setIf(out, "POSTGRES_PASSWORD", "password")
		setIf(out, "POSTGRES_DATABASE", "database")
		setIf(out, "POSTGRES_SCHEMA", "schema")
		return out
	case "gitlab-mr":
		out := map[string]any{}
		setIf(out, "GITLAB_TOKEN", "token")
		setIf(out, "DOMAIN", "domain")
		return out
	case "discord":
		out := map[string]any{}
		setIf(out, "DISCORD_KEY", "discordKey")
		setIf(out, "DISCORD_GUILD_ID", "guildId")
		setIf(out, "DISCORD_CHANNELS", "channels")
		return out
	case "commits":
		out := map[string]any{}
		setIf(out, "DEPTH", "Depth")
		setIf(out, "LAST_N_COMMITS_DEPTH", "LastXCommitsDepth")
		return out
	default:
		return nil
	}
}

var officialContextProviders = map[string]struct{}{
	"web": {}, "debugger": {}, "issue": {}, "database": {}, "google": {}, "http": {},
}

func convertContext(configJSON config_types.ConfigJson) []any {
	context := make([]any, 0, len(configJSON.ContextProviders))
	for _, ctx := range configJSON.ContextProviders {
		if _, official := officialContextProviders[ctx.Name]; official {
			entry := map[string]any{"provider": ctx.Name}
			if ctx.Params != nil {
				entry["params"] = ctx.Params
			}
			context = append(context, entry)
			continue
		}
		name := ctx.Name
		if name == "open" {
			name = "open-files"
		}
		entry := map[string]any{"uses": "continuedev/" + name + "-context"}
		if ctx.Params != nil {
			entry["with"] = ctx.Params
		}
		context = append(context, entry)
	}
	return context
}

func convertCustomCommand(cmd config_types.CustomCommand) map[string]any {
	return map[string]any{
		"name":        cmd.Name,
		"description": cmd.Description,
		"prompt":      cmd.Prompt,
	}
}

func convertMcp(mcp config_types.MCPServerConfig) map[string]any {
	transport := mcp.Transport
	name := transport.ServerName
	if name == "" {
		name = "MCP Server"
	}
	out := map[string]any{
		"command": transport.Command,
		"name":    name,
	}
	if transport.Args != nil {
		out["args"] = transport.Args
	}
	if transport.Env != nil {
		out["env"] = transport.Env
	}
	return out
}

func convertDoc(doc config_types.SiteIndexingConfig) map[string]any {
	out := map[string]any{
		"name":     doc.Title,
		"startUrl": doc.StartURL,
	}
	if doc.RootURL != nil {
		out["rootUrl"] = *doc.RootURL
	}
	if doc.FaviconURL != nil {
		out["faviconUrl"] = *doc.FaviconURL
	}
	return out
}

// ConvertJsonToYamlConfig 把旧版 config.json 转成 config.yaml 结构。
func ConvertJsonToYamlConfig(configJSON config_types.ConfigJson) schemas.ConfigYaml {
	models := make([]any, 0, len(configJSON.Models)+2)
	for _, m := range configJSON.Models {
		models = append(models, convertModel(m, []string{"chat"}))
	}
	if configJSON.TabAutocompleteModel != nil {
		models = append(models, convertModel(*configJSON.TabAutocompleteModel, []string{"autocomplete"}))
	}
	if configJSON.EmbeddingsProvider != nil {
		models = append(models, convertEmbeddingsProvider(*configJSON.EmbeddingsProvider))
	}
	if configJSON.Reranker != nil {
		models = append(models, convertReranker(*configJSON.Reranker))
	}

	context := convertContext(configJSON)

	var mcpServers any
	if configJSON.Experimental != nil && configJSON.Experimental.ModelContextProtocolServers != nil {
		servers := make([]any, 0, len(configJSON.Experimental.ModelContextProtocolServers))
		for _, mcp := range configJSON.Experimental.ModelContextProtocolServers {
			servers = append(servers, convertMcp(mcp))
		}
		mcpServers = servers
	}

	var prompts any
	if configJSON.CustomCommands != nil {
		list := make([]any, 0, len(configJSON.CustomCommands))
		for _, cmd := range configJSON.CustomCommands {
			list = append(list, convertCustomCommand(cmd))
		}
		prompts = list
	}

	var docs any
	if configJSON.Docs != nil {
		list := make([]any, 0, len(configJSON.Docs))
		for _, doc := range configJSON.Docs {
			list = append(list, convertDoc(doc))
		}
		docs = list
	}

	configYaml := schemas.ConfigYaml{
		"name":    "TNT Config",
		"version": "0.0.1",
		"models":  models,
		"context": context,
	}
	if configJSON.SystemMessage != nil {
		configYaml["rules"] = []any{*configJSON.SystemMessage}
	}
	if prompts != nil {
		configYaml["prompts"] = prompts
	}
	if mcpServers != nil {
		configYaml["mcpServers"] = mcpServers
	}
	if docs != nil {
		configYaml["docs"] = docs
	}
	if configJSON.RequestOptions != nil {
		configYaml["requestOptions"] = viaJSON(configJSON.RequestOptions)
	}
	return configYaml
}
