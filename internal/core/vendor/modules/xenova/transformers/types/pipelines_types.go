// 文件用途：@xenova/transformers 的 pipelines.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/pipelines.d.ts
package types

// 导出函数（TS）：export function pipeline<T extends PipelineType>( task: T, model?: string, { quantized, progress_callback, config, cache_dir, local_files_only, revision, }?: import("./utils/hub.js").PretrainedOptions, ): Promise<AllTasks[T]>

// Pipeline 对应 TS 的声明（extends Pipeline_base）。
// 方法（TS 签名）：
//
//	constructor({ task, model, tokenizer, processor, }: { task?: string; model?: PreTrainedModel; tokenizer?: PreTrainedTokenizer; processor?: Processor; })
//	dispose(): Promise<void>
type Pipeline struct {
	Task      string               `json:"task"`
	Model     *PreTrainedModel     `json:"model"`
	Tokenizer *PreTrainedTokenizer `json:"tokenizer"`
	Processor *Processor           `json:"processor"`
}

// TextClassificationPipeline 对应 TS 的声明（extends TextClassificationPipeline_base）。
// 方法（TS 签名）：
//
//	_call( texts: string | string[], options?: TextClassificationPipelineOptions, ): Promise<TextClassificationOutput | TextClassificationOutput[]>
type TextClassificationPipeline struct{}

// TokenClassificationPipeline 对应 TS 的声明（extends TokenClassificationPipeline_base）。
// 方法（TS 签名）：
//
//	_call( texts: string | string[], options?: TokenClassificationPipelineOptions, ): Promise<TokenClassificationOutput | TokenClassificationOutput[]>
type TokenClassificationPipeline struct{}

// QuestionAnsweringPipeline 对应 TS 的声明（extends QuestionAnsweringPipeline_base）。
// 方法（TS 签名）：
//
//	_call( question: string | string[], context: string | string[], options?: QuestionAnsweringPipelineOptions, ): Promise<QuestionAnsweringOutput | QuestionAnsweringOutput[]>
type QuestionAnsweringPipeline struct{}

// FillMaskPipeline 对应 TS 的声明（extends FillMaskPipeline_base）。
// 方法（TS 签名）：
//
//	_call( texts: string | string[], options?: FillMaskPipelineOptions, ): Promise<FillMaskOutput | FillMaskOutput[]>
type FillMaskPipeline struct{}

// Text2TextGenerationPipeline 对应 TS 的声明（extends Text2TextGenerationPipeline_base）。
// 方法（TS 签名）：
//
//	_call( texts: string | string[], options?: import("./utils/generation.js").GenerationConfigType, ): Promise<Text2TextGenerationOutput | Text2TextGenerationOutput[]>
type Text2TextGenerationPipeline struct {
	Key any `json:"_key"`
}

// SummarizationPipeline 对应 TS 的声明（extends SummarizationPipeline_base）。
type SummarizationPipeline struct {
	Key any `json:"_key"`
}

// TranslationPipeline 对应 TS 的声明（extends TranslationPipeline_base）。
type TranslationPipeline struct {
	Key any `json:"_key"`
}

// TextGenerationPipeline 对应 TS 的声明（extends TextGenerationPipeline_base）。
// 方法（TS 签名）：
//
//	_call( texts: string | string[], options?: TextGenerationConfig, ): Promise<TextGenerationOutput | TextGenerationOutput[]>
type TextGenerationPipeline struct{}

// ZeroShotClassificationPipeline 对应 TS 的声明（extends ZeroShotClassificationPipeline_base）。
// 方法（TS 签名）：
//
//	_call( texts: string | string[], candidate_labels: string | string[], options?: ZeroShotClassificationPipelineOptions, ): Promise<ZeroShotClassificationOutput | ZeroShotClassificationOutput[]>
type ZeroShotClassificationPipeline struct {
	Label2id        map[string]any `json:"label2id"`
	EntailmentId    any            `json:"entailment_id"`
	ContradictionId any            `json:"contradiction_id"`
}

// FeatureExtractionPipeline 对应 TS 的声明（extends FeatureExtractionPipeline_base）。
// 方法（TS 签名）：
//
//	_call( texts: string | string[], options?: FeatureExtractionPipelineOptions, ): Promise<Tensor>
type FeatureExtractionPipeline struct{}

// AudioClassificationPipeline 对应 TS 的声明（extends AudioClassificationPipeline_base）。
// 方法（TS 签名）：
//
//	_call( audio: AudioPipelineInputs, options?: AudioClassificationPipelineOptions, ): Promise<AudioClassificationOutput | AudioClassificationOutput[]>
type AudioClassificationPipeline struct{}

// ZeroShotAudioClassificationPipeline 对应 TS 的声明（extends ZeroShotAudioClassificationPipeline_base）。
// 方法（TS 签名）：
//
//	_call( audio: AudioPipelineInputs, candidate_labels: string[], options?: ZeroShotAudioClassificationPipelineOptions, ): Promise< ZeroShotAudioClassificationOutput[] | ZeroShotAudioClassificationOutput[][] >
type ZeroShotAudioClassificationPipeline struct{}

