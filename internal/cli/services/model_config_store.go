// 提供商设置流程背后的模型配置存储：读写 config.yaml 的 models 列表与 model 选择，
// 走 YAML 文档模型保留注释与顺序，写完后重载配置与模型服务，浏览器写入的改动立刻生效。
//
// 来源：extensions/cli/src/services/modelConfigStore.ts
package services

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// ModelRoles 是模型条目可声明的角色：直接取 schema 的列表，
// 表单既不能提供配置会拒绝的角色，也不会漏掉配置接受的角色。
var ModelRoles = schemas.ModelRolesSchema.Enum

// EditableRoles 是可写角色集合。
var EditableRoles = func() map[string]struct{} {
	set := make(map[string]struct{}, len(ModelRoles))
	for _, role := range ModelRoles {
		set[role] = struct{}{}
	}
	return set
}()

// DeclaredModel 是设置页编辑的一条 config.yaml 模型条目。
type DeclaredModel struct {
	Name     string `json:"name"`
	Model    string `json:"model"`
	Provider string `json:"provider"`
	// HasAPIKey 只表示是否设置了密钥；密钥本身永不离开进程。
	HasAPIKey       bool     `json:"hasApiKey"`
	APIBase         *string  `json:"apiBase"`
	Roles           []string `json:"roles"`
	ContextLength   *int     `json:"contextLength"`
	UseResponsesAPI *bool    `json:"useResponsesApi"`
}

// ModelConfigInput 是 POST /models 接受的模型条目可写字段。
type ModelConfigInput struct {
	Name            string   `json:"name"`
	Model           string   `json:"model"`
	Provider        string   `json:"provider"`
	APIKey          *string  `json:"apiKey,omitempty"`
	APIBase         *string  `json:"apiBase,omitempty"`
	Roles           []string `json:"roles,omitempty"`
	ContextLength   *int     `json:"contextLength,omitempty"`
	UseResponsesAPI *bool    `json:"useResponsesApi,omitempty"`
}

// ModelConfigPatch 是更新条目的部分字段；nil 表示补丁未携带该字段。
type ModelConfigPatch struct {
	Name            *string  `json:"name,omitempty"`
	Model           *string  `json:"model,omitempty"`
	Provider        *string  `json:"provider,omitempty"`
	APIKey          *string  `json:"apiKey,omitempty"`
	APIBase         *string  `json:"apiBase,omitempty"`
	Roles           []string `json:"roles,omitempty"`
	ContextLength   *int     `json:"contextLength,omitempty"`
	UseResponsesAPI *bool    `json:"useResponsesApi,omitempty"`
}

// ModelConfigMutationResult 是一次写入后回读的结果。
type ModelConfigMutationResult struct {
	Declared   []DeclaredModel `json:"declared"`
	ConfigPath string          `json:"configPath"`
}

// modelConfigPathHook / modelConfigReloadHook 是测试注入点（对应 TS 测试对 ./index.js 的 vi.mock）。
var (
	modelConfigPathHook   func() string
	modelConfigReloadHook func() error
)

func modelConfigPath() string {
	if modelConfigPathHook != nil {
		if path := modelConfigPathHook(); path != "" {
			return path
		}
	}
	if state := Services.Config.GetState(); state.ConfigPath != nil && *state.ConfigPath != "" {
		return *state.ConfigPath
	}
	return config.DefaultConfigPath()
}

// ---- YAML 节点辅助：保留注释与顺序的文档模型编辑 ----

func newMapNode() *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
}

func newScalarNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func newIntNode(value int) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(value)}
}

func newBoolNode(value bool) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(value)}
}

func newSeqNode() *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
}

func newStringSeqNode(values []string) *yaml.Node {
	seq := newSeqNode()
	for _, value := range values {
		seq.Content = append(seq.Content, newScalarNode(value))
	}
	return seq
}

func parseYamlDocument(data string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(data), &doc); err != nil {
		return nil, err
	}
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		return &doc, nil
	}
	return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{newMapNode()}}, nil
}

func docRoot(doc *yaml.Node) *yaml.Node {
	if doc.Kind == yaml.DocumentNode {
		if len(doc.Content) == 0 {
			doc.Content = []*yaml.Node{newMapNode()}
		}
		return doc.Content[0]
	}
	return doc
}

