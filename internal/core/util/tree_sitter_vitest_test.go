// tree-sitter 符号提取测试。
//
// 来源：core/util/treeSitter.vitest.ts
package util

import "testing"

func TestTreeSitterLoadsTypeScriptAndExtractsFunctionSymbol(t *testing.T) {
	language, ok := GetLanguageForFile("example.ts")
	if !ok || language == nil {
		t.Fatal("GetLanguageForFile(example.ts) returned nil")
	}
	symbols, err := GetSymbolsForFile("example.ts", "function greet(name: string) { return `Hello ${name}`; }")
	if err != nil {
		t.Fatalf("GetSymbolsForFile error: %v", err)
	}
	if len(symbols) != 1 {
		t.Fatalf("symbols = %+v, want 1", symbols)
	}
	if symbols[0].Name != "greet" {
		t.Errorf("symbol name = %q, want greet", symbols[0].Name)
	}
}