// AutomaticSpeechRecognitionPipeline 对应 TS 的声明（extends AutomaticSpeechRecognitionPipeline_base）。
// 方法（TS 签名）：
//
//	_call( audio: AudioPipelineInputs, options?: AutomaticSpeechRecognitionConfig, ): Promise< AutomaticSpeechRecognitionOutput | AutomaticSpeechRecognitionOutput[] >
//	_call_wav2vec2
//	_call_whisper
type AutomaticSpeechRecognitionPipeline struct{}

// ImageToTextPipeline 对应 TS 的声明（extends ImageToTextPipeline_base）。
// 方法（TS 签名）：
//
//	_call( texts: ImagePipelineInputs, options?: import("./utils/generation.js").GenerationConfigType, ): Promise<ImageToTextOutput | ImageToTextOutput[]>
type ImageToTextPipeline struct{}

// ImageClassificationPipeline 对应 TS 的声明（extends ImageClassificationPipeline_base）。
// 方法（TS 签名）：
//
//	_call( images: ImagePipelineInputs, options?: ImageClassificationPipelineOptions, ): Promise<ImageClassificationOutput | ImageClassificationOutput[]>
type ImageClassificationPipeline struct{}

// ImageSegmentationPipeline 对应 TS 的声明（extends ImageSegmentationPipeline_base）。
// 方法（TS 签名）：
//
//	_call( images: ImagePipelineInputs, options?: ImageSegmentationPipelineOptions, ): Promise<ImageSegmentationPipelineOutput[]>
type ImageSegmentationPipeline struct {
	SubtasksMapping map[string]string `json:"subtasks_mapping"`
}

// ZeroShotImageClassificationPipeline 对应 TS 的声明（extends ZeroShotImageClassificationPipeline_base）。
// 方法（TS 签名）：
//
//	_call( images: ImagePipelineInputs, candidate_labels: string[], options?: ZeroShotImageClassificationPipelineOptions, ): Promise< ZeroShotImageClassificationOutput[] | ZeroShotImageClassificationOutput[][] >
type ZeroShotImageClassificationPipeline struct{}

// ObjectDetectionPipeline 对应 TS 的声明（extends ObjectDetectionPipeline_base）。
// 方法（TS 签名）：
//
//	_call( images: ImagePipelineInputs, options?: ObjectDetectionPipelineOptions, ): Promise<ObjectDetectionPipelineOutput | ObjectDetectionPipelineOutput[]>
type ObjectDetectionPipeline struct{}

// ZeroShotObjectDetectionPipeline 对应 TS 的声明（extends ZeroShotObjectDetectionPipeline_base）。
// 方法（TS 签名）：
//
//	_call( images: ImagePipelineInputs, candidate_labels: string[], options?: ZeroShotObjectDetectionPipelineOptions, ): Promise< ZeroShotObjectDetectionOutput[] | ZeroShotObjectDetectionOutput[][] >
type ZeroShotObjectDetectionPipeline struct{}

// DocumentQuestionAnsweringPipeline 对应 TS 的声明（extends DocumentQuestionAnsweringPipeline_base）。
// 方法（TS 签名）：
//
//	_call( image: ImageInput, question: string, options?: import("./utils/generation.js").GenerationConfigType, ): Promise< DocumentQuestionAnsweringOutput | DocumentQuestionAnsweringOutput[] >
type DocumentQuestionAnsweringPipeline struct{}

// TextToAudioPipeline 对应 TS 的声明（extends TextToAudioPipeline_base）。
// 方法（TS 签名）：
//
//	_call( texts: string | string[], options: TextToAudioPipelineOptions, ): Promise<TextToAudioOutput>
//	_call_text_to_waveform(text_inputs: any): Promise<{ audio: any; sampling_rate: any; }>
//	_call_text_to_spectrogram( text_inputs: any, { speaker_embeddings, }: { speaker_embeddings: any; }, ): Promise<{ audio: any; sampling_rate: any; }>
type TextToAudioPipeline struct {
	DEFAULTVOCODERID string           `json:"DEFAULT_VOCODER_ID"`
	Vocoder          *PreTrainedModel `json:"vocoder"`
}

// ImageToImagePipeline 对应 TS 的声明（extends ImageToImagePipeline_base）。
// 方法（TS 签名）：
//
//	_call(images: ImagePipelineInputs): Promise<RawImage | RawImage[]>
type ImageToImagePipeline struct{}

// DepthEstimationPipeline 对应 TS 的声明（extends DepthEstimationPipeline_base）。
// 方法（TS 签名）：
//
//	_call( images: ImagePipelineInputs, ): Promise<DepthEstimationPipelineOutput | DepthEstimationPipelineOutput[]>
type DepthEstimationPipeline struct{}

// ImageInput 对应 TS 的 type ImageInput = string | RawImage | URL。
type ImageInput = any

// ImagePipelineInputs 对应 TS 的 type ImagePipelineInputs = ImageInput | ImageInput[]。
type ImagePipelineInputs = []any

