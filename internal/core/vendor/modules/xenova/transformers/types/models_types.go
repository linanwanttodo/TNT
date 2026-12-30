// 文件用途：@xenova/transformers 的 models.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/models.d.ts
package types

// PreTrainedModel 对应 TS 的声明（extends PreTrainedModel_base）。
// 方法（TS 签名）：
//
//	static from_pretrained( pretrained_model_name_or_path: string, { quantized, progress_callback, config, cache_dir, local_files_only, revision, model_file_name, }?: import("./utils/hub.js").PretrainedOptions, ): Promise<PreTrainedModel>
//	constructor(config: any, session: any)
//	dispose(): Promise<unknown[]>
//	_call(model_inputs: any): Promise<any>
//	forward(model_inputs: any): Promise<any>
//	_get_logits_processor
//	_get_generation_config( generation_config: import("./utils/generation.js").GenerationConfigType, ): import("./utils/generation.js").GenerationConfigType
//	generate( inputs: any[] | import("./transformers.js").TypedArray | Tensor, generation_config?: | any | (new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType) | null, logits_processor?: any | null, { inputs_attention_mask, }?: { inputs_attention_mask?: any; }, ): Promise<any>
//	addAttentionsToBeam
//	groupBeams(beams: any[]): any[]
//	getPastKeyValues(decoderResults: any, pastKeyValues: any): any
//	getAttentions(decoderResults: any): any
//	addPastKeyValues(decoderFeeds: any, pastKeyValues: any): void
//	getStartBeams
//	runBeam
//	updateBeam
type PreTrainedModel struct {
	MainInputName string `json:"main_input_name"`
	Config        any    `json:"config"`
	Session       any    `json:"session"`
	CanGenerate   bool   `json:"can_generate"`
	RunBeam       any    `json:"_runBeam"`
	GetStartBeams any    `json:"_getStartBeams"`
	UpdateBeam    any    `json:"_updateBeam"`
	Forward       any    `json:"_forward"`
}

// ModelOutput 对应 TS 的声明。
type ModelOutput struct{}

// BaseModelOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ last_hidden_state, hidden_states, attentions, }: { last_hidden_state: Tensor; hidden_states?: Tensor; attentions?: Tensor; })
type BaseModelOutput struct {
	LastHiddenState any `json:"last_hidden_state"`
	HiddenStates    any `json:"hidden_states"`
	Attentions      any `json:"attentions"`
}

// BertPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type BertPreTrainedModel struct{}

// BertModel 对应 TS 的声明（extends BertPreTrainedModel）。
type BertModel struct{}

// BertForMaskedLM 对应 TS 的声明（extends BertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type BertForMaskedLM struct{}

// BertForSequenceClassification 对应 TS 的声明（extends BertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type BertForSequenceClassification struct{}

// BertForTokenClassification 对应 TS 的声明（extends BertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type BertForTokenClassification struct{}

// BertForQuestionAnswering 对应 TS 的声明（extends BertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type BertForQuestionAnswering struct{}

// RoFormerPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type RoFormerPreTrainedModel struct{}

// RoFormerModel 对应 TS 的声明（extends RoFormerPreTrainedModel）。
type RoFormerModel struct{}

// RoFormerForMaskedLM 对应 TS 的声明（extends RoFormerPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type RoFormerForMaskedLM struct{}

// RoFormerForSequenceClassification 对应 TS 的声明（extends RoFormerPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type RoFormerForSequenceClassification struct{}

// RoFormerForTokenClassification 对应 TS 的声明（extends RoFormerPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type RoFormerForTokenClassification struct{}

// RoFormerForQuestionAnswering 对应 TS 的声明（extends RoFormerPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type RoFormerForQuestionAnswering struct{}

// ConvBertPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type ConvBertPreTrainedModel struct{}

// ConvBertModel 对应 TS 的声明（extends ConvBertPreTrainedModel）。
type ConvBertModel struct{}

// ConvBertForMaskedLM 对应 TS 的声明（extends ConvBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type ConvBertForMaskedLM struct{}

// ConvBertForSequenceClassification 对应 TS 的声明（extends ConvBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type ConvBertForSequenceClassification struct{}

// ConvBertForTokenClassification 对应 TS 的声明（extends ConvBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type ConvBertForTokenClassification struct{}

// ConvBertForQuestionAnswering 对应 TS 的声明（extends ConvBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type ConvBertForQuestionAnswering struct{}

// ElectraPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type ElectraPreTrainedModel struct{}

// ElectraModel 对应 TS 的声明（extends ElectraPreTrainedModel）。
type ElectraModel struct{}

// ElectraForMaskedLM 对应 TS 的声明（extends ElectraPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type ElectraForMaskedLM struct{}

// ElectraForSequenceClassification 对应 TS 的声明（extends ElectraPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type ElectraForSequenceClassification struct{}

// ElectraForTokenClassification 对应 TS 的声明（extends ElectraPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type ElectraForTokenClassification struct{}

// ElectraForQuestionAnswering 对应 TS 的声明（extends ElectraPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type ElectraForQuestionAnswering struct{}

// CamembertPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type CamembertPreTrainedModel struct{}

// CamembertModel 对应 TS 的声明（extends CamembertPreTrainedModel）。
type CamembertModel struct{}

// CamembertForMaskedLM 对应 TS 的声明（extends CamembertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type CamembertForMaskedLM struct{}

// CamembertForSequenceClassification 对应 TS 的声明（extends CamembertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type CamembertForSequenceClassification struct{}

// CamembertForTokenClassification 对应 TS 的声明（extends CamembertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type CamembertForTokenClassification struct{}

// CamembertForQuestionAnswering 对应 TS 的声明（extends CamembertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type CamembertForQuestionAnswering struct{}

// DebertaPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type DebertaPreTrainedModel struct{}

// DebertaModel 对应 TS 的声明（extends DebertaPreTrainedModel）。
type DebertaModel struct{}

// DebertaForMaskedLM 对应 TS 的声明（extends DebertaPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type DebertaForMaskedLM struct{}

// DebertaForSequenceClassification 对应 TS 的声明（extends DebertaPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type DebertaForSequenceClassification struct{}

