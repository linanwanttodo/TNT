// 文件用途：@xenova/transformers 的 utils/data-structures.d.ts 类型声明的 Go 侧替身：导出类型映射为
// Go 类型（字段保留原名 JSON tag），方法/函数签名以注释保留；Go 侧没有该库的运行时实现。
// 来源：core/vendor/modules/@xenova/transformers/types/utils/data-structures.d.ts
package utils

// PriorityQueue 对应 TS 的声明。
// 方法（TS 签名）：
//
//	constructor(comparator?: Function)
//	get size(): number
//	isEmpty(): boolean
//	peek(): any
//	push(...values: any[]): number
//	extend(values: any[]): number
//	pop(): any
//	replace(value: any): any
//	_parent
//	_left
//	_right
//	_greater
//	_swap
//	_siftUp
//	_siftDown
type PriorityQueue struct {
	Heap       []any `json:"_heap"`
	Comparator any   `json:"_comparator"`
}

// CharTrie 对应 TS 的声明。
// 方法（TS 签名）：
//
//	extend(texts: string[]): void
//	push(text: string): void
//	commonPrefixSearch(text: string): Generator<string, void, unknown>
type CharTrie struct {
	Root any `json:"root"`
}

// TokenLattice 对应 TS 的声明。
// 方法（TS 签名）：
//
//	constructor(sentence: string, bosTokenId: number, eosTokenId: number)
//	insert(pos: number, length: number, score: number, tokenId: number): void
//	viterbi(): TokenLatticeNode[]
//	piece(node: TokenLatticeNode): string
//	tokens(): any[]
//	tokenIds(): any[]
type TokenLattice struct {
	Sentence   string  `json:"sentence"`
	Len        float64 `json:"len"`
	BosTokenId float64 `json:"bosTokenId"`
	EosTokenId float64 `json:"eosTokenId"`
	Nodes      []any   `json:"nodes"`
	BeginNodes [][]any `json:"beginNodes"`
	EndNodes   [][]any `json:"endNodes"`
}

// 重新导出（TS）：export {};
