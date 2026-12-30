// 各模型的 Fill-in-the-Middle 提示词模板（字符串或前缀/后缀编译函数）。
// 来源：core/autocomplete/templating/AutocompleteTemplate.ts
package templating

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// CompilePrefixSuffixFunc 在多文件场景下把片段注入 prefix/suffix 并返回编译后的两者。
type CompilePrefixSuffixFunc func(
	prefix string,
	suffix string,
	filepath string,
	reponame string,
	snippetsList []snippets.AutocompleteSnippet,
	workspaceUris []string,
) (string, string)

// TemplateFunc 根据上下文生成完整提示词。
type TemplateFunc func(
	prefix string,
	suffix string,
	filepath string,
	reponame string,
	language string,
	snippetsList []snippets.AutocompleteSnippet,
	workspaceUris []string,
) string

// AutocompleteTemplate 是模型模板：Template 为 string 或 TemplateFunc。
type AutocompleteTemplate struct {
	CompilePrefixSuffix CompilePrefixSuffixFunc
	Template            any
	CompletionOptions   *core.BaseCompletionOptions
}

func stopOptions(stops ...string) *core.BaseCompletionOptions {
	return &core.BaseCompletionOptions{Stop: stops}
}

// stringifyURIPath 复现 TS 模板字符串对 {uri, uniquePath} 对象的插值结果（"[object Object]"）。
// shortcut: TS 的 codegeex 模板直接插值 relativePaths[i] 对象，实际输出 "[object Object]"（疑似上游 bug）；
// 为保持 1:1 行为暂与 TS 一致，上游改成 .uniquePath 时再同步。
func stringifyURIPath(coreutil.UniqueURIPath) string {
	return "[object Object]"
}

// getFileName 对应 TS 模板内的 getFileName：file:// URI 用唯一相对路径，其余原样返回。
func getFileName(snippet coreutil.UniqueURIPath) string {
	if strings.HasPrefix(snippet.URI, "file://") {
		return snippet.UniquePath
	}
	return snippet.URI
}

// https://huggingface.co/stabilityai/stable-code-3b
var stableCodeFimTemplate = AutocompleteTemplate{
	Template: "<fim_prefix>{{{prefix}}}<fim_suffix>{{{suffix}}}<fim_middle>",
	CompletionOptions: stopOptions(
		"<fim_prefix>",
		"<fim_suffix>",
		"<fim_middle>",
		"<file_sep>",
		"<|endoftext|>",
		"</fim_middle>",
		"</code>",
	),
}

// https://github.com/QwenLM/Qwen2.5-Coder?tab=readme-ov-file#3-file-level-code-completion-fill-in-the-middle
var qwenCoderFimTemplate = AutocompleteTemplate{
	Template: "<|fim_prefix|>{{{prefix}}}<|fim_suffix|>{{{suffix}}}<|fim_middle|>",
	CompletionOptions: stopOptions(
		"<|endoftext|>",
		"<|fim_prefix|>",
		"<|fim_middle|>",
		"<|fim_suffix|>",
		"<|fim_pad|>",
		"<|repo_name|>",
		"<|file_sep|>",
		"<|im_start|>",
		"<|im_end|>",
	),
}

const qwenSystemSeparator = "<|system_separator_istruction_repository_level|>"