// DebertaForTokenClassification 对应 TS 的声明（extends DebertaPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type DebertaForTokenClassification struct{}

// DebertaForQuestionAnswering 对应 TS 的声明（extends DebertaPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type DebertaForQuestionAnswering struct{}

// DebertaV2PreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type DebertaV2PreTrainedModel struct{}

// DebertaV2Model 对应 TS 的声明（extends DebertaV2PreTrainedModel）。
type DebertaV2Model struct{}

// DebertaV2ForMaskedLM 对应 TS 的声明（extends DebertaV2PreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type DebertaV2ForMaskedLM struct{}

// DebertaV2ForSequenceClassification 对应 TS 的声明（extends DebertaV2PreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type DebertaV2ForSequenceClassification struct{}

// DebertaV2ForTokenClassification 对应 TS 的声明（extends DebertaV2PreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type DebertaV2ForTokenClassification struct{}

// DebertaV2ForQuestionAnswering 对应 TS 的声明（extends DebertaV2PreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type DebertaV2ForQuestionAnswering struct{}

// DistilBertPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type DistilBertPreTrainedModel struct{}

// DistilBertModel 对应 TS 的声明（extends DistilBertPreTrainedModel）。
type DistilBertModel struct{}

// DistilBertForSequenceClassification 对应 TS 的声明（extends DistilBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type DistilBertForSequenceClassification struct{}

// DistilBertForTokenClassification 对应 TS 的声明（extends DistilBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type DistilBertForTokenClassification struct{}

// DistilBertForQuestionAnswering 对应 TS 的声明（extends DistilBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type DistilBertForQuestionAnswering struct{}

// DistilBertForMaskedLM 对应 TS 的声明（extends DistilBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type DistilBertForMaskedLM struct{}

// EsmPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type EsmPreTrainedModel struct{}

// EsmModel 对应 TS 的声明（extends EsmPreTrainedModel）。
type EsmModel struct{}

// EsmForMaskedLM 对应 TS 的声明（extends EsmPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type EsmForMaskedLM struct{}

// EsmForSequenceClassification 对应 TS 的声明（extends EsmPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type EsmForSequenceClassification struct{}

// EsmForTokenClassification 对应 TS 的声明（extends EsmPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type EsmForTokenClassification struct{}

// MobileBertPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type MobileBertPreTrainedModel struct{}

// MobileBertModel 对应 TS 的声明（extends MobileBertPreTrainedModel）。
type MobileBertModel struct{}

// MobileBertForMaskedLM 对应 TS 的声明（extends MobileBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type MobileBertForMaskedLM struct{}

// MobileBertForSequenceClassification 对应 TS 的声明（extends MobileBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type MobileBertForSequenceClassification struct{}

// MobileBertForQuestionAnswering 对应 TS 的声明（extends MobileBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type MobileBertForQuestionAnswering struct{}

// MPNetPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type MPNetPreTrainedModel struct{}

// MPNetModel 对应 TS 的声明（extends MPNetPreTrainedModel）。
type MPNetModel struct{}

// MPNetForMaskedLM 对应 TS 的声明（extends MPNetPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type MPNetForMaskedLM struct{}

// MPNetForSequenceClassification 对应 TS 的声明（extends MPNetPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type MPNetForSequenceClassification struct{}

// MPNetForTokenClassification 对应 TS 的声明（extends MPNetPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type MPNetForTokenClassification struct{}

// MPNetForQuestionAnswering 对应 TS 的声明（extends MPNetPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type MPNetForQuestionAnswering struct{}

// SqueezeBertPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type SqueezeBertPreTrainedModel struct{}

// SqueezeBertModel 对应 TS 的声明（extends SqueezeBertPreTrainedModel）。
type SqueezeBertModel struct{}

// SqueezeBertForMaskedLM 对应 TS 的声明（extends SqueezeBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type SqueezeBertForMaskedLM struct{}

// SqueezeBertForSequenceClassification 对应 TS 的声明（extends SqueezeBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type SqueezeBertForSequenceClassification struct{}

// SqueezeBertForQuestionAnswering 对应 TS 的声明（extends SqueezeBertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type SqueezeBertForQuestionAnswering struct{}

// AlbertPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type AlbertPreTrainedModel struct{}

// AlbertModel 对应 TS 的声明（extends AlbertPreTrainedModel）。
type AlbertModel struct{}

// AlbertForSequenceClassification 对应 TS 的声明（extends AlbertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type AlbertForSequenceClassification struct{}

// AlbertForQuestionAnswering 对应 TS 的声明（extends AlbertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type AlbertForQuestionAnswering struct{}

// AlbertForMaskedLM 对应 TS 的声明（extends AlbertPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type AlbertForMaskedLM struct{}

// T5PreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type T5PreTrainedModel struct{}

// T5Model 对应 TS 的声明（extends T5PreTrainedModel）。
type T5Model struct{}

// T5ForConditionalGeneration 对应 TS 的声明（extends T5PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, decoder_merged_session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type T5ForConditionalGeneration struct {
	DecoderMergedSession any `json:"decoder_merged_session"`
	GenerationConfig     any `json:"generation_config"`
	NumDecoderLayers     any `json:"num_decoder_layers"`
	NumDecoderHeads      any `json:"num_decoder_heads"`
	DecoderDimKv         any `json:"decoder_dim_kv"`
	NumEncoderLayers     any `json:"num_encoder_layers"`
	NumEncoderHeads      any `json:"num_encoder_heads"`
	EncoderDimKv         any `json:"encoder_dim_kv"`
}

// LongT5PreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type LongT5PreTrainedModel struct{}

// LongT5Model 对应 TS 的声明（extends LongT5PreTrainedModel）。
type LongT5Model struct{}

// LongT5ForConditionalGeneration 对应 TS 的声明（extends LongT5PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, decoder_merged_session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type LongT5ForConditionalGeneration struct {
	DecoderMergedSession any `json:"decoder_merged_session"`
	GenerationConfig     any `json:"generation_config"`
	NumDecoderLayers     any `json:"num_decoder_layers"`
	NumDecoderHeads      any `json:"num_decoder_heads"`
	DecoderDimKv         any `json:"decoder_dim_kv"`
	NumEncoderLayers     any `json:"num_encoder_layers"`
	NumEncoderHeads      any `json:"num_encoder_heads"`
	EncoderDimKv         any `json:"encoder_dim_kv"`
}

