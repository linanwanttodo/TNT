// 文件用途：@xenova/transformers 的 utils/image.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/utils/image.d.ts
package utils

// RawImage 对应 TS 的声明。
// 方法（TS 签名）：
//
//	static read(input: RawImage | string | URL): Promise<RawImage>
//	static fromURL(url: string | URL): Promise<RawImage>
//	static fromBlob(blob: Blob): Promise<RawImage>
//	static fromTensor( tensor: import("./tensor.js").Tensor, channel_format?: string, ): RawImage
//	constructor( data: Uint8ClampedArray | Uint8Array, width: number, height: number, channels: 1 | 2 | 3 | 4, )
//	get size(): [number, number]
//	grayscale(): RawImage
//	rgb(): RawImage
//	rgba(): RawImage
//	resize( width: number, height: number, { resample, }?: { resample?: 0 | 1 | 2 | 3 | 4 | 5 | string; }, ): Promise<RawImage>
//	pad([left, right, top, bottom]: [any, any, any, any]): Promise<any>
//	crop([x_min, y_min, x_max, y_max]: [any, any, any, any]): Promise<any>
//	center_crop(crop_width: any, crop_height: any): Promise<any>
//	toBlob(type?: string, quality?: number): Promise<any>
//	toCanvas(): any
//	_update
//	clone(): RawImage
//	convert(numChannels: number): RawImage
//	save(path: string): Promise<any>
//	toSharp(): any
type RawImage struct {
	Data     any     `json:"data"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
	Channels any     `json:"channels"`
}
