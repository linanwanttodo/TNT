// 逐行解析 ```tool 代码块并产出结构化的工具调用增量。
// 来源：core/tools/systemMessageTools/toolCodeblocks/parseSystemToolCall.ts
package toolcodeblocks

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	smt "github.com/linanwanttodo/TNT/internal/core/tools/systemmessagetools"
)

var (
	toolNameLineRe     = regexp.MustCompile(`(?i)tool_?name:`)
	beginArgRe         = regexp.MustCompile(`(?i)begin_?arg:`)
	endArgRe           = regexp.MustCompile(`(?i)end_?arg`)
	jsonStringRe       = regexp.MustCompile(`"(?:\\[\s\S]|[^"\\])*?"`)
	unescapedNewlineRe = regexp.MustCompile(`([^\\])\n`)
	leadingNewlineRe   = regexp.MustCompile(`^\n`)
)

/*
Efficiently applies chunks to a tool call state as they come in
Expects chunks to be broken so that new lines and codeblocks are alone
For now, this parser collects entire arg before
This is because support for JSON booleans is tricky otherwise
*/
// HandleToolCallBuffer 逐块累积到解析状态，有完整动作时返回工具调用增量。
func HandleToolCallBuffer(chunk string, state *smt.ToolCallParseState) (*core.ToolCallDelta, error) {
	lineIndex := state.CurrentLineIndex
	for len(state.LineChunks) <= lineIndex {
		state.LineChunks = append(state.LineChunks, nil)
	}
	state.LineChunks[lineIndex] = append(state.LineChunks[lineIndex], chunk)

	isNewLine := chunk == "\n"
	if isNewLine {
		state.CurrentLineIndex++
	}

	line := strings.Join(state.LineChunks[lineIndex], "")

	if lineIndex == 0 {
		// 第一行跳过（例如 ```tool\n），但非标准起始可能把 tool_name 拼在同一块里。
		splitBuffer := strings.Split(line, "\n")
		if len(splitBuffer) > 0 && splitBuffer[0] != "" {
			state.LineChunks[0] = []string{splitBuffer[0], "\n"}
		}
		if len(splitBuffer) > 1 && splitBuffer[1] != "" {
			for len(state.LineChunks) <= 1 {
				state.LineChunks = append(state.LineChunks, nil)
			}
			state.LineChunks[1] = []string{splitBuffer[1]}
		}
		state.CurrentLineIndex = 1
		// 与 TS 的 fallthrough 一致：继续按工具名行处理。
		lineIndex = 1
	}

	switch lineIndex {
	case 1:
		// 工具名行：等到换行才处理。
		if isNewLine {
			name := strings.TrimSpace(splitAfterFirstMatch(line, toolNameLineRe))
			if name == "" {
				return nil, errors.New("Invalid tool name")
			}
			delta := smt.CreateDelta(name, "", state.ToolCallID)
			return &delta, nil
		}
		return nil, nil
	default:
		if state.IsWithinArgStart {
			if isNewLine {
				argName := strings.TrimSpace(splitAfterFirstMatch(line, beginArgRe))
				if argName == "" {
					return nil, errors.New("Invalid begin arg line")
				}
				state.CurrentArgName = argName
				state.IsWithinArgStart = false
				argPrefix := ","
				if len(state.ProcessedArgNames) == 0 {
					argPrefix = "{"
				}
				delta := smt.CreateDelta("", argPrefix+`"`+argName+`":`, state.ToolCallID)
				return &delta, nil
			}
		} else if state.CurrentArgName != "" {
			if isNewLine {
				if endArgRe.MatchString(line) {
					trimmedValue := strings.TrimSpace(strings.Join(state.CurrentArgChunks, ""))
					state.CurrentArgChunks = []string{}
					if state.ProcessedArgNames == nil {
						state.ProcessedArgNames = map[string]struct{}{}
					}
					state.ProcessedArgNames[state.CurrentArgName] = struct{}{}
					state.CurrentArgName = ""

					if strings.HasPrefix(trimmedValue, "[") || strings.HasPrefix(trimmedValue, "{") {
						trimmedValue = escapeNewlinesInJSONStrings(trimmedValue)
					}
					stringifiedArg, ok := normalizeJSONValue(trimmedValue)
					if !ok {
						// 与 TS 的 JSON.parse 失败分支一致：退化为字符串字面量。
						encoded, err := jsJSONEncode(trimmedValue)
						if err != nil {
							return nil, err
						}
						stringifiedArg = encoded
					}
					delta := smt.CreateDelta("", stringifiedArg, state.ToolCallID)
					return &delta, nil
				}
				state.CurrentArgChunks = append(state.CurrentArgChunks, line)
			}
		} else {
			if beginArgRe.MatchString(line) {
				state.IsWithinArgStart = true
			}
			if line == "```" || isNewLine {
				state.Done = true
				if len(state.ProcessedArgNames) > 0 {
					delta := smt.CreateDelta("", "}", state.ToolCallID)
					return &delta, nil
				}
			}
		}
	}
	return nil, nil
}

// splitAfterFirstMatch 等价于 JS 的 str.split(re)[1]：取第一个匹配之后、第二个匹配之前的部分。
func splitAfterFirstMatch(s string, re *regexp.Regexp) string {
	locs := re.FindAllStringIndex(s, 2)
	if len(locs) == 0 {
		return ""
	}
	end := len(s)
	if len(locs) > 1 {
		end = locs[1][0]
	}
	return s[locs[0][1]:end]
}

// escapeNewlinesInJSONStrings 把 JSON 字符串字面量内未转义的换行替换成 \n，
// 让模型输出中包含真实换行的字符串也能被 JSON 解析。
func escapeNewlinesInJSONStrings(s string) string {
	return jsonStringRe.ReplaceAllStringFunc(s, func(match string) string {
		content := match[1 : len(match)-1]
		content = unescapedNewlineRe.ReplaceAllString(content, "${1}\\n")
		content = leadingNewlineRe.ReplaceAllString(content, "\\n")
		return `"` + content + `"`
	})
}

// normalizeJSONValue 解析 JSON 值并压成紧凑 JSON；失败返回 false 走字符串回退。
func normalizeJSONValue(s string) (string, bool) {
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		return "", false
	}
	if dec.More() {
		return "", false
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return "", false
	}
	encoded, err := jsJSONEncode(parsed)
	if err != nil {
		return "", false
	}
	return encoded, true
}

// jsJSONEncode 对齐 JSON.stringify：紧凑输出且不转义 HTML 字符。
func jsJSONEncode(v any) (string, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}
