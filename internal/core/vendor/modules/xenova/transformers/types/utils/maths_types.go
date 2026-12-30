// 文件用途：@xenova/transformers 的 utils/maths.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/utils/maths.d.ts
package utils

// 导出函数（TS）：export function interpolate_data( input: TypedArray, [in_channels, in_height, in_width]: [any, any, any], [out_height, out_width]: [any, any], mode?: string, align_corners?: boolean, ): any

// 导出函数（TS）：export function transpose_data<T extends AnyTypedArray>( array: T, dims: number[], axes: number[], ): [T, number[]]

// 导出函数（TS）：export function softmax<T extends number[] | TypedArray>(arr: T): T

// 导出函数（TS）：export function log_softmax<T extends number[] | TypedArray>(arr: T): T

// 导出函数（TS）：export function dot(arr1: number[], arr2: number[]): number

// 导出函数（TS）：export function getTopItems( items: any[] | TypedArray, top_k?: number | null, ): [number, any][]

// 导出函数（TS）：export function cos_sim(arr1: number[], arr2: number[]): number

// 导出函数（TS）：export function magnitude(arr: number[]): number

// 导出函数（TS）：export function min(arr: number[] | TypedArray): number[]

// 导出函数（TS）：export function max(arr: number[] | AnyTypedArray): [number, number]

// 导出函数（TS）：export function medianFilter(data: AnyTypedArray, windowSize: number): any

// 导出函数（TS）：export function round(num: number, decimals: number): number

// FFT 对应 TS 的声明。
// 方法（TS 签名）：
//
//	constructor(fft_length: any)
//	realTransform(out: any, input: any): void
//	transform(out: any, input: any): void
type FFT struct {
	FftLength        any     `json:"fft_length"`
	IsPowerOfTwo     bool    `json:"isPowerOfTwo"`
	Fft              any     `json:"fft"`
	OutputBufferSize float64 `json:"outputBufferSize"`
}

// TypedArray 对应 TS 的 type TypedArray = | Int8Array | Uint8Array | Uint8ClampedArray | Int16Array | Uint16Array | Int32Array | Uint32Array | Float32Array | Float64Array。
type TypedArray = any

// BigTypedArray 对应 TS 的 type BigTypedArray = BigInt64Array | BigUint64Array。
type BigTypedArray = any

// AnyTypedArray 对应 TS 的 type AnyTypedArray = TypedArray | BigTypedArray。
type AnyTypedArray = any

// 重新导出（TS）：export {};