// MT5PreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type MT5PreTrainedModel struct{}

// MT5Model 对应 TS 的声明（extends MT5PreTrainedModel）。
type MT5Model struct{}

// MT5ForConditionalGeneration 对应 TS 的声明（extends MT5PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, decoder_merged_session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type MT5ForConditionalGeneration struct {
	DecoderMergedSession any `json:"decoder_merged_session"`
	GenerationConfig     any `json:"generation_config"`
	NumDecoderLayers     any `json:"num_decoder_layers"`
	NumDecoderHeads      any `json:"num_decoder_heads"`
	DecoderDimKv         any `json:"decoder_dim_kv"`
	NumEncoderLayers     any `json:"num_encoder_layers"`
	NumEncoderHeads      any `json:"num_encoder_heads"`
	EncoderDimKv         any `json:"encoder_dim_kv"`
}

// BartPretrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type BartPretrainedModel struct{}

// BartModel 对应 TS 的声明（extends BartPretrainedModel）。
type BartModel struct{}

// BartForConditionalGeneration 对应 TS 的声明（extends BartPretrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, decoder_merged_session: any, generation_config: any, )
type BartForConditionalGeneration struct {
	DecoderMergedSession any     `json:"decoder_merged_session"`
	GenerationConfig     any     `json:"generation_config"`
	NumDecoderLayers     any     `json:"num_decoder_layers"`
	NumDecoderHeads      any     `json:"num_decoder_heads"`
	DecoderDimKv         float64 `json:"decoder_dim_kv"`
	NumEncoderLayers     any     `json:"num_encoder_layers"`
	NumEncoderHeads      any     `json:"num_encoder_heads"`
	EncoderDimKv         float64 `json:"encoder_dim_kv"`
}

// BartForSequenceClassification 对应 TS 的声明（extends BartPretrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type BartForSequenceClassification struct{}

// MBartPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type MBartPreTrainedModel struct{}

// MBartModel 对应 TS 的声明（extends MBartPreTrainedModel）。
type MBartModel struct{}

// MBartForConditionalGeneration 对应 TS 的声明（extends MBartPreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, decoder_merged_session: any, generation_config: any, )
type MBartForConditionalGeneration struct {
	DecoderMergedSession any     `json:"decoder_merged_session"`
	GenerationConfig     any     `json:"generation_config"`
	NumDecoderLayers     any     `json:"num_decoder_layers"`
	NumDecoderHeads      any     `json:"num_decoder_heads"`
	DecoderDimKv         float64 `json:"decoder_dim_kv"`
	NumEncoderLayers     any     `json:"num_encoder_layers"`
	NumEncoderHeads      any     `json:"num_encoder_heads"`
	EncoderDimKv         float64 `json:"encoder_dim_kv"`
}

// MBartForSequenceClassification 对应 TS 的声明（extends MBartPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type MBartForSequenceClassification struct{}

// MBartForCausalLM 对应 TS 的声明（extends MBartPreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor(config: any, decoder_merged_session: any, generation_config: any)
type MBartForCausalLM struct {
	GenerationConfig any     `json:"generation_config"`
	NumDecoderLayers any     `json:"num_decoder_layers"`
	NumDecoderHeads  any     `json:"num_decoder_heads"`
	DecoderDimKv     float64 `json:"decoder_dim_kv"`
	NumEncoderLayers any     `json:"num_encoder_layers"`
	NumEncoderHeads  any     `json:"num_encoder_heads"`
	EncoderDimKv     float64 `json:"encoder_dim_kv"`
}

// BlenderbotPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type BlenderbotPreTrainedModel struct{}

// BlenderbotModel 对应 TS 的声明（extends BlenderbotPreTrainedModel）。
type BlenderbotModel struct{}

// BlenderbotForConditionalGeneration 对应 TS 的声明（extends BlenderbotPreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, decoder_merged_session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type BlenderbotForConditionalGeneration struct {
	DecoderMergedSession any     `json:"decoder_merged_session"`
	GenerationConfig     any     `json:"generation_config"`
	NumDecoderLayers     any     `json:"num_decoder_layers"`
	NumDecoderHeads      any     `json:"num_decoder_heads"`
	DecoderDimKv         float64 `json:"decoder_dim_kv"`
	NumEncoderLayers     any     `json:"num_encoder_layers"`
	NumEncoderHeads      any     `json:"num_encoder_heads"`
	EncoderDimKv         float64 `json:"encoder_dim_kv"`
}

// BlenderbotSmallPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type BlenderbotSmallPreTrainedModel struct{}

// BlenderbotSmallModel 对应 TS 的声明（extends BlenderbotSmallPreTrainedModel）。
type BlenderbotSmallModel struct{}

// BlenderbotSmallForConditionalGeneration 对应 TS 的声明（extends BlenderbotSmallPreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, decoder_merged_session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type BlenderbotSmallForConditionalGeneration struct {
	DecoderMergedSession any     `json:"decoder_merged_session"`
	GenerationConfig     any     `json:"generation_config"`
	NumDecoderLayers     any     `json:"num_decoder_layers"`
	NumDecoderHeads      any     `json:"num_decoder_heads"`
	DecoderDimKv         float64 `json:"decoder_dim_kv"`
	NumEncoderLayers     any     `json:"num_encoder_layers"`
	NumEncoderHeads      any     `json:"num_encoder_heads"`
	EncoderDimKv         float64 `json:"encoder_dim_kv"`
}

// RobertaPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type RobertaPreTrainedModel struct{}

// RobertaModel 对应 TS 的声明（extends RobertaPreTrainedModel）。
type RobertaModel struct{}

// RobertaForMaskedLM 对应 TS 的声明（extends RobertaPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type RobertaForMaskedLM struct{}

// RobertaForSequenceClassification 对应 TS 的声明（extends RobertaPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type RobertaForSequenceClassification struct{}

// RobertaForTokenClassification 对应 TS 的声明（extends RobertaPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type RobertaForTokenClassification struct{}

