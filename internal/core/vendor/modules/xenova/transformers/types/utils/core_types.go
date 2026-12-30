// 文件用途：@xenova/transformers 的 utils/core.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/utils/core.d.ts
package utils

// 导出函数（TS）：export function dispatchCallback(progress_callback: Function, data: any): void

// 导出函数（TS）：export function reverseDictionary(data: any): any

// 导出函数（TS）：export function escapeRegExp(string: string): string

// 导出函数（TS）：export function isTypedArray(val: any): boolean

// 导出函数（TS）：export function isIntegralNumber(x: any): boolean

// 导出函数（TS）：export function exists(x: any): boolean

// 导出函数（TS）：export function calculateDimensions(arr: any[]): number[]

// 导出函数（TS）：export function pop(obj: any, key: string, defaultValue?: any): any

// 导出函数（TS）：export function mergeArrays(...arrs: any[][]): any[]

// 导出函数（TS）：export function product(...a: any[][]): any[]

// 导出函数（TS）：export function calculateReflectOffset(i: number, w: number): number

// Callable 对应 TS 的导出const Callable: new () => { (...args: any[]): any; _call(...args: any[]): any; }。
var Callable any
