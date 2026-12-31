// 文件用途：token 计数、消息裁剪与 chat 消息编译（上下文预算、工具序列提取、工具结果压缩）。
// 来源：core/llm/countTokens.ts
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/attachments"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// readSkillToolName 是内置 ReadSkill 工具名（core/tools/builtIn.ts 的 BuiltInToolNames.ReadSkill）。
const readSkillToolName = "read_skill"

// tokenEncoding 是分词编码器接口。
type tokenEncoding interface {
	encode(text string) []int
	decode(tokens []int) string
}

// wordEncoding 是词/标点级分词近似（保持 encode/decode 往返一致）。
// shortcut: TS 用 llama.cpp / js-tiktoken 的真 BPE 分词器；Go 侧暂用该近似替换，
// 如需与 TS token 数逐一对齐，接入真正 BPE 库后替换本类型。
type wordEncoding struct {
	mu     sync.Mutex
	vocab  map[string]int
	tokens []string
}

var wordPattern = regexp.MustCompile(`\s+|[^\s]+`)

func newWordEncoding() *wordEncoding {
	return &wordEncoding{vocab: map[string]int{}}
}

func (e *wordEncoding) encode(text string) []int {
	e.mu.Lock()
	defer e.mu.Unlock()
	rawPieces := wordPattern.FindAllString(text, -1)
	pieces := make([]string, 0, len(rawPieces))
	for _, piece := range rawPieces {
		// 近似 BPE：非空白长串按 4 个字符切片，避免整段长文本只算 1 个 token。
		if !strings.HasPrefix(piece, " ") && !strings.ContainsAny(piece, " \t\n\r") {
			for len(piece) > 4 {
				pieces = append(pieces, piece[:4])
				piece = piece[4:]
			}
		}
		if piece != "" {
			pieces = append(pieces, piece)
		}
	}
	out := make([]int, 0, len(pieces))
	for _, piece := range pieces {
		id, ok := e.vocab[piece]
		if !ok {
			id = len(e.tokens)
			e.vocab[piece] = id
			e.tokens = append(e.tokens, piece)
		}
		out = append(out, id)
	}
	return out
}

func (e *wordEncoding) decode(tokens []int) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var sb strings.Builder
	for _, token := range tokens {
		if token >= 0 && token < len(e.tokens) {
			sb.WriteString(e.tokens[token])
		}
	}
	return sb.String()
}

var (
	gptEncoding   = newWordEncoding()
	llamaEncoding = newWordEncoding()
	llamaAsync    = NewLlamaAsyncEncoder()
)

func encodingForModel(modelName string) tokenEncoding {
	modelType := AutodetectTemplateType(modelName)
	if modelType == "" || modelType == "none" {
		return gptEncoding
	}
	return llamaEncoding
}

func asyncEncoderForModel(modelName string) AsyncEncoder {
	if v := AutodetectTemplateType(modelName); v == "" || v == "none" {
		return NewGPTAsyncEncoder()
	}
	return llamaAsync
}

func countImageTokens(content core.MessagePart) (int, error) {
	if content.Type == "imageUrl" || (content.Type == "attachment" && content.Attachment != nil && content.Attachment.Kind == "image") {
		return 1024, nil
	}
	return 0, errors.New("Non-image content type")
}

// attachmentPlaceholderText 返回非图片附件占位文本的 token 估算来源。
func attachmentPlaceholderText(part core.MessagePart) string {
	if part.Type != "attachment" || part.Attachment == nil {
		return ""
	}
	name := part.Attachment.Name
	if name == "" {
		name = part.Attachment.Path
	}
	if name == "" {
		name = "attachment"
	}
	return "[Attached file: " + name + "]"
}

// messageParts 把 MessageContent 归一为分片列表（非数组时返回 false）。
func contentParts(content any) ([]core.MessagePart, bool) {
	switch v := content.(type) {
	case []core.MessagePart:
		return v, true
	case []any:
		parts := make([]core.MessagePart, 0, len(v))
		for _, item := range v {
			if part, ok := item.(core.MessagePart); ok {
				parts = append(parts, part)
				continue
			}
			raw, err := json.Marshal(item)
			if err != nil {
				continue
			}
			var part core.MessagePart
			if json.Unmarshal(raw, &part) == nil {
				parts = append(parts, part)
			}
		}
		return parts, true
	}
	return nil, false
}

