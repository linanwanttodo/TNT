// 改动模型条目之前的检查：改名或换模型后仍须是可用的条目，提交的 apiBase
// 必须可解析，角色必须是表单可设置的那些。放在存储旁边而不是里面，两边都保持精简。
//
// 来源：extensions/cli/src/services/modelConfigPatch.ts
package services

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// ValidateModelPatch 校验一次条目补丁；不通过返回错误。
func ValidateModelPatch(entry *yaml.Node, name string, patch ModelConfigPatch) error {
	if patch.Name != nil || patch.Model != nil {
		candidateName := name
		if patch.Name != nil {
			candidateName = strings.TrimSpace(*patch.Name)
		}
		candidateModel := name
		if patch.Model != nil {
			candidateModel = *patch.Model
		} else if entryModel, ok := nodeString(mappingGet(entry, "model")); ok {
			candidateModel = entryModel
		}
		candidateProvider := ""
		if patch.Provider != nil {
			candidateProvider = *patch.Provider
		} else if entryProvider, ok := nodeString(mappingGet(entry, "provider")); ok {
			candidateProvider = entryProvider
		}
		problem := ValidateModelInput(ModelConfigInput{
			Name:     candidateName,
			Model:    candidateModel,
			Provider: candidateProvider,
		})
		if problem != "" {
			return fmt.Errorf("%s", problem)
		}
	}
	if patch.APIBase != nil && *patch.APIBase != "" {
		if !isValidURL(*patch.APIBase) {
			return fmt.Errorf("%s", i18n.T("services.modelConfig.apiBaseInvalid", nil))
		}
	}
	if patch.Roles != nil {
		for _, role := range patch.Roles {
			if _, ok := EditableRoles[role]; !ok {
				return fmt.Errorf("%s", i18n.T("services.modelConfig.rolesInvalid", map[string]any{
					"roles": strings.Join(ModelRoles, ", "),
				}))
			}
		}
	}
	return nil
}

// ApplyModelPatch 写入补丁实际携带的字段，其余字段保持原样。
func ApplyModelPatch(entry *yaml.Node, name string, patch ModelConfigPatch) {
	if patch.Name != nil {
		if renamed := strings.TrimSpace(*patch.Name); renamed != "" && renamed != name {
			mappingSet(entry, "name", newScalarNode(renamed))
		}
	}
	if patch.Model != nil && strings.TrimSpace(*patch.Model) != "" {
		mappingSet(entry, "model", newScalarNode(strings.TrimSpace(*patch.Model)))
	}
	if patch.Provider != nil && strings.TrimSpace(*patch.Provider) != "" {
		mappingSet(entry, "provider", newScalarNode(strings.TrimSpace(*patch.Provider)))
	}
	if patch.APIKey != nil && strings.TrimSpace(*patch.APIKey) != "" {
		mappingSet(entry, "apiKey", newScalarNode(strings.TrimSpace(*patch.APIKey)))
	}
	if patch.UseResponsesAPI != nil {
		mappingSet(entry, "useResponsesApi", newBoolNode(*patch.UseResponsesAPI))
	}
	if patch.APIBase != nil {
		if trimmed := strings.TrimSpace(*patch.APIBase); *patch.APIBase != "" && trimmed != "" {
			mappingSet(entry, "apiBase", newScalarNode(trimmed))
		} else {
			mappingDelete(entry, "apiBase")
		}
	}
	if patch.Roles != nil {
		roles := make([]string, 0, len(patch.Roles))
		for _, role := range patch.Roles {
			if _, ok := EditableRoles[role]; ok {
				roles = append(roles, role)
			}
		}
		mappingSet(entry, "roles", newStringSeqNode(roles))
	}
	if patch.ContextLength != nil {
		if *patch.ContextLength > 0 {
			mappingSet(entry, "contextLength", newIntNode(*patch.ContextLength))
		} else {
			mappingDelete(entry, "contextLength")
		}
	}
}
