// 文件用途：@xenova/transformers 的 utils/audio.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/utils/audio.d.ts
package utils

// 导出函数（TS）：export function read_audio( url: string | URL, sampling_rate: number, ): Promise<Float32Array>

// 导出函数（TS）：export function hanning(M: number): Float64Array

// 导出函数（TS）：export function mel_filter_bank( num_frequency_bins: number, num_mel_filters: number, min_frequency: number, max_frequency: number, sampling_rate: number, norm?: string, mel_scale?: string, triangularize_in_mel_space?: boolean, ): number[][]

// 导出函数（TS）：export function spectrogram( waveform: Float32Array | Float64Array, window: Float32Array | Float64Array, frame_length: number, hop_length: number, { fft_length, power, center, pad_mode, onesided, preemphasis, mel_filters, mel_floor, log_mel, reference, min_value, db_range, remove_dc_offset, max_num_frames, do_pad, transpose, }?: { fft_length?: number; power?: number; center?: boolean; pad_mode?: string; onesided?: boolean; preemphasis?: number; mel_filters?: number[][]; mel_floor?: number; log_mel?: string; reference?: number; min_value?: number; db_range?: number; remove_dc_offset?: boolean; max_num_frames?: number; do_pad?: boolean; transpose?: boolean; }, ): { data: Float32Array; dims: number[]; }

// 导出函数（TS）：export function window_function( window_length: number, name: string, { periodic, frame_length, center, }?: { periodic?: boolean; frame_length?: number; center?: boolean; }, ): Float64Array