// AudioInput 对应 TS 的 type AudioInput = string | URL | Float32Array | Float64Array。
type AudioInput = any

// AudioPipelineInputs 对应 TS 的 type AudioPipelineInputs = AudioInput | AudioInput[]。
type AudioPipelineInputs = []any

// BoundingBox 对应 TS 的声明。
type BoundingBox struct {
	Xmin float64 `json:"xmin"`
	Ymin float64 `json:"ymin"`
	Xmax float64 `json:"xmax"`
	Ymax float64 `json:"ymax"`
}

// TaskType 对应 TS 的 type TaskType = keyof typeof SUPPORTED_TASKS。
type TaskType = any

// AliasType 对应 TS 的 type AliasType = keyof typeof TASK_ALIASES。
type AliasType = any

// PipelineType 对应 TS 的 type PipelineType = TaskType | AliasType。
type PipelineType = any

// SupportedTasks 对应 TS 的声明。
// 方法（TS 签名）：
//
//	"text-classification": TextClassificationPipeline
//	"token-classification": TokenClassificationPipeline
//	"question-answering": QuestionAnsweringPipeline
//	"fill-mask": FillMaskPipeline
//	"text2text-generation": Text2TextGenerationPipeline
//	"text-generation": TextGenerationPipeline
//	"zero-shot-classification": ZeroShotClassificationPipeline
//	"audio-classification": AudioClassificationPipeline
//	"zero-shot-audio-classification": ZeroShotAudioClassificationPipeline
//	"automatic-speech-recognition": AutomaticSpeechRecognitionPipeline
//	"text-to-audio": TextToAudioPipeline
//	"image-to-text": ImageToTextPipeline
//	"image-classification": ImageClassificationPipeline
//	"image-segmentation": ImageSegmentationPipeline
//	"zero-shot-image-classification": ZeroShotImageClassificationPipeline
//	"object-detection": ObjectDetectionPipeline
//	"zero-shot-object-detection": ZeroShotObjectDetectionPipeline
//	"document-question-answering": DocumentQuestionAnsweringPipeline
//	"image-to-image": ImageToImagePipeline
//	"depth-estimation": DepthEstimationPipeline
//	"feature-extraction": FeatureExtractionPipeline
type SupportedTasks struct {
	Summarization *SummarizationPipeline `json:"summarization"`
	Translation   *TranslationPipeline   `json:"translation"`
}

// AliasTasks 对应 TS 的声明。
// 方法（TS 签名）：
//
//	"sentiment-analysis": TextClassificationPipeline
//	"text-to-speech": TextToAudioPipeline
type AliasTasks struct {
	Ner        *TokenClassificationPipeline        `json:"ner"`
	Asr        *AutomaticSpeechRecognitionPipeline `json:"asr"`
	Embeddings *FeatureExtractionPipeline          `json:"embeddings"`
}

// AllTasks 对应 TS 的 type AllTasks = SupportedTasks & AliasTasks。
type AllTasks = any

// DisposeType 对应 TS 的 type DisposeType = () => Promise<void>。
type DisposeType = any

// Disposable 对应 TS 的声明。
type Disposable struct {
	Dispose DisposeType `json:"dispose"`
}

// ModelTokenizerConstructorArgs 对应 TS 的声明。
type ModelTokenizerConstructorArgs struct {
	Task      string               `json:"task"`
	Model     *PreTrainedModel     `json:"model"`
	Tokenizer *PreTrainedTokenizer `json:"tokenizer"`
}

// TextPipelineConstructorArgs 对应 TS 的 type TextPipelineConstructorArgs = ModelTokenizerConstructorArgs。
type TextPipelineConstructorArgs = *ModelTokenizerConstructorArgs

// ModelProcessorConstructorArgs 对应 TS 的声明。
type ModelProcessorConstructorArgs struct {
	Task      string           `json:"task"`
	Model     *PreTrainedModel `json:"model"`
	Processor *Processor       `json:"processor"`
}

// AudioPipelineConstructorArgs 对应 TS 的 type AudioPipelineConstructorArgs = ModelProcessorConstructorArgs。
type AudioPipelineConstructorArgs = *ModelProcessorConstructorArgs

// ImagePipelineConstructorArgs 对应 TS 的 type ImagePipelineConstructorArgs = ModelProcessorConstructorArgs。
type ImagePipelineConstructorArgs = *ModelProcessorConstructorArgs

// ModelTokenizerProcessorConstructorArgs 对应 TS 的声明。
type ModelTokenizerProcessorConstructorArgs struct {
	Task      string               `json:"task"`
	Model     *PreTrainedModel     `json:"model"`
	Tokenizer *PreTrainedTokenizer `json:"tokenizer"`
	Processor *Processor           `json:"processor"`
}

// TextAudioPipelineConstructorArgs 对应 TS 的 type TextAudioPipelineConstructorArgs = ModelTokenizerProcessorConstructorArgs。
type TextAudioPipelineConstructorArgs = *ModelTokenizerProcessorConstructorArgs