// CountTokensAsync 异步计数（按模型选择编码器）；默认模型 llama2。
func CountTokensAsync(ctx context.Context, content any, modelName string) (int, error) {
	if modelName == "" {
		modelName = "llama2"
	}
	encoding := asyncEncoderForModel(modelName)
	if parts, ok := contentParts(content); ok {
		total := 0
		for _, part := range parts {
			if part.Type == "imageUrl" || (part.Type == "attachment" && part.Attachment != nil && part.Attachment.Kind == "image") {
				n, err := countImageTokens(part)
				if err != nil {
					return 0, err
				}
				total += n
				continue
			}
			if part.Type == "audio" {
				total += 1024
				continue
			}
			text := part.Text
			if part.Type == "attachment" {
				text = attachmentPlaceholderText(part)
			}
			tokens, err := encoding.Encode(ctx, text)
			if err != nil {
				return 0, err
			}
			total += len(tokens)
		}
		return total, nil
	}
	text, _ := content.(string)
	tokens, err := encoding.Encode(ctx, text)
	if err != nil {
		return 0, err
	}
	return len(tokens), nil
}

// CountTokens 同步计数并按模型族乘安全系数。
func CountTokens(content any, modelName string) int {
	if modelName == "" {
		modelName = "llama2"
	}
	encoding := encodingForModel(modelName)
	baseTokens := 0
	if parts, ok := contentParts(content); ok {
		for _, part := range parts {
			switch {
			case part.Type == "text":
				baseTokens += len(encoding.encode(part.Text))
			case part.Type == "audio":
				baseTokens += 1024
			case part.Type == "attachment" && (part.Attachment == nil || part.Attachment.Kind != "image"):
				baseTokens += len(encoding.encode(attachmentPlaceholderText(part)))
			default:
				n, err := countImageTokens(part)
				if err != nil {
					n = 0
				}
				baseTokens += n
			}
		}
	} else {
		text, _ := content.(string)
		baseTokens = len(encoding.encode(text))
	}
	return GetAdjustedTokenCountFromModel(baseTokens, modelName)
}

// countSingleToolTokens 估算单个工具定义的 token 数（对照 TS countSingleToolTokens）。
func countSingleToolTokens(tool core.Tool, modelName string) int {
	count := func(value string) int { return len(encodingForModel(modelName).encode(value)) }

	functionTokens := count(tool.Function.Name)
	if tool.Function.Description != "" {
		functionTokens += count(tool.Function.Description)
	}
	if tool.Function.Parameters != nil {
		if rawProps, ok := tool.Function.Parameters["properties"].(map[string]any); ok {
			for key, raw := range rawProps {
				functionTokens += count(key)
				fields, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				if fieldType, ok := fields["type"].(string); ok && fieldType != "" {
					functionTokens += 2
					functionTokens += count(fieldType)
				}
				if fieldDesc, ok := fields["description"].(string); ok && fieldDesc != "" {
					functionTokens += 2
					functionTokens += count(fieldDesc)
				}
				if fieldEnum, ok := fields["enum"].([]any); ok {
					functionTokens -= 3
					for _, e := range fieldEnum {
						functionTokens += 3
						if s, ok := e.(string); ok {
							functionTokens += count(s)
						} else {
							functionTokens += 5
						}
					}
				}
			}
		}
	}
	return functionTokens
}

func countToolsTokens(tools []core.Tool, modelName string) int {
	numTokens := 12
	for _, tool := range tools {
		numTokens += countSingleToolTokens(tool, modelName)
	}
	return numTokens + 12
}

func countChatMessageTokens(modelName string, chatMessage core.ChatMessage) int {
	const baseTokens = 4
	const toolCallExtraTokens = 10
	const toolOutputExtraTokens = 10
	tokens := baseTokens

	if contentIsNonEmpty(chatMessage.Content) {
		tokens += CountTokens(chatMessage.Content, modelName)
	}
	for _, call := range chatMessage.ToolCalls {
		tokens += toolCallExtraTokens
		raw, _ := json.Marshal(call)
		tokens += CountTokens(string(raw), modelName)
	}
	if chatMessage.Role == "thinking" {
		if chatMessage.RedactedThinking != "" {
			tokens += CountTokens(chatMessage.RedactedThinking, modelName)
		}
		if chatMessage.Signature != "" {
			tokens += CountTokens(chatMessage.Signature, modelName)
		}
	}
	if chatMessage.Role == "tool" {
		tokens += toolOutputExtraTokens
		if chatMessage.ToolCallID != "" {
			tokens += CountTokens(chatMessage.ToolCallID, modelName)
		}
	}
	return tokens
}