func newEmptyModelDocument() *yaml.Node {
	root := newMapNode()
	mappingSet(root, "name", newScalarNode("Agent"))
	mappingSet(root, "schema", newScalarNode("v1"))
	mappingSet(root, "version", newScalarNode("0.0.1"))
	return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}
}

// mappingGet 在映射节点里查键；不存在或不是映射返回 nil。
func mappingGet(root *yaml.Node, key string) *yaml.Node {
	if root == nil || root.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			return root.Content[i+1]
		}
	}
	return nil
}

// mappingSet 设置键值：已有则替换值（不换位置），否则追加。
func mappingSet(root *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			root.Content[i+1] = value
			return
		}
	}
	root.Content = append(root.Content, newScalarNode(key), value)
}

// mappingDelete 删除键（若存在）。
func mappingDelete(root *yaml.Node, key string) {
	if root == nil || root.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			root.Content = append(root.Content[:i], root.Content[i+2:]...)
			return
		}
	}
}

func nodeString(node *yaml.Node) (string, bool) {
	if node == nil || node.Kind != yaml.ScalarNode || node.Tag != "!!str" {
		return "", false
	}
	return node.Value, true
}

func nodeBool(node *yaml.Node) (bool, bool) {
	if node == nil || node.Kind != yaml.ScalarNode || node.Tag != "!!bool" {
		return false, false
	}
	parsed, err := strconv.ParseBool(node.Value)
	if err != nil {
		return false, false
	}
	return parsed, true
}

func nodeInt(node *yaml.Node) (int, bool) {
	if node == nil || node.Kind != yaml.ScalarNode || node.Tag != "!!int" {
		return 0, false
	}
	parsed, err := strconv.Atoi(node.Value)
	if err != nil {
		return 0, false
	}
	return parsed, true
}

func nodeStrings(node *yaml.Node) []string {
	if node == nil || node.Kind != yaml.SequenceNode {
		return nil
	}
	values := make([]string, 0, len(node.Content))
	for _, item := range node.Content {
		if value, ok := nodeString(item); ok {
			values = append(values, value)
		}
	}
	return values
}

// ---- 读取与校验 ----

// ReadDeclaredModels 通过 YAML 文档模型读取 config.yaml 的 models 条目；
// 文件不存在返回空列表（调用方随后提示创建第一条，顺带创建文件）。
func ReadDeclaredModels(fileArgs ...string) ([]DeclaredModel, error) {
	file := modelConfigPath()
	if len(fileArgs) > 0 && fileArgs[0] != "" {
		file = fileArgs[0]
	}
	if _, err := os.Stat(file); err != nil {
		return []DeclaredModel{}, nil
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		coreutil.SessionLog.Warn("Failed to parse config.yaml for the model list", map[string]any{"error": err})
		return nil, fmt.Errorf("%s", i18n.T("services.modelConfig.parseFailed", map[string]any{"reason": err.Error()}))
	}
	doc, err := parseYamlDocument(string(raw))
	if err != nil {
		coreutil.SessionLog.Warn("Failed to parse config.yaml for the model list", map[string]any{"error": err})
		return nil, fmt.Errorf("%s", i18n.T("services.modelConfig.parseFailed", map[string]any{"reason": err.Error()}))
	}
	models := mappingGet(docRoot(doc), "models")
	if models == nil || models.Kind != yaml.SequenceNode {
		return []DeclaredModel{}, nil
	}
	declared := []DeclaredModel{}
	for _, item := range models.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		name, nameOK := nodeString(mappingGet(item, "name"))
		provider, providerOK := nodeString(mappingGet(item, "provider"))
		if !nameOK || !providerOK {
			continue
		}
		model := name
		if value, ok := nodeString(mappingGet(item, "model")); ok {
			model = value
		}
		entry := DeclaredModel{
			Name:     name,
			Model:    model,
			Provider: provider,
			Roles:    []string{},
		}
		if _, ok := nodeString(mappingGet(item, "apiKey")); ok {
			entry.HasAPIKey = true
		}
		if apiBase, ok := nodeString(mappingGet(item, "apiBase")); ok {
			value := apiBase
			entry.APIBase = &value
		}
		if roles := nodeStrings(mappingGet(item, "roles")); roles != nil {
			entry.Roles = roles
		}
		if contextLength, ok := nodeInt(mappingGet(item, "contextLength")); ok {
			value := contextLength
			entry.ContextLength = &value
		}
		if useResponsesAPI, ok := nodeBool(mappingGet(item, "useResponsesApi")); ok {
			value := useResponsesAPI
			entry.UseResponsesAPI = &value
		}
		declared = append(declared, entry)
	}
	return declared, nil
}

