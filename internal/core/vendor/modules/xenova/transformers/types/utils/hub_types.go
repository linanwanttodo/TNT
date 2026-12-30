// 文件用途：@xenova/transformers 的 utils/hub.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/utils/hub.d.ts
package utils

// 导出函数（TS）：export function getFile( urlOrPath: URL | string, ): Promise<FileResponse | Response>

// 导出函数（TS）：export function getModelFile( path_or_repo_id: string, filename: string, fatal?: boolean, options?: PretrainedOptions, ): Promise<any>

// 导出函数（TS）：export function getModelJSON( modelPath: string, fileName: string, fatal?: boolean, options?: PretrainedOptions, ): Promise<any>

// PretrainedOptions 对应 TS 的 type PretrainedOptions = { quantized?: boolean | null; progress_callback?: Function; config?: any; cache_dir?: string; local_files_only?: boolean; revision?: string; model_file_name?: string; }。
type PretrainedOptions = map[string]any

// 重新导出（TS）：export {};
