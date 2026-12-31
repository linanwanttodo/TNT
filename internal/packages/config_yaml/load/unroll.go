// config.yaml 的解析、模板变量替换与 unroll：展开 uses/with 块、注入块、合并密钥为 FQSN。
//
// 来源：packages/config-yaml/src/load/unroll.ts
package load

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	config_yaml "github.com/linanwanttodo/TNT/internal/packages/config_yaml"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// ParseConfigYaml 解析并校验 config.yaml，支持 providers: 简写展开。
func ParseConfigYaml(configYaml string) (schemas.ConfigYaml, error) {
	parsed, err := parseYAML(configYaml)
	if err != nil {
		return nil, fmt.Errorf("Failed to parse config: %s", formatZodError(err))
	}
	var input map[string]any
	record, ok := parsed.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("Failed to parse config: expected object, got %T", parsed)
	}
	input = ExpandProviderBlocks(record)
	result, err := schemas.ConfigYamlSchema.Parse(input)
	if err != nil {
		return nil, fmt.Errorf("Failed to parse config: %s", formatZodError(err))
	}
	return result, nil
}

// ParseAssistantUnrolled 解析并校验展开后的 assistant 配置。
func ParseAssistantUnrolled(configYaml string) (schemas.AssistantUnrolled, error) {
	parsed, err := parseYAML(configYaml)
	if err != nil {
		detail := formatZodError(err)
		fmt.Fprintln(os.Stderr, "Failed to parse unrolled assistant: "+detail)
		return nil, fmt.Errorf("Failed to parse config: %s", detail)
	}
	record, ok := parsed.(map[string]any)
	if !ok {
		detail := fmt.Sprintf("expected object, got %T", parsed)
		fmt.Fprintln(os.Stderr, "Failed to parse unrolled assistant: "+detail)
		return nil, fmt.Errorf("Failed to parse config: %s", detail)
	}
	result, err := schemas.AssistantUnrolledSchema.Parse(record)
	if err != nil {
		detail := formatZodError(err)
		fmt.Fprintln(os.Stderr, "Failed to parse unrolled assistant: "+detail)
		return nil, fmt.Errorf("Failed to parse config: %s", detail)
	}
	return result, nil
}

// ParseBlock 解析并校验单个块文件里定义的 block。
func ParseBlock(configYaml string) (schemas.Block, error) {
	parsed, err := parseYAML(configYaml)
	if err != nil {
		return nil, fmt.Errorf("Failed to parse block: %s", formatZodError(err))
	}
	record, ok := parsed.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("Failed to parse block: expected object, got %T", parsed)
	}
	result, err := schemas.BlockSchema.Parse(record)
	if err != nil {
		return nil, fmt.Errorf("Failed to parse block: %s", formatZodError(err))
	}
	block, ok := result.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("Failed to parse block: expected object, got %T", result)
	}
	return block, nil
}

// TEMPLATE_VAR_REGEX 匹配 ${{ variable }} 模板变量。
var TEMPLATE_VAR_REGEX = regexp.MustCompile(`\${{[\s]*([^}\s]+)[\s]*}}`)

// GetTemplateVariables 提取模板变量名（去重，保持首次出现顺序）。
func GetTemplateVariables(templatedYaml string) []string {
	if templatedYaml == "" {
		return []string{}
	}
	seen := map[string]struct{}{}
	variables := []string{}
	for _, match := range TEMPLATE_VAR_REGEX.FindAllStringSubmatch(templatedYaml, -1) {
		if len(match) < 2 {
			continue
		}
		name := match[1]
		if _, ok := seen[name]; !ok {
			seen[name] = struct{}{}
			variables = append(variables, name)
		}
	}
	return variables
}

// FillTemplateVariables 用 data 替换模板变量；未命中的变量保留原表达式。
func FillTemplateVariables(templatedYaml string, data map[string]string) string {
	if templatedYaml == "" {
		return ""
	}
	return TEMPLATE_VAR_REGEX.ReplaceAllStringFunc(templatedYaml, func(match string) string {
		sub := TEMPLATE_VAR_REGEX.FindStringSubmatch(match)
		if len(sub) >= 2 {
			if value, ok := data[sub[1]]; ok {
				return value
			}
		}
		return match
	})
}

// TemplateData 是模板渲染数据：inputs / secrets / continue。
type TemplateData struct {
	Inputs   map[string]string
	Secrets  map[string]string
	Continue map[string]any
}

