// 文件用途：@xenova/transformers 的 tokenizers.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/tokenizers.d.ts
package types

// TokenizerModel 对应 TS 的声明（extends TokenizerModel_base）。
// 方法（TS 签名）：
//
//	static fromConfig(config: any, ...args: any[]): TokenizerModel
//	constructor(config: any)
//	_call(tokens: string[]): string[]
//	encode(tokens: string[]): string[]
//	convert_tokens_to_ids(tokens: string[]): number[]
//	convert_ids_to_tokens(ids: number[]): string[]
type TokenizerModel struct {
	Config          any      `json:"config"`
	Vocab           []string `json:"vocab"`
	TokensToIds     any      `json:"tokens_to_ids"`
	UnkTokenId      any      `json:"unk_token_id"`
	UnkToken        any      `json:"unk_token"`
	EndOfWordSuffix any      `json:"end_of_word_suffix"`
	FuseUnk         bool     `json:"fuse_unk"`
}

// PreTrainedTokenizer 对应 TS 的声明（extends PreTrainedTokenizer_base）。
// 方法（TS 签名）：
//
//	static from_pretrained( pretrained_model_name_or_path: string, { progress_callback, config, cache_dir, local_files_only, revision, legacy, }?: PretrainedTokenizerOptions, ): Promise<PreTrainedTokenizer>
//	constructor(tokenizerJSON: any, tokenizerConfig: any)
//	getToken(...keys: string[]): string | null
//	_call( text: string | string[], { text_pair, add_special_tokens, padding, truncation, max_length, return_tensor, }?: { text_pair?: string | string[]; padding?: boolean | "max_length"; add_special_tokens?: boolean; truncation?: boolean; max_length?: number; return_tensor?: boolean; }, ): { input_ids: number[] | Tensor | number[][]; attention_mask: number[] | Tensor | number[][]; token_type_ids?: number[] | Tensor | number[][]; }
//	_encode_text(text: string | null): string[] | null
//	_encode_plus
//	encode( text: string, text_pair?: string | null, { add_special_tokens, }?: { add_special_tokens?: boolean; }, ): number[]
//	batch_decode(batch: number[][] | Tensor, decode_args?: any): string[]
//	decode( token_ids: number[] | Tensor, decode_args?: { skip_special_tokens?: boolean; clean_up_tokenization_spaces?: boolean; }, ): string
//	decode_single( token_ids: number[], { skip_special_tokens, clean_up_tokenization_spaces, }: { skip_special_tokens?: boolean; clean_up_tokenization_spaces?: boolean; }, ): string
//	get default_chat_template(): string
//	apply_chat_template( conversation: { role: string; content: string; }[], { chat_template, add_generation_prompt, tokenize, padding, truncation, max_length, return_tensor, }?: { chat_template?: string; add_generation_prompt?: boolean; tokenize?: boolean; padding?: boolean; truncation?: boolean; max_length?: number; return_tensor?: boolean; }, ): string | Tensor | number[] | number[][]
type PreTrainedTokenizer struct {
	TokenizerConfig            any             `json:"_tokenizer_config"`
	Normalizer                 any             `json:"normalizer"`
	PreTokenizer               any             `json:"pre_tokenizer"`
	PostProcessor              any             `json:"post_processor"`
	Decoder                    any             `json:"decoder"`
	AdditionalSpecialTokens    any             `json:"additional_special_tokens"`
	AddedTokensRegex           any             `json:"added_tokens_regex"`
	ModelMaxLength             any             `json:"model_max_length"`
	CleanUpTokenizationSpaces  any             `json:"clean_up_tokenization_spaces"`
	DoLowercaseAndRemoveAccent any             `json:"do_lowercase_and_remove_accent"`
	PaddingSide                any             `json:"padding_side"`
	ChatTemplate               any             `json:"chat_template"`
	CompiledTemplateCache      any             `json:"_compiled_template_cache"`
	Model                      *TokenizerModel `json:"model"`
	DefaultChatTemplate        string          `json:"_default_chat_template"`
	MaskToken                  string          `json:"mask_token"`
	PadToken                   string          `json:"pad_token"`
	SepToken                   string          `json:"sep_token"`
	UnkToken                   string          `json:"unk_token"`
	SpecialTokens              []any           `json:"special_tokens"`
	AllSpecialIds              []float64       `json:"all_special_ids"`
	AddedTokens                []any           `json:"added_tokens"`
	MaskTokenId                float64         `json:"mask_token_id"`
	PadTokenId                 float64         `json:"pad_token_id"`
	SepTokenId                 float64         `json:"sep_token_id"`
	UnkTokenId                 float64         `json:"unk_token_id"`
	ReturnTokenTypeIds         bool            `json:"return_token_type_ids"`
	RemoveSpace                bool            `json:"remove_space"`
	Legacy                     bool            `json:"legacy"`
	WarnedAboutChatTemplate    bool            `json:"_warned_about_chat_template"`
}

// BertTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type BertTokenizer struct{}

// AlbertTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type AlbertTokenizer struct{}

// MobileBertTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type MobileBertTokenizer struct{}

// SqueezeBertTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type SqueezeBertTokenizer struct{}

// DebertaTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type DebertaTokenizer struct{}

// DebertaV2Tokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type DebertaV2Tokenizer struct{}

// HerbertTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type HerbertTokenizer struct{}

// ConvBertTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type ConvBertTokenizer struct{}

// RoFormerTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type RoFormerTokenizer struct{}

// DistilBertTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type DistilBertTokenizer struct{}

// CamembertTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type CamembertTokenizer struct{}

// XLMTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
// 方法（TS 签名）：
//
//	constructor(tokenizerJSON: any, tokenizerConfig: any)
type XLMTokenizer struct{}

// ElectraTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type ElectraTokenizer struct{}

// T5Tokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type T5Tokenizer struct{}

// GPT2Tokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type GPT2Tokenizer struct{}

// BartTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type BartTokenizer struct{}

// MBartTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
// 方法（TS 签名）：
//
//	constructor(tokenizerJSON: any, tokenizerConfig: any)
//	_build_translation_inputs( raw_inputs: string | string[], tokenizer_options: any, generate_kwargs: any, ): any
type MBartTokenizer struct {
	LanguageRegex any   `json:"languageRegex"`
	LanguageCodes []any `json:"language_codes"`
	LangToToken   any   `json:"lang_to_token"`
}

// MBart50Tokenizer 对应 TS 的声明（extends MBartTokenizer）。
type MBart50Tokenizer struct{}

// RobertaTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type RobertaTokenizer struct{}

// BloomTokenizer 对应 TS 的声明（extends GPT2Tokenizer）。
// 方法（TS 签名）：
//
//	constructor(tokenizerJSON: any, tokenizerConfig: any)
type BloomTokenizer struct{}

// LlamaTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
// 方法（TS 签名）：
//
//	constructor(tokenizerJSON: any, tokenizerConfig: any)
//	get default_chat_template(): any
type LlamaTokenizer struct {
	DEFAULTSYSTEMPROMPT    string `json:"DEFAULT_SYSTEM_PROMPT"`
	UseDefaultSystemPrompt any    `json:"use_default_system_prompt"`
	Legacy                 any    `json:"legacy"`
}

// CodeLlamaTokenizer 对应 TS 的声明（extends LlamaTokenizer）。
type CodeLlamaTokenizer struct{}

// XLMRobertaTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type XLMRobertaTokenizer struct{}

// MPNetTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type MPNetTokenizer struct{}

// FalconTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type FalconTokenizer struct{}

// GPTNeoXTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type GPTNeoXTokenizer struct{}

// EsmTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type EsmTokenizer struct{}

// NllbTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
// 方法（TS 签名）：
//
//	constructor(tokenizerJSON: any, tokenizerConfig: any)
//	_build_translation_inputs( raw_inputs: string | string[], tokenizer_options: any, generate_kwargs: any, ): any
type NllbTokenizer struct {
	LanguageRegex any   `json:"languageRegex"`
	LanguageCodes []any `json:"language_codes"`
	LangToToken   any   `json:"lang_to_token"`
}

// M2M100Tokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
// 方法（TS 签名）：
//
//	constructor(tokenizerJSON: any, tokenizerConfig: any)
//	_build_translation_inputs( raw_inputs: string | string[], tokenizer_options: any, generate_kwargs: any, ): any
type M2M100Tokenizer struct {
	LanguageRegex any   `json:"languageRegex"`
	LanguageCodes []any `json:"language_codes"`
	LangToToken   any   `json:"lang_to_token"`
}

// WhisperTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
// 方法（TS 签名）：
//
//	_decode_asr( sequences: Array<{ tokens: number[]; token_timestamps?: number[]; stride: number[]; }>, { return_timestamps, return_language, time_precision, force_full_sequences, }?: any, ): ( | string | { chunks?: | undefined | Array<{ language: string | null; timestamp: Array<number | null>; text: string; }>; } )[]
//	findLongestCommonSequence
//	collateWordTimestamps
//	combineTokensIntoWords
//	decodeWithTimestamps
//	splitTokensOnUnicode
//	splitTokensOnSpaces
//	mergePunctuations
//	get_decoder_prompt_ids({ language, task, no_timestamps, }?: { language?: string; task?: string; no_timestamps?: boolean; }): number[][]
type WhisperTokenizer struct{}

// CodeGenTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type CodeGenTokenizer struct{}

// CLIPTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type CLIPTokenizer struct{}

// SiglipTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type SiglipTokenizer struct{}

// MarianTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
// 方法（TS 签名）：
//
//	_encode_text(text: string | null): any[]
type MarianTokenizer struct {
	LanguageRegex          any      `json:"languageRegex"`
	SupportedLanguageCodes []string `json:"supported_language_codes"`
}

// Wav2Vec2CTCTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type Wav2Vec2CTCTokenizer struct{}

// BlenderbotTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type BlenderbotTokenizer struct{}

// BlenderbotSmallTokenizer 对应 TS 的声明（extends BlenderbotTokenizer）。
type BlenderbotSmallTokenizer struct{}

// SpeechT5Tokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type SpeechT5Tokenizer struct{}

// NougatTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
type NougatTokenizer struct{}

// VitsTokenizer 对应 TS 的声明（extends PreTrainedTokenizer）。
// 方法（TS 签名）：
//
//	constructor(tokenizerJSON: any, tokenizerConfig: any)
type VitsTokenizer struct{}

// AutoTokenizer 对应 TS 的声明。
// 方法（TS 签名）：
//
//	static TOKENIZER_CLASS_MAPPING: { T5Tokenizer: typeof T5Tokenizer; DistilBertTokenizer: typeof DistilBertTokenizer; CamembertTokenizer: typeof CamembertTokenizer; DebertaTokenizer: typeof DebertaTokenizer; DebertaV2Tokenizer: typeof DebertaV2Tokenizer; BertTokenizer: typeof BertTokenizer; HerbertTokenizer: typeof HerbertTokenizer; ConvBertTokenizer: typeof ConvBertTokenizer; RoFormerTokenizer: typeof RoFormerTokenizer; XLMTokenizer: typeof XLMTokenizer; ElectraTokenizer: typeof ElectraTokenizer; MobileBertTokenizer: typeof MobileBertTokenizer; SqueezeBertTokenizer: typeof SqueezeBertTokenizer; AlbertTokenizer: typeof AlbertTokenizer; GPT2Tokenizer: typeof GPT2Tokenizer; BartTokenizer: typeof BartTokenizer; MBartTokenizer: typeof MBartTokenizer; MBart50Tokenizer: typeof MBart50Tokenizer; RobertaTokenizer: typeof RobertaTokenizer; WhisperTokenizer: typeof WhisperTokenizer; CodeGenTokenizer: typeof CodeGenTokenizer; CLIPTokenizer: typeof CLIPTokenizer; SiglipTokenizer: typeof SiglipTokenizer; MarianTokenizer: typeof MarianTokenizer; BloomTokenizer: typeof BloomTokenizer; NllbTokenizer: typeof NllbTokenizer; M2M100Tokenizer: typeof M2M100Tokenizer; LlamaTokenizer: typeof LlamaTokenizer; CodeLlamaTokenizer: typeof CodeLlamaTokenizer; XLMRobertaTokenizer: typeof XLMRobertaTokenizer; MPNetTokenizer: typeof MPNetTokenizer; FalconTokenizer: typeof FalconTokenizer; GPTNeoXTokenizer: typeof GPTNeoXTokenizer; EsmTokenizer: typeof EsmTokenizer; Wav2Vec2CTCTokenizer: typeof Wav2Vec2CTCTokenizer; BlenderbotTokenizer: typeof BlenderbotTokenizer; BlenderbotSmallTokenizer: typeof BlenderbotSmallTokenizer; SpeechT5Tokenizer: typeof SpeechT5Tokenizer; NougatTokenizer: typeof NougatTokenizer; VitsTokenizer: typeof VitsTokenizer; PreTrainedTokenizer: typeof PreTrainedTokenizer; }
//	static from_pretrained( pretrained_model_name_or_path: string, { quantized, progress_callback, config, cache_dir, local_files_only, revision, legacy, }?: PretrainedTokenizerOptions, ): Promise<PreTrainedTokenizer>
type AutoTokenizer struct{}

// TokenizerProperties 对应 TS 的声明。
type TokenizerProperties struct {
	Legacy bool `json:"legacy,omitempty"`
}

// PretrainedTokenizerOptions 对应 TS 的 type PretrainedTokenizerOptions = import("./utils/hub.js").PretrainedOptions & TokenizerProperties。
type PretrainedTokenizerOptions = any

// BPENode 对应 TS 的声明。
type BPENode struct {
	Token string   `json:"token"`
	Bias  float64  `json:"bias"`
	Score float64  `json:"score,omitempty"`
	Prev  *BPENode `json:"prev,omitempty"`
	Next  *BPENode `json:"next,omitempty"`
}

// SplitDelimiterBehavior 对应 TS 的 type SplitDelimiterBehavior = | "removed" | "isolated" | "mergedWithPrevious" | "mergedWithNext" | "contiguous"。
type SplitDelimiterBehavior = any

// PostProcessedOutput 对应 TS 的声明。
type PostProcessedOutput struct {
	Tokens       []string  `json:"tokens"`
	TokenTypeIds []float64 `json:"token_type_ids,omitempty"`
}

// EncodingSingle 对应 TS 的声明。
type EncodingSingle struct {
	InputIds      []float64 `json:"input_ids"`
	AttentionMask []float64 `json:"attention_mask"`
	TokenTypeIds  []float64 `json:"token_type_ids,omitempty"`
}

// 重新导出（TS）：export {};
