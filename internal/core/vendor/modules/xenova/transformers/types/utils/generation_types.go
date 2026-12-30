// 文件用途：@xenova/transformers 的 utils/generation.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/utils/generation.d.ts
package utils

// LogitsProcessorList 对应 TS 的声明（extends LogitsProcessorList_base）。
// 方法（TS 签名）：
//
//	push(item: LogitsProcessor): void
//	extend(items: LogitsProcessor[]): void
//	_call(input_ids: number[], batchedLogits: number[][]): void
//	[Symbol.iterator](): IterableIterator<any>
type LogitsProcessorList struct {
	Processors []any `json:"processors"`
}

// LogitsProcessor 对应 TS 的声明（extends LogitsProcessor_base）。
// 方法（TS 签名）：
//
//	_call(input_ids: any[], logits: Tensor): void
type LogitsProcessor struct{}

// ForceTokensLogitsProcessor 对应 TS 的声明（extends LogitsProcessor）。
// 方法（TS 签名）：
//
//	constructor(forced_decoder_ids: any[])
//	_call(input_ids: any[], logits: Tensor): Tensor
type ForceTokensLogitsProcessor struct {
	ForceTokenMap map[string]any `json:"force_token_map"`
}

// ForcedBOSTokenLogitsProcessor 对应 TS 的声明（extends LogitsProcessor）。
// 方法（TS 签名）：
//
//	constructor(bos_token_id: number)
//	_call(input_ids: any[], logits: any): any
type ForcedBOSTokenLogitsProcessor struct {
	BosTokenId float64 `json:"bos_token_id"`
}

// ForcedEOSTokenLogitsProcessor 对应 TS 的声明（extends LogitsProcessor）。
// 方法（TS 签名）：
//
//	constructor(max_length: number, forced_eos_token_id: number | number[])
//	_call(input_ids: number[], logits: Tensor): void
type ForcedEOSTokenLogitsProcessor struct {
	MaxLength        float64 `json:"max_length"`
	ForcedEosTokenId []any   `json:"forced_eos_token_id"`
}

// SuppressTokensAtBeginLogitsProcessor 对应 TS 的声明（extends LogitsProcessor）。
// 方法（TS 签名）：
//
//	constructor(begin_suppress_tokens: number[], begin_index: number)
//	_call(input_ids: any[], logits: any): any
type SuppressTokensAtBeginLogitsProcessor struct {
	BeginSuppressTokens []float64 `json:"begin_suppress_tokens"`
	BeginIndex          float64   `json:"begin_index"`
}

// WhisperTimeStampLogitsProcessor 对应 TS 的声明（extends LogitsProcessor）。
// 方法（TS 签名）：
//
//	constructor(generate_config: { eos_token_id: number; no_timestamps_token_id: number; forced_decoder_ids?: number[][]; max_initial_timestamp_index?: number; })
//	_call(input_ids: any[], logits: Tensor): Tensor
type WhisperTimeStampLogitsProcessor struct {
	EosTokenId               float64 `json:"eos_token_id"`
	NoTimestampsTokenId      float64 `json:"no_timestamps_token_id"`
	TimestampBegin           float64 `json:"timestamp_begin"`
	BeginIndex               float64 `json:"begin_index"`
	MaxInitialTimestampIndex float64 `json:"max_initial_timestamp_index"`
}

// NoRepeatNGramLogitsProcessor 对应 TS 的声明（extends LogitsProcessor）。
// 方法（TS 签名）：
//
//	constructor(no_repeat_ngram_size: number)
//	getNgrams(prevInputIds: number[]): Map<string, number[]>
//	getGeneratedNgrams( bannedNgrams: Map<string, number[]>, prevInputIds: number[], ): number[]
//	calcBannedNgramTokens(prevInputIds: number[]): number[]
//	_call(input_ids: any[], logits: any): any
type NoRepeatNGramLogitsProcessor struct {
	NoRepeatNgramSize float64 `json:"no_repeat_ngram_size"`
}

// RepetitionPenaltyLogitsProcessor 对应 TS 的声明（extends LogitsProcessor）。
// 方法（TS 签名）：
//
//	constructor(penalty: number)
//	_call(input_ids: any[], logits: any): any
type RepetitionPenaltyLogitsProcessor struct {
	Penalty float64 `json:"penalty"`
}

// MinLengthLogitsProcessor 对应 TS 的声明（extends LogitsProcessor）。
// 方法（TS 签名）：
//
//	constructor(min_length: number, eos_token_id: number | number[])
//	_call(input_ids: any[], logits: any): any
type MinLengthLogitsProcessor struct {
	MinLength  float64   `json:"min_length"`
	EosTokenId []float64 `json:"eos_token_id"`
}

// MinNewTokensLengthLogitsProcessor 对应 TS 的声明（extends LogitsProcessor）。
// 方法（TS 签名）：
//
//	constructor( prompt_length_to_skip: number, min_new_tokens: number, eos_token_id: number | number[], )
//	_call(input_ids: any[], logits: any): any
type MinNewTokensLengthLogitsProcessor struct {
	PromptLengthToSkip float64   `json:"prompt_length_to_skip"`
	MinNewTokens       float64   `json:"min_new_tokens"`
	EosTokenId         []float64 `json:"eos_token_id"`
}