func flattenTemplateData(templateData TemplateData) map[string]string {
	flattened := map[string]string{}
	for key, value := range templateData.Inputs {
		flattened["inputs."+key] = value
	}
	for key, value := range templateData.Secrets {
		flattened["secrets."+key] = value
	}
	return flattened
}

func secretToFQSNMap(secretNames []string, parentPackages []interfaces.PackageIdentifier) map[string]string {
	result := map[string]string{}
	parentSlugs := make([]string, len(parentPackages))
	for i, pkg := range parentPackages {
		parentSlugs[i] = PackageIdentifierToShorthandSlug(pkg)
	}
	for _, secret := range secretNames {
		parts := append(append([]string{}, parentSlugs...), secret)
		result[secret] = "${{ secrets." + strings.Join(parts, "/") + " }}"
	}
	return result
}

func extractFQSNMap(rawContent string, parentPackages []interfaces.PackageIdentifier) map[string]string {
	templateVars := GetTemplateVariables(rawContent)
	secrets := make([]string, 0, len(templateVars))
	for _, v := range templateVars {
		if strings.HasPrefix(v, "secrets.") {
			secrets = append(secrets, strings.Replace(v, "secrets.", "", 1))
		}
	}
	return secretToFQSNMap(secrets, parentPackages)
}

// extractRenderedSecretsMap 把所有 FQSN 解析成用户密钥值或具体密钥位置。
func extractRenderedSecretsMap(
	rawContent string,
	platformClient interfaces.PlatformClient,
	alwaysUseProxy bool,
) (map[string]string, error) {
	templateVars := GetTemplateVariables(rawContent)
	fqsns := make([]interfaces.FQSN, 0, len(templateVars))
	for _, v := range templateVars {
		if !strings.HasPrefix(v, "secrets.") {
			continue
		}
		fqsn, err := interfaces.DecodeFQSN(strings.Replace(v, "secrets.", "", 1))
		if err != nil {
			return nil, err
		}
		fqsns = append(fqsns, fqsn)
	}

	secretResults, err := platformClient.ResolveFQSNs(fqsns)
	if err != nil {
		return nil, err
	}

	result := map[string]string{}
	for _, secretResult := range secretResults {
		if secretResult == nil {
			continue
		}
		encodedFQSN := interfaces.EncodeFQSN(secretResult.FQSN)
		if secretResult.Value != nil && !alwaysUseProxy {
			result[encodedFQSN] = *secretResult.Value
		} else {
			encodedLocation, err := interfaces.EncodeSecretLocation(secretResult.SecretLocation)
			if err != nil {
				return nil, err
			}
			result[encodedFQSN] = "${{ secrets." + encodedLocation + " }}"
		}
	}
	return result, nil
}

// UnrollAssistantOptions 对应 TS 的 UnrollAssistantOptions 联合类型。
type UnrollAssistantOptions struct {
	PlatformClient       interfaces.PlatformClient
	InjectRequestOptions *schemas.RequestOptions
	CurrentUserSlug      string
	InjectBlocks         []interfaces.PackageIdentifier
	AllowlistedBlocks    []interfaces.PackageSlug
	BlocklistedBlocks    []interfaces.PackageSlug
	RenderSecrets        bool
	AlwaysUseProxy       bool
}

// UnrollAssistant 从 registry 读取包内容并展开为 assistant 配置。
func UnrollAssistant(
	id interfaces.PackageIdentifier,
	registry interfaces.Registry,
	options UnrollAssistantOptions,
) (config_yaml.ConfigResult[schemas.AssistantUnrolled], error) {
	rawContent, err := registry.GetContent(id)
	if err != nil {
		return config_yaml.ConfigResult[schemas.AssistantUnrolled]{}, err
	}
	return UnrollAssistantFromContent(id, rawContent, registry, options)
}

// ReplaceInputsWithSecrets 把 ${{ inputs.x }} 替换成 ${{ secrets.x }}。
func ReplaceInputsWithSecrets(yamlContent string) string {
	inputsToSecretsMap := map[string]string{}
	for _, v := range GetTemplateVariables(yamlContent) {
		if strings.HasPrefix(v, "inputs.") {
			inputsToSecretsMap[v] = "${{ " + strings.Replace(v, "inputs.", "secrets.", 1) + " }}"
		}
	}
	return FillTemplateVariables(yamlContent, inputsToSecretsMap)
}

