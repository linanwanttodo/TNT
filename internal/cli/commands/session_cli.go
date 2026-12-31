// `tnt session` 子命令：列表/删除、导出/导入单个会话（可选脱敏）与本地会话全文检索。
package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/output"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// RunSessionCLI 是 session 子命令的入口处理器。
func RunSessionCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = io.WriteString(stderr, "Usage: tnt session <list|export|import|delete|search> ...\n")
		output.Hintf(stderr, "tnt session list --json  # list sessions")
		return 1
	}
	switch args[0] {
	case "list":
		return runSessionList(args[1:], stdout, stderr)
	case "export":
		return runSessionExport(args[1:], stdout, stderr)
	case "import":
		return runSessionImport(args[1:], stdout, stderr)
	case "delete":
		return runSessionDelete(args[1:], stdout, stderr)
	case "search":
		return runSessionSearch(args[1:], stdout, stderr)
	default:
		_, _ = io.WriteString(stderr, fmt.Sprintf("Unknown session command: %s\n", args[0]))
		return 1
	}
}

func writeSessionJSON(writer io.Writer, value any) int {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return 1
	}
	_, _ = writer.Write(append(encoded, '\n'))
	return 0
}

func runSessionList(args []string, stdout, stderr io.Writer) int {
	_, outFlags := output.Split(args)
	format := outFlags.Effective()
	if format == output.Quiet {
		for _, meta := range session.SessionStoreSingleton.List(session.SessionStoreListOptions{
			IncludeArchived:  true,
			IncludeSubagents: true,
			IncludeEmpty:     true,
		}) {
			_, _ = io.WriteString(stdout, meta.SessionID+"\n")
		}
		return 0
	}
	jsonOutput := format == output.JSON
	metas := session.SessionStoreSingleton.List(session.SessionStoreListOptions{
		IncludeArchived:  true,
		IncludeSubagents: true,
		IncludeEmpty:     true,
	})
	if jsonOutput {
		document := listedSessionsDocument{Sessions: make([]listedSession, 0, len(metas))}
		for _, meta := range metas {
			document.Sessions = append(document.Sessions, listedSession{
				ID:                 meta.SessionID,
				Timestamp:          meta.DateCreated,
				WorkspaceDirectory: meta.WorkspaceDirectory,
				Title:              meta.Title,
				FirstUserMessage:   meta.FirstUserMessage,
			})
		}
		return writeSessionJSON(stdout, document)
	}
	if len(metas) == 0 {
		_, _ = io.WriteString(stdout, "No sessions.\n")
		return 0
	}
	for _, meta := range metas {
		_, _ = io.WriteString(stdout, fmt.Sprintf("%s  %s  %s\n", meta.SessionID, meta.UpdatedAt, meta.Title))
	}
	return 0
}

func runSessionExport(args []string, stdout, stderr io.Writer) int {
	sanitize := false
	jsonOutput := false
	output := ""
	positional := []string{}
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--sanitize":
			sanitize = true
		case args[i] == "--json":
			jsonOutput = true
		case (args[i] == "--output" || args[i] == "-o") && i+1 < len(args):
			i++
			output = args[i]
		case strings.HasPrefix(args[i], "--output="):
			output = strings.TrimPrefix(args[i], "--output=")
		case !strings.HasPrefix(args[i], "-"):
			positional = append(positional, args[i])
		}
	}
	if len(positional) == 0 {
		_, _ = io.WriteString(stderr, "Usage: tnt session export <session-id> [--sanitize] [--output file] [--json]\n")
		return 1
	}
	doc, err := session.ExportSession(positional[0], session.ExportSessionOptions{Sanitize: sanitize})
	if err != nil {
		_, _ = io.WriteString(stderr, err.Error()+"\n")
		return 1
	}
	encoded, err := session.EncodeSessionExport(doc)
	if err != nil {
		_, _ = io.WriteString(stderr, err.Error()+"\n")
		return 1
	}
	if output != "" {
		if err := os.WriteFile(output, encoded, 0o600); err != nil {
			_, _ = io.WriteString(stderr, err.Error()+"\n")
			return 1
		}
		if jsonOutput {
			return writeSessionJSON(stdout, map[string]any{
				"sessionId": doc.SessionID,
				"output":    output,
				"sanitized": doc.Sanitized,
			})
		}
		_, _ = io.WriteString(stdout, fmt.Sprintf("Exported session %s to %s\n", doc.SessionID, output))
		return 0
	}
	if jsonOutput {
		return writeSessionJSON(stdout, doc)
	}
	_, _ = stdout.Write(encoded)
	return 0
}

