// 文件用途：@xenova/transformers 的 processors.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/processors.d.ts
package types

// FeatureExtractor 对应 TS 的声明（extends FeatureExtractor_base）。
// 方法（TS 签名）：
//
//	constructor(config: any)
type FeatureExtractor struct {
	Config any `json:"config"`
}

// ImageFeatureExtractor 对应 TS 的声明（extends FeatureExtractor）。
// 方法（TS 签名）：
//
//	constructor(config: { image_mean: number[]; image_std: number[]; do_rescale: boolean; rescale_factor: number; do_normalize: boolean; do_resize: boolean; resample: number; size: number; })
//	thumbnail( image: RawImage, size: { height: number; width: number; }, resample?: string | 0 | 1 | 2 | 3 | 4 | 5, ): Promise<RawImage>
//	crop_margin(image: RawImage, gray_threshold?: number): Promise<RawImage>
//	pad_image( pixelData: Float32Array, imgDims: number[], padSize: | { width: number; height: number; } | number, { mode, center, constant_values, }?: { mode?: "constant" | "symmetric"; center?: boolean; constant_values?: number; }, ): [Float32Array, number[]]
//	rescale(pixelData: Float32Array): void
//	get_resize_output_image_size(image: RawImage, size: any): [number, number]
//	resize(image: RawImage): Promise<RawImage>
//	preprocess( image: RawImage, { do_normalize, do_pad, do_convert_rgb, do_convert_grayscale }?: any, ): Promise<{ original_size: HeightWidth; reshaped_input_size: HeightWidth; pixel_values: Tensor; }>
//	_call( images: RawImage[], ...args: any[] ): Promise<ImageFeatureExtractorResult>
type ImageFeatureExtractor struct {
	ImageMean        any `json:"image_mean"`
	ImageStd         any `json:"image_std"`
	Resample         any `json:"resample"`
	DoRescale        any `json:"do_rescale"`
	RescaleFactor    any `json:"rescale_factor"`
	DoNormalize      any `json:"do_normalize"`
	DoResize         any `json:"do_resize"`
	DoThumbnail      any `json:"do_thumbnail"`
	Size             any `json:"size"`
	SizeDivisibility any `json:"size_divisibility"`
	DoCenterCrop     any `json:"do_center_crop"`
	CropSize         any `json:"crop_size"`
	DoConvertRgb     any `json:"do_convert_rgb"`
	DoCropMargin     any `json:"do_crop_margin"`
	PadSize          any `json:"pad_size"`
	DoPad            any `json:"do_pad"`
}

// SegformerFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
// 方法（TS 签名）：
//
//	post_process_semantic_segmentation( outputs: any, target_sizes?: number[][], ): { segmentation: Tensor; labels: number[]; }[]
type SegformerFeatureExtractor struct{}

// BitImageProcessor 对应 TS 的声明（extends ImageFeatureExtractor）。
type BitImageProcessor struct{}

// DPTFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
type DPTFeatureExtractor struct{}

// GLPNFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
type GLPNFeatureExtractor struct{}

// CLIPFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
type CLIPFeatureExtractor struct{}

// ChineseCLIPFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
type ChineseCLIPFeatureExtractor struct{}

// SiglipImageProcessor 对应 TS 的声明（extends ImageFeatureExtractor）。
type SiglipImageProcessor struct{}

// ConvNextFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
// 方法（TS 签名）：
//
//	constructor(config: any)
//	resize(image: any): Promise<any>
type ConvNextFeatureExtractor struct {
	CropPct any `json:"crop_pct"`
}

// ConvNextImageProcessor 对应 TS 的声明（extends ConvNextFeatureExtractor）。
type ConvNextImageProcessor struct{}

// ViTFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
type ViTFeatureExtractor struct{}

// ViTImageProcessor 对应 TS 的声明（extends ImageFeatureExtractor）。
type ViTImageProcessor struct{}

// MobileViTFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
type MobileViTFeatureExtractor struct{}

// OwlViTFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
// 方法（TS 签名）：
//
//	post_process_object_detection( outputs: { logits: Tensor; pred_boxes: Tensor; }, threshold?: number, target_sizes?: number[][], is_zero_shot?: boolean, ): any[]
type OwlViTFeatureExtractor struct{}

// DeiTFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
type DeiTFeatureExtractor struct{}

// BeitFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
type BeitFeatureExtractor struct{}

// DonutFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
// 方法（TS 签名）：
//
//	pad_image( pixelData: any, imgDims: any, padSize: any, options?: {}, ): [Float32Array, number[]]
type DonutFeatureExtractor struct{}

// NougatImageProcessor 对应 TS 的声明（extends DonutFeatureExtractor）。
type NougatImageProcessor struct{}

// DetrFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
// 方法（TS 签名）：
//
//	_call(images: RawImage[]): Promise<DetrFeatureExtractorResult>
//	post_process_object_detection( outputs: { logits: Tensor; pred_boxes: Tensor; }, threshold?: number, target_sizes?: number[][], is_zero_shot?: boolean, ): any[]
//	remove_low_and_no_objects( class_logits: Tensor, mask_logits: Tensor, object_mask_threshold: number, num_labels: number, ): [Tensor[], number[], number[]]
//	check_segment_validity( mask_labels: Int32Array, mask_probs: Tensor[], k: number, mask_threshold?: number, overlap_mask_area_threshold?: number, ): [boolean, number[]]
//	compute_segments( mask_probs: Tensor[], pred_scores: number[], pred_labels: number[], mask_threshold: number, overlap_mask_area_threshold: number, label_ids_to_fuse?: Set<number>, target_size?: number[], ): [ Tensor, Array<{ id: number; label_id: number; score: number; }>, ]
//	post_process_panoptic_segmentation( outputs: any, threshold?: number, mask_threshold?: number, overlap_mask_area_threshold?: number, label_ids_to_fuse?: Set<number>, target_sizes?: number[][], ): Array<{ segmentation: Tensor; segments_info: Array<{ id: number; label_id: number; score: number; }>; }>
//	post_process_instance_segmentation(): void
type DetrFeatureExtractor struct{}

// YolosFeatureExtractor 对应 TS 的声明（extends ImageFeatureExtractor）。
// 方法（TS 签名）：
//
//	post_process_object_detection( outputs: { logits: Tensor; pred_boxes: Tensor; }, threshold?: number, target_sizes?: number[][], is_zero_shot?: boolean, ): any[]
type YolosFeatureExtractor struct{}

// SamImageProcessor 对应 TS 的声明（extends ImageFeatureExtractor）。
// 方法（TS 签名）：
//
//	reshape_input_points( input_points: any, original_sizes: HeightWidth[], reshaped_input_sizes: HeightWidth[], ): Tensor
//	add_input_labels(input_labels: any, input_points: Tensor): Tensor
//	_call( images: any[], input_points?: any, input_labels?: any, ): Promise<SamImageProcessorResult>
//	post_process_masks( masks: Tensor, original_sizes: number[][], reshaped_input_sizes: number[][], { mask_threshold, binarize, pad_size, }?: { mask_threshold?: number; binarize?: boolean; pad_size?: { height?: number; width?: number; }; }, ): Tensor[]
type SamImageProcessor struct{}

// Swin2SRImageProcessor 对应 TS 的声明（extends ImageFeatureExtractor）。
// 方法（TS 签名）：
//
//	pad_image( pixelData: any, imgDims: any, padSize: any, options?: {}, ): [Float32Array, number[]]
type Swin2SRImageProcessor struct{}

// VitMatteImageProcessor 对应 TS 的声明（extends ImageFeatureExtractor）。
// 方法（TS 签名）：
//
//	_call( images: RawImage[], trimaps: RawImage[], ): Promise<ImageFeatureExtractorResult>
type VitMatteImageProcessor struct{}