func renderTemplateData(rawYaml string, templateData TemplateData) string {
	if templateData.Inputs == nil {
		templateData.Inputs = map[string]string{}
	}
	if templateData.Secrets == nil {
		templateData.Secrets = map[string]string{}
	}
	if templateData.Continue == nil {
		templateData.Continue = map[string]any{}
	}
	return FillTemplateVariables(rawYaml, flattenTemplateData(templateData))
}

// UnrollAssistantFromContent 解析原始内容、展开块并把密钥模板转换为 FQSN。
func UnrollAssistantFromContent(
	id interfaces.PackageIdentifier,
	rawYaml string,
	registry interfaces.Registry,
	options UnrollAssistantOptions,
) (config_yaml.ConfigResult[schemas.AssistantUnrolled], error) {
	parsedYaml, err := parseMarkdownRuleOrConfigYaml(rawYaml, id)
	if err != nil {
		return config_yaml.ConfigResult[schemas.AssistantUnrolled]{}, err
	}

	unrolled := UnrollBlocks(
		parsedYaml,
		registry,
		options.InjectBlocks,
		options.AllowlistedBlocks,
		options.BlocklistedBlocks,
		options.InjectRequestOptions,
	)

	unrolledConfig := schemas.AssistantUnrolled{}
	if unrolled.Config != nil {
		unrolledConfig = *unrolled.Config
	}
	rawUnrolledYamlBytes, err := yaml.Marshal(unrolledConfig)
	if err != nil {
		return config_yaml.ConfigResult[schemas.AssistantUnrolled]{}, err
	}
	rawUnrolledYaml := string(rawUnrolledYamlBytes)

	// 块里的密钥模板补全 assistant 的包路径，转成 FQSN。
	templatedYaml := renderTemplateData(rawUnrolledYaml, TemplateData{
		Secrets: extractFQSNMap(rawUnrolledYaml, []interfaces.PackageIdentifier{id}),
	})

	if !options.RenderSecrets {
		parsed, err := ParseAssistantUnrolled(templatedYaml)
		if err != nil {
			return config_yaml.ConfigResult[schemas.AssistantUnrolled]{}, err
		}
		return makeUnrollResult(parsed, []config_yaml.ConfigValidationError{}, false, mapString(parsed, "name")), nil
	}

	secrets, err := extractRenderedSecretsMap(templatedYaml, options.PlatformClient, options.AlwaysUseProxy)
	if err != nil {
		return config_yaml.ConfigResult[schemas.AssistantUnrolled]{}, err
	}
	renderedYaml := renderTemplateData(templatedYaml, TemplateData{Secrets: secrets})

	renderedConfig, err := ParseAssistantUnrolled(renderedYaml)
	if err != nil {
		return config_yaml.ConfigResult[schemas.AssistantUnrolled]{}, err
	}
	return makeUnrollResult(renderedConfig, unrolled.Errors, unrolled.ConfigLoadInterrupted, mapString(renderedConfig, "name")), nil
}

func mapString(m map[string]any, key string) string {
	if value, ok := m[key].(string); ok {
		return value
	}
	return ""
}

func makeUnrollResult(
	config schemas.AssistantUnrolled,
	errs []config_yaml.ConfigValidationError,
	interrupted bool,
	name string,
) config_yaml.ConfigResult[schemas.AssistantUnrolled] {
	result := config_yaml.ConfigResult[schemas.AssistantUnrolled]{
		Config:                &config,
		Errors:                errs,
		ConfigLoadInterrupted: interrupted,
	}
	if name != "" {
		result.ConfigName = &name
	}
	return result
}

func init() {
	config_yaml.RegisterConfigYAMLParser(func(content string) (map[string]any, error) {
		return ParseConfigYaml(content)
	})
}

func isPackageAllowed(
	pkgID interfaces.PackageIdentifier,
	allowlistedBlocks []interfaces.PackageSlug,
	blocklistedBlocks []interfaces.PackageSlug,
) bool {
	// 只有 slug 型块可以列入允许/禁止名单。
	if pkgID.URIType != interfaces.URITypeSlug {
		return true
	}
	packageSlug := interfaces.PackageSlug{
		OwnerSlug:   pkgID.FullSlug.OwnerSlug,
		PackageSlug: pkgID.FullSlug.PackageSlug,
	}
	if allowlistedBlocks != nil {
		allowed := false
		for _, block := range allowlistedBlocks {
			if interfaces.PackageSlugsEqual(block, packageSlug) {
				allowed = true
				break
			}
		}
		if !allowed {
			return false
		}
	}
	if blocklistedBlocks != nil {
		for _, block := range blocklistedBlocks {
			if interfaces.PackageSlugsEqual(block, packageSlug) {
				return false
			}
		}
	}
	return true
}