// RobertaForQuestionAnswering 对应 TS 的声明（extends RobertaPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type RobertaForQuestionAnswering struct{}

// XLMPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type XLMPreTrainedModel struct{}

// XLMModel 对应 TS 的声明（extends XLMPreTrainedModel）。
type XLMModel struct{}

// XLMWithLMHeadModel 对应 TS 的声明（extends XLMPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type XLMWithLMHeadModel struct{}

// XLMForSequenceClassification 对应 TS 的声明（extends XLMPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type XLMForSequenceClassification struct{}

// XLMForTokenClassification 对应 TS 的声明（extends XLMPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type XLMForTokenClassification struct{}

// XLMForQuestionAnswering 对应 TS 的声明（extends XLMPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type XLMForQuestionAnswering struct{}

// XLMRobertaPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type XLMRobertaPreTrainedModel struct{}

// XLMRobertaModel 对应 TS 的声明（extends XLMRobertaPreTrainedModel）。
type XLMRobertaModel struct{}

// XLMRobertaForMaskedLM 对应 TS 的声明（extends XLMRobertaPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<MaskedLMOutput>
type XLMRobertaForMaskedLM struct{}

// XLMRobertaForSequenceClassification 对应 TS 的声明（extends XLMRobertaPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type XLMRobertaForSequenceClassification struct{}

// XLMRobertaForTokenClassification 对应 TS 的声明（extends XLMRobertaPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TokenClassifierOutput>
type XLMRobertaForTokenClassification struct{}

// XLMRobertaForQuestionAnswering 对应 TS 的声明（extends XLMRobertaPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<QuestionAnsweringModelOutput>
type XLMRobertaForQuestionAnswering struct{}

// ASTPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type ASTPreTrainedModel struct{}

// ASTModel 对应 TS 的声明（extends ASTPreTrainedModel）。
type ASTModel struct{}

// ASTForAudioClassification 对应 TS 的声明（extends ASTPreTrainedModel）。
type ASTForAudioClassification struct{}

// WhisperPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type WhisperPreTrainedModel struct{}

// WhisperModel 对应 TS 的声明（extends WhisperPreTrainedModel）。
type WhisperModel struct{}

// WhisperForConditionalGeneration 对应 TS 的声明（extends WhisperPreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, decoder_merged_session: any, generation_config: any, )
//	generate( inputs: any, generation_config?: any, logits_processor?: any, ): Promise<any>
//	_extract_token_timestamps( generate_outputs: { cross_attentions: Tensor[][][]; decoder_attentions: Tensor[][][]; sequences: number[][]; }, alignment_heads: number[][], num_frames?: number, time_precision?: number, ): Tensor
type WhisperForConditionalGeneration struct {
	RequiresAttentionMask bool    `json:"requires_attention_mask"`
	DecoderMergedSession  any     `json:"decoder_merged_session"`
	GenerationConfig      any     `json:"generation_config"`
	NumDecoderLayers      any     `json:"num_decoder_layers"`
	NumDecoderHeads       any     `json:"num_decoder_heads"`
	DecoderDimKv          float64 `json:"decoder_dim_kv"`
	NumEncoderLayers      any     `json:"num_encoder_layers"`
	NumEncoderHeads       any     `json:"num_encoder_heads"`
	EncoderDimKv          float64 `json:"encoder_dim_kv"`
}

// VisionEncoderDecoderModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, decoder_merged_session: any, generation_config: any, )
type VisionEncoderDecoderModel struct {
	DecoderMergedSession any  `json:"decoder_merged_session"`
	GenerationConfig     any  `json:"generation_config"`
	AddEncoderPkv        bool `json:"add_encoder_pkv"`
	NumDecoderLayers     any  `json:"num_decoder_layers"`
	NumDecoderHeads      any  `json:"num_decoder_heads"`
	DecoderDimKv         any  `json:"decoder_dim_kv"`
	NumEncoderLayers     any  `json:"num_encoder_layers"`
	NumEncoderHeads      any  `json:"num_encoder_heads"`
	EncoderDimKv         any  `json:"encoder_dim_kv"`
	NumLayers            any  `json:"num_layers"`
	NumHeads             any  `json:"num_heads"`
	DimKv                any  `json:"dim_kv"`
}

// CLIPPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type CLIPPreTrainedModel struct{}

// CLIPModel 对应 TS 的声明（extends CLIPPreTrainedModel）。
type CLIPModel struct{}

// CLIPTextModelWithProjection 对应 TS 的声明（extends CLIPPreTrainedModel）。
type CLIPTextModelWithProjection struct{}

// CLIPVisionModelWithProjection 对应 TS 的声明（extends CLIPPreTrainedModel）。
type CLIPVisionModelWithProjection struct{}

// SiglipPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type SiglipPreTrainedModel struct{}

// SiglipModel 对应 TS 的声明（extends SiglipPreTrainedModel）。
type SiglipModel struct{}

// SiglipTextModel 对应 TS 的声明（extends SiglipPreTrainedModel）。
type SiglipTextModel struct{}

// SiglipVisionModel 对应 TS 的声明（extends CLIPPreTrainedModel）。
type SiglipVisionModel struct{}

// ChineseCLIPPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type ChineseCLIPPreTrainedModel struct{}

// ChineseCLIPModel 对应 TS 的声明（extends ChineseCLIPPreTrainedModel）。
type ChineseCLIPModel struct{}

// CLIPSegPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type CLIPSegPreTrainedModel struct{}

// CLIPSegModel 对应 TS 的声明（extends CLIPSegPreTrainedModel）。
type CLIPSegModel struct{}

// CLIPSegForImageSegmentation 对应 TS 的声明（extends CLIPSegPreTrainedModel）。
type CLIPSegForImageSegmentation struct{}

// GPT2PreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type GPT2PreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// GPT2Model 对应 TS 的声明（extends GPT2PreTrainedModel）。
type GPT2Model struct{}

// GPT2LMHeadModel 对应 TS 的声明（extends GPT2PreTrainedModel）。
type GPT2LMHeadModel struct{}

// GPTNeoPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type GPTNeoPreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// GPTNeoModel 对应 TS 的声明（extends GPTNeoPreTrainedModel）。
type GPTNeoModel struct{}