// WhisperFeatureExtractor 对应 TS 的声明（extends FeatureExtractor）。
// 方法（TS 签名）：
//
//	constructor(config: any)
//	_extract_fbank_features(waveform: Float32Array | Float64Array): { data: Float32Array; dims: number[]; }
//	_call(audio: Float32Array | Float64Array): Promise<{ input_features: Tensor; }>
type WhisperFeatureExtractor struct {
	Window any `json:"window"`
}

// Wav2Vec2FeatureExtractor 对应 TS 的声明（extends FeatureExtractor）。
// 方法（TS 签名）：
//
//	_zero_mean_unit_var_norm(input_values: Float32Array): Float32Array
//	_call(audio: Float32Array | Float64Array): Promise<{ input_values: Tensor; attention_mask: Tensor; }>
type Wav2Vec2FeatureExtractor struct{}

// ASTFeatureExtractor 对应 TS 的声明（extends FeatureExtractor）。
// 方法（TS 签名）：
//
//	constructor(config: any)
//	_extract_fbank_features( waveform: Float32Array | Float64Array, max_length: number, ): { data: Float32Array; dims: number[]; }
//	_call(audio: Float32Array | Float64Array): Promise<{ input_values: Tensor; }>
type ASTFeatureExtractor struct {
	MelFilters [][]float64 `json:"mel_filters"`
	Window     any         `json:"window"`
	Mean       any         `json:"mean"`
	Std        any         `json:"std"`
}

// ClapFeatureExtractor 对应 TS 的声明（extends FeatureExtractor）。
// 方法（TS 签名）：
//
//	constructor(config: any)
//	_get_input_mel( waveform: Float32Array | Float64Array, max_length: number, truncation: string, padding: string, ): { data: Float32Array; dims: number[]; longer: boolean; }
//	_extract_fbank_features( waveform: Float32Array | Float64Array, mel_filters: number[][], max_length?: number, ): { data: Float32Array; dims: number[]; }
//	_call( audio: Float32Array | Float64Array, { max_length, }?: { max_length?: any; }, ): Promise<{ input_features: Tensor; }>
type ClapFeatureExtractor struct {
	MelFilters       [][]float64 `json:"mel_filters"`
	MelFiltersSlaney [][]float64 `json:"mel_filters_slaney"`
	Window           any         `json:"window"`
}

// SpeechT5FeatureExtractor 对应 TS 的声明（extends FeatureExtractor）。
type SpeechT5FeatureExtractor struct{}

// Processor 对应 TS 的声明（extends Processor_base）。
// 方法（TS 签名）：
//
//	constructor(feature_extractor: FeatureExtractor)
//	_call(input: any, ...args: any[]): Promise<any>
type Processor struct {
	FeatureExtractor *FeatureExtractor `json:"feature_extractor"`
}

// SamProcessor 对应 TS 的声明（extends Processor）。
// 方法（TS 签名）：
//
//	_call(...args: any[]): Promise<any>
//	post_process_masks(...args: any[]): any
//	reshape_input_points(...args: any[]): any
type SamProcessor struct{}

// WhisperProcessor 对应 TS 的声明（extends Processor）。
// 方法（TS 签名）：
//
//	_call(audio: any): Promise<any>
type WhisperProcessor struct{}

// Wav2Vec2ProcessorWithLM 对应 TS 的声明（extends Processor）。
// 方法（TS 签名）：
//
//	_call(audio: any): Promise<any>
type Wav2Vec2ProcessorWithLM struct{}

// SpeechT5Processor 对应 TS 的声明（extends Processor）。
// 方法（TS 签名）：
//
//	_call(input: any): Promise<any>
type SpeechT5Processor struct{}

// OwlViTProcessor 对应 TS 的声明（extends Processor）。
type OwlViTProcessor struct{}