func blockError(uses any, err error, filePath string) config_yaml.ConfigValidationError {
	if filePath != "" {
		return config_yaml.ConfigValidationError{
			Fatal:   false,
			Message: fmt.Sprintf("%s.\n> %s", err.Error(), filePath),
		}
	}
	encoded, _ := json.Marshal(uses)
	return config_yaml.ConfigValidationError{
		Fatal:   false,
		Message: fmt.Sprintf("%s.\n> %s", err.Error(), string(encoded)),
	}
}

func usesFilePath(uses any) string {
	if record, ok := uses.(map[string]any); ok {
		if path, ok := record["filePath"].(string); ok {
			return path
		}
	}
	return ""
}

// UnrollBlocks 展开 assistant 中所有 uses/with 块、规则引用与注入块，并按类型去重。
func UnrollBlocks(
	assistant schemas.ConfigYaml,
	registry interfaces.Registry,
	injectBlocks []interfaces.PackageIdentifier,
	allowlistedBlocks []interfaces.PackageSlug,
	blocklistedBlocks []interfaces.PackageSlug,
	injectRequestOptions *schemas.RequestOptions,
) config_yaml.ConfigResult[schemas.AssistantUnrolled] {
	errorsList := []config_yaml.ConfigValidationError{}

	unrolledAssistant := schemas.AssistantUnrolled{}
	if name, ok := assistant["name"]; ok {
		unrolledAssistant["name"] = name
	}
	if version, ok := assistant["version"]; ok {
		unrolledAssistant["version"] = version
	}
	if injectRequestOptions != nil {
		merged := mergeRequestOptionsMaps(asStringMap(assistant["requestOptions"]), requestOptionsToMap(injectRequestOptions))
		if merged != nil {
			unrolledAssistant["requestOptions"] = merged
		}
	} else if options, ok := assistant["requestOptions"]; ok {
		unrolledAssistant["requestOptions"] = options
	}

	sections := []BlockType{"models", "context", "data", "mcpServers", "prompts", "docs"}

	type sectionResult struct {
		section string
		blocks  []any
		// hasBlocks 区分“该 section 不存在”（false）与“存在但为空/全被过滤”（true）。
		hasBlocks bool
		errors    []config_yaml.ConfigValidationError
	}
	sectionResults := make([]sectionResult, len(sections))

	var sectionsWG sync.WaitGroup
	for i, section := range sections {
		sectionsWG.Add(1)
		go func(i int, section BlockType) {
			defer sectionsWG.Done()
			list := listOf(assistant, string(section))
			if list == nil {
				sectionResults[i] = sectionResult{section: string(section)}
				return
			}
			results := make([]any, len(list))
			resultErrors := make([]*config_yaml.ConfigValidationError, len(list))

			var blocksWG sync.WaitGroup
			for j, rawBlock := range list {
				blocksWG.Add(1)
				go func(j int, rawBlock any) {
					defer blocksWG.Done()
					blockRecord, ok := rawBlock.(map[string]any)
					if !ok {
						results[j] = rawBlock
						return
					}
					uses, hasUses := blockRecord["uses"]
					if !hasUses {
						results[j] = rawBlock
						return
					}
					usesValue, _ := uses.(string)
					blockIdentifier := interfaces.DecodePackageIdentifier(usesValue)

					if !isPackageAllowed(blockIdentifier, allowlistedBlocks, blocklistedBlocks) {
						var encoded string
						if blockIdentifier.URIType == interfaces.URITypeSlug {
							encoded = interfaces.EncodePackageSlug(interfaces.PackageSlug{
								OwnerSlug:   blockIdentifier.FullSlug.OwnerSlug,
								PackageSlug: blockIdentifier.FullSlug.PackageSlug,
							})
						} else {
							encoded, _ = interfaces.EncodePackageIdentifier(blockIdentifier)
						}
						err := fmt.Errorf("%s is block listed and can not be used.", encoded)
						jsonUses, _ := json.Marshal(uses)
						fmt.Fprintf(os.Stderr, "Failed to unroll block %s: %s\n", string(jsonUses), err.Error())
						blockErr := blockError(uses, err, usesFilePath(uses))
						resultErrors[j] = &blockErr
						return
					}

					blockConfigYaml, err := ResolveBlock(blockIdentifier, asStringMap(blockRecord["with"]), registry)
					if err != nil {
						jsonUses, _ := json.Marshal(uses)
						fmt.Fprintf(os.Stderr, "Failed to unroll block %s: %s\n", string(jsonUses), err.Error())
						blockErr := blockError(uses, err, usesFilePath(uses))
						resultErrors[j] = &blockErr
						return
					}
					sectionBlocks := listOf(blockConfigYaml, string(section))
					if len(sectionBlocks) > 0 && sectionBlocks[0] != nil {
						var overrides map[string]any
						if overrideRecord, ok := blockRecord["override"].(map[string]any); ok {
							overrides = overrideRecord
						}
						results[j] = MergeOverrides(sectionBlocks[0], overrides)
						return
					}
					results[j] = nil
				}(j, rawBlock)
			}
			blocksWG.Wait()

			sectionErrors := []config_yaml.ConfigValidationError{}
			for _, resultErr := range resultErrors {
				if resultErr != nil {
					sectionErrors = append(sectionErrors, *resultErr)
				}
			}
			sectionResults[i] = sectionResult{
				section:   string(section),
				blocks:    results,
				hasBlocks: true,
				errors:    sectionErrors,
			}
		}(i, section)
	}

	// 规则引用块并行展开。
	type rulesResult struct {
		rules    []any
		hasRules bool
		errors   []config_yaml.ConfigValidationError
	}
	var rulesOut rulesResult
	var rulesWG sync.WaitGroup
	rulesList := listOf(assistant, "rules")
	if rulesList != nil {
		rulesWG.Add(1)
		go func() {
			defer rulesWG.Done()
			results := make([]any, len(rulesList))
			resultErrors := make([]*config_yaml.ConfigValidationError, len(rulesList))
			var wg sync.WaitGroup
			for j, rawRule := range rulesList {
				wg.Add(1)
				go func(j int, rawRule any) {
					defer wg.Done()
					ruleRecord, ok := rawRule.(map[string]any)
					if !ok {
						results[j] = rawRule
						return
					}
					uses, hasUses := ruleRecord["uses"]
					if !hasUses {
						results[j] = rawRule
						return
					}
					usesValue, _ := uses.(string)
					blockConfigYaml, err := ResolveBlock(
						interfaces.DecodePackageIdentifier(usesValue),
						asStringMap(ruleRecord["with"]),
						registry,
					)
					if err != nil {
						fmt.Fprintf(os.Stderr, "Failed to unroll block %s: %s\n", usesValue, err.Error())
						ruleErr := config_yaml.ConfigValidationError{
							Fatal:   false,
							Message: fmt.Sprintf("%s:\n%s", err.Error(), usesValue),
						}
						resultErrors[j] = &ruleErr
						return
					}
					ruleBlocks := listOf(blockConfigYaml, "rules")
					if len(ruleBlocks) > 0 && ruleBlocks[0] != nil {
						results[j] = ruleBlocks[0]
					} else {
						results[j] = nil
					}
				}(j, rawRule)
			}
			wg.Wait()
			ruleErrors := []config_yaml.ConfigValidationError{}
			for _, resultErr := range resultErrors {
				if resultErr != nil {
					ruleErrors = append(ruleErrors, *resultErr)
				}
			}
			rulesOut = rulesResult{rules: results, hasRules: true, errors: ruleErrors}
		}()
	} else {
		rulesOut = rulesResult{hasRules: false, errors: []config_yaml.ConfigValidationError{}}
	}

	// 注入块并行展开。
	type injectedBlock struct {
		blockType     BlockType
		resolvedBlock schemas.ConfigYaml
		source        *string
	}
	type injectedResult struct {
		blocks []injectedBlock
		errors []config_yaml.ConfigValidationError
	}
	var injectedOut injectedResult
	var injectedWG sync.WaitGroup
	if injectBlocks != nil {
		injectedWG.Add(1)
		go func() {
			defer injectedWG.Done()
			type injectionSlot struct {
				block *injectedBlock
				err   *config_yaml.ConfigValidationError
			}
			slots := make([]injectionSlot, len(injectBlocks))
			var wg sync.WaitGroup
			for j, injectBlock := range injectBlocks {
				wg.Add(1)
				go func(j int, injectBlock interfaces.PackageIdentifier) {
					defer wg.Done()
					content, err := registry.GetContent(injectBlock)
					if err != nil {
						slots[j] = injectionSlot{err: injectionError(injectBlock, err)}
						return
					}
					withSecrets := ReplaceInputsWithSecrets(content)
					withFQSNs := renderTemplateData(withSecrets, TemplateData{
						Secrets: extractFQSNMap(withSecrets, []interfaces.PackageIdentifier{injectBlock}),
					})
					resolvedBlock, err := parseMarkdownRuleOrConfigYaml(withFQSNs, injectBlock)
					if err != nil {
						slots[j] = injectionSlot{err: injectionError(injectBlock, err)}
						return
					}
					blockType := GetBlockType(resolvedBlock)
					if blockType == nil {
						slots[j] = injectionSlot{}
						return
					}
					var source *string
					if injectBlock.URIType == interfaces.URITypeFile {
						fileURI := injectBlock.FileURI
						source = &fileURI
					}
					slots[j] = injectionSlot{block: &injectedBlock{
						blockType:     *blockType,
						resolvedBlock: resolvedBlock,
						source:        source,
					}}
				}(j, injectBlock)
			}
			wg.Wait()
			injectedErrors := []config_yaml.ConfigValidationError{}
			injectedBlocks := []injectedBlock{}
			for _, slot := range slots {
				if slot.err != nil {
					injectedErrors = append(injectedErrors, *slot.err)
				} else if slot.block != nil {
					injectedBlocks = append(injectedBlocks, *slot.block)
				}
			}
			injectedOut = injectedResult{blocks: injectedBlocks, errors: injectedErrors}
		}()
	} else {
		injectedOut = injectedResult{blocks: []injectedBlock{}, errors: []config_yaml.ConfigValidationError{}}
	}

	sectionsWG.Wait()
	rulesWG.Wait()
	injectedWG.Wait()

	for _, sectionResult := range sectionResults {
		if len(sectionResult.errors) > 0 {
			errorsList = append(errorsList, sectionResult.errors...)
		}
	}
	errorsList = append(errorsList, rulesOut.errors...)
	errorsList = append(errorsList, injectedOut.errors...)

	detector := NewBlockDuplicationDetector()

	for _, sectionResult := range sectionResults {
		if !sectionResult.hasBlocks {
			continue
		}
		filtered := make([]any, 0, len(sectionResult.blocks))
		for _, block := range sectionResult.blocks {
			if !detector.IsDuplicated(block, BlockType(sectionResult.section)) {
				filtered = append(filtered, block)
			}
		}
		unrolledAssistant[sectionResult.section] = filtered
	}

	if rulesOut.hasRules {
		filtered := make([]any, 0, len(rulesOut.rules))
		for _, rule := range rulesOut.rules {
			if !detector.IsDuplicated(rule, "rules") {
				filtered = append(filtered, rule)
			}
		}
		unrolledAssistant["rules"] = filtered
	}

	for _, injected := range injectedOut.blocks {
		key := string(injected.blockType)
		existing, _ := unrolledAssistant[key].([]any)
		if existing == nil {
			existing = []any{}
		}
		for _, block := range injectLocalSourceFile(injected.blockType, injected.resolvedBlock, injected.source) {
			if !detector.IsDuplicated(block, injected.blockType) {
				existing = append(existing, block)
			}
		}
		unrolledAssistant[key] = existing
	}

	var errorsOut []config_yaml.ConfigValidationError
	if len(errorsList) > 0 {
		errorsOut = errorsList
	}
	return makeUnrollResult(unrolledAssistant, errorsOut, false, mapString(unrolledAssistant, "name"))
}