// Qwen 多文件 FIM 模板（仓库级自动补全）。
var qwenMultifileFimTemplate = AutocompleteTemplate{
	CompilePrefixSuffix: func(
		prefix string,
		suffix string,
		filepath string,
		reponame string,
		snippetsList []snippets.AutocompleteSnippet,
		workspaceUris []string,
	) (string, string) {
		if len(snippetsList) == 0 {
			return prefix, suffix
		}

		uris := make([]string, 0, len(snippetsList)+1)
		for _, snippet := range snippetsList {
			if snippet.Filepath != "" {
				uris = append(uris, snippet.Filepath)
			} else {
				uris = append(uris, "Untitled.txt")
			}
		}
		uris = append(uris, filepath)
		relativePaths := coreutil.GetShortestUniqueRelativeURIPaths(uris, workspaceUris)

		fileContents := make([]string, len(snippetsList))
		for i, snippet := range snippetsList {
			fileContents[i] = "<|file_sep|>" + getFileName(relativePaths[i]) + "\n" + snippet.Content
		}

		fullPrefix := "<|repo_name|>" + reponame + "\n" + strings.Join(fileContents, "\n") + "\n<|file_sep|>" +
			getFileName(relativePaths[len(relativePaths)-1]) + qwenSystemSeparator + prefix
		return fullPrefix, suffix
	},
	Template: func(prefix, suffix, _filepath, _reponame, _language string, _snippets []snippets.AutocompleteSnippet, _workspaceUris []string) string {
		if strings.Contains(prefix, qwenSystemSeparator) {
			parts := strings.Split(prefix, qwenSystemSeparator)
			beforeSeparator := parts[0]
			combinedAfterSeparator := strings.Join(parts[1:], "")
			return beforeSeparator + "\n<|fim_prefix|>" + combinedAfterSeparator + "<|fim_suffix|>" + suffix + "<|fim_middle|>"
		}
		return "<|fim_prefix|>" + prefix + "<|fim_suffix|>" + suffix + "<|fim_middle|>"
	},
	CompletionOptions: stopOptions(
		"<|endoftext|>",
		"<|fim_prefix|>",
		"<|fim_middle|>",
		"<|fim_suffix|>",
		"<|fim_pad|>",
		"<|repo_name|>",
		"<|file_sep|>",
		"<|im_start|>",
		"<|im_end|>",
	),
}

// https://www.ibm.com/granite/docs/models/granite#fim
var granite4FimTemplate = AutocompleteTemplate{
	Template: "<|fim_prefix|>{{{prefix}}}<|fim_suffix|>{{{suffix}}}<|fim_middle|>",
	CompletionOptions: stopOptions(
		"<|end_of_text|>",
		"<|fim_prefix|>",
		"<|fim_middle|>",
		"<|fim_suffix|>",
		"<|fim_pad|>",
	),
}

var seedCoderFimTemplate = AutocompleteTemplate{
	Template: "<[fim-prefix]>{{{prefix}}}<[fim-suffix]>{{{suffix}}}<[fim-middle]>",
	CompletionOptions: stopOptions(
		"<[end▁of▁sentence]>",
		"<[fim-prefix]>",
		"<[fim-middle]>",
		"<[fim-suffix]>",
		"<[PAD▁TOKEN]>",
		"<[SEP▁TOKEN]>",
		"<[begin▁of▁sentence]>",
	),
}

var codestralFimTemplate = AutocompleteTemplate{
	Template:          "[SUFFIX]{{{suffix}}}[PREFIX]{{{prefix}}}",
	CompletionOptions: stopOptions("[PREFIX]", "[SUFFIX]"),
}

var codestralMultifileFimTemplate = AutocompleteTemplate{
	CompilePrefixSuffix: func(
		prefix string,
		suffix string,
		filepath string,
		reponame string,
		snippetsList []snippets.AutocompleteSnippet,
		workspaceUris []string,
	) (string, string) {
		if len(snippetsList) == 0 {
			if strings.TrimSpace(suffix) == "" && strings.TrimSpace(prefix) == "" {
				return "+++++ " + coreutil.GetLastNURIRelativePathParts(workspaceUris, filepath, 2) + "\n" + prefix, suffix
			}
			return prefix, suffix
		}

		uris := make([]string, 0, len(snippetsList)+1)
		for _, snippet := range snippetsList {
			if snippet.Filepath != "" {
				uris = append(uris, snippet.Filepath)
			} else {
				uris = append(uris, "file:///Untitled.txt")
			}
		}
		uris = append(uris, filepath)
		relativePaths := coreutil.GetShortestUniqueRelativeURIPaths(uris, workspaceUris)

		otherFilesList := make([]string, len(snippetsList))
		for i, snippet := range snippetsList {
			if snippet.Type == snippets.AutocompleteSnippetTypeDiff {
				otherFilesList[i] = snippet.Content
				continue
			}
			otherFilesList[i] = "+++++ " + getFileName(relativePaths[i]) + " \n" + snippet.Content
		}
		otherFiles := strings.Join(otherFilesList, "\n\n")

		return otherFiles + "\n\n+++++ " + getFileName(relativePaths[len(relativePaths)-1]) + "\n" + prefix, suffix
	},
	Template: func(prefix, suffix, _filepath, _reponame, _language string, _snippets []snippets.AutocompleteSnippet, _workspaceUris []string) string {
		return "[SUFFIX]" + suffix + "[PREFIX]" + prefix
	},
	CompletionOptions: stopOptions("[PREFIX]", "[SUFFIX]", "\n+++++ "),
}