// readSelectedModel 返回 model: 当前指向的名字；未选择时为 nil。
func readSelectedModel(doc *yaml.Node) *string {
	selected, ok := nodeString(mappingGet(docRoot(doc), "model"))
	if !ok || strings.TrimSpace(selected) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(selected)
	return &trimmed
}

func isValidURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	return parsed.Scheme != ""
}

// ValidateModelInput 校验创建/更新负载；错误文案点名字段，未知角色被拒绝。
func ValidateModelInput(input ModelConfigInput) string {
	if strings.TrimSpace(input.Name) == "" {
		return i18n.T("services.modelConfig.nameRequired", nil)
	}
	if strings.TrimSpace(input.Model) == "" {
		return i18n.T("services.modelConfig.modelRequired", nil)
	}
	if strings.TrimSpace(input.Provider) == "" {
		return i18n.T("services.modelConfig.providerRequired", nil)
	}
	if input.APIBase != nil && *input.APIBase != "" {
		if !isValidURL(*input.APIBase) {
			return i18n.T("services.modelConfig.apiBaseInvalid", nil)
		}
	}
	if input.Roles != nil {
		for _, role := range input.Roles {
			if _, ok := EditableRoles[role]; !ok {
				return i18n.T("services.modelConfig.rolesInvalid", map[string]any{"roles": strings.Join(ModelRoles, ", ")})
			}
		}
	}
	if input.ContextLength != nil && *input.ContextLength <= 0 {
		return i18n.T("services.modelConfig.contextLengthInvalid", nil)
	}
	return ""
}

// assertNameAvailable 拒绝与已有条目重名的创建。
func assertNameAvailable(doc *yaml.Node, name string) error {
	models := mappingGet(docRoot(doc), "models")
	if models == nil || models.Kind != yaml.SequenceNode {
		return nil
	}
	for _, item := range models.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		if existing, ok := nodeString(mappingGet(item, "name")); ok && existing == name {
			return fmt.Errorf("%s", i18n.T("services.modelConfig.nameExists", map[string]any{"name": name}))
		}
	}
	return nil
}

// writeModelDoc 是一次写周期：持久化文档并按平台配置权限收紧文件。
func writeModelDoc(file string, doc *yaml.Node) error {
	encoded, err := yaml.Marshal(doc)
	if err != nil {
		return err
	}
	if err := coreutil.WriteFileAtomically(file, string(encoded)); err != nil {
		return err
	}
	coreutil.SetConfigFilePermissions(file)
	return nil
}