func injectionError(injectBlock interfaces.PackageIdentifier, err error) *config_yaml.ConfigValidationError {
	var target string
	if injectBlock.URIType == interfaces.URITypeFile {
		target = injectBlock.FileURI
	} else {
		target = interfaces.EncodeFullSlug(injectBlock.FullSlug)
	}
	jsonBlock, _ := json.Marshal(injectBlock)
	fmt.Fprintf(os.Stderr, "Failed to unroll block %s: %s\n", string(jsonBlock), err.Error())
	return &config_yaml.ConfigValidationError{
		Fatal:   false,
		Message: fmt.Sprintf("%s.\n> %s", err.Error(), target),
	}
}

func injectLocalSourceFile(blockType BlockType, resolvedBlock schemas.ConfigYaml, source *string) []any {
	blocks := listOf(resolvedBlock, string(blockType))
	if blocks == nil {
		blocks = []any{}
	}
	if source == nil {
		return blocks
	}
	if blockType == "rules" {
		result := make([]any, 0, len(blocks))
		for _, block := range blocks {
			if s, ok := block.(string); ok {
				result = append(result, map[string]any{
					"sourceFile": *source,
					"name":       s,
					"rule":       s,
				})
				continue
			}
			if record, ok := block.(map[string]any); ok {
				record["sourceFile"] = *source
			}
			result = append(result, block)
		}
		return result
	}
	result := make([]any, 0, len(blocks))
	for _, block := range blocks {
		if record, ok := block.(map[string]any); ok {
			copied := cloneMap(record)
			copied["sourceFile"] = *source
			result = append(result, copied)
		} else {
			result = append(result, block)
		}
	}
	return result
}