// GPTNeoForCausalLM 对应 TS 的声明（extends GPTNeoPreTrainedModel）。
type GPTNeoForCausalLM struct{}

// GPTNeoXPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type GPTNeoXPreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// GPTNeoXModel 对应 TS 的声明（extends GPTNeoXPreTrainedModel）。
type GPTNeoXModel struct{}

// GPTNeoXForCausalLM 对应 TS 的声明（extends GPTNeoXPreTrainedModel）。
type GPTNeoXForCausalLM struct{}

// GPTJPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type GPTJPreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// GPTJModel 对应 TS 的声明（extends GPTJPreTrainedModel）。
type GPTJModel struct{}

// GPTJForCausalLM 对应 TS 的声明（extends GPTJPreTrainedModel）。
type GPTJForCausalLM struct{}

// GPTBigCodePreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type GPTBigCodePreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// GPTBigCodeModel 对应 TS 的声明（extends GPTBigCodePreTrainedModel）。
type GPTBigCodeModel struct{}

// GPTBigCodeForCausalLM 对应 TS 的声明（extends GPTBigCodePreTrainedModel）。
type GPTBigCodeForCausalLM struct{}

// CodeGenPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type CodeGenPreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// CodeGenModel 对应 TS 的声明（extends CodeGenPreTrainedModel）。
type CodeGenModel struct{}

// CodeGenForCausalLM 对应 TS 的声明（extends CodeGenPreTrainedModel）。
type CodeGenForCausalLM struct{}

// LlamaPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type LlamaPreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// LlamaModel 对应 TS 的声明（extends LlamaPreTrainedModel）。
type LlamaModel struct{}

// LlamaForCausalLM 对应 TS 的声明（extends LlamaPreTrainedModel）。
type LlamaForCausalLM struct{}

// PhiPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type PhiPreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// PhiModel 对应 TS 的声明（extends PhiPreTrainedModel）。
type PhiModel struct{}

// PhiForCausalLM 对应 TS 的声明（extends PhiPreTrainedModel）。
type PhiForCausalLM struct{}

// BloomPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type BloomPreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// BloomModel 对应 TS 的声明（extends BloomPreTrainedModel）。
type BloomModel struct{}

// BloomForCausalLM 对应 TS 的声明（extends BloomPreTrainedModel）。
type BloomForCausalLM struct{}

// MptPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type MptPreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// MptModel 对应 TS 的声明（extends MptPreTrainedModel）。
type MptModel struct{}

// MptForCausalLM 对应 TS 的声明（extends MptPreTrainedModel）。
type MptForCausalLM struct{}

// OPTPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type OPTPreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// OPTModel 对应 TS 的声明（extends OPTPreTrainedModel）。
type OPTModel struct{}

// OPTForCausalLM 对应 TS 的声明（extends OPTPreTrainedModel）。
type OPTForCausalLM struct{}

// ViTPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type ViTPreTrainedModel struct{}

// ViTModel 对应 TS 的声明（extends ViTPreTrainedModel）。
type ViTModel struct{}

// ViTForImageClassification 对应 TS 的声明（extends ViTPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type ViTForImageClassification struct{}

// VitMattePreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type VitMattePreTrainedModel struct{}

// VitMatteForImageMatting 对应 TS 的声明（extends VitMattePreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<ImageMattingOutput>
type VitMatteForImageMatting struct{}

// MobileViTPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type MobileViTPreTrainedModel struct{}

// MobileViTModel 对应 TS 的声明（extends MobileViTPreTrainedModel）。
type MobileViTModel struct{}

// MobileViTForImageClassification 对应 TS 的声明（extends MobileViTPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type MobileViTForImageClassification struct{}

// OwlViTPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type OwlViTPreTrainedModel struct{}

// OwlViTModel 对应 TS 的声明（extends OwlViTPreTrainedModel）。
type OwlViTModel struct{}

// OwlViTForObjectDetection 对应 TS 的声明（extends OwlViTPreTrainedModel）。
type OwlViTForObjectDetection struct{}

// BeitPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type BeitPreTrainedModel struct{}

// BeitModel 对应 TS 的声明（extends BeitPreTrainedModel）。
type BeitModel struct{}

// BeitForImageClassification 对应 TS 的声明（extends BeitPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type BeitForImageClassification struct{}

// DetrPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type DetrPreTrainedModel struct{}

// DetrModel 对应 TS 的声明（extends DetrPreTrainedModel）。
type DetrModel struct{}

// DetrForObjectDetection 对应 TS 的声明（extends DetrPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<DetrObjectDetectionOutput>
type DetrForObjectDetection struct{}

// DetrForSegmentation 对应 TS 的声明（extends DetrPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<DetrSegmentationOutput>
type DetrForSegmentation struct{}

// DetrObjectDetectionOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ logits, pred_boxes }: { logits: Tensor; pred_boxes: Tensor })
type DetrObjectDetectionOutput struct {
	Logits    any `json:"logits"`
	PredBoxes any `json:"pred_boxes"`
}

// DetrSegmentationOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ logits, pred_boxes, pred_masks, }: { logits: Tensor; pred_boxes: Tensor; pred_masks: Tensor; })
type DetrSegmentationOutput struct {
	Logits    any `json:"logits"`
	PredBoxes any `json:"pred_boxes"`
	PredMasks any `json:"pred_masks"`
}

// TableTransformerPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type TableTransformerPreTrainedModel struct{}

// TableTransformerModel 对应 TS 的声明（extends TableTransformerPreTrainedModel）。
type TableTransformerModel struct{}

// TableTransformerForObjectDetection 对应 TS 的声明（extends TableTransformerPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<TableTransformerObjectDetectionOutput>
type TableTransformerForObjectDetection struct{}

// TableTransformerObjectDetectionOutput 对应 TS 的声明（extends DetrObjectDetectionOutput）。
type TableTransformerObjectDetectionOutput struct{}

// DeiTPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type DeiTPreTrainedModel struct{}

// DeiTModel 对应 TS 的声明（extends DeiTPreTrainedModel）。
type DeiTModel struct{}

// DeiTForImageClassification 对应 TS 的声明（extends DeiTPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type DeiTForImageClassification struct{}

// ResNetPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type ResNetPreTrainedModel struct{}