func contentIsNonEmpty(content any) bool {
	switch v := content.(type) {
	case nil:
		return false
	case string:
		return v != ""
	case []core.MessagePart:
		return len(v) > 0
	case []any:
		return len(v) > 0
	}
	return true
}

// ExtractToolSequence 从消息末尾提取并校验工具调用序列（会从 msgs 末端弹出消息）。
// 返回提取出的序列与剩余的 msgs。
func ExtractToolSequence(messages []core.ChatMessage) (sequence []core.ChatMessage, remaining []core.ChatMessage, err error) {
	if len(messages) == 0 {
		return nil, nil, errors.New("Error parsing chat history: no user/tool message found")
	}
	remaining = append([]core.ChatMessage(nil), messages...)
	lastMsg := remaining[len(remaining)-1]
	remaining = remaining[:len(remaining)-1]

	if lastMsg.Role == "tool" {
		sequence = append(sequence, lastMsg)
		for len(remaining) > 0 && remaining[len(remaining)-1].Role == "tool" {
			popped := remaining[len(remaining)-1]
			remaining = remaining[:len(remaining)-1]
			sequence = append([]core.ChatMessage{popped}, sequence...)
		}
		if len(remaining) > 0 {
			assistantMsg := remaining[len(remaining)-1]
			remaining = remaining[:len(remaining)-1]
			sequence = append([]core.ChatMessage{assistantMsg}, sequence...)
			for _, toolMsg := range sequence[1:] {
				if toolMsg.Role == "tool" && !MessageHasToolCallID(&assistantMsg, toolMsg.ToolCallID) {
					return nil, nil, fmt.Errorf("Error parsing chat history: no tool call found to match tool output for id %q", toolMsg.ToolCallID)
				}
			}
		}
	} else if lastMsg.Role == "assistant" || lastMsg.Role == "thinking" {
		sequence = append(sequence, lastMsg)
		for len(remaining) > 0 {
			role := remaining[len(remaining)-1].Role
			if role != "thinking" && role != "assistant" {
				break
			}
			popped := remaining[len(remaining)-1]
			remaining = remaining[:len(remaining)-1]
			sequence = append([]core.ChatMessage{popped}, sequence...)
		}
	} else {
		sequence = append(sequence, lastMsg)
	}
	return sequence, remaining, nil
}

// PruneLinesFromTop 从顶部按行裁剪提示词直到 token 预算内。
func PruneLinesFromTop(prompt string, maxTokens int, modelName string) string {
	lines := strings.Split(prompt, "\n")
	lineTokens := make([]int, len(lines))
	totalTokens := 0
	for i, line := range lines {
		lineTokens[i] = CountTokens(line, modelName)
		totalTokens += lineTokens[i]
	}
	start := 0
	currentLines := len(lines)
	if currentLines > 1 {
		totalTokens += currentLines - 1
	}
	for totalTokens > maxTokens && start < currentLines {
		totalTokens -= lineTokens[start]
		if currentLines-start > 1 {
			totalTokens--
		}
		start++
	}
	return strings.Join(lines[start:], "\n")
}

// PruneLinesFromBottom 从底部按行裁剪提示词直到 token 预算内。
func PruneLinesFromBottom(prompt string, maxTokens int, modelName string) string {
	lines := strings.Split(prompt, "\n")
	lineTokens := make([]int, len(lines))
	totalTokens := 0
	for i, line := range lines {
		lineTokens[i] = CountTokens(line, modelName)
		totalTokens += lineTokens[i]
	}
	end := len(lines)
	if end > 1 {
		totalTokens += end - 1
	}
	for totalTokens > maxTokens && end > 0 {
		end--
		totalTokens -= lineTokens[end]
		if end > 0 {
			totalTokens--
		}
	}
	return strings.Join(lines[:end], "\n")
}