// AddDeclaredModel 往 config.yaml 加一条模型条目；未指定角色时默认 chat，
// 让新加的模型立刻出现在聊天模型列表里。
func AddDeclaredModel(input ModelConfigInput) (ModelConfigMutationResult, error) {
	if problem := ValidateModelInput(input); problem != "" {
		return ModelConfigMutationResult{}, fmt.Errorf("%s", problem)
	}

	file := modelConfigPath()
	var doc *yaml.Node
	var err error
	if _, statErr := os.Stat(file); statErr == nil {
		raw, readErr := os.ReadFile(file)
		if readErr != nil {
			return ModelConfigMutationResult{}, readErr
		}
		doc, err = parseYamlDocument(string(raw))
		if err != nil {
			coreutil.SessionLog.Warn("Failed to parse config.yaml for the model list", map[string]any{"error": err})
			return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.parseFailed", map[string]any{"reason": err.Error()}))
		}
	} else {
		doc = newEmptyModelDocument()
	}

	name := strings.TrimSpace(input.Name)
	if err := assertNameAvailable(doc, name); err != nil {
		return ModelConfigMutationResult{}, err
	}

	root := docRoot(doc)
	seq := mappingGet(root, "models")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		seq = newSeqNode()
		mappingSet(root, "models", seq)
	}

	entry := newMapNode()
	mappingSet(entry, "name", newScalarNode(name))
	mappingSet(entry, "model", newScalarNode(strings.TrimSpace(input.Model)))
	mappingSet(entry, "provider", newScalarNode(strings.TrimSpace(input.Provider)))
	if input.APIKey != nil && strings.TrimSpace(*input.APIKey) != "" {
		mappingSet(entry, "apiKey", newScalarNode(strings.TrimSpace(*input.APIKey)))
	}
	if input.APIBase != nil && strings.TrimSpace(*input.APIBase) != "" {
		mappingSet(entry, "apiBase", newScalarNode(strings.TrimSpace(*input.APIBase)))
	}
	if len(input.Roles) > 0 {
		seen := map[string]struct{}{}
		roles := make([]string, 0, len(input.Roles)+1)
		for _, role := range append(append([]string{}, input.Roles...), "chat") {
			if _, duplicate := seen[role]; duplicate {
				continue
			}
			seen[role] = struct{}{}
			if _, editable := EditableRoles[role]; editable {
				roles = append(roles, role)
			}
		}
		mappingSet(entry, "roles", newStringSeqNode(roles))
	} else {
		mappingSet(entry, "roles", newStringSeqNode([]string{"chat"}))
	}
	if input.ContextLength != nil && *input.ContextLength > 0 {
		mappingSet(entry, "contextLength", newIntNode(*input.ContextLength))
	}
	if input.UseResponsesAPI != nil {
		mappingSet(entry, "useResponsesApi", newBoolNode(*input.UseResponsesAPI))
	}
	seq.Content = append(seq.Content, entry)

	if err := writeModelDoc(file, doc); err != nil {
		return ModelConfigMutationResult{}, err
	}
	ReloadConfiguredModels()
	declared, err := ReadDeclaredModels(file)
	if err != nil {
		return ModelConfigMutationResult{}, err
	}
	return ModelConfigMutationResult{Declared: declared, ConfigPath: file}, nil
}

// UpdateDeclaredModel 按名字更新已有条目；补丁省略的字段保持不变，
// apiKey 为空串时保留已存密钥（表单只在用户输入新密钥时才回传）。
func UpdateDeclaredModel(name string, patch ModelConfigPatch) (ModelConfigMutationResult, error) {
	if strings.TrimSpace(name) == "" {
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.nameRequired", nil))
	}

	file := modelConfigPath()
	if _, err := os.Stat(file); err != nil {
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.noConfigFile", map[string]any{"path": file}))
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return ModelConfigMutationResult{}, err
	}
	doc, err := parseYamlDocument(string(raw))
	if err != nil {
		coreutil.SessionLog.Warn("Failed to parse config.yaml for the model list", map[string]any{"error": err})
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.parseFailed", map[string]any{"reason": err.Error()}))
	}

	root := docRoot(doc)
	models := mappingGet(root, "models")
	if models == nil || models.Kind != yaml.SequenceNode {
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.noModelNamed", map[string]any{"name": name, "path": file}))
	}
	var entry *yaml.Node
	for _, item := range models.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		if existing, ok := nodeString(mappingGet(item, "name")); ok && existing == name {
			entry = item
			break
		}
	}
	if entry == nil {
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.noModelNamed", map[string]any{"name": name, "path": file}))
	}

	if err := ValidateModelPatch(entry, name, patch); err != nil {
		return ModelConfigMutationResult{}, err
	}
	if patch.Name != nil {
		if renamed := strings.TrimSpace(*patch.Name); renamed != "" && renamed != name {
			if err := assertNameAvailable(doc, renamed); err != nil {
				return ModelConfigMutationResult{}, err
			}
		}
	}
	ApplyModelPatch(entry, name, patch)

	if err := writeModelDoc(file, doc); err != nil {
		return ModelConfigMutationResult{}, err
	}
	ReloadConfiguredModels()
	declared, err := ReadDeclaredModels(file)
	if err != nil {
		return ModelConfigMutationResult{}, err
	}
	return ModelConfigMutationResult{Declared: declared, ConfigPath: file}, nil
}

