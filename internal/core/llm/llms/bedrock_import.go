// 文件用途：Bedrock Imported Model provider（用自定义模型 ARN 调 InvokeModelWithResponseStream）。
// 来源：core/llm/llms/BedrockImport.ts
package llms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

// BedrockImport 是 Bedrock 导入模型 provider。
type BedrockImport struct {
	llm.BaseLLM
	modelARN string
}

// NewBedrockImport 构造 Bedrock Import provider。
func NewBedrockImport(options llm.LLMOptions) *BedrockImport {
	if options.Region == "" {
		options.Region = "us-east-1"
	}
	if options.APIBase == "" {
		options.APIBase = fmt.Sprintf("https://bedrock-runtime.%s.amazonaws.com", options.Region)
	}
	if options.Profile == "" {
		options.Profile = "bedrock"
	}
	b := &BedrockImport{
		BaseLLM:  llm.NewBaseLLM("bedrockimport", options),
		modelARN: options.ModelARN,
	}
	b.StreamCompleteHook = b.streamComplete
	return b
}

func (b *BedrockImport) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	creds, err := b.getCredentials(ctx)
	if err != nil {
		return core.PromptLog{}, err
	}
	endpoint := bedrockEndpoint(b.APIBase, "/model/"+url.PathEscape(b.modelARN)+"/invoke-with-response-stream")
	payload := map[string]any{"prompt": prompt}
	req, err := newAWSRequest(ctx, "POST", endpoint, encodeJSON(payload), map[string]string{
		"Accept":       "application/json",
		"Content-Type": "application/json",
	})
	if err != nil {
		return core.PromptLog{}, err
	}
	if err := signAWSRequest(req, reqBodyBytes(req), b.Region, "bedrock", creds); err != nil {
		return core.PromptLog{}, err
	}
	resp, err := doHTTP(req, b.HTTPClient)
	if err != nil {
		return core.PromptLog{}, err
	}
	defer resp.Body.Close()
	if !okResponse(resp) {
		text, _ := responseText(resp)
		return core.PromptLog{}, fmt.Errorf("Bedrock invoke-with-response-stream failed (%d): %s", resp.StatusCode, text)
	}
	err = streamEventStream(resp.Body, func(event map[string]any) error {
		chunk, ok := event["chunk"].(map[string]any)
		if !ok {
			return nil
		}
		bytesField := str(chunk["bytes"])
		if bytesField == "" {
			return nil
		}
		decoded, err := decodeBase64Bytes(bytesField)
		if err != nil {
			return nil
		}
		var parsed map[string]any
		if err := json.Unmarshal(decoded, &parsed); err != nil {
			return fmt.Errorf("Malformed JSON received from Bedrock: %s", string(decoded))
		}
		outputs, _ := parsed["outputs"].([]any)
		if len(outputs) == 0 {
			return nil
		}
		output, _ := outputs[0].(map[string]any)
		if text := str(output["text"]); text != "" {
			return emit(text)
		}
		return nil
	})
	return core.PromptLog{}, err
}

// getCredentials 先试配置的 profile，再回退默认 profile。
func (b *BedrockImport) getCredentials(ctx context.Context) (awsCredentials, error) {
	profile := b.Profile
	if profile == "" {
		profile = "bedrock"
	}
	if creds, ok := loadAWSCredentials(ctx, profile); ok {
		return creds, nil
	}
	fmt.Printf("AWS profile with name %s not found in ~/.aws/credentials, using default profile\n", profile)
	if creds, ok := loadAWSCredentials(ctx, "default"); ok {
		return creds, nil
	}
	if creds, ok := loadAWSCredentials(ctx, ""); ok {
		return creds, nil
	}
	return awsCredentials{}, fmt.Errorf("unable to load AWS credentials for profile %s", profile)
}