// PruneStringFromBottom 按 token 保留提示词前部。
func PruneStringFromBottom(modelName string, maxTokens int, prompt string) string {
	encoding := encodingForModel(modelName)
	tokens := encoding.encode(prompt)
	if len(tokens) <= maxTokens {
		return prompt
	}
	if maxTokens < 0 {
		maxTokens = 0
	}
	return encoding.decode(tokens[:maxTokens])
}

// PruneStringFromTop 按 token 保留提示词后部。
func PruneStringFromTop(modelName string, maxTokens int, prompt string) string {
	encoding := encodingForModel(modelName)
	tokens := encoding.encode(prompt)
	if len(tokens) <= maxTokens {
		return prompt
	}
	if maxTokens < 0 {
		maxTokens = 0
	}
	return encoding.decode(tokens[len(tokens)-maxTokens:])
}

const (
	maxTokenSafetyBuffer  = 1000.0
	tokenSafetyProportion = 0.02
	minResponseTokens     = 1000
)

// GetTokenCountingBufferSafety 返回计数安全缓冲（token 数）。
func GetTokenCountingBufferSafety(contextLength int) float64 {
	return math.Min(maxTokenSafetyBuffer, float64(contextLength)*tokenSafetyProportion)
}

// PruneRawPromptFromTop 为补全预留输出与安全缓冲后，从顶部裁剪原始提示词。
func PruneRawPromptFromTop(modelName string, contextLength int, prompt string, tokensForCompletion int) string {
	maxTokens := int(float64(contextLength) - float64(tokensForCompletion) - GetTokenCountingBufferSafety(contextLength))
	return PruneStringFromTop(modelName, maxTokens, prompt)
}

// CompileChatMessagesArgs 是 CompileChatMessages 的入参。
type CompileChatMessagesArgs struct {
	ModelName          string
	Msgs               []core.ChatMessage
	KnownContextLength *int
	MaxTokens          int
	SupportsImages     bool
	Tools              []core.Tool
}

