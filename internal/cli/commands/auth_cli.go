// `tnt auth`：查看已保存的登录状态（只读，令牌永不输出），支持 --json。
// 多账号、导出/导入凭据属于后续的账号体系，这里只做薄壳列表。
// 用法：tnt auth list [--json]
package commands

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/auth"
)

const authCLIUsage = `Usage: tnt auth <action> [options]

Actions:
  list                       Show the saved login account (redacted)

Options:
  --json                     Emit machine-readable JSON
  -h, --help                 Show this help
`

type authAccountView struct {
	Email     string `json:"email,omitempty"`
	AccountID string `json:"accountId,omitempty"`
	OrgID     string `json:"orgId,omitempty"`
	Server    string `json:"server"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
	Expired   bool   `json:"expired"`
}

type authListDocument struct {
	LoggedIn bool             `json:"loggedIn"`
	Path     string           `json:"path"`
	Account  *authAccountView `json:"account,omitempty"`
}

// RunAuthCLI 是 auth 子命令入口。
func RunAuthCLI(args []string, stdout, stderr io.Writer) int {
	action := ""
	jsonOut := false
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
			}
		}
	}
	if action == "" {
		_, _ = fmt.Fprint(stderr, authCLIUsage)
		return 2
	}
	if action != "list" && action != "ls" && action != "status" {
		_, _ = fmt.Fprintf(stderr, "error: unknown auth action '%s'\n", action)
		_, _ = fmt.Fprint(stderr, authCLIUsage)
		return 2
	}
	doc := authListDocument{Path: auth.OpenCodeLoginPath("")}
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
	if jsonOut {
		return writeDebugJSON(stdout, doc)
	}
	if !doc.LoggedIn {
		_, _ = fmt.Fprintln(stdout, "Not logged in.")
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "Logged in as %s (%s) on %s\n", doc.Account.Email, doc.Account.AccountID, doc.Account.Server)
	if doc.Account.Expired {
		_, _ = fmt.Fprintln(stdout, "Token expired.")
	}
	return 0
}