var mercuryMultifileFimTemplate = AutocompleteTemplate{
	CompilePrefixSuffix: func(
		prefix string,
		suffix string,
		filepath string,
		reponame string,
		snippetsList []snippets.AutocompleteSnippet,
		workspaceUris []string,
	) (string, string) {
		// 当前片段格式与 mercury 不兼容，TS 侧直接清空片段列表
		snippetsList = nil

		if len(snippetsList) == 0 {
			if strings.TrimSpace(suffix) == "" && strings.TrimSpace(prefix) == "" {
				return "<|file_sep|>" + coreutil.GetLastNURIRelativePathParts(workspaceUris, filepath, 2) +
					"\n<|fim_prefix|>" + prefix, suffix
			}
			return prefix, suffix
		}

		// 以下分支在 snippetsList 被清空后不会执行，保留与 TS 相同的结构
		uris := make([]string, 0, len(snippetsList)+1)
		for _, snippet := range snippetsList {
			if snippet.Filepath != "" {
				uris = append(uris, snippet.Filepath)
			} else {
				uris = append(uris, "file:///Untitled.txt")
			}
		}
		uris = append(uris, filepath)
		relativePaths := coreutil.GetShortestUniqueRelativeURIPaths(uris, workspaceUris)

		otherFilesList := make([]string, len(snippetsList))
		for i, snippet := range snippetsList {
			if snippet.Type == snippets.AutocompleteSnippetTypeDiff {
				otherFilesList[i] = snippet.Content
				continue
			}
			otherFilesList[i] = "<|file_sep|>" + getFileName(relativePaths[i]) + " \n" + snippet.Content
		}
		otherFiles := strings.Join(otherFilesList, "\n\n")
		separator := ""
		if otherFiles != "" {
			separator = "\n\n"
		}
		return otherFiles + separator + "<|file_sep|>" + getFileName(relativePaths[len(relativePaths)-1]) +
			"\n<|fim_prefix|>" + prefix, suffix
	},
	Template: func(prefix, suffix, _filepath, _reponame, _language string, _snippets []snippets.AutocompleteSnippet, _workspaceUris []string) string {
		return prefix + "<|fim_suffix|>" + suffix + "<|fim_middle|>"
	},
}

var codegemmaFimTemplate = AutocompleteTemplate{
	Template: "<|fim_prefix|>{{{prefix}}}<|fim_suffix|>{{{suffix}}}<|fim_middle|>",
	CompletionOptions: stopOptions(
		"<|fim_prefix|>",
		"<|fim_suffix|>",
		"<|fim_middle|>",
		"<|file_separator|>",
		"<end_of_turn>",
		"<eos>",
	),
}

// https://arxiv.org/pdf/2402.19173.pdf section 5.1
var starcoder2FimTemplate = AutocompleteTemplate{
	Template: func(prefix, suffix, _filename, _reponame, _language string, snippetsList []snippets.AutocompleteSnippet, _workspaceUris []string) string {
		otherFiles := ""
		if len(snippetsList) > 0 {
			contents := make([]string, len(snippetsList))
			for i, snippet := range snippetsList {
				contents[i] = snippet.Content
			}
			otherFiles = "<file_sep>" + strings.Join(contents, "<file_sep>") + "<file_sep>"
		}
		return otherFiles + "<fim_prefix>" + prefix + "<fim_suffix>" + suffix + "<fim_middle>"
	},
	CompletionOptions: stopOptions(
		"<fim_prefix>",
		"<fim_suffix>",
		"<fim_middle>",
		"<file_sep>",
		"<|endoftext|>",
	),
}

