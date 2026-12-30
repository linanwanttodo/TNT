// 文件用途：@xenova/transformers 的 configs.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/configs.d.ts
package types

// PretrainedConfig 对应 TS 的声明。
// 方法（TS 签名）：
//
//	static from_pretrained( pretrained_model_name_or_path: string, { progress_callback, config, cache_dir, local_files_only, revision, }?: PretrainedOptions, ): Promise<PretrainedConfig>
//	constructor(configJSON: any)
type PretrainedConfig struct {
	ModelType        any  `json:"model_type"`
	IsEncoderDecoder bool `json:"is_encoder_decoder"`
}

// AutoConfig 对应 TS 的声明。
// 方法（TS 签名）：
//
//	static from_pretrained( pretrained_model_name_or_path: string, { progress_callback, config, cache_dir, local_files_only, revision, }?: import("./utils/hub.js").PretrainedOptions, ): Promise<PretrainedConfig>
type AutoConfig struct{}

// PretrainedOptions 对应 TS 的 type PretrainedOptions = import("./utils/hub.js").PretrainedOptions。
type PretrainedOptions = any