// AutoProcessor 对应 TS 的声明。
// 方法（TS 签名）：
//
//	static FEATURE_EXTRACTOR_CLASS_MAPPING: { WhisperFeatureExtractor: typeof WhisperFeatureExtractor; ViTFeatureExtractor: typeof ViTFeatureExtractor; MobileViTFeatureExtractor: typeof MobileViTFeatureExtractor; OwlViTFeatureExtractor: typeof OwlViTFeatureExtractor; CLIPFeatureExtractor: typeof CLIPFeatureExtractor; ChineseCLIPFeatureExtractor: typeof ChineseCLIPFeatureExtractor; SiglipImageProcessor: typeof SiglipImageProcessor; ConvNextFeatureExtractor: typeof ConvNextFeatureExtractor; ConvNextImageProcessor: typeof ConvNextImageProcessor; SegformerFeatureExtractor: typeof SegformerFeatureExtractor; BitImageProcessor: typeof BitImageProcessor; DPTFeatureExtractor: typeof DPTFeatureExtractor; GLPNFeatureExtractor: typeof GLPNFeatureExtractor; BeitFeatureExtractor: typeof BeitFeatureExtractor; DeiTFeatureExtractor: typeof DeiTFeatureExtractor; DetrFeatureExtractor: typeof DetrFeatureExtractor; YolosFeatureExtractor: typeof YolosFeatureExtractor; DonutFeatureExtractor: typeof DonutFeatureExtractor; NougatImageProcessor: typeof NougatImageProcessor; ViTImageProcessor: typeof ViTImageProcessor; VitMatteImageProcessor: typeof VitMatteImageProcessor; SamImageProcessor: typeof SamImageProcessor; Swin2SRImageProcessor: typeof Swin2SRImageProcessor; Wav2Vec2FeatureExtractor: typeof Wav2Vec2FeatureExtractor; SpeechT5FeatureExtractor: typeof SpeechT5FeatureExtractor; ASTFeatureExtractor: typeof ASTFeatureExtractor; ClapFeatureExtractor: typeof ClapFeatureExtractor; }
//	static PROCESSOR_CLASS_MAPPING: { WhisperProcessor: typeof WhisperProcessor; Wav2Vec2ProcessorWithLM: typeof Wav2Vec2ProcessorWithLM; SamProcessor: typeof SamProcessor; SpeechT5Processor: typeof SpeechT5Processor; OwlViTProcessor: typeof OwlViTProcessor; }
//	static from_pretrained( pretrained_model_name_or_path: string, { progress_callback, config, cache_dir, local_files_only, revision, }?: import("./utils/hub.js").PretrainedOptions, ): Promise<Processor>
type AutoProcessor struct{}

// HeightWidth 对应 TS 的 type HeightWidth = [height: number, width: number]。
type HeightWidth = any

// ImageFeatureExtractorResult 对应 TS 的声明。
type ImageFeatureExtractorResult struct {
	PixelValues        any           `json:"pixel_values"`
	OriginalSizes      []HeightWidth `json:"original_sizes"`
	ReshapedInputSizes []HeightWidth `json:"reshaped_input_sizes"`
}

// DetrFeatureExtractorResultProps 对应 TS 的声明。
type DetrFeatureExtractorResultProps struct {
	PixelMask any `json:"pixel_mask"`
}

// DetrFeatureExtractorResult 对应 TS 的 type DetrFeatureExtractorResult = ImageFeatureExtractorResult & DetrFeatureExtractorResultProps。
type DetrFeatureExtractorResult = any

// SamImageProcessorResult 对应 TS 的声明。
type SamImageProcessorResult struct {
	PixelValues        any           `json:"pixel_values"`
	OriginalSizes      []HeightWidth `json:"original_sizes"`
	ReshapedInputSizes []HeightWidth `json:"reshaped_input_sizes"`
	InputPoints        any           `json:"input_points,omitempty"`
	InputLabels        any           `json:"input_labels,omitempty"`
}

// 重新导出（TS）：export {};