// ResNetModel 对应 TS 的声明（extends ResNetPreTrainedModel）。
type ResNetModel struct{}

// ResNetForImageClassification 对应 TS 的声明（extends ResNetPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type ResNetForImageClassification struct{}

// SwinPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type SwinPreTrainedModel struct{}

// SwinModel 对应 TS 的声明（extends SwinPreTrainedModel）。
type SwinModel struct{}

// SwinForImageClassification 对应 TS 的声明（extends SwinPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type SwinForImageClassification struct{}

// Swin2SRPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type Swin2SRPreTrainedModel struct{}

// Swin2SRModel 对应 TS 的声明（extends Swin2SRPreTrainedModel）。
type Swin2SRModel struct{}

// Swin2SRForImageSuperResolution 对应 TS 的声明（extends Swin2SRPreTrainedModel）。
type Swin2SRForImageSuperResolution struct{}

// DPTPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type DPTPreTrainedModel struct{}

// DPTModel 对应 TS 的声明（extends DPTPreTrainedModel）。
type DPTModel struct{}

// DPTForDepthEstimation 对应 TS 的声明（extends DPTPreTrainedModel）。
type DPTForDepthEstimation struct{}

// GLPNPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type GLPNPreTrainedModel struct{}

// GLPNModel 对应 TS 的声明（extends GLPNPreTrainedModel）。
type GLPNModel struct{}

// GLPNForDepthEstimation 对应 TS 的声明（extends GLPNPreTrainedModel）。
type GLPNForDepthEstimation struct{}

// DonutSwinPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type DonutSwinPreTrainedModel struct{}

// DonutSwinModel 对应 TS 的声明（extends DonutSwinPreTrainedModel）。
type DonutSwinModel struct{}

// ConvNextPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type ConvNextPreTrainedModel struct{}

// ConvNextModel 对应 TS 的声明（extends ConvNextPreTrainedModel）。
type ConvNextModel struct{}

// ConvNextForImageClassification 对应 TS 的声明（extends ConvNextPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type ConvNextForImageClassification struct{}

// ConvNextV2PreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type ConvNextV2PreTrainedModel struct{}

// ConvNextV2Model 对应 TS 的声明（extends ConvNextV2PreTrainedModel）。
type ConvNextV2Model struct{}

// ConvNextV2ForImageClassification 对应 TS 的声明（extends ConvNextV2PreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type ConvNextV2ForImageClassification struct{}

// Dinov2PreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type Dinov2PreTrainedModel struct{}

// Dinov2Model 对应 TS 的声明（extends Dinov2PreTrainedModel）。
type Dinov2Model struct{}

// Dinov2ForImageClassification 对应 TS 的声明（extends Dinov2PreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type Dinov2ForImageClassification struct{}

// YolosPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type YolosPreTrainedModel struct{}

// YolosModel 对应 TS 的声明（extends YolosPreTrainedModel）。
type YolosModel struct{}

// YolosForObjectDetection 对应 TS 的声明（extends YolosPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<YolosObjectDetectionOutput>
type YolosForObjectDetection struct{}

// YolosObjectDetectionOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ logits, pred_boxes }: { logits: Tensor; pred_boxes: Tensor })
type YolosObjectDetectionOutput struct {
	Logits    any `json:"logits"`
	PredBoxes any `json:"pred_boxes"`
}

// SamPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type SamPreTrainedModel struct{}

// SamModel 对应 TS 的声明（extends SamPreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, vision_encoder: any, prompt_encoder_mask_decoder: any, )
//	get_image_embeddings({ pixel_values }: { pixel_values: Tensor }): Promise<{ image_embeddings: Tensor; image_positional_embeddings: Tensor; }>
//	forward(model_inputs: { pixel_values: Tensor; input_points: Tensor; input_labels?: Tensor; image_embeddings?: Tensor; image_positional_embeddings?: Tensor; }): Promise<any>
//	_call(model_inputs: any): Promise<SamImageSegmentationOutput>
type SamModel struct {
	PromptEncoderMaskDecoder any `json:"prompt_encoder_mask_decoder"`
}

// SamImageSegmentationOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ iou_scores, pred_masks, }: { iou_scores: Tensor; pred_masks: Tensor; })
type SamImageSegmentationOutput struct {
	IouScores any `json:"iou_scores"`
	PredMasks any `json:"pred_masks"`
}

// MarianPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type MarianPreTrainedModel struct{}

// MarianModel 对应 TS 的声明（extends MarianPreTrainedModel）。
type MarianModel struct{}

// MarianMTModel 对应 TS 的声明（extends MarianPreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, decoder_merged_session: any, generation_config: any, )
type MarianMTModel struct {
	DecoderMergedSession any     `json:"decoder_merged_session"`
	GenerationConfig     any     `json:"generation_config"`
	NumDecoderLayers     any     `json:"num_decoder_layers"`
	NumDecoderHeads      any     `json:"num_decoder_heads"`
	DecoderDimKv         float64 `json:"decoder_dim_kv"`
	NumEncoderLayers     any     `json:"num_encoder_layers"`
	NumEncoderHeads      any     `json:"num_encoder_heads"`
	EncoderDimKv         float64 `json:"encoder_dim_kv"`
}

// M2M100PreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type M2M100PreTrainedModel struct{}

// M2M100Model 对应 TS 的声明（extends M2M100PreTrainedModel）。
type M2M100Model struct{}

// M2M100ForConditionalGeneration 对应 TS 的声明（extends M2M100PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, decoder_merged_session: any, generation_config: any, )
type M2M100ForConditionalGeneration struct {
	DecoderMergedSession any     `json:"decoder_merged_session"`
	GenerationConfig     any     `json:"generation_config"`
	NumDecoderLayers     any     `json:"num_decoder_layers"`
	NumDecoderHeads      any     `json:"num_decoder_heads"`
	DecoderDimKv         float64 `json:"decoder_dim_kv"`
	NumEncoderLayers     any     `json:"num_encoder_layers"`
	NumEncoderHeads      any     `json:"num_encoder_heads"`
	EncoderDimKv         float64 `json:"encoder_dim_kv"`
}

// Wav2Vec2PreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type Wav2Vec2PreTrainedModel struct{}