// DeleteDeclaredModel 按名字删除条目；被删条目正是当前选择时清掉选择，
// 由剩余第一条模型接管，进程不会指向已不存在的名字。
func DeleteDeclaredModel(name string) (ModelConfigMutationResult, error) {
	if strings.TrimSpace(name) == "" {
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.nameRequired", nil))
	}

	file := modelConfigPath()
	if _, err := os.Stat(file); err != nil {
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.noConfigFile", map[string]any{"path": file}))
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return ModelConfigMutationResult{}, err
	}
	doc, err := parseYamlDocument(string(raw))
	if err != nil {
		coreutil.SessionLog.Warn("Failed to parse config.yaml for the model list", map[string]any{"error": err})
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.parseFailed", map[string]any{"reason": err.Error()}))
	}

	root := docRoot(doc)
	models := mappingGet(root, "models")
	if models == nil || models.Kind != yaml.SequenceNode {
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.noModelNamed", map[string]any{"name": name, "path": file}))
	}
	index := -1
	for i, item := range models.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		if existing, ok := nodeString(mappingGet(item, "name")); ok && existing == name {
			index = i
			break
		}
	}
	if index == -1 {
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.noModelNamed", map[string]any{"name": name, "path": file}))
	}
	models.Content = append(models.Content[:index], models.Content[index+1:]...)

	if selected := readSelectedModel(doc); selected != nil && *selected == name {
		replacement := ""
		for _, item := range models.Content {
			if item.Kind != yaml.MappingNode {
				continue
			}
			if candidate, ok := nodeString(mappingGet(item, "name")); ok {
				replacement = candidate
				break
			}
		}
		if replacement != "" {
			mappingSet(root, "model", newScalarNode(replacement))
		} else {
			mappingDelete(root, "model")
		}
	}

	if err := writeModelDoc(file, doc); err != nil {
		return ModelConfigMutationResult{}, err
	}
	ReloadConfiguredModels()
	declared, err := ReadDeclaredModels(file)
	if err != nil {
		return ModelConfigMutationResult{}, err
	}
	return ModelConfigMutationResult{Declared: declared, ConfigPath: file}, nil
}

// ReorderDeclaredModels 按 names 精确重排条目：必须是既有条目的排列，
// 拖拽列表只能重排不能增删；选择（model:）是名字不是位置，重排后仍有效。
func ReorderDeclaredModels(names []string) (ModelConfigMutationResult, error) {
	if len(names) == 0 {
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.nameRequired", nil))
	}
	for _, name := range names {
		if strings.TrimSpace(name) == "" {
			return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.nameRequired", nil))
		}
	}

	file := modelConfigPath()
	if _, err := os.Stat(file); err != nil {
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.noConfigFile", map[string]any{"path": file}))
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return ModelConfigMutationResult{}, err
	}
	doc, err := parseYamlDocument(string(raw))
	if err != nil {
		coreutil.SessionLog.Warn("Failed to parse config.yaml for the model list", map[string]any{"error": err})
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.parseFailed", map[string]any{"reason": err.Error()}))
	}
	root := docRoot(doc)
	models := mappingGet(root, "models")
	if models == nil || models.Kind != yaml.SequenceNode {
		return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.noModelNamed", map[string]any{"name": names[0], "path": file}))
	}

	byName := map[string]*yaml.Node{}
	for _, item := range models.Content {
		if item.Kind != yaml.MappingNode {
			continue
		}
		if name, ok := nodeString(mappingGet(item, "name")); ok {
			byName[name] = item
		}
	}

	requested := map[string]struct{}{}
	for _, name := range names {
		if _, duplicate := requested[name]; duplicate {
			return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.nameExists", map[string]any{"name": "(duplicate)"}))
		}
		requested[name] = struct{}{}
	}
	for _, name := range names {
		if _, ok := byName[name]; !ok {
			return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.noModelNamed", map[string]any{"name": name, "path": file}))
		}
	}
	for name := range byName {
		if _, ok := requested[name]; !ok {
			return ModelConfigMutationResult{}, fmt.Errorf("%s", i18n.T("services.modelConfig.noModelNamed", map[string]any{"name": name, "path": file}))
		}
	}

	ordered := newSeqNode()
	for _, name := range names {
		ordered.Content = append(ordered.Content, byName[name])
	}
	mappingSet(root, "models", ordered)

	if err := writeModelDoc(file, doc); err != nil {
		return ModelConfigMutationResult{}, err
	}
	ReloadConfiguredModels()
	declared, err := ReadDeclaredModels(file)
	if err != nil {
		return ModelConfigMutationResult{}, err
	}
	return ModelConfigMutationResult{Declared: declared, ConfigPath: file}, nil
}

