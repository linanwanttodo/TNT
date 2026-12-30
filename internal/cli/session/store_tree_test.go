// 会话树读取、checkout 分支与大树性能的 parity 测试。
// 来源：extensions/cli/src/session/store.tree.test.ts
package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

type storeTreeEnv struct {
	root string
	dir  string
}

func newStoreTreeEnv(t *testing.T) *storeTreeEnv {
	t.Helper()
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", root)
	t.Setenv("TNT_TEST", "")
	env := &storeTreeEnv{root: root}
	env.dir = filepath.Join(root, "sessions")
	if got := coresession.GetSessionDir(); got != env.dir {
		t.Fatalf("GetSessionDir = %q, want %q", got, env.dir)
	}
	coresession.SessionStoreSingleton.ClearAll()
	t.Cleanup(func() {
		coresession.SessionStoreSingleton.ReleaseAll()
	})
	return env
}

func treeUser(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func treeAssistant(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func makeStoreTreeSession(history []core.ChatHistoryItem, overrides func(*core.Session)) core.Session {
	cwd, _ := os.Getwd()
	session := core.Session{
		SessionID:          uuid.NewString(),
		Title:              "Tree",
		WorkspaceDirectory: cwd,
		History:            history,
		Usage: &core.SessionUsage{
			Usage: core.Usage{PromptTokensDetails: &core.PromptTokensDetail{}},
		},
	}
	if overrides != nil {
		overrides(&session)
	}
	return session
}

func historyContents(history []core.ChatHistoryItem) []string {
	out := make([]string, len(history))
	for i, item := range history {
		out[i] = fmt.Sprint(item.Message.Content)
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func transcriptRecords(t *testing.T, sessionID string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(coresession.GetTranscriptPath(sessionID))
	if err != nil {
		t.Fatal(err)
	}
	lines := splitNonEmptyLines(string(raw))
	records := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("bad transcript line %q: %v", line, err)
		}
		records = append(records, record)
	}
	return records
}

func splitNonEmptyLines(text string) []string {
	lines := []string{}
	start := 0
	for i := 0; i <= len(text); i++ {
		if i == len(text) || text[i] == '\n' {
			line := text[start:i]
			if line != "" {
				lines = append(lines, line)
			}
			start = i + 1
		}
	}
	return lines
}

func TestSessionStoreTree(t *testing.T) {
	t.Run("reading the session as a tree", func(t *testing.T) {
		newStoreTreeEnv(t)
		t.Run("reads a legacy flat session as one chain", func(t *testing.T) {
			sessionID := uuid.NewString()
			if err := os.MkdirAll(coresession.GetSessionDir(), 0o755); err != nil {
				t.Fatal(err)
			}
			legacy := makeStoreTreeSession([]core.ChatHistoryItem{treeUser("one"), treeAssistant("two")}, func(s *core.Session) {
				s.SessionID = sessionID
			})
			encoded, _ := json.Marshal(legacy)
			if err := os.WriteFile(filepath.Join(coresession.GetSessionDir(), sessionID+".json"), encoded, 0o644); err != nil {
				t.Fatal(err)
			}

			tree := coresession.SessionStoreSingleton.ReadTree(sessionID)
			if tree == nil {
				t.Fatal("ReadTree = nil")
			}
			roles := []string{tree.Nodes[0].Role, tree.Nodes[1].Role}
			if !equalStrings(roles, []string{"user", "assistant"}) {
				t.Fatalf("roles = %v", roles)
			}
			previews := []string{tree.Nodes[0].Preview, tree.Nodes[1].Preview}
			if !equalStrings(previews, []string{"one", "two"}) {
				t.Fatalf("previews = %v", previews)
			}
			if tree.Nodes[1].ParentID == nil || *tree.Nodes[1].ParentID != tree.Nodes[0].ID {
				t.Fatalf("parentId = %v, want %q", tree.Nodes[1].ParentID, tree.Nodes[0].ID)
			}
			if tree.LeafID == nil || *tree.LeafID != tree.Nodes[1].ID {
				t.Fatalf("leafId = %v, want %q", tree.LeafID, tree.Nodes[1].ID)
			}
		})

		t.Run("keeps a branch a rewind left behind", func(t *testing.T) {
			env := newStoreTreeEnv(t)
			_ = env
			session := makeStoreTreeSession([]core.ChatHistoryItem{treeUser("one"), treeAssistant("two")}, nil)
			if err := coresession.SessionStoreSingleton.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true}); err != nil {
				t.Fatal(err)
			}
			session.History = []core.ChatHistoryItem{session.History[0], treeAssistant("two again")}
			coresession.SessionStoreSingleton.Sync(session)

			tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
			if tree == nil {
				t.Fatal("ReadTree = nil")
			}
			previews := make([]string, len(tree.Nodes))
			for i, node := range tree.Nodes {
				previews[i] = node.Preview
			}
			if !equalStrings(previews, []string{"one", "two", "two again"}) {
				t.Fatalf("previews = %v", previews)
			}
			root, oldTail, newTail := tree.Nodes[0], tree.Nodes[1], tree.Nodes[2]
			if oldTail.ParentID == nil || *oldTail.ParentID != root.ID {
				t.Fatalf("oldTail.parentId = %v", oldTail.ParentID)
			}
			if newTail.ParentID == nil || *newTail.ParentID != root.ID {
				t.Fatalf("newTail.parentId = %v", newTail.ParentID)
			}
			if tree.LeafID == nil || *tree.LeafID != newTail.ID {
				t.Fatalf("leafId = %v, want %q", tree.LeafID, newTail.ID)
			}
			loaded := coresession.SessionStoreSingleton.Load(session.SessionID)
			if got := historyContents(loaded.Session.History); !equalStrings(got, []string{"one", "two again"}) {
				t.Fatalf("loaded = %v", got)
			}
		})

		t.Run("reports a compaction as one node with the entries before it folded away", func(t *testing.T) {
			newStoreTreeEnv(t)
			session := makeStoreTreeSession([]core.ChatHistoryItem{treeUser("one"), treeAssistant("two"), treeUser("three")}, nil)
			if err := coresession.SessionStoreSingleton.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true}); err != nil {
				t.Fatal(err)
			}
			summary := treeAssistant("brief")
			summary.ConversationSummary = "brief"
			third := session.History[2]
			session.History = []core.ChatHistoryItem{summary, third}
			coresession.SessionStoreSingleton.Sync(session)

			tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
			hasCompaction := false
			foundThird := false
			for _, node := range tree.Nodes {
				if node.Compaction {
					hasCompaction = true
				}
				if node.Preview == "three" {
					foundThird = true
				}
			}
			if !hasCompaction || !foundThird {
				t.Fatalf("tree = %+v", tree.Nodes)
			}
		})

		t.Run("returns null for a session that was never stored", func(t *testing.T) {
			newStoreTreeEnv(t)
			if tree := coresession.SessionStoreSingleton.ReadTree(uuid.NewString()); tree != nil {
				t.Fatalf("ReadTree = %+v, want nil", tree)
			}
		})
	})

	t.Run("checking out another entry", func(t *testing.T) {
		branchedSession := func(t *testing.T) core.Session {
			newStoreTreeEnv(t)
			session := makeStoreTreeSession([]core.ChatHistoryItem{treeUser("one"), treeAssistant("two")}, nil)
			if err := coresession.SessionStoreSingleton.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true}); err != nil {
				t.Fatal(err)
			}
			session.History = []core.ChatHistoryItem{session.History[0], treeAssistant("two again")}
			coresession.SessionStoreSingleton.Sync(session)
			return session
		}

		t.Run("rebuilds the history at the entry and continues from it", func(t *testing.T) {
			session := branchedSession(t)
			tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
			rootID := tree.Nodes[0].ID
			root := rootID

			result, err := coresession.SessionStoreSingleton.Checkout(session, coresession.SessionCheckoutOptions{LeafID: &root})
			if err != nil {
				t.Fatal(err)
			}
			if got := historyContents(result.History); !equalStrings(got, []string{"one"}) {
				t.Fatalf("history = %v", got)
			}
			if result.LeafID == nil || *result.LeafID != root {
				t.Fatalf("leafId = %v", result.LeafID)
			}
			loaded := coresession.SessionStoreSingleton.Load(session.SessionID)
			if got := historyContents(loaded.Session.History); !equalStrings(got, []string{"one"}) {
				t.Fatalf("loaded = %v", got)
			}

			session.History = append(append([]core.ChatHistoryItem{}, result.History...), treeAssistant("another answer"))
			coresession.SessionStoreSingleton.Sync(session)
			after := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
			added := after.Nodes[len(after.Nodes)-1]
			if added.ParentID == nil || *added.ParentID != root {
				t.Fatalf("added.parentId = %v, want %q", added.ParentID, root)
			}
			loaded = coresession.SessionStoreSingleton.Load(session.SessionID)
			if got := historyContents(loaded.Session.History); !equalStrings(got, []string{"one", "another answer"}) {
				t.Fatalf("loaded = %v", got)
			}
		})

		t.Run("writes the summary after the entry and keeps it as context", func(t *testing.T) {
			session := branchedSession(t)
			tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
			root := tree.Nodes[0].ID
			summary := treeAssistant("what the other branch did")
			fromLeaf := *tree.LeafID
			result, err := coresession.SessionStoreSingleton.Checkout(session, coresession.SessionCheckoutOptions{
				LeafID:      &root,
				SummaryItem: &summary,
				SummaryOf:   &coresession.SessionCheckoutBranch{FromLeafID: &fromLeaf, Entries: 1},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := historyContents(result.History); !equalStrings(got, []string{"one", "what the other branch did"}) {
				t.Fatalf("history = %v", got)
			}
			after := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
			var summaryNode *coresession.SessionTreeNode
			for i := range after.Nodes {
				if after.Nodes[i].Preview == "what the other branch did" {
					summaryNode = &after.Nodes[i]
					break
				}
			}
			if summaryNode == nil {
				t.Fatal("summary node missing")
			}
			if summaryNode.ParentID == nil || *summaryNode.ParentID != root {
				t.Fatalf("summary parent = %v", summaryNode.ParentID)
			}
			if !summaryNode.BranchSummary {
				t.Fatal("branchSummary = false")
			}
			if after.LeafID == nil || *after.LeafID != summaryNode.ID {
				t.Fatalf("leafId = %v, want %q", after.LeafID, summaryNode.ID)
			}
			checkouts := []map[string]any{}
			for _, record := range transcriptRecords(t, session.SessionID) {
				if record["type"] == "checkout" {
					checkouts = append(checkouts, record)
				}
			}
			if len(checkouts) != 1 || checkouts[0]["leafId"] != summaryNode.ID {
				t.Fatalf("checkout records = %+v", checkouts)
			}
		})

		t.Run("switches back to the branch it left", func(t *testing.T) {
			session := branchedSession(t)
			tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
			abandonedLeaf := *tree.LeafID
			root := tree.Nodes[0].ID
			if _, err := coresession.SessionStoreSingleton.Checkout(session, coresession.SessionCheckoutOptions{LeafID: &root}); err != nil {
				t.Fatal(err)
			}
			back, err := coresession.SessionStoreSingleton.Checkout(session, coresession.SessionCheckoutOptions{LeafID: &abandonedLeaf})
			if err != nil {
				t.Fatal(err)
			}
			if got := historyContents(back.History); !equalStrings(got, []string{"one", "two again"}) {
				t.Fatalf("history = %v", got)
			}
			loaded := coresession.SessionStoreSingleton.Load(session.SessionID)
			if got := historyContents(loaded.Session.History); !equalStrings(got, []string{"one", "two again"}) {
				t.Fatalf("loaded = %v", got)
			}
		})

		t.Run("costs one record per switch instead of a copy of the branch", func(t *testing.T) {
			session := branchedSession(t)
			tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
			root := tree.Nodes[0].ID
			leaf := *tree.LeafID
			big := treeAssistant(repeatChar('y', 4000))
			session.History = append(append([]core.ChatHistoryItem{}, session.History...), big)
			coresession.SessionStoreSingleton.Sync(session)
			before, _ := os.Stat(coresession.GetTranscriptPath(session.SessionID))

			for i := 0; i < 10; i++ {
				target := leaf
				if i%2 == 0 {
					target = root
				}
				if _, err := coresession.SessionStoreSingleton.Checkout(session, coresession.SessionCheckoutOptions{LeafID: &target}); err != nil {
					t.Fatal(err)
				}
			}
			after, _ := os.Stat(coresession.GetTranscriptPath(session.SessionID))
			checkouts := 0
			for _, record := range transcriptRecords(t, session.SessionID) {
				if record["type"] == "checkout" {
					checkouts++
				}
			}
			if checkouts != 10 {
				t.Fatalf("checkout records = %d, want 10", checkouts)
			}
			delta := after.Size() - before.Size()
			if delta >= 2000 || delta >= 4000 {
				t.Fatalf("transcript grew by %d bytes", delta)
			}
		})

		t.Run("collapses the chain at a compaction when sitting past it", func(t *testing.T) {
			newStoreTreeEnv(t)
			session := makeStoreTreeSession([]core.ChatHistoryItem{treeUser("one"), treeAssistant("two"), treeUser("three")}, nil)
			if err := coresession.SessionStoreSingleton.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true}); err != nil {
				t.Fatal(err)
			}
			summary := treeAssistant("brief")
			summary.ConversationSummary = "brief"
			third := session.History[2]
			session.History = []core.ChatHistoryItem{summary, third}
			coresession.SessionStoreSingleton.Sync(session)

			tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
			var thirdID string
			for _, node := range tree.Nodes {
				if node.Preview == "three" {
					thirdID = node.ID
				}
			}
			result, err := coresession.SessionStoreSingleton.Checkout(session, coresession.SessionCheckoutOptions{LeafID: &thirdID})
			if err != nil {
				t.Fatal(err)
			}
			if got := historyContents(result.History); !equalStrings(got, []string{"brief", "three"}) {
				t.Fatalf("history = %v", got)
			}
		})

		t.Run("refuses an entry the session does not have", func(t *testing.T) {
			session := branchedSession(t)
			missing := "msg-missing"
			_, err := coresession.SessionStoreSingleton.Checkout(session, coresession.SessionCheckoutOptions{LeafID: &missing})
			storeErr, ok := err.(*coresession.SessionStoreError)
			if !ok || storeErr.Code != coresession.StoreErrNotFound {
				t.Fatalf("err = %v, want NOT_FOUND", err)
			}
		})

		t.Run("refuses to write under another writer", func(t *testing.T) {
			session := branchedSession(t)
			tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
			f, err := os.OpenFile(coresession.GetTranscriptPath(session.SessionID), os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = f.WriteString("\n")
			_ = f.Close()
			root := tree.Nodes[0].ID
			_, err = coresession.SessionStoreSingleton.Checkout(session, coresession.SessionCheckoutOptions{LeafID: &root})
			storeErr, ok := err.(*coresession.SessionStoreError)
			if !ok || storeErr.Code != coresession.StoreErrConflict {
				t.Fatalf("err = %v, want CONFLICT", err)
			}
		})

		t.Run("clears the history when the checkout names no entry", func(t *testing.T) {
			session := branchedSession(t)
			result, err := coresession.SessionStoreSingleton.Checkout(session, coresession.SessionCheckoutOptions{LeafID: nil})
			if err != nil {
				t.Fatal(err)
			}
			if len(result.History) != 0 || result.LeafID != nil {
				t.Fatalf("result = %+v", result)
			}
			loaded := coresession.SessionStoreSingleton.Load(session.SessionID)
			if len(loaded.Session.History) != 0 {
				t.Fatalf("loaded history = %+v", loaded.Session.History)
			}
		})
	})

	t.Run("deep and large histories", func(t *testing.T) {
		t.Run("walks a 4,000-entry chain without losing the path", func(t *testing.T) {
			newStoreTreeEnv(t)
			history := make([]core.ChatHistoryItem, 0, 4000)
			for i := 0; i < 4000; i++ {
				if i%2 == 0 {
					history = append(history, treeUser(fmt.Sprintf("q%d", i)))
				} else {
					history = append(history, treeAssistant(fmt.Sprintf("a%d", i)))
				}
			}
			session := makeStoreTreeSession(history, nil)
			if err := coresession.SessionStoreSingleton.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true}); err != nil {
				t.Fatal(err)
			}
			started := time.Now()
			tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
			readMs := time.Since(started).Milliseconds()
			if len(tree.Nodes) != 4000 {
				t.Fatalf("nodes = %d, want 4000", len(tree.Nodes))
			}
			if tree.Nodes[3999].ParentID == nil || *tree.Nodes[3999].ParentID != tree.Nodes[3998].ID {
				t.Fatalf("node[3999].parentId = %v", tree.Nodes[3999].ParentID)
			}
			leaf := tree.Nodes[1999].ID
			second := time.Now()
			result, err := coresession.SessionStoreSingleton.Checkout(session, coresession.SessionCheckoutOptions{LeafID: &leaf})
			if err != nil {
				t.Fatal(err)
			}
			checkoutMs := time.Since(second).Milliseconds()
			if len(result.History) != 2000 {
				t.Fatalf("history = %d, want 2000", len(result.History))
			}
			if readMs+checkoutMs >= 5000 {
				t.Fatalf("read %dms + checkout %dms, want < 5000ms", readMs, checkoutMs)
			}
		})

		t.Run("compares a switch across branches in constant time per node", func(t *testing.T) {
			newStoreTreeEnv(t)
			history := make([]core.ChatHistoryItem, 0, 2000)
			for i := 0; i < 2000; i++ {
				if i%2 == 0 {
					history = append(history, treeUser(fmt.Sprintf("q%d", i)))
				} else {
					history = append(history, treeAssistant(fmt.Sprintf("a%d", i)))
				}
			}
			session := makeStoreTreeSession(history, nil)
			if err := coresession.SessionStoreSingleton.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true}); err != nil {
				t.Fatal(err)
			}
			tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
			started := time.Now()
			for i := 0; i < 20; i++ {
				target := tree.Nodes[1000+i].ID
				if _, err := coresession.SessionStoreSingleton.Checkout(session, coresession.SessionCheckoutOptions{LeafID: &target}); err != nil {
					t.Fatal(err)
				}
			}
			if time.Since(started).Milliseconds() >= 10000 {
				t.Fatalf("20 switches took %dms", time.Since(started).Milliseconds())
			}
		})
	})

	t.Run("ids in the tree", func(t *testing.T) {
		newStoreTreeEnv(t)
		session := makeStoreTreeSession([]core.ChatHistoryItem{treeUser("one"), treeAssistant("two"), treeUser("three")}, nil)
		if err := coresession.SessionStoreSingleton.EnsureSession(session, coresession.EnsureSessionOptions{PersistEmpty: true}); err != nil {
			t.Fatal(err)
		}
		tree := coresession.SessionStoreSingleton.ReadTree(session.SessionID)
		if len(tree.Nodes[1].ID) == 0 {
			t.Fatal("node id missing")
		}
		firstID := tree.Nodes[0].ID
		result, err := coresession.SessionStoreSingleton.Checkout(session, coresession.SessionCheckoutOptions{LeafID: &firstID})
		if err != nil {
			t.Fatal(err)
		}
		next := treeAssistant("after the checkout")
		session.History = append(append([]core.ChatHistoryItem{}, result.History...), next)
		coresession.SessionStoreSingleton.Sync(session)

		loaded := coresession.SessionStoreSingleton.Load(session.SessionID)
		if got := historyContents(loaded.Session.History); !equalStrings(got, []string{"one", "after the checkout"}) {
			t.Fatalf("loaded = %v", got)
		}
		if len(tree.Nodes) != 3 {
			t.Fatalf("nodes = %d, want 3", len(tree.Nodes))
		}
	})
}

func repeatChar(char byte, count int) string {
	buf := make([]byte, count)
	for i := range buf {
		buf[i] = char
	}
	return string(buf)
}