// Wav2Vec2Model 对应 TS 的声明（extends Wav2Vec2PreTrainedModel）。
type Wav2Vec2Model struct{}

// Wav2Vec2ForCTC 对应 TS 的声明（extends Wav2Vec2PreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: { input_values: Tensor; attention_mask: Tensor; }): Promise<CausalLMOutput>
type Wav2Vec2ForCTC struct{}

// Wav2Vec2ForSequenceClassification 对应 TS 的声明（extends Wav2Vec2PreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type Wav2Vec2ForSequenceClassification struct{}

// HubertPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type HubertPreTrainedModel struct{}

// HubertModel 对应 TS 的声明（extends Wav2Vec2PreTrainedModel）。
type HubertModel struct{}

// HubertForCTC 对应 TS 的声明（extends Wav2Vec2PreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: { input_values: Tensor; attention_mask: Tensor; }): Promise<CausalLMOutput>
type HubertForCTC struct{}

// HubertForSequenceClassification 对应 TS 的声明（extends Wav2Vec2PreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type HubertForSequenceClassification struct{}

// WavLMPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type WavLMPreTrainedModel struct{}

// WavLMModel 对应 TS 的声明（extends WavLMPreTrainedModel）。
type WavLMModel struct{}

// WavLMForCTC 对应 TS 的声明（extends WavLMPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: { input_values: Tensor; attention_mask: Tensor; }): Promise<CausalLMOutput>
type WavLMForCTC struct{}

// WavLMForSequenceClassification 对应 TS 的声明（extends WavLMPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<SequenceClassifierOutput>
type WavLMForSequenceClassification struct{}

// SpeechT5PreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type SpeechT5PreTrainedModel struct{}

// SpeechT5Model 对应 TS 的声明（extends SpeechT5PreTrainedModel）。
type SpeechT5Model struct{}

// SpeechT5ForSpeechToText 对应 TS 的声明（extends SpeechT5PreTrainedModel）。
type SpeechT5ForSpeechToText struct{}

// SpeechT5ForTextToSpeech 对应 TS 的声明（extends SpeechT5PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, decoder_merged_session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
//	generate_speech( input_values: Tensor, speaker_embeddings: Tensor, { threshold, minlenratio, maxlenratio, vocoder, }?: { threshold?: number; minlenratio?: number; maxlenratio?: number; vocoder?: any; output_cross_attentions?: boolean; }, ): Promise<{ spectrogram?: Tensor; waveform?: Tensor; cross_attentions?: Tensor; }>
type SpeechT5ForTextToSpeech struct {
	DecoderMergedSession any     `json:"decoder_merged_session"`
	GenerationConfig     any     `json:"generation_config"`
	NumDecoderLayers     any     `json:"num_decoder_layers"`
	NumDecoderHeads      any     `json:"num_decoder_heads"`
	DecoderDimKv         float64 `json:"decoder_dim_kv"`
	NumEncoderLayers     any     `json:"num_encoder_layers"`
	NumEncoderHeads      any     `json:"num_encoder_heads"`
	EncoderDimKv         float64 `json:"encoder_dim_kv"`
}

// SpeechT5HifiGan 对应 TS 的声明（extends PreTrainedModel）。
type SpeechT5HifiGan struct{}

// TrOCRPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type TrOCRPreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumEncoderLayers any     `json:"num_encoder_layers"`
	NumDecoderLayers any     `json:"num_decoder_layers"`
	NumEncoderHeads  any     `json:"num_encoder_heads"`
	NumDecoderHeads  any     `json:"num_decoder_heads"`
	EncoderDimKv     float64 `json:"encoder_dim_kv"`
	DecoderDimKv     float64 `json:"decoder_dim_kv"`
}

// TrOCRForCausalLM 对应 TS 的声明（extends TrOCRPreTrainedModel）。
type TrOCRForCausalLM struct{}

// MistralPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type MistralPreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// MistralModel 对应 TS 的声明（extends MistralPreTrainedModel）。
type MistralModel struct{}

// MistralForCausalLM 对应 TS 的声明（extends MistralPreTrainedModel）。
type MistralForCausalLM struct{}

// FalconPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
// 方法（TS 签名）：
//
//	constructor( config: any, session: any, generation_config: new ( kwargs?: import("./utils/generation.js").GenerationConfigType, ) => import("./utils/generation.js").GenerationConfigType, )
type FalconPreTrainedModel struct {
	GenerationConfig any     `json:"generation_config"`
	NumHeads         any     `json:"num_heads"`
	NumLayers        any     `json:"num_layers"`
	DimKv            float64 `json:"dim_kv"`
}

// FalconModel 对应 TS 的声明（extends FalconPreTrainedModel）。
type FalconModel struct{}

// FalconForCausalLM 对应 TS 的声明（extends FalconPreTrainedModel）。
type FalconForCausalLM struct{}

// ClapPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type ClapPreTrainedModel struct{}

// ClapModel 对应 TS 的声明（extends ClapPreTrainedModel）。
type ClapModel struct{}

// ClapTextModelWithProjection 对应 TS 的声明（extends ClapPreTrainedModel）。
type ClapTextModelWithProjection struct{}

// ClapAudioModelWithProjection 对应 TS 的声明（extends ClapPreTrainedModel）。
type ClapAudioModelWithProjection struct{}

// VitsPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type VitsPreTrainedModel struct{}

// VitsModel 对应 TS 的声明（extends VitsPreTrainedModel）。
// 方法（TS 签名）：
//
//	_call(model_inputs: any): Promise<VitsModelOutput>
type VitsModel struct{}

// SegformerPreTrainedModel 对应 TS 的声明（extends PreTrainedModel）。
type SegformerPreTrainedModel struct{}

// SegformerModel 对应 TS 的声明（extends SegformerPreTrainedModel）。
type SegformerModel struct{}

// SegformerForImageClassification 对应 TS 的声明（extends SegformerPreTrainedModel）。
type SegformerForImageClassification struct{}

// SegformerForSemanticSegmentation 对应 TS 的声明（extends SegformerPreTrainedModel）。
type SegformerForSemanticSegmentation struct{}

