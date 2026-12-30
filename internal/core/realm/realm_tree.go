// RealmTree：空间隔离轴。一个 realm 可持有自己的服务槽版本和事件监听，
// 叠加在父 realm 之上；可见性单向：查找向上走，子 realm 看不到父级以外的内容。
// 来源：core/realm/realmTree.ts
package realm

import (
	"fmt"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// RealmID 是 realm 标识。
type RealmID = int

// RootRealm 是所有上下文起始的根 realm。
const RootRealm RealmID = 0

// RealmTree 维护 realm 父子关系。
type RealmTree struct {
	mu      sync.Mutex
	parents map[RealmID]RealmID
	nextID  int
}

// NewRealmTree 创建只含根 realm 的树。
func NewRealmTree() *RealmTree {
	return &RealmTree{
		parents: map[RealmID]RealmID{RootRealm: -1},
		nextID:  1,
	}
}

// Fork 从 parent 分叉一个子 realm；子 realm 继承祖先定义，自身安装项只对其子树可见。
func (t *RealmTree) Fork(parent RealmID) (RealmID, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.parents[parent]; !ok {
		return 0, fmt.Errorf("%s", i18n.T("realm.unknownParent", map[string]any{"realm": parent}))
	}
	id := t.nextID
	t.nextID++
	t.parents[id] = parent
	return id, nil
}

// ParentOf 返回 realm 的直接父级；根或未知返回 ok=false。
func (t *RealmTree) ParentOf(realm RealmID) (RealmID, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.parentOfLocked(realm)
}

func (t *RealmTree) parentOfLocked(realm RealmID) (RealmID, bool) {
	p, ok := t.parents[realm]
	if !ok || p == -1 {
		return 0, false
	}
	return p, true
}

// Ancestry 返回 realm 及其全部祖先，最近的在前。
func (t *RealmTree) Ancestry(realm RealmID) []RealmID {
	t.mu.Lock()
	defer t.mu.Unlock()
	chain := []RealmID{realm}
	current := realm
	for {
		parent, ok := t.parentOfLocked(current)
		if !ok {
			break
		}
		found := false
		for _, id := range chain {
			if id == parent {
				found = true
				break
			}
		}
		if found {
			break
		}
		chain = append(chain, parent)
		current = parent
	}
	return chain
}

// VisibleFrom 报告注册在 owner 的东西对 viewer 是否可见：
// owner==viewer、owner==RootRealm、或 owner 是 viewer 的祖先。
func (t *RealmTree) VisibleFrom(owner, viewer RealmID) bool {
	if owner == viewer || owner == RootRealm {
		return true
	}
	for _, id := range t.Ancestry(viewer) {
		if id == owner {
			return true
		}
	}
	return false
}

// RealmTreeSingleton 是进程级单例，对应 TS 的 realmTree。
var RealmTreeSingleton = NewRealmTree()