func runSessionImport(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	workspace := ""
	sessionID := ""
	positional := []string{}
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			jsonOutput = true
		case args[i] == "--workspace" && i+1 < len(args):
			i++
			workspace = args[i]
		case strings.HasPrefix(args[i], "--workspace="):
			workspace = strings.TrimPrefix(args[i], "--workspace=")
		case args[i] == "--id" && i+1 < len(args):
			i++
			sessionID = args[i]
		case strings.HasPrefix(args[i], "--id="):
			sessionID = strings.TrimPrefix(args[i], "--id=")
		case !strings.HasPrefix(args[i], "-") || args[i] == "-":
			positional = append(positional, args[i])
		}
	}
	if len(positional) == 0 {
		_, _ = io.WriteString(stderr, "Usage: tnt session import <file|-> [--workspace dir] [--id session-id] [--json]\n")
		return 1
	}
	var data []byte
	var err error
	if positional[0] == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(positional[0])
	}
	if err != nil {
		_, _ = io.WriteString(stderr, err.Error()+"\n")
		return 1
	}
	options := session.ImportSessionOptions{SessionID: sessionID}
	if workspace != "" {
		options.WorkspaceDirectory = &workspace
	}
	meta, err := session.ImportSessionJSON(data, options)
	if err != nil {
		_, _ = io.WriteString(stderr, err.Error()+"\n")
		return 1
	}
	if jsonOutput {
		return writeSessionJSON(stdout, map[string]any{
			"sessionId": meta.SessionID,
			"imported":  true,
			"entries":   meta.EntryCount,
		})
	}
	_, _ = io.WriteString(stdout, fmt.Sprintf("Imported session %s (%d entries)\n", meta.SessionID, meta.EntryCount))
	return 0
}

func runSessionDelete(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	positional := []string{}
	for _, arg := range args {
		switch {
		case arg == "--json":
			jsonOutput = true
		case !strings.HasPrefix(arg, "-"):
			positional = append(positional, arg)
		}
	}
	if len(positional) == 0 {
		_, _ = io.WriteString(stderr, "Usage: tnt session delete <session-id> [--json]\n")
		return 1
	}
	sessionID := positional[0]
	if session.SessionStoreSingleton.GetMeta(sessionID) == nil {
		_, _ = io.WriteString(stderr, fmt.Sprintf("Session %s not found\n", sessionID))
		return 1
	}
	session.SessionStoreSingleton.Delete(sessionID, false)
	if jsonOutput {
		return writeSessionJSON(stdout, map[string]any{"id": sessionID, "deleted": true})
	}
	_, _ = io.WriteString(stdout, fmt.Sprintf("Deleted session %s\n", sessionID))
	return 0
}

func runSessionSearch(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	limit := 0
	words := []string{}
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			jsonOutput = true
		case args[i] == "--limit" && i+1 < len(args):
			i++
			if parsed, err := strconv.Atoi(args[i]); err == nil {
				limit = parsed
			}
		case strings.HasPrefix(args[i], "--limit="):
			if parsed, err := strconv.Atoi(strings.TrimPrefix(args[i], "--limit=")); err == nil {
				limit = parsed
			}
		default:
			words = append(words, args[i])
		}
	}
	query := strings.TrimSpace(strings.Join(words, " "))
	if query == "" {
		_, _ = io.WriteString(stderr, "Usage: tnt session search <query> [--limit N] [--json]\n")
		return 1
	}
	hits, err := session.SearchSessions(query, limit)
	if err != nil {
		_, _ = io.WriteString(stderr, err.Error()+"\n")
		return 1
	}
	if jsonOutput {
		return writeSessionJSON(stdout, hits)
	}
	_, _ = io.WriteString(stdout, session.FormatSessionSearchHits(query, hits)+"\n")
	return 0
}