// PretrainedMixin 对应 TS 的声明。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map<string, any>[]
//	static BASE_IF_FAIL: boolean
//	static from_pretrained( pretrained_model_name_or_path: string, { quantized, progress_callback, config, cache_dir, local_files_only, revision, model_file_name, }?: import("./utils/hub.js").PretrainedOptions, ): Promise<PreTrainedModel>
type PretrainedMixin struct{}

// AutoModel 对应 TS 的声明（extends PretrainedMixin）。
type AutoModel struct{}

// AutoModelForSequenceClassification 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof BertForSequenceClassification)[] >[]
type AutoModelForSequenceClassification struct{}

// AutoModelForTokenClassification 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof BertForTokenClassification)[] >[]
type AutoModelForTokenClassification struct{}

// AutoModelForSeq2SeqLM 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, | (string | typeof T5ForConditionalGeneration)[] | (string | typeof BartForConditionalGeneration)[] >[]
type AutoModelForSeq2SeqLM struct{}

// AutoModelForSpeechSeq2Seq 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, | (string | typeof SpeechT5ForSpeechToText)[] | (string | typeof WhisperForConditionalGeneration)[] >[]
type AutoModelForSpeechSeq2Seq struct{}

// AutoModelForTextToSpectrogram 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof SpeechT5ForTextToSpeech)[] >[]
type AutoModelForTextToSpectrogram struct{}

// AutoModelForTextToWaveform 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map<string, (string | typeof VitsModel)[]>[]
type AutoModelForTextToWaveform struct{}

// AutoModelForCausalLM 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof BloomForCausalLM)[] | (string | typeof MBartForCausalLM)[] >[]
type AutoModelForCausalLM struct{}

// AutoModelForMaskedLM 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof BertForMaskedLM)[] >[]
type AutoModelForMaskedLM struct{}

// AutoModelForQuestionAnswering 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof BertForQuestionAnswering)[] >[]
type AutoModelForQuestionAnswering struct{}

// AutoModelForVision2Seq 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof VisionEncoderDecoderModel)[] >[]
type AutoModelForVision2Seq struct{}

// AutoModelForImageClassification 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof SegformerForImageClassification)[] >[]
type AutoModelForImageClassification struct{}

// AutoModelForImageSegmentation 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof CLIPSegForImageSegmentation)[] >[]
type AutoModelForImageSegmentation struct{}

// AutoModelForSemanticSegmentation 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof SegformerForSemanticSegmentation)[] >[]
type AutoModelForSemanticSegmentation struct{}

// AutoModelForObjectDetection 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof DetrForObjectDetection)[] >[]
type AutoModelForObjectDetection struct{}

// AutoModelForZeroShotObjectDetection 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof OwlViTForObjectDetection)[] >[]
type AutoModelForZeroShotObjectDetection struct{}

// AutoModelForMaskGeneration 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map<string, (string | typeof SamModel)[]>[]
type AutoModelForMaskGeneration struct{}

// AutoModelForCTC 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof Wav2Vec2ForCTC)[] >[]
type AutoModelForCTC struct{}

// AutoModelForAudioClassification 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof ASTForAudioClassification)[] >[]
type AutoModelForAudioClassification struct{}

// AutoModelForDocumentQuestionAnswering 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof VisionEncoderDecoderModel)[] >[]
type AutoModelForDocumentQuestionAnswering struct{}

// AutoModelForImageMatting 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof VitMatteForImageMatting)[] >[]
type AutoModelForImageMatting struct{}

// AutoModelForImageToImage 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof Swin2SRForImageSuperResolution)[] >[]
type AutoModelForImageToImage struct{}

// AutoModelForDepthEstimation 对应 TS 的声明（extends PretrainedMixin）。
// 方法（TS 签名）：
//
//	static MODEL_CLASS_MAPPINGS: Map< string, (string | typeof DPTForDepthEstimation)[] >[]
type AutoModelForDepthEstimation struct{}

// Seq2SeqLMOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ logits, past_key_values, encoder_outputs, decoder_attentions, cross_attentions, }: { logits: Tensor; past_key_values: Tensor; encoder_outputs: Tensor; decoder_attentions?: Tensor; cross_attentions?: Tensor; })
type Seq2SeqLMOutput struct {
	Logits            any `json:"logits"`
	PastKeyValues     any `json:"past_key_values"`
	EncoderOutputs    any `json:"encoder_outputs"`
	DecoderAttentions any `json:"decoder_attentions"`
	CrossAttentions   any `json:"cross_attentions"`
}

// SequenceClassifierOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ logits }: { logits: Tensor })
type SequenceClassifierOutput struct {
	Logits any `json:"logits"`
}

// TokenClassifierOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ logits }: { logits: Tensor })
type TokenClassifierOutput struct {
	Logits any `json:"logits"`
}

// MaskedLMOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ logits }: { logits: Tensor })
type MaskedLMOutput struct {
	Logits any `json:"logits"`
}

// QuestionAnsweringModelOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ start_logits, end_logits, }: { start_logits: Tensor; end_logits: Tensor; })
type QuestionAnsweringModelOutput struct {
	StartLogits any `json:"start_logits"`
	EndLogits   any `json:"end_logits"`
}

// CausalLMOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ logits }: { logits: Tensor })
type CausalLMOutput struct {
	Logits any `json:"logits"`
}

// CausalLMOutputWithPast 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ logits, past_key_values, }: { logits: Tensor; past_key_values: Tensor; })
type CausalLMOutputWithPast struct {
	Logits        any `json:"logits"`
	PastKeyValues any `json:"past_key_values"`
}

// ImageMattingOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ alphas }: { alphas: Tensor })
type ImageMattingOutput struct {
	Alphas any `json:"alphas"`
}

// VitsModelOutput 对应 TS 的声明（extends ModelOutput）。
// 方法（TS 签名）：
//
//	constructor({ waveform, spectrogram, }: { waveform: Tensor; spectrogram: Tensor; })
type VitsModelOutput struct {
	Waveform    any `json:"waveform"`
	Spectrogram any `json:"spectrogram"`
}

// InferenceSession 对应 TS 的 type InferenceSession = import("onnxruntime-web").InferenceSession。
type InferenceSession = any

// 重新导出（TS）：export {};