// TextImagePipelineConstructorArgs 对应 TS 的 type TextImagePipelineConstructorArgs = ModelTokenizerProcessorConstructorArgs。
type TextImagePipelineConstructorArgs = *ModelTokenizerProcessorConstructorArgs

// TextClassificationSingle 对应 TS 的声明。
type TextClassificationSingle struct {
	Label string  `json:"label"`
	Score float64 `json:"score"`
}

// TextClassificationOutput 对应 TS 的 type TextClassificationOutput = TextClassificationSingle[]。
type TextClassificationOutput = []*TextClassificationSingle

// TextClassificationPipelineOptions 对应 TS 的声明。
type TextClassificationPipelineOptions struct {
	Topk float64 `json:"topk,omitempty"`
}

// TextClassificationPipelineCallback 对应 TS 的 type TextClassificationPipelineCallback = ( texts: string | string[], options?: TextClassificationPipelineOptions, ) => Promise<TextClassificationOutput | TextClassificationOutput[]>。
type TextClassificationPipelineCallback = any

// TextClassificationPipelineType 对应 TS 的 type TextClassificationPipelineType = TextPipelineConstructorArgs & TextClassificationPipelineCallback & Disposable。
type TextClassificationPipelineType = any

// TokenClassificationSingle 对应 TS 的声明。
type TokenClassificationSingle struct {
	Word   string  `json:"word"`
	Score  float64 `json:"score"`
	Entity string  `json:"entity"`
	Index  float64 `json:"index"`
	Start  float64 `json:"start,omitempty"`
	End    float64 `json:"end,omitempty"`
}

// TokenClassificationOutput 对应 TS 的 type TokenClassificationOutput = TokenClassificationSingle[]。
type TokenClassificationOutput = []*TokenClassificationSingle

// TokenClassificationPipelineOptions 对应 TS 的声明。
type TokenClassificationPipelineOptions struct {
	IgnoreLabels []string `json:"ignore_labels,omitempty"`
}

// TokenClassificationPipelineCallback 对应 TS 的 type TokenClassificationPipelineCallback = ( texts: string | string[], options?: TokenClassificationPipelineOptions, ) => Promise<TokenClassificationOutput | TokenClassificationOutput[]>。
type TokenClassificationPipelineCallback = any

// TokenClassificationPipelineType 对应 TS 的 type TokenClassificationPipelineType = TextPipelineConstructorArgs & TokenClassificationPipelineCallback & Disposable。
type TokenClassificationPipelineType = any

// QuestionAnsweringOutput 对应 TS 的声明。
type QuestionAnsweringOutput struct {
	Score  float64 `json:"score"`
	Start  float64 `json:"start,omitempty"`
	End    float64 `json:"end,omitempty"`
	Answer string  `json:"answer"`
}

// QuestionAnsweringPipelineOptions 对应 TS 的声明。
type QuestionAnsweringPipelineOptions struct {
	Topk float64 `json:"topk,omitempty"`
}

// QuestionAnsweringPipelineCallback 对应 TS 的 type QuestionAnsweringPipelineCallback = ( question: string | string[], context: string | string[], options?: QuestionAnsweringPipelineOptions, ) => Promise<QuestionAnsweringOutput | QuestionAnsweringOutput[]>。
type QuestionAnsweringPipelineCallback = any

// QuestionAnsweringPipelineType 对应 TS 的 type QuestionAnsweringPipelineType = TextPipelineConstructorArgs & QuestionAnsweringPipelineCallback & Disposable。
type QuestionAnsweringPipelineType = any

// FillMaskSingle 对应 TS 的声明。
type FillMaskSingle struct {
	Sequence string  `json:"sequence"`
	Score    float64 `json:"score"`
	Token    float64 `json:"token"`
	TokenStr string  `json:"token_str"`
}

// FillMaskOutput 对应 TS 的 type FillMaskOutput = FillMaskSingle[]。
type FillMaskOutput = []*FillMaskSingle

// FillMaskPipelineOptions 对应 TS 的声明。
type FillMaskPipelineOptions struct {
	Topk float64 `json:"topk,omitempty"`
}

// FillMaskPipelineCallback 对应 TS 的 type FillMaskPipelineCallback = ( texts: string | string[], options?: FillMaskPipelineOptions, ) => Promise<FillMaskOutput | FillMaskOutput[]>。
type FillMaskPipelineCallback = any

// FillMaskPipelineType 对应 TS 的 type FillMaskPipelineType = TextPipelineConstructorArgs & FillMaskPipelineCallback & Disposable。
type FillMaskPipelineType = any

// Text2TextGenerationSingle 对应 TS 的声明。
type Text2TextGenerationSingle struct {
	GeneratedText string `json:"generated_text"`
}

// Text2TextGenerationOutput 对应 TS 的 type Text2TextGenerationOutput = Text2TextGenerationSingle[]。
type Text2TextGenerationOutput = []*Text2TextGenerationSingle