// ReloadConfiguredModels 让运行中的进程指向刚改过的文件：先重载配置服务
// （重新展开 config.yaml），再重载模型服务（拾取新声明的模型与 model: 选择）。
// 文件已经写成；无法热重载的进程（没有完整容器的测试宿主）只告警并保留旧列表。
func ReloadConfiguredModels() {
	if err := reloadConfiguredModels(); err != nil {
		coreutil.SessionLog.Warn("Model config written but the services were not reloaded", map[string]any{"error": err})
	}
}

func reloadConfiguredModels() error {
	if modelConfigReloadHook != nil {
		return modelConfigReloadHook()
	}
	apiClientValue, err := ServiceContainer.Get(coreservices.ServiceNameAPIClient)
	if err != nil {
		return err
	}
	apiClientState, _ := apiClientValue.(coreservices.ApiClientServiceState)
	agentFileValue, err := ServiceContainer.Get(coreservices.ServiceNameAgentFile)
	if err != nil {
		return err
	}
	agentFileState, _ := agentFileValue.(coreservices.AgentFileServiceState)
	permissionsValue, err := ServiceContainer.Get(coreservices.ServiceNameToolPermissions)
	if err != nil {
		return err
	}
	permissionState, _ := permissionsValue.(coreservices.ToolPermissionServiceState)
	isHeadless := permissionState.IsHeadless
	if _, err := Services.Config.Reload(coreservices.ConfigServiceInit{
		APIClient:      apiClientState.APIClient,
		AgentFileState: agentFileState,
		IsHeadless:     &isHeadless,
	}); err != nil {
		return err
	}
	_, err = ServiceContainer.Reload(coreservices.ServiceNameModel)
	return err
}

// ModelConnectivityInput 是"测试连接"的输入。
type ModelConnectivityInput struct {
	Provider string
	Model    string
	APIKey   string
	APIBase  string
}

// ModelConnectivityResult 是一次连通性测试结果。
type ModelConnectivityResult struct {
	OK        bool   `json:"ok"`
	Detail    string `json:"detail"`
	LatencyMs int64  `json:"latencyMs"`
}

// TestModelConnectivity 真发一次极小的补全请求，20 秒上限：
// 足够冷启动的提供商，又不会让卡死的端点长期占住路由。
func TestModelConnectivity(ctx context.Context, input ModelConnectivityInput) ModelConnectivityResult {
	if strings.TrimSpace(input.Provider) == "" || strings.TrimSpace(input.Model) == "" {
		return ModelConnectivityResult{OK: false, Detail: "provider and model are required", LatencyMs: 0}
	}

	llmAPI, ok := config.CreateLlmApi(config.ModelConfig{
		Name:     input.Model,
		Model:    input.Model,
		Provider: input.Provider,
		APIKey:   input.APIKey,
		APIBase:  input.APIBase,
	}).(apis.BaseLlmApi)
	if !ok || llmAPI == nil {
		return ModelConnectivityResult{
			OK:     false,
			Detail: i18n.T("services.modelConfig.providerUnsupported", map[string]any{"provider": input.Provider}),
		}
	}

	requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	startedAt := time.Now()
	maxTokens := 8
	completion, err := llmAPI.ChatCompletionNonStream(requestCtx, apis.ChatCompletionCreateParams{
		Model: input.Model,
		Messages: []apis.ChatCompletionMessageParam{{
			Role:    "user",
			Content: "Reply with the word: ok",
		}},
		MaxTokens: &maxTokens,
	})
	latency := time.Since(startedAt).Milliseconds()
	if err != nil {
		detail := err.Error()
		if len(detail) > 300 {
			detail = detail[:300]
		}
		return ModelConnectivityResult{OK: false, Detail: detail, LatencyMs: latency}
	}
	detail := "the provider responded"
	if completion != nil && len(completion.Choices) > 0 {
		if content := completion.Choices[0].Message.Content; content != nil && strings.TrimSpace(*content) != "" {
			trimmed := strings.TrimSpace(*content)
			if runes := []rune(trimmed); len(runes) > 120 {
				trimmed = string(runes[:120])
			}
			detail = trimmed
		}
	}
	return ModelConnectivityResult{OK: true, Detail: detail, LatencyMs: latency}
}