// ResolveBlock 读取块内容，把输入转成 FQSN 并校验为块结构。
func ResolveBlock(
	id interfaces.PackageIdentifier,
	inputs map[string]any,
	registry interfaces.Registry,
) (schemas.AssistantUnrolled, error) {
	rawYaml, err := registry.GetContent(id)
	if err != nil {
		return nil, err
	}

	renderedInputs := inputsToFQSNs(inputs, id)
	templatedYaml := renderTemplateData(rawYaml, TemplateData{
		Inputs:  renderedInputs,
		Secrets: extractFQSNMap(rawYaml, []interfaces.PackageIdentifier{id}),
	})

	unresolvedInputs := []string{}
	for _, v := range GetTemplateVariables(templatedYaml) {
		if strings.HasPrefix(v, "inputs.") {
			unresolvedInputs = append(unresolvedInputs, v)
		}
	}
	if len(unresolvedInputs) > 0 {
		missing := make([]string, len(unresolvedInputs))
		for i, v := range unresolvedInputs {
			missing[i] = strings.Replace(v, "inputs.", "", 1)
		}
		blockName := PackageIdentifierToShorthandSlug(id)
		return nil, fmt.Errorf(
			`Missing required input(s) for block "%s": %s. Please provide these values in the "with" block.`,
			blockName,
			strings.Join(missing, ", "),
		)
	}

	parsed, err := ParseMarkdownRuleOrAssistantUnrolled(templatedYaml, id)
	if err != nil {
		return nil, err
	}
	if id.URIType == interfaces.URITypeSlug {
		if servers := listOf(parsed, "mcpServers"); len(servers) > 0 {
			if server, ok := servers[0].(map[string]any); ok {
				server["sourceSlug"] = id.FullSlug.OwnerSlug + "/" + id.FullSlug.PackageSlug
			}
		}
	}
	return parsed, nil
}