// Text2TextGenerationPipelineCallback 对应 TS 的 type Text2TextGenerationPipelineCallback = ( texts: string | string[], options?: import("./utils/generation.js").GenerationConfigType, ) => Promise<Text2TextGenerationOutput | Text2TextGenerationOutput[]>。
type Text2TextGenerationPipelineCallback = any

// Text2TextGenerationPipelineType 对应 TS 的 type Text2TextGenerationPipelineType = TextPipelineConstructorArgs & Text2TextGenerationPipelineCallback & Disposable。
type Text2TextGenerationPipelineType = any

// SummarizationSingle 对应 TS 的声明。
type SummarizationSingle struct {
	SummaryText string `json:"summary_text"`
}

// SummarizationOutput 对应 TS 的 type SummarizationOutput = SummarizationSingle[]。
type SummarizationOutput = []*SummarizationSingle

// SummarizationPipelineCallback 对应 TS 的 type SummarizationPipelineCallback = ( texts: string | string[], options?: import("./utils/generation.js").GenerationConfigType, ) => Promise<SummarizationOutput | SummarizationOutput[]>。
type SummarizationPipelineCallback = any

// SummarizationPipelineType 对应 TS 的 type SummarizationPipelineType = TextPipelineConstructorArgs & SummarizationPipelineCallback & Disposable。
type SummarizationPipelineType = any

// TranslationSingle 对应 TS 的声明。
type TranslationSingle struct {
	TranslationText string `json:"translation_text"`
}

// TranslationOutput 对应 TS 的 type TranslationOutput = TranslationSingle[]。
type TranslationOutput = []*TranslationSingle

// TranslationPipelineCallback 对应 TS 的 type TranslationPipelineCallback = ( texts: string | string[], options?: import("./utils/generation.js").GenerationConfigType, ) => Promise<TranslationOutput | TranslationOutput[]>。
type TranslationPipelineCallback = any

// TranslationPipelineType 对应 TS 的 type TranslationPipelineType = TextPipelineConstructorArgs & TranslationPipelineCallback & Disposable。
type TranslationPipelineType = any

// TextGenerationSingle 对应 TS 的声明。
type TextGenerationSingle struct {
	GeneratedText string `json:"generated_text"`
}

// TextGenerationOutput 对应 TS 的 type TextGenerationOutput = TextGenerationSingle[]。
type TextGenerationOutput = []*TextGenerationSingle

// TextGenerationSpecificParams 对应 TS 的声明。
type TextGenerationSpecificParams struct {
	AddSpecialTokens bool `json:"add_special_tokens,omitempty"`
}

// TextGenerationConfig 对应 TS 的 type TextGenerationConfig = import("./utils/generation.js").GenerationConfigType & TextGenerationSpecificParams。
type TextGenerationConfig = any

// TextGenerationPipelineCallback 对应 TS 的 type TextGenerationPipelineCallback = ( texts: string | string[], options?: TextGenerationConfig, ) => Promise<TextGenerationOutput | TextGenerationOutput[]>。
type TextGenerationPipelineCallback = any

// TextGenerationPipelineType 对应 TS 的 type TextGenerationPipelineType = TextPipelineConstructorArgs & TextGenerationPipelineCallback & Disposable。
type TextGenerationPipelineType = any

// ZeroShotClassificationOutput 对应 TS 的声明。
type ZeroShotClassificationOutput struct {
	Sequence string    `json:"sequence"`
	Labels   []string  `json:"labels"`
	Scores   []float64 `json:"scores"`
}

// ZeroShotClassificationPipelineOptions 对应 TS 的声明。
type ZeroShotClassificationPipelineOptions struct {
	HypothesisTemplate string `json:"hypothesis_template,omitempty"`
	MultiLabel         bool   `json:"multi_label,omitempty"`
}

// ZeroShotClassificationPipelineCallback 对应 TS 的 type ZeroShotClassificationPipelineCallback = ( texts: string | string[], candidate_labels: string | string[], options?: ZeroShotClassificationPipelineOptions, ) => Promise<ZeroShotClassificationOutput | ZeroShotClassificationOutput[]>。
type ZeroShotClassificationPipelineCallback = any

// ZeroShotClassificationPipelineType 对应 TS 的 type ZeroShotClassificationPipelineType = TextPipelineConstructorArgs & ZeroShotClassificationPipelineCallback & Disposable。
type ZeroShotClassificationPipelineType = any

// FeatureExtractionPipelineOptions 对应 TS 的 type FeatureExtractionPipelineOptions = { pooling?: "none" | "mean" | "cls"; normalize?: boolean; }。
type FeatureExtractionPipelineOptions = map[string]any

// FeatureExtractionPipelineCallback 对应 TS 的 type FeatureExtractionPipelineCallback = ( texts: string | string[], options?: FeatureExtractionPipelineOptions, ) => Promise<Tensor>。
type FeatureExtractionPipelineCallback = any

// FeatureExtractionPipelineType 对应 TS 的 type FeatureExtractionPipelineType = TextPipelineConstructorArgs & FeatureExtractionPipelineCallback & Disposable。
type FeatureExtractionPipelineType = any

