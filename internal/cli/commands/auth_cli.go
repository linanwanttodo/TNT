// `tnt auth`：查看已保存的登录状态与多账号凭证，支持切换与脱敏导出/导入。
// 令牌永不输出；导出只包含 provider、账号与标签等元数据，不含明文或加密后的密钥。
// 用法：tnt auth list|switch|export|import [options]
package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/output"
	"github.com/linanwanttodo/TNT/internal/core/auth"
)

const authCLIUsage = `Usage: tnt auth <action> [options]

Actions:
  list                       Show the saved login account and stored credentials
  switch <provider> <id>     Select a stored credential as active
  export [provider]          Print credential metadata as JSON (no secrets)
  import <file>              Import credential metadata from a JSON file

Options:
  --json                     Emit machine-readable JSON
  -q, --quiet                Print only credential ids
  -h, --help                 Show this help

Examples:
  tnt auth list
  tnt auth list -q
  tnt auth switch <provider> <id>
`

type authAccountView struct {
	Email     string `json:"email,omitempty"`
	AccountID string `json:"accountId,omitempty"`
	OrgID     string `json:"orgId,omitempty"`
	Server    string `json:"server"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
	Expired   bool   `json:"expired"`
}

type authCredentialView struct {
	ID        string `json:"id"`
	Provider  string `json:"provider"`
	Label     string `json:"label,omitempty"`
	Type      string `json:"type"`
	Email     string `json:"email,omitempty"`
	AccountID string `json:"accountId,omitempty"`
	Active    bool   `json:"active"`
	Expired   bool   `json:"expired,omitempty"`
}

type authListDocument struct {
	LoggedIn bool                 `json:"loggedIn"`
	Path     string               `json:"path"`
	Account  *authAccountView     `json:"account,omitempty"`
	Accounts []authCredentialView `json:"accounts"`
}

// RunAuthCLI 是 auth 子命令入口。
func RunAuthCLI(args []string, stdout, stderr io.Writer) int {
	args, outFlags := output.Split(args)
	action := ""
	jsonOut := false
	positionals := []string{}
	for _, arg := range args {
		switch arg {
		case "--json":
			jsonOut = true
		case "--help", "-h":
			_, _ = fmt.Fprint(stdout, authCLIUsage)
			return 0
		default:
			if strings.HasPrefix(arg, "-") {
				_, _ = fmt.Fprintf(stderr, "error: unknown option '%s'\n", arg)
				return 2
			}
			if action == "" {
				action = arg
			} else {
				positionals = append(positionals, arg)
			}
		}
	}
	if action == "" {
		_, _ = fmt.Fprint(stderr, authCLIUsage)
		return 2
	}
	store, loadErr := auth.LoadCredentials("")
	if loadErr != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", loadErr)
		return 1
	}
	if outFlags.Effective() == output.JSON {
		jsonOut = true
	}
	switch action {
	case "list", "ls", "status":
		if outFlags.Quiet {
			return authListQuiet(store, stdout)
		}
		return authListShow(store, jsonOut, stdout)
	case "switch":
		if len(positionals) != 2 {
			_, _ = fmt.Fprintln(stderr, "error: usage: tnt auth switch <provider> <id>")
			return 2
		}
		if err := store.Switch(positionals[0], positionals[1]); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if err := store.Save(""); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Switched %s to %s\n", positionals[0], positionals[1])
		return 0
	case "export":
		provider := ""
		if len(positionals) > 0 {
			provider = positionals[0]
		}
		return writeDebugJSON(stdout, store.Export(provider))
	case "import":
		if len(positionals) != 1 {
			_, _ = fmt.Fprintln(stderr, "error: usage: tnt auth import <file>")
			return 2
		}
		raw, err := os.ReadFile(positionals[0])
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		var entries []auth.CredentialMetadata
		if err := json.Unmarshal(raw, &entries); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		added, skipped := store.Import(entries)
		if err := store.Save(""); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Imported %d credentials, skipped %d already present\n", added, skipped)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "error: unknown auth action '%s'\n", action)
		_, _ = fmt.Fprint(stderr, authCLIUsage)
		output.Hintf(stderr, "tnt auth list  # show saved accounts and credentials")
		return 2
	}
}

// authListQuiet 只打印凭证 id（每行一个），方便脚本串联。
func authListQuiet(store *auth.CredentialStore, stdout io.Writer) int {
	for _, cred := range store.List("") {
		_, _ = fmt.Fprintln(stdout, cred.ID)
	}
	return 0
}

func authListShow(store *auth.CredentialStore, jsonOut bool, stdout io.Writer) int {
	doc := authListDocument{Path: auth.OpenCodeLoginPath(""), Accounts: []authCredentialView{}}
	if saved := auth.LoadOpenCodeLogin(""); saved != nil {
		doc.LoggedIn = true
		doc.Account = &authAccountView{
			Email:     saved.Email,
			AccountID: saved.AccountID,
			OrgID:     saved.OrgID,
			Server:    saved.Server,
			ExpiresAt: saved.ExpiresAt,
			Expired:   saved.ExpiresAt > 0 && time.Now().UnixMilli() >= saved.ExpiresAt,
		}
	}
	now := time.Now().UnixMilli()
	for _, cred := range store.List("") {
		doc.Accounts = append(doc.Accounts, authCredentialView{
			ID:        cred.ID,
			Provider:  cred.Provider,
			Label:     cred.Label,
			Type:      cred.Type,
			Email:     cred.Email,
			AccountID: cred.AccountID,
			Active:    cred.Active,
			Expired:   cred.Type == auth.CredentialTypeOAuth && cred.ExpiresAt > 0 && now >= cred.ExpiresAt,
		})
	}
	if jsonOut {
		return writeDebugJSON(stdout, doc)
	}
	if !doc.LoggedIn && len(doc.Accounts) == 0 {
		_, _ = fmt.Fprintln(stdout, "Not logged in.")
		return 0
	}
	if doc.LoggedIn {
		_, _ = fmt.Fprintf(stdout, "Logged in as %s (%s) on %s\n", doc.Account.Email, doc.Account.AccountID, doc.Account.Server)
		if doc.Account.Expired {
			_, _ = fmt.Fprintln(stdout, "Token expired.")
		}
	}
	for _, account := range doc.Accounts {
		marker := " "
		if account.Active {
			marker = "*"
		}
		label := account.Label
		if label == "" {
			label = account.Email
		}
		if label == "" {
			label = account.ID
		}
		_, _ = fmt.Fprintf(stdout, "%s %s/%s [%s] %s\n", marker, account.Provider, account.ID, account.Type, label)
	}
	return 0
}