// ParseMarkdownRuleOrAssistantUnrolled 先按 YAML 块解析，失败再按 markdown rule 解析。
func ParseMarkdownRuleOrAssistantUnrolled(content string, id interfaces.PackageIdentifier) (schemas.AssistantUnrolled, error) {
	return parseYamlOrMarkdownRule(content, id, ParseBlock)
}

func parseMarkdownRuleOrConfigYaml(content string, id interfaces.PackageIdentifier) (schemas.ConfigYaml, error) {
	return parseYamlOrMarkdownRule(content, id, ParseConfigYaml)
}

func parseYamlOrMarkdownRule(
	content string,
	id interfaces.PackageIdentifier,
	parseYamlFn func(string) (map[string]any, error),
) (map[string]any, error) {
	parsedYaml, yamlErr := parseYamlFn(content)
	if yamlErr == nil {
		return parsedYaml, nil
	}

	if id.URIType == interfaces.URITypeFile &&
		(strings.HasSuffix(id.FileURI, ".yaml") || strings.HasSuffix(id.FileURI, ".yml")) {
		return nil, yamlErr
	}

	rule := markdown.MarkdownToRule(content, id, nil)
	return map[string]any{
		"name":    rule.Name,
		"version": "1.0.0",
		"rules":   []any{ruleObjectToMap(rule)},
	}, nil
}

