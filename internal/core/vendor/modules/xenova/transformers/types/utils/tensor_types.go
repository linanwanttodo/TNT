// 文件用途：@xenova/transformers 的 utils/tensor.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/utils/tensor.d.ts
package utils

// 导出函数（TS）：export function transpose(tensor: any, axes: any[]): Tensor

// 导出函数（TS）：export function interpolate( input: Tensor, [out_height, out_width]: number[], mode?: string, align_corners?: boolean, ): Tensor

// 导出函数（TS）：export function mean_pooling( last_hidden_state: Tensor, attention_mask: Tensor, ): Tensor

// 导出函数（TS）：export function cat(tensors: Tensor[], dim?: number): Tensor

// 导出函数（TS）：export function stack(tensors: Tensor[], dim?: number): Tensor

// 导出函数（TS）：export function std_mean( input: Tensor, dim?: number | null, correction?: number, keepdim?: boolean, ): Tensor[]

// 导出函数（TS）：export function mean( input: Tensor, dim?: number | null, keepdim?: boolean, ): Tensor

// 导出函数（TS）：export function dynamicTimeWarping(matrix: Tensor): number[][]

// 导出函数（TS）：export function ones(size: number[]): Tensor

// 导出函数（TS）：export function ones_like(tensor: Tensor): Tensor

// Tensor 对应 TS 的声明。
// 方法（TS 签名）：
//
//	constructor( ...args: | [DataType, DataArray, number[]] | [import("onnxruntime-common").Tensor] )
//	_getitem(index: number): Tensor
//	indexOf(item: number | bigint): number
//	_subarray(index: number, iterSize: number, iterDims: any): Tensor
//	item(): number | bigint
//	tolist(): any[]
//	sigmoid(): Tensor
//	sigmoid_(): Tensor
//	mul(val: number): Tensor
//	mul_(val: number): Tensor
//	add(val: number): Tensor
//	add_(val: number): Tensor
//	clone(): Tensor
//	slice(...slices: any[]): Tensor
//	transpose(...dims: number[]): Tensor
//	sum(dim?: number, keepdim?: boolean): Tensor
//	norm(p?: number | string, dim?: number, keepdim?: boolean): Tensor
//	normalize_(p?: number, dim?: number): Tensor
//	normalize(p?: number, dim?: number): Tensor
//	stride(): number[]
//	squeeze(dim?: number): Tensor
//	squeeze_(dim?: any): this
//	unsqueeze(dim?: number): Tensor
//	unsqueeze_(dim?: any): this
//	flatten_(start_dim?: number, end_dim?: number): this
//	flatten(start_dim?: number, end_dim?: number): Tensor
//	view(...dims: number[]): Tensor
//	neg_(): this
//	neg(): Tensor
//	clamp_(min: any, max: any): this
//	clamp(min: number, max: number): Tensor
//	round_(): this
//	round(): Tensor
//	to(type: DataType): Tensor
//	[Symbol.iterator](): Iterator<any, any, undefined>
type Tensor struct {
	Dims []float64 `json:"dims"`
	Type DataType  `json:"type"`
	Data DataArray `json:"data"`
	Size float64   `json:"size"`
}

// NestArray 对应 TS 的 type NestArray = Acc["length"] extends Depth ? T : NestArray<T[], Depth, [...Acc, never]>。
type NestArray = any

// DataType 对应 TS 的 type DataType = keyof typeof DataTypeMap。
type DataType = any

// DataArray 对应 TS 的 type DataArray = import("./maths.js").AnyTypedArray | any[]。
type DataArray = []any

// 重新导出（TS）：export {};