var codeLlamaFimTemplate = AutocompleteTemplate{
	Template:          "<PRE> {{{prefix}}} <SUF>{{{suffix}}} <MID>",
	CompletionOptions: stopOptions("<PRE>", "<SUF>", "<MID>", "<EOT>"),
}

// https://huggingface.co/deepseek-ai/deepseek-coder-1.3b-base
var deepseekFimTemplate = AutocompleteTemplate{
	Template: "<｜fim▁begin｜>{{{prefix}}}<｜fim▁hole｜>{{{suffix}}}<｜fim▁end｜>",
	CompletionOptions: stopOptions(
		"<｜fim▁begin｜>",
		"<｜fim▁hole｜>",
		"<｜fim▁end｜>",
		"//",
		"<｜end▁of▁sentence｜>",
	),
}

// https://github.com/THUDM/CodeGeeX4/blob/main/guides/Infilling_guideline.md
var codegeexFimTemplate = AutocompleteTemplate{
	Template: func(prefix, suffix, filepath, _reponame, language string, allSnippets []snippets.AutocompleteSnippet, workspaceUris []string) string {
		codeSnippets := make([]snippets.AutocompleteSnippet, 0, len(allSnippets))
		for _, snippet := range allSnippets {
			if snippet.Type == snippets.AutocompleteSnippetTypeCode {
				codeSnippets = append(codeSnippets, snippet)
			}
		}

		uris := make([]string, 0, len(codeSnippets)+1)
		for _, snippet := range codeSnippets {
			uris = append(uris, snippet.Filepath)
		}
		uris = append(uris, filepath)
		relativePaths := coreutil.GetShortestUniqueRelativeURIPaths(uris, workspaceUris)

		baseTemplate := "###PATH:" + stringifyURIPath(relativePaths[len(relativePaths)-1]) + "\n###LANGUAGE:" + language +
			"\n###MODE:BLOCK\n<|code_suffix|>" + suffix + "<|code_prefix|>" + prefix + "<|code_middle|>"
		if len(codeSnippets) == 0 {
			return "<|user|>\n" + baseTemplate + "<|assistant|>\n"
		}
		referencesList := make([]string, len(codeSnippets))
		for i, snippet := range codeSnippets {
			referencesList[i] = "###PATH:" + stringifyURIPath(relativePaths[i]) + "\n" + snippet.Content + "\n"
		}
		references := "###REFERENCE:\n" + strings.Join(referencesList, "###REFERENCE:\n")
		return "<|user|>\n" + references + "\n" + baseTemplate + "<|assistant|>\n"
	},
	CompletionOptions: stopOptions(
		"<|user|>",
		"<|code_suffix|>",
		"<|code_prefix|>",
		"<|code_middle|>",
		"<|assistant|>",
		"<|endoftext|>",
	),
}

var gptAutocompleteTemplate = AutocompleteTemplate{
	Template:          "```\n{{{prefix}}}[BLANK]{{{suffix}}}\n```\n\nFill in the blank to complete the code block. Your response should include only the code to replace [BLANK], without surrounding backticks.",
	CompletionOptions: stopOptions("\n"),
}