func ruleObjectToMap(rule schemas.RuleObject) map[string]any {
	out := map[string]any{
		"name": rule.Name,
		"rule": rule.Rule,
	}
	if rule.Description != nil {
		out["description"] = *rule.Description
	}
	if rule.Globs != nil {
		out["globs"] = rule.Globs
	}
	if rule.Regex != nil {
		out["regex"] = rule.Regex
	}
	if rule.AlwaysApply != nil {
		out["alwaysApply"] = *rule.AlwaysApply
	}
	if rule.Invokable != nil {
		out["invokable"] = *rule.Invokable
	}
	if rule.SourceFile != nil {
		out["sourceFile"] = *rule.SourceFile
	}
	return out
}

func inputsToFQSNs(
	inputs map[string]any,
	blockIdentifier interfaces.PackageIdentifier,
) map[string]string {
	renderedInputs := map[string]string{}
	for key, value := range inputs {
		if value == nil {
			fmt.Fprintf(os.Stderr, "Skipping input %q with invalid value type: <nil>. Expected string.\n", key)
			continue
		}
		s, ok := value.(string)
		if !ok {
			fmt.Fprintf(os.Stderr, "Skipping input %q with invalid value type: %T. Expected string.\n", key, value)
			continue
		}
		renderedInputs[key] = renderTemplateData(s, TemplateData{
			Secrets: extractFQSNMap(s, []interfaces.PackageIdentifier{blockIdentifier}),
		})
	}
	return renderedInputs
}

// MergeOverrides 把 overrides 的所有键写入 block（原地覆盖）。
func MergeOverrides(block any, overrides map[string]any) any {
	record, ok := block.(map[string]any)
	if !ok {
		return block
	}
	for key, value := range overrides {
		record[key] = value
	}
	return record
}

func parseYAML(content string) (any, error) {
	var parsed any
	if err := yaml.Unmarshal([]byte(content), &parsed); err != nil {
		return nil, err
	}
	return parsed, nil
}

var yamlLineRegex = regexp.MustCompile(`line (\d+)`)

// formatYamlParseError 只返回 YAML 出错行号，不回显源码（可能包含已渲染的密钥）。
func formatYamlParseError(err error) string {
	if err == nil {
		return ""
	}
	var typeErr *yaml.TypeError
	if errors.As(err, &typeErr) {
		if len(typeErr.Errors) > 0 {
			if match := yamlLineRegex.FindStringSubmatch(typeErr.Errors[0]); len(match) > 1 {
				return "Invalid YAML at line " + match[1]
			}
		}
		return "Invalid YAML"
	}
	msg := err.Error()
	if strings.HasPrefix(msg, "yaml:") {
		if match := yamlLineRegex.FindStringSubmatch(msg); len(match) > 1 {
			return "Invalid YAML at line " + match[1]
		}
		return "Invalid YAML"
	}
	return ""
}

func formatZodIssueMessage(message string) string {
	if strings.Contains(message, "invalid enum value") {
		return "Invalid enum value"
	}
	if strings.Contains(message, "unrecognized") {
		return "Unrecognized key(s) in object"
	}
	if strings.Contains(message, "missing required field") {
		return "Required"
	}
	return message
}

func formatZodError(err error) string {
	if err == nil {
		return "Validation failed"
	}
	if yamlError := formatYamlParseError(err); yamlError != "" {
		return yamlError
	}
	message := err.Error()
	path := []string{}
	rest := message
	for {
		if strings.HasPrefix(rest, `field "`) {
			end := strings.Index(rest[len(`field "`):], `"`)
			if end < 0 {
				break
			}
			path = append(path, rest[len(`field "`):len(`field "`)+end])
			rest = strings.TrimPrefix(rest[len(`field "`)+end+1:], ": ")
			continue
		}
		if strings.HasPrefix(rest, "item ") {
			colon := strings.Index(rest, ":")
			if colon < 0 {
				break
			}
			path = append(path, strings.TrimSpace(rest[len("item "):colon]))
			rest = strings.TrimPrefix(rest[colon+1:], " ")
			continue
		}
		break
	}
	issue := formatZodIssueMessage(rest)
	if len(path) > 0 {
		return strings.Join(path, ".") + ": " + issue
	}
	return issue
}