// NoBadWordsLogitsProcessor 对应 TS 的声明（extends LogitsProcessor）。
// 方法（TS 签名）：
//
//	constructor(bad_words_ids: number[][], eos_token_id: number | number[])
//	_call(input_ids: any[], logits: any): any
type NoBadWordsLogitsProcessor struct {
	BadWordsIds [][]float64 `json:"bad_words_ids"`
	EosTokenId  []float64   `json:"eos_token_id"`
}

// GenerationConfig 对应 TS 的导出const GenerationConfig: new ( kwargs?: GenerationConfigType, ) => GenerationConfigType。
var GenerationConfig any

// Sampler 对应 TS 的声明（extends Sampler_base）。
// 方法（TS 签名）：
//
//	static getSampler(generation_config: GenerationConfigType): Sampler
//	constructor(generation_config: GenerationConfigType)
//	_call(logits: Tensor, index?: number): void
//	sample(logits: Tensor, index: number): void
//	getLogits(logits: Tensor, index: number): Float32Array
//	randomSelect(probabilities: any[]): number
type Sampler struct {
	GenerationConfig *GenerationConfigType `json:"generation_config"`
}

// GenerationConfigType 对应 TS 的声明。
type GenerationConfigType struct {
	MaxLength                     float64     `json:"max_length,omitempty"`
	MaxNewTokens                  float64     `json:"max_new_tokens,omitempty"`
	MinLength                     float64     `json:"min_length,omitempty"`
	MinNewTokens                  float64     `json:"min_new_tokens,omitempty"`
	EarlyStopping                 any         `json:"early_stopping,omitempty"`
	MaxTime                       float64     `json:"max_time,omitempty"`
	DoSample                      bool        `json:"do_sample,omitempty"`
	NumBeams                      float64     `json:"num_beams,omitempty"`
	NumBeamGroups                 float64     `json:"num_beam_groups,omitempty"`
	PenaltyAlpha                  float64     `json:"penalty_alpha,omitempty"`
	UseCache                      bool        `json:"use_cache,omitempty"`
	Temperature                   float64     `json:"temperature,omitempty"`
	TopK                          float64     `json:"top_k,omitempty"`
	TopP                          float64     `json:"top_p,omitempty"`
	TypicalP                      float64     `json:"typical_p,omitempty"`
	EpsilonCutoff                 float64     `json:"epsilon_cutoff,omitempty"`
	EtaCutoff                     float64     `json:"eta_cutoff,omitempty"`
	DiversityPenalty              float64     `json:"diversity_penalty,omitempty"`
	RepetitionPenalty             float64     `json:"repetition_penalty,omitempty"`
	EncoderRepetitionPenalty      float64     `json:"encoder_repetition_penalty,omitempty"`
	LengthPenalty                 float64     `json:"length_penalty,omitempty"`
	NoRepeatNgramSize             float64     `json:"no_repeat_ngram_size,omitempty"`
	BadWordsIds                   [][]float64 `json:"bad_words_ids,omitempty"`
	ForceWordsIds                 [][][]any   `json:"force_words_ids,omitempty"`
	RenormalizeLogits             bool        `json:"renormalize_logits,omitempty"`
	Constraints                   []any       `json:"constraints,omitempty"`
	ForcedBosTokenId              float64     `json:"forced_bos_token_id,omitempty"`
	ForcedEosTokenId              []any       `json:"forced_eos_token_id,omitempty"`
	RemoveInvalidValues           bool        `json:"remove_invalid_values,omitempty"`
	ExponentialDecayLengthPenalty []float64   `json:"exponential_decay_length_penalty,omitempty"`
	SuppressTokens                []float64   `json:"suppress_tokens,omitempty"`
	BeginSuppressTokens           []float64   `json:"begin_suppress_tokens,omitempty"`
	ForcedDecoderIds              [][]float64 `json:"forced_decoder_ids,omitempty"`
	NumReturnSequences            float64     `json:"num_return_sequences,omitempty"`
	OutputAttentions              bool        `json:"output_attentions,omitempty"`
	OutputHiddenStates            bool        `json:"output_hidden_states,omitempty"`
	OutputScores                  bool        `json:"output_scores,omitempty"`
	ReturnDictInGenerate          bool        `json:"return_dict_in_generate,omitempty"`
	PadTokenId                    float64     `json:"pad_token_id,omitempty"`
	BosTokenId                    float64     `json:"bos_token_id,omitempty"`
	EosTokenId                    []any       `json:"eos_token_id,omitempty"`
	EncoderNoRepeatNgramSize      float64     `json:"encoder_no_repeat_ngram_size,omitempty"`
	DecoderStartTokenId           float64     `json:"decoder_start_token_id,omitempty"`
	GenerationKwargs              any         `json:"generation_kwargs,omitempty"`
}

// 重新导出（TS）：export {};