// CompileChatMessages 按上下文预算裁剪历史消息，保证系统消息、工具与最后一轮工具序列完整。
func CompileChatMessages(args CompileChatMessagesArgs) (core.CompiledChatMessagesReport, error) {
	modelName := args.ModelName
	didPrune := false

	msgsCopy := make([]core.ChatMessage, len(args.Msgs))
	copy(msgsCopy, args.Msgs)

	// 不支持图片时先把附件引用物化为路径文本，再把分片内容渲染成纯文本，
	// 这样路径对模型可见（可再读该文件），内联图片则被剥掉。
	if !args.SupportsImages {
		msgsCopy = attachments.MaterializeMessages(msgsCopy, nil)
		for i := range msgsCopy {
			if _, ok := contentParts(msgsCopy[i].Content); ok {
				msgsCopy[i].Content = util.RenderChatMessage(msgsCopy[i])
			}
		}
	}

	// 只保留第一条 system 消息作为请求头；其余 system 消息同样从历史移除，
	// 否则它们会重复占窗口并在请求里发两条 system。
	var systemMsg *core.ChatMessage
	rest := make([]core.ChatMessage, 0, len(msgsCopy))
	for _, msg := range msgsCopy {
		if msg.Role == "system" {
			if systemMsg == nil {
				copied := msg
				systemMsg = &copied
			}
			continue
		}
		rest = append(rest, msg)
	}
	msgsCopy = rest

	filtered := make([]core.ChatMessage, 0, len(msgsCopy))
	for _, msg := range msgsCopy {
		if ChatMessageIsEmpty(msg) {
			continue
		}
		filtered = append(filtered, msg)
	}
	msgsCopy = AddSpaceToAnyEmptyMessages(filtered)

	toolSequence, remainingMsgs, err := ExtractToolSequence(msgsCopy)
	if err != nil {
		return core.CompiledChatMessagesReport{}, err
	}

	lastMessagesTokens := 0
	for _, msg := range toolSequence {
		lastMessagesTokens += countChatMessageTokens(modelName, msg)
	}

	systemMsgTokens := 0
	if systemMsg != nil {
		systemMsgTokens = countChatMessageTokens(modelName, *systemMsg)
	}

	toolTokens := 0
	mcpTokens := 0
	skillTokens := 0
	// 传入空列表（非 nil）同样计入数组包装开销，与调用方是否声明了工具列表一致。
	if args.Tools != nil {
		toolTokens = countToolsTokens(args.Tools, modelName)
		for _, tool := range args.Tools {
			tokens := countSingleToolTokens(tool, modelName)
			if tool.Function.Name == readSkillToolName {
				skillTokens += tokens
			} else if strings.HasPrefix(tool.URI, "mcp://") {
				mcpTokens += tokens
			}
		}
	}

	contextLength := DefaultPruningLength
	if args.KnownContextLength != nil {
		contextLength = *args.KnownContextLength
	}
	countingSafetyBuffer := GetTokenCountingBufferSafety(contextLength)
	minOutputTokens := float64(min(minResponseTokens, args.MaxTokens))

	inputTokensAvailable := float64(contextLength) - countingSafetyBuffer - minOutputTokens - float64(toolTokens) - float64(systemMsgTokens) - float64(lastMessagesTokens)

	if args.KnownContextLength != nil && inputTokensAvailable < 0 {
		return core.CompiledChatMessagesReport{}, fmt.Errorf(`Not enough context available to include the system message, last user message, and tools.
        There must be at least %d tokens remaining for output.
        Request had the following token counts:
        - contextLength: %d
        - counting safety buffer: %v
        - tools: ~%d
        - system message: ~%d
        - max output tokens: %d`,
			int(minOutputTokens), *args.KnownContextLength, countingSafetyBuffer, toolTokens, systemMsgTokens, args.MaxTokens)
	}

	type tokenMessage struct {
		message core.ChatMessage
		tokens  int
	}
	withTokens := func(messages []core.ChatMessage) ([]tokenMessage, int) {
		entries := make([]tokenMessage, 0, len(messages))
		total := 0
		for _, message := range messages {
			tokens := countChatMessageTokens(modelName, message)
			total += tokens
			entries = append(entries, tokenMessage{message: message, tokens: tokens})
		}
		return entries, total
	}

	historyWithTokens, currentTotal := withTokens(remainingMsgs)

	if float64(currentTotal) > inputTokensAvailable {
		compacted := util.CompactToolResults(remainingMsgs, defaultToolResultKeepRecent)
		if compacted.TruncatedCount > 0 {
			historyWithTokens, currentTotal = withTokens(compacted.Messages)
			didPrune = true
		}
	}

	for len(historyWithTokens) > 0 && float64(currentTotal) > inputTokensAvailable {
		currentTotal -= historyWithTokens[0].tokens
		historyWithTokens = historyWithTokens[1:]
		didPrune = true
		for len(historyWithTokens) > 0 && historyWithTokens[0].message.Role == "tool" {
			currentTotal -= historyWithTokens[0].tokens
			historyWithTokens = historyWithTokens[1:]
		}
	}

	reassembled := make([]core.ChatMessage, 0, len(historyWithTokens)+len(toolSequence)+1)
	if systemMsg != nil {
		reassembled = append(reassembled, *systemMsg)
	}
	for _, entry := range historyWithTokens {
		reassembled = append(reassembled, entry.message)
	}
	reassembled = append(reassembled, toolSequence...)

	inputTokens := int(float64(currentTotal + systemMsgTokens + toolTokens + lastMessagesTokens))
	availableTokens := int(float64(contextLength) - countingSafetyBuffer - minOutputTokens)
	contextPercentage := 0.0
	if availableTokens != 0 {
		contextPercentage = float64(inputTokens) / float64(availableTokens)
	}
	return core.CompiledChatMessagesReport{
		CompiledChatMessages: reassembled,
		DidPrune:             didPrune,
		ContextPercentage:    contextPercentage,
		TokenBreakdown: &core.ContextTokenBreakdown{
			SystemPrompt:  systemMsgTokens,
			Tools:         toolTokens - mcpTokens - skillTokens,
			MCP:           mcpTokens,
			Skills:        skillTokens,
			Conversation:  currentTotal + lastMessagesTokens,
			Used:          inputTokens,
			Available:     availableTokens,
			ContextLength: contextLength,
		},
	}, nil
}

// defaultToolResultKeepRecent 对应 TS compactToolResults 的默认保留最近条数。
const defaultToolResultKeepRecent = 5

// CleanupAsyncEncoders 关闭异步编码器。
func CleanupAsyncEncoders() error {
	return llamaAsync.Close()
}

// ContentParts 把消息内容归一为分片列表（供 provider 转换消息复用）。
func ContentParts(content any) ([]core.MessagePart, bool) {
	return contentParts(content)
}
