// Realm 感知的 ServiceTable：在 RealmTree 上按 realm 解析服务槽。
// 子 realm 提供的同 key 服务遮蔽祖先；查找沿祖先链向上走。
// 来源：core/realm/serviceTable.ts
package realm

import (
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// RealmSlot 是一个 realm 内的服务槽。
type RealmSlot struct {
	Realm RealmID
	Value any
	Owner string
}

// ServiceTableEntry 是 list 返回的槽位摘要。
type ServiceTableEntry struct {
	Realm RealmID
	Owner string
}

// ServiceTableVisibleEntry 是 listVisible 返回的可见槽位摘要。
type ServiceTableVisibleEntry struct {
	Key   string
	Realm RealmID
	Owner string
}

// ServiceTable 保存每个 key 在各 realm 的槽位与缓存，并提供事件通知。
type ServiceTable struct {
	mu        sync.Mutex
	realmTree *RealmTree
	slots     map[string]map[RealmID]*RealmSlot
	cache     map[string]map[RealmID]any
	listeners map[string]map[int]func(any)
	nextID    int
}

// NewServiceTable 创建服务表；tree 为空时新建一棵树。
func NewServiceTable(tree *RealmTree) *ServiceTable {
	if tree == nil {
		tree = NewRealmTree()
	}
	return &ServiceTable{
		realmTree: tree,
		slots:     map[string]map[RealmID]*RealmSlot{},
		cache:     map[string]map[RealmID]any{},
		listeners: map[string]map[int]func(any){},
	}
}

// GetRealmTree 返回服务表使用的 realm 树。
func (t *ServiceTable) GetRealmTree() *RealmTree {
	return t.realmTree
}

// On 注册事件监听（对应 EventEmitter.on）；返回取消函数。
func (t *ServiceTable) On(event string, listener func(any)) func() {
	t.mu.Lock()
	if t.listeners[event] == nil {
		t.listeners[event] = map[int]func(any){}
	}
	t.nextID++
	id := t.nextID
	t.listeners[event][id] = listener
	t.mu.Unlock()
	return func() {
		t.mu.Lock()
		delete(t.listeners[event], id)
		if len(t.listeners[event]) == 0 {
			delete(t.listeners, event)
		}
		t.mu.Unlock()
	}
}

func (t *ServiceTable) emit(event string, payload any) {
	t.mu.Lock()
	items := make([]func(any), 0, len(t.listeners[event]))
	for _, listener := range t.listeners[event] {
		if listener != nil {
			items = append(items, listener)
		}
	}
	t.mu.Unlock()
	for _, listener := range items {
		listener(payload)
	}
}

// Provide 提供一份服务；同 realm 重复提供会报冲突。
func (t *ServiceTable) Provide(key string, realm RealmID, value any, owner string) error {
	t.mu.Lock()
	realmMap := t.slots[key]
	if realmMap == nil {
		realmMap = map[RealmID]*RealmSlot{}
		t.slots[key] = realmMap
	}
	if existing, ok := realmMap[realm]; ok {
		t.mu.Unlock()
		return errorString(i18n.T("realm.serviceConflict", map[string]any{
			"key":   key,
			"realm": realm,
			"owner": existing.Owner,
		}))
	}
	realmMap[realm] = &RealmSlot{Realm: realm, Value: value, Owner: owner}
	delete(t.cache, key)
	t.mu.Unlock()
	t.emit(key+":provided", map[string]any{"key": key, "realm": realm, "value": value, "owner": owner})
	return nil
}

type errorString string

func (e errorString) Error() string { return string(e) }

// Set 覆盖设置一份服务。
func (t *ServiceTable) Set(key string, realm RealmID, value any, owner string) {
	t.mu.Lock()
	realmMap := t.slots[key]
	if realmMap == nil {
		realmMap = map[RealmID]*RealmSlot{}
		t.slots[key] = realmMap
	}
	realmMap[realm] = &RealmSlot{Realm: realm, Value: value, Owner: owner}
	delete(t.cache, key)
	t.mu.Unlock()
	t.emit(key+":provided", map[string]any{"key": key, "realm": realm, "value": value, "owner": owner})
}

// Get 从 viewerRealm 沿祖先链查找服务。
func (t *ServiceTable) Get(key string, viewerRealm RealmID) any {
	t.mu.Lock()
	if keyCache, ok := t.cache[key]; ok {
		if cached, ok := keyCache[viewerRealm]; ok {
			t.mu.Unlock()
			return cached
		}
	}
	realmMap, ok := t.slots[key]
	if !ok {
		t.setCacheLocked(key, viewerRealm, nil)
		t.mu.Unlock()
		return nil
	}
	var found any
	for _, realmID := range t.realmTree.Ancestry(viewerRealm) {
		if slot, ok := realmMap[realmID]; ok {
			found = slot.Value
			break
		}
	}
	t.setCacheLocked(key, viewerRealm, found)
	t.mu.Unlock()
	return found
}

// Has 报告 viewerRealm 是否可见该 key。
func (t *ServiceTable) Has(key string, viewerRealm RealmID) bool {
	return t.Get(key, viewerRealm) != nil
}

// GetLocal 只取本 realm 的槽位值，不走祖先链。
func (t *ServiceTable) GetLocal(key string, realm RealmID) any {
	t.mu.Lock()
	defer t.mu.Unlock()
	if realmMap, ok := t.slots[key]; ok {
		if slot, ok := realmMap[realm]; ok {
			return slot.Value
		}
	}
	return nil
}

// Revoke 撤回 owner 在 realm 的槽位。
func (t *ServiceTable) Revoke(key string, realm RealmID, owner string) bool {
	t.mu.Lock()
	realmMap, ok := t.slots[key]
	if !ok {
		t.mu.Unlock()
		return false
	}
	slot, ok := realmMap[realm]
	if !ok || slot.Owner != owner {
		t.mu.Unlock()
		return false
	}
	delete(realmMap, realm)
	delete(t.cache, key)
	t.mu.Unlock()
	t.emit(key+":revoked", map[string]any{"key": key, "realm": realm})
	return true
}

func (t *ServiceTable) setCacheLocked(key string, realm RealmID, value any) {
	keyCache := t.cache[key]
	if keyCache == nil {
		keyCache = map[RealmID]any{}
		t.cache[key] = keyCache
	}
	keyCache[realm] = value
}

// List 返回某个 key 在各 realm 的槽位摘要。
func (t *ServiceTable) List(key string) []ServiceTableEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	realmMap, ok := t.slots[key]
	if !ok {
		return []ServiceTableEntry{}
	}
	result := make([]ServiceTableEntry, 0, len(realmMap))
	for realm, slot := range realmMap {
		result = append(result, ServiceTableEntry{Realm: realm, Owner: slot.Owner})
	}
	return result
}

// ListVisible 返回 viewerRealm 能看到的每个 key 的解析结果。
func (t *ServiceTable) ListVisible(viewerRealm RealmID) []ServiceTableVisibleEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	result := []ServiceTableVisibleEntry{}
	for key, realmMap := range t.slots {
		for _, realmID := range t.realmTree.Ancestry(viewerRealm) {
			if slot, ok := realmMap[realmID]; ok {
				result = append(result, ServiceTableVisibleEntry{Key: key, Realm: realmID, Owner: slot.Owner})
				break
			}
		}
	}
	return result
}

// ServiceTableSingleton 是进程级单例，对应 TS 的 serviceTable。
var ServiceTableSingleton = NewServiceTable(RealmTreeSingleton)
