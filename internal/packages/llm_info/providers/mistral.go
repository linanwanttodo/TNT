// Package providers 存放 llm-info 各模型提供商的内置模型目录。
// 用途：按提供商提供模型上下文窗口/输出上限/regex 等静态元数据。
// 来源：packages/llm-info/src/providers/mistral.ts
package providers

import (
	"regexp"
)

// Mistral 提供商的模型目录。
var Mistral = ModelProvider{
	ID:          "mistral",
	DisplayName: "Mistral",
	Models: []LlmInfo{
		{
			Model:          "mistral-large-latest",
			DisplayName:    "Mistral Large",
			ContextLength:  32768,
			Description:    "Flagship model ideal for complex tasks requiring large reasoning capabilities or highly specialized tasks like synthetic text generation, code generation, RAG, or agents.",
			Regex:          regexp.MustCompile(`(?i)mistral-large`),
			RecommendedFor: []UseCase{UseCaseChat},
		},
		{
			Model:         "mistral-medium-latest",
			DisplayName:   "Mistral Medium",
			ContextLength: 32768,
			Description:   "Ideal for intermediate tasks requiring moderate reasoning such as data extraction, document summarization, email writing, job descriptions, or product descriptions. (Note: Will be deprecated in the coming months)",
			Regex:         regexp.MustCompile(`(?i)mistral-medium`),
		},
		{
			Model:         "mistral-small-latest",
			DisplayName:   "Mistral Small",
			ContextLength: 32768,
			Description:   "Suitable for simple tasks that can be done in bulk like classification, customer support, or text generation.",
			Regex:         regexp.MustCompile(`(?i)mistral-small`),
		},
		{
			Model:         "open-mistral-7b",
			DisplayName:   "Mistral 7B",
			ContextLength: 32768,
			Description:   "First dense model released by Mistral AI, perfect for experimentation, customization, and quick iteration. Matches capabilities of models up to 30B parameters at release time.",
			Regex:         regexp.MustCompile(`(?i)open-mistral-7b`),
		},
		{
			Model:         "open-mixtral-8x7b",
			DisplayName:   "Mixtral 8x7B",
			ContextLength: 32768,
			Description:   "Sparse mixture of experts model leveraging up to 45B parameters but using about 12B during inference, offering better inference throughput at the cost of more vRAM.",
			Regex:         regexp.MustCompile(`(?i)open-mixtral-8x7b`),
		},
		{
			Model:         "open-mixtral-8x22b",
			DisplayName:   "Mixtral 8x22B",
			ContextLength: 65536,
			Description:   "Larger sparse mixture of experts model leveraging up to 141B parameters but using about 39B during inference, providing better inference throughput at the cost of more vRAM.",
			Regex:         regexp.MustCompile(`(?i)open-mixtral-8x22b`),
		},
		{
			Model:          "mistral-embed",
			DisplayName:    "Mistral Embeddings",
			ContextLength:  8192,
			Description:    "Model that converts text into numerical vectors of embeddings in 1024 dimensions. Enables retrieval and retrieval-augmented generation applications with a retrieval score of 55.26 on MTEB.",
			Regex:          regexp.MustCompile(`(?i)mistral-embed`),
			RecommendedFor: []UseCase{UseCaseEmbed},
		},
		{
			Model:               "devstral-small-2505",
			DisplayName:         "Devstral Small",
			ContextLength:       128000,
			MaxCompletionTokens: 128000,
			Description:         "A small code-focused model from Mistral AI, optimized for development tasks.",
			Regex:               regexp.MustCompile(`(?i)devstral-small`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
		{
			Model:               "devstral-medium-latest",
			DisplayName:         "Devstral Medium",
			ContextLength:       262144,
			MaxCompletionTokens: 262144,
			Description:         "A medium-sized code-focused model from Mistral AI with extended context.",
			Regex:               regexp.MustCompile(`(?i)devstral-medium`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
		{
			Model:               "devstral-2512",
			DisplayName:         "Devstral",
			ContextLength:       262144,
			MaxCompletionTokens: 262144,
			Description:         "The latest devstral model from Mistral AI for code generation.",
			Regex:               regexp.MustCompile(`(?i)^devstral-2512$`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
		{
			Model:               "magistral-medium-latest",
			DisplayName:         "Magistral Medium",
			ContextLength:       128000,
			MaxCompletionTokens: 16384,
			Description:         "Mistral's reasoning model for complex tasks requiring step-by-step thinking.",
			Regex:               regexp.MustCompile(`(?i)magistral-medium`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
		{
			Model:               "magistral-small",
			DisplayName:         "Magistral Small",
			ContextLength:       128000,
			MaxCompletionTokens: 128000,
			Description:         "A smaller reasoning model from Mistral AI for efficient step-by-step thinking.",
			Regex:               regexp.MustCompile(`(?i)magistral-small`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
		{
			Model:               "ministral-3b-latest",
			DisplayName:         "Ministral 3B",
			ContextLength:       128000,
			MaxCompletionTokens: 128000,
			Description:         "Mistral's tiny model for lightweight tasks and edge deployments.",
			Regex:               regexp.MustCompile(`(?i)ministral-3b`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
		{
			Model:               "ministral-8b-latest",
			DisplayName:         "Ministral 8B",
			ContextLength:       128000,
			MaxCompletionTokens: 128000,
			Description:         "Mistral's small model balancing capability and efficiency.",
			Regex:               regexp.MustCompile(`(?i)ministral-8b`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
		{
			Model:               "mistral-nemo",
			DisplayName:         "Mistral Nemo",
			ContextLength:       128000,
			MaxCompletionTokens: 128000,
			Description:         "An open-weight model from Mistral AI and NVIDIA with strong performance.",
			Regex:               regexp.MustCompile(`(?i)mistral-nemo`),
			RecommendedFor:      []UseCase{UseCaseChat},
		},
		{
			Model:         "codestral-mamba-latest",
			DisplayName:   "Codestral Mamba",
			ContextLength: 256000,
			Description:   "A Mamba 2 language model specialized in code generation.",
			Regex:         regexp.MustCompile(`(?i)codestral-mamba`),
		},
		{
			Model:          "codestral-latest",
			DisplayName:    "Codestral",
			ContextLength:  32768,
			Description:    "Cutting-edge generative model specifically designed and optimized for code generation tasks, including fill-in-the-middle and code completion.",
			Regex:          regexp.MustCompile(`(?i)codestral`),
			RecommendedFor: []UseCase{UseCaseAutocomplete},
		},
	},
}