const holeFillerSystemMsg = `You are a HOLE FILLER. You are provided with a file containing holes, formatted as '{{HOLE_NAME}}'. Your TASK is to complete with a string to replace this hole with, inside a <COMPLETION/> XML tag, including context-aware indentation, if needed.  All completions MUST be truthful, accurate, well-written and correct.

## EXAMPLE QUERY:

<QUERY>
function sum_evens(lim) {
  var sum = 0;
  for (var i = 0; i < lim; ++i) {
    {{FILL_HERE}}
  }
  return sum;
}
</QUERY>

TASK: Fill the {{FILL_HERE}} hole.

## CORRECT COMPLETION

<COMPLETION>if (i % 2 === 0) {
      sum += i;
    }</COMPLETION>

## EXAMPLE QUERY:

<QUERY>
def sum_list(lst):
  total = 0
  for x in lst:
  {{FILL_HERE}}
  return total

print sum_list([1, 2, 3])
</QUERY>

## CORRECT COMPLETION:

<COMPLETION>  total += x</COMPLETION>

## EXAMPLE QUERY:

<QUERY>
// data Tree a = Node (Tree a) (Tree a) | Leaf a

// sum :: Tree Int -> Int
// sum (Node lft rgt) = sum lft + sum rgt
// sum (Leaf val)     = val

// convert to TypeScript:
{{FILL_HERE}}
</QUERY>

## CORRECT COMPLETION:

<COMPLETION>type Tree<T>
  = {$:"Node", lft: Tree<T>, rgt: Tree<T>}
  | {$:"Leaf", val: T};

function sum(tree: Tree<number>): number {
  switch (tree.$) {
    case "Node":
      return sum(tree.lft) + sum(tree.rgt);
    case "Leaf":
      return tree.val;
  }
}</COMPLETION>

## EXAMPLE QUERY:

The 5th {{FILL_HERE}} is Jupiter.

## CORRECT COMPLETION:

<COMPLETION>planet from the Sun</COMPLETION>

## EXAMPLE QUERY:

function hypothenuse(a, b) {
  return Math.sqrt({{FILL_HERE}}b ** 2);
}

## CORRECT COMPLETION:

<COMPLETION>a ** 2 + </COMPLETION>`

var holeFillerTemplate = AutocompleteTemplate{
	Template: func(prefix, suffix, _filepath, _reponame, _language string, _snippets []snippets.AutocompleteSnippet, _workspaceUris []string) string {
		// From https://github.com/VictorTaelin/AI-scripts
		return holeFillerSystemMsg +
			"\n\n<QUERY>\n" + prefix + "{{FILL_HERE}}" + suffix +
			"\n</QUERY>\nTASK: Fill the {{FILL_HERE}} hole. Answer only with the CORRECT completion, and NOTHING else. Do it now.\n<COMPLETION>"
	},
	CompletionOptions: stopOptions("</COMPLETION>"),
}

// GetTemplateForModel 按模型名选择 FIM 模板（判断顺序与 TS 一致）。
func GetTemplateForModel(model string) AutocompleteTemplate {
	lowerCaseModel := strings.ToLower(model)

	// if (lowerCaseModel.includes("starcoder2")) return starcoder2FimTemplate
	if strings.Contains(lowerCaseModel, "mercury") {
		return mercuryMultifileFimTemplate
	}
	if strings.Contains(lowerCaseModel, "qwen") && strings.Contains(lowerCaseModel, "coder") {
		return qwenMultifileFimTemplate
	}
	if strings.Contains(lowerCaseModel, "granite") && strings.Contains(lowerCaseModel, "4") {
		return granite4FimTemplate
	}
	if strings.Contains(lowerCaseModel, "seed") && strings.Contains(lowerCaseModel, "coder") {
		return seedCoderFimTemplate
	}
	if strings.Contains(lowerCaseModel, "starcoder") ||
		strings.Contains(lowerCaseModel, "star-coder") ||
		strings.Contains(lowerCaseModel, "starchat") ||
		strings.Contains(lowerCaseModel, "octocoder") ||
		strings.Contains(lowerCaseModel, "stable") ||
		strings.Contains(lowerCaseModel, "codeqwen") ||
		strings.Contains(lowerCaseModel, "qwen") {
		return stableCodeFimTemplate
	}
	if strings.Contains(lowerCaseModel, "codestral") {
		return codestralMultifileFimTemplate
	}
	if strings.Contains(lowerCaseModel, "codegemma") {
		return codegemmaFimTemplate
	}
	if strings.Contains(lowerCaseModel, "codellama") {
		return codeLlamaFimTemplate
	}
	if strings.Contains(lowerCaseModel, "deepseek") {
		return deepseekFimTemplate
	}
	if strings.Contains(lowerCaseModel, "codegeex") {
		return codegeexFimTemplate
	}
	if strings.Contains(lowerCaseModel, "gpt") ||
		strings.Contains(lowerCaseModel, "davinci-002") ||
		strings.Contains(lowerCaseModel, "claude") ||
		strings.Contains(lowerCaseModel, "granite3") ||
		strings.Contains(lowerCaseModel, "granite-3") {
		return holeFillerTemplate
	}
	return stableCodeFimTemplate
}