// AudioClassificationSingle 对应 TS 的声明。
type AudioClassificationSingle struct {
	Label string  `json:"label"`
	Score float64 `json:"score"`
}

// AudioClassificationOutput 对应 TS 的 type AudioClassificationOutput = AudioClassificationSingle[]。
type AudioClassificationOutput = []*AudioClassificationSingle

// AudioClassificationPipelineOptions 对应 TS 的声明。
type AudioClassificationPipelineOptions struct {
	Topk float64 `json:"topk,omitempty"`
}

// AudioClassificationPipelineCallback 对应 TS 的 type AudioClassificationPipelineCallback = ( audio: AudioPipelineInputs, options?: AudioClassificationPipelineOptions, ) => Promise<AudioClassificationOutput | AudioClassificationOutput[]>。
type AudioClassificationPipelineCallback = any

// AudioClassificationPipelineType 对应 TS 的 type AudioClassificationPipelineType = AudioPipelineConstructorArgs & AudioClassificationPipelineCallback & Disposable。
type AudioClassificationPipelineType = any

// ZeroShotAudioClassificationOutput 对应 TS 的声明。
type ZeroShotAudioClassificationOutput struct {
	Label string  `json:"label"`
	Score float64 `json:"score"`
}

// ZeroShotAudioClassificationPipelineOptions 对应 TS 的声明。
type ZeroShotAudioClassificationPipelineOptions struct {
	HypothesisTemplate string `json:"hypothesis_template,omitempty"`
}

// ZeroShotAudioClassificationPipelineCallback 对应 TS 的 type ZeroShotAudioClassificationPipelineCallback = ( audio: AudioPipelineInputs, candidate_labels: string[], options?: ZeroShotAudioClassificationPipelineOptions, ) => Promise< ZeroShotAudioClassificationOutput[] | ZeroShotAudioClassificationOutput[][] >。
type ZeroShotAudioClassificationPipelineCallback = any

// ZeroShotAudioClassificationPipelineType 对应 TS 的 type ZeroShotAudioClassificationPipelineType = TextAudioPipelineConstructorArgs & ZeroShotAudioClassificationPipelineCallback & Disposable。
type ZeroShotAudioClassificationPipelineType = any

// ChunkCallbackItem 对应 TS 的声明。
type ChunkCallbackItem struct {
	Stride          []float64 `json:"stride"`
	InputFeatures   any       `json:"input_features"`
	IsLast          bool      `json:"is_last"`
	Tokens          []float64 `json:"tokens,omitempty"`
	TokenTimestamps []float64 `json:"token_timestamps,omitempty"`
}

// ChunkCallback 对应 TS 的 type ChunkCallback = (chunk: ChunkCallbackItem) => any。
type ChunkCallback = any

// Chunk 对应 TS 的声明。
type Chunk struct {
	Timestamp any    `json:"timestamp"`
	Text      string `json:"text"`
}

// AutomaticSpeechRecognitionOutput 对应 TS 的声明。
type AutomaticSpeechRecognitionOutput struct {
	Text   string   `json:"text"`
	Chunks []*Chunk `json:"chunks,omitempty"`
}

// AutomaticSpeechRecognitionSpecificParams 对应 TS 的 type AutomaticSpeechRecognitionSpecificParams = { return_timestamps?: boolean | "word"; chunk_length_s?: number; stride_length_s?: number; chunk_callback?: ChunkCallback; force_full_sequences?: boolean; language?: string; task?: string; forced_decoder_ids?: number[][]; num_frames?: number; }。
type AutomaticSpeechRecognitionSpecificParams = map[string]any

// AutomaticSpeechRecognitionConfig 对应 TS 的 type AutomaticSpeechRecognitionConfig = import("./utils/generation.js").GenerationConfigType & AutomaticSpeechRecognitionSpecificParams。
type AutomaticSpeechRecognitionConfig = any

// AutomaticSpeechRecognitionPipelineCallback 对应 TS 的 type AutomaticSpeechRecognitionPipelineCallback = ( audio: AudioPipelineInputs, options?: AutomaticSpeechRecognitionConfig, ) => Promise< AutomaticSpeechRecognitionOutput | AutomaticSpeechRecognitionOutput[] >。
type AutomaticSpeechRecognitionPipelineCallback = any

// AutomaticSpeechRecognitionPipelineType 对应 TS 的 type AutomaticSpeechRecognitionPipelineType = TextAudioPipelineConstructorArgs & AutomaticSpeechRecognitionPipelineCallback & Disposable。
type AutomaticSpeechRecognitionPipelineType = any

// ImageToTextSingle 对应 TS 的声明。
type ImageToTextSingle struct {
	GeneratedText string `json:"generated_text"`
}

// ImageToTextOutput 对应 TS 的 type ImageToTextOutput = ImageToTextSingle[]。
type ImageToTextOutput = []*ImageToTextSingle

// ImageToTextPipelineCallback 对应 TS 的 type ImageToTextPipelineCallback = ( texts: ImagePipelineInputs, options?: import("./utils/generation.js").GenerationConfigType, ) => Promise<ImageToTextOutput | ImageToTextOutput[]>。
type ImageToTextPipelineCallback = any

