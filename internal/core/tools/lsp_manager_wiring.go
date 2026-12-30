// 把 core/lsp 的语言服务器管理器接到工具的 lspManagerHook（TS 里 tools 直接 import manager）。
package tools

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core/lsp"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

type lspManagerAdapter struct {
	manager *lsp.LspManager
}

func currentLspManager() lspManagerAdapter {
	return lspManagerAdapter{manager: lsp.GetLspManager(util.WorkspaceRoot(context.Background()))}
}

func init() {
	lspManagerHook = func() lspManagerPort { return currentLspManager() }
}

func convertLSPRange(raw any) *lspRange {
	record, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	start, ok := record["start"].(map[string]any)
	if !ok {
		return nil
	}
	line, _ := numberAsInt(start["line"])
	character, _ := numberAsInt(start["character"])
	return &lspRange{Start: &lspPosition{Line: line, Character: character}}
}

func numberAsInt(value any) (int, bool) {
	switch v := value.(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	}
	return 0, false
}

func convertLSPLocation(location lsp.LspLocation) lspLocation {
	return lspLocation{URI: location.URI, Range: convertLSPRange(location.Range)}
}

func (a lspManagerAdapter) EnsureStarted(root, file string) (int, error) {
	if root == "" {
		root = util.WorkspaceRoot(context.Background())
	}
	return a.manager.EnsureStarted(root, file)
}

func (a lspManagerAdapter) DefinitionAt(file string, line, character int, kind string) ([]lspLocation, error) {
	locations, err := a.manager.DefinitionAt(file, line, character, kind)
	if err != nil {
		return nil, err
	}
	out := make([]lspLocation, 0, len(locations))
	for _, location := range locations {
		out = append(out, convertLSPLocation(location))
	}
	return out, nil
}

func (a lspManagerAdapter) CallHierarchyAt(file string, line, character int, direction string) (*lspCallHierarchy, error) {
	hierarchy, err := a.manager.CallHierarchyAt(file, line, character, direction)
	if err != nil || hierarchy == nil {
		return nil, err
	}
	out := &lspCallHierarchy{Symbol: hierarchy.Symbol, Direction: hierarchy.Direction}
	for _, site := range hierarchy.Sites {
		out.Sites = append(out.Sites, lspCallSite{Name: site.Name, URI: site.URI, Line: site.Line, Character: site.Character})
	}
	return out, nil
}

func (a lspManagerAdapter) CompletionAt(file string, line, character int) ([]lspCompletionItem, error) {
	items, err := a.manager.CompletionAt(file, line, character)
	if err != nil {
		return nil, err
	}
	out := make([]lspCompletionItem, 0, len(items))
	for _, item := range items {
		out = append(out, lspCompletionItem{Label: item.Label, Kind: item.Kind, Detail: item.Detail})
	}
	return out, nil
}

func (a lspManagerAdapter) FindSymbols(query string) ([]LSPWorkspaceSymbol, error) {
	symbols, err := a.manager.FindSymbols(query)
	if err != nil {
		return nil, err
	}
	out := make([]LSPWorkspaceSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		converted := LSPWorkspaceSymbol{}
		if name, ok := symbol["name"].(string); ok {
			converted.Name = name
		}
		if container, ok := symbol["containerName"].(string); ok {
			converted.ContainerName = container
		}
		if kind, ok := numberAsInt(symbol["kind"]); ok {
			converted.Kind = &kind
		}
		if location, ok := symbol["location"].(map[string]any); ok {
			uri, _ := location["uri"].(string)
			converted.Location = &lspLocation{URI: uri, Range: convertLSPRange(location["range"])}
		}
		out = append(out, converted)
	}
	return out, nil
}

func (a lspManagerAdapter) ReferencesAt(file string, line, character int, includeDeclaration bool) ([]lspLocation, error) {
	locations, err := a.manager.ReferencesAt(file, line, character, includeDeclaration)
	if err != nil {
		return nil, err
	}
	out := make([]lspLocation, 0, len(locations))
	for _, location := range locations {
		out = append(out, convertLSPLocation(location))
	}
	return out, nil
}

func (a lspManagerAdapter) HoverAt(file string, line, character int) (string, error) {
	rendered, err := a.manager.HoverAt(file, line, character)
	if err != nil || rendered == nil {
		return "", err
	}
	return *rendered, nil
}

func (a lspManagerAdapter) DocumentSymbols(file string) ([]LSPDocumentSymbol, error) {
	symbols, err := a.manager.DocumentSymbols(file)
	if err != nil {
		return nil, err
	}
	out := make([]LSPDocumentSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		out = append(out, LSPDocumentSymbol{
			Name:      symbol.Name,
			Kind:      symbol.Kind,
			Depth:     symbol.Depth,
			Line:      symbol.Line,
			Character: symbol.Character,
		})
	}
	return out, nil
}

func (a lspManagerAdapter) CollectDiagnostics(file string) ([]LSPDiagnostic, error) {
	diagnostics, err := a.manager.CollectDiagnostics(file)
	if err != nil {
		return nil, err
	}
	out := make([]LSPDiagnostic, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		out = append(out, LSPDiagnostic{
			Range:    convertLSPRange(diagnostic.Range),
			Severity: diagnostic.Severity,
			Source:   diagnostic.Source,
			Message:  diagnostic.Message,
		})
	}
	return out, nil
}

func (a lspManagerAdapter) RenameAt(file string, line, character int, newName string) (*lsp.LspWorkspaceEdit, error) {
	return a.manager.RenameAt(file, line, character, newName)
}