// ImageToTextPipelineType 对应 TS 的 type ImageToTextPipelineType = TextImagePipelineConstructorArgs & ImageToTextPipelineCallback & Disposable。
type ImageToTextPipelineType = any

// ImageClassificationSingle 对应 TS 的声明。
type ImageClassificationSingle struct {
	Label string  `json:"label"`
	Score float64 `json:"score"`
}

// ImageClassificationOutput 对应 TS 的 type ImageClassificationOutput = ImageClassificationSingle[]。
type ImageClassificationOutput = []*ImageClassificationSingle

// ImageClassificationPipelineOptions 对应 TS 的声明。
type ImageClassificationPipelineOptions struct {
	Topk float64 `json:"topk,omitempty"`
}

// ImageClassificationPipelineCallback 对应 TS 的 type ImageClassificationPipelineCallback = ( images: ImagePipelineInputs, options?: ImageClassificationPipelineOptions, ) => Promise<ImageClassificationOutput | ImageClassificationOutput[]>。
type ImageClassificationPipelineCallback = any

// ImageClassificationPipelineType 对应 TS 的 type ImageClassificationPipelineType = ImagePipelineConstructorArgs & ImageClassificationPipelineCallback & Disposable。
type ImageClassificationPipelineType = any

// ImageSegmentationPipelineOutput 对应 TS 的声明。
type ImageSegmentationPipelineOutput struct {
	Label string `json:"label"`
	Score any    `json:"score"`
	Mask  any    `json:"mask"`
}

// ImageSegmentationPipelineOptions 对应 TS 的声明。
type ImageSegmentationPipelineOptions struct {
	Threshold                float64     `json:"threshold,omitempty"`
	MaskThreshold            float64     `json:"mask_threshold,omitempty"`
	OverlapMaskAreaThreshold float64     `json:"overlap_mask_area_threshold,omitempty"`
	Subtask                  any         `json:"subtask,omitempty"`
	LabelIdsToFuse           []float64   `json:"label_ids_to_fuse,omitempty"`
	TargetSizes              [][]float64 `json:"target_sizes,omitempty"`
}

// ImageSegmentationPipelineCallback 对应 TS 的 type ImageSegmentationPipelineCallback = ( images: ImagePipelineInputs, options?: ImageSegmentationPipelineOptions, ) => Promise<ImageSegmentationPipelineOutput[]>。
type ImageSegmentationPipelineCallback = any

// ImageSegmentationPipelineType 对应 TS 的 type ImageSegmentationPipelineType = ImagePipelineConstructorArgs & ImageSegmentationPipelineCallback & Disposable。
type ImageSegmentationPipelineType = any

// ZeroShotImageClassificationOutput 对应 TS 的声明。
type ZeroShotImageClassificationOutput struct {
	Label string  `json:"label"`
	Score float64 `json:"score"`
}

// ZeroShotImageClassificationPipelineOptions 对应 TS 的声明。
type ZeroShotImageClassificationPipelineOptions struct {
	HypothesisTemplate string `json:"hypothesis_template,omitempty"`
}

// ZeroShotImageClassificationPipelineCallback 对应 TS 的 type ZeroShotImageClassificationPipelineCallback = ( images: ImagePipelineInputs, candidate_labels: string[], options?: ZeroShotImageClassificationPipelineOptions, ) => Promise< ZeroShotImageClassificationOutput[] | ZeroShotImageClassificationOutput[][] >。
type ZeroShotImageClassificationPipelineCallback = any

// ZeroShotImageClassificationPipelineType 对应 TS 的 type ZeroShotImageClassificationPipelineType = TextImagePipelineConstructorArgs & ZeroShotImageClassificationPipelineCallback & Disposable。
type ZeroShotImageClassificationPipelineType = any

// ObjectDetectionPipelineSingle 对应 TS 的声明。
type ObjectDetectionPipelineSingle struct {
	Label string       `json:"label"`
	Score float64      `json:"score"`
	Box   *BoundingBox `json:"box"`
}

// ObjectDetectionPipelineOutput 对应 TS 的 type ObjectDetectionPipelineOutput = ObjectDetectionPipelineSingle[]。
type ObjectDetectionPipelineOutput = []*ObjectDetectionPipelineSingle

// ObjectDetectionPipelineOptions 对应 TS 的声明。
type ObjectDetectionPipelineOptions struct {
	Threshold  float64 `json:"threshold,omitempty"`
	Percentage bool    `json:"percentage,omitempty"`
}

// ObjectDetectionPipelineCallback 对应 TS 的 type ObjectDetectionPipelineCallback = ( images: ImagePipelineInputs, options?: ObjectDetectionPipelineOptions, ) => Promise<ObjectDetectionPipelineOutput | ObjectDetectionPipelineOutput[]>。
type ObjectDetectionPipelineCallback = any

// ObjectDetectionPipelineType 对应 TS 的 type ObjectDetectionPipelineType = ImagePipelineConstructorArgs & ObjectDetectionPipelineCallback & Disposable。
type ObjectDetectionPipelineType = any

// ZeroShotObjectDetectionOutput 对应 TS 的声明。
type ZeroShotObjectDetectionOutput struct {
	Label string       `json:"label"`
	Score float64      `json:"score"`
	Box   *BoundingBox `json:"box"`
}

// ZeroShotObjectDetectionPipelineOptions 对应 TS 的声明。
type ZeroShotObjectDetectionPipelineOptions struct {
	Threshold  float64 `json:"threshold,omitempty"`
	Topk       float64 `json:"topk,omitempty"`
	Percentage bool    `json:"percentage,omitempty"`
}

// ZeroShotObjectDetectionPipelineCallback 对应 TS 的 type ZeroShotObjectDetectionPipelineCallback = ( images: ImagePipelineInputs, candidate_labels: string[], options?: ZeroShotObjectDetectionPipelineOptions, ) => Promise< ZeroShotObjectDetectionOutput[] | ZeroShotObjectDetectionOutput[][] >。
type ZeroShotObjectDetectionPipelineCallback = any

// ZeroShotObjectDetectionPipelineType 对应 TS 的 type ZeroShotObjectDetectionPipelineType = TextImagePipelineConstructorArgs & ZeroShotObjectDetectionPipelineCallback & Disposable。
type ZeroShotObjectDetectionPipelineType = any

// DocumentQuestionAnsweringSingle 对应 TS 的声明。
type DocumentQuestionAnsweringSingle struct {
	Answer string `json:"answer"`
}

// DocumentQuestionAnsweringOutput 对应 TS 的 type DocumentQuestionAnsweringOutput = DocumentQuestionAnsweringSingle[]。
type DocumentQuestionAnsweringOutput = []*DocumentQuestionAnsweringSingle

// DocumentQuestionAnsweringPipelineCallback 对应 TS 的 type DocumentQuestionAnsweringPipelineCallback = ( image: ImageInput, question: string, options?: import("./utils/generation.js").GenerationConfigType, ) => Promise< DocumentQuestionAnsweringOutput | DocumentQuestionAnsweringOutput[] >。
type DocumentQuestionAnsweringPipelineCallback = any

// DocumentQuestionAnsweringPipelineType 对应 TS 的 type DocumentQuestionAnsweringPipelineType = TextImagePipelineConstructorArgs & DocumentQuestionAnsweringPipelineCallback & Disposable。
type DocumentQuestionAnsweringPipelineType = any

// VocoderOptions 对应 TS 的声明。
type VocoderOptions struct {
	Vocoder *PreTrainedModel `json:"vocoder,omitempty"`
}

// TextToAudioPipelineConstructorArgs 对应 TS 的 type TextToAudioPipelineConstructorArgs = TextAudioPipelineConstructorArgs & VocoderOptions。
type TextToAudioPipelineConstructorArgs = any

// TextToAudioOutput 对应 TS 的声明。
type TextToAudioOutput struct {
	Audio        any     `json:"audio"`
	SamplingRate float64 `json:"sampling_rate"`
}

// TextToAudioPipelineOptions 对应 TS 的 type TextToAudioPipelineOptions = { speaker_embeddings?: Tensor | Float32Array | string | URL; }。
type TextToAudioPipelineOptions = map[string]any

// TextToAudioPipelineCallback 对应 TS 的 type TextToAudioPipelineCallback = ( texts: string | string[], options: TextToAudioPipelineOptions, ) => Promise<TextToAudioOutput>。
type TextToAudioPipelineCallback = any

// TextToAudioPipelineType 对应 TS 的 type TextToAudioPipelineType = TextToAudioPipelineConstructorArgs & TextToAudioPipelineCallback & Disposable。
type TextToAudioPipelineType = any

// ImageToImagePipelineCallback 对应 TS 的 type ImageToImagePipelineCallback = ( images: ImagePipelineInputs, ) => Promise<RawImage | RawImage[]>。
type ImageToImagePipelineCallback = any

// ImageToImagePipelineType 对应 TS 的 type ImageToImagePipelineType = ImagePipelineConstructorArgs & ImageToImagePipelineCallback & Disposable。
type ImageToImagePipelineType = any

// DepthEstimationPipelineOutput 对应 TS 的声明。
type DepthEstimationPipelineOutput struct {
	PredictedDepth any `json:"predicted_depth"`
	Depth          any `json:"depth"`
}

// DepthEstimationPipelineCallback 对应 TS 的 type DepthEstimationPipelineCallback = ( images: ImagePipelineInputs, ) => Promise<DepthEstimationPipelineOutput | DepthEstimationPipelineOutput[]>。
type DepthEstimationPipelineCallback = any

// DepthEstimationPipelineType 对应 TS 的 type DepthEstimationPipelineType = ImagePipelineConstructorArgs & DepthEstimationPipelineCallback & Disposable。
type DepthEstimationPipelineType = any

// 重新导出（TS）：export {};
