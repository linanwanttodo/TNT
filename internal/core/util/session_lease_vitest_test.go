// 会话写租约测试。
//
// 来源：core/util/sessionLease.vitest.ts
package util

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newLeaseTestStore(t *testing.T) (*SessionLeaseStore, string, *int64) {
	t.Helper()
	dir := t.TempDir()
	now := int64(1_000_000)
	store := NewSessionLeaseStore(dir, &SessionLeaseOptions{TTLMs: 30_000, Now: func() int64 { return now }})
	return store, dir, &now
}

func TestSessionLeaseRefusesSecondOwnerWhileLive(t *testing.T) {
	store, _, _ := newLeaseTestStore(t)
	first, err := store.Acquire("s1", "host-a", "sidebar")
	if err != nil || !first.OK {
		t.Fatalf("first acquire = %+v, err=%v", first, err)
	}
	second, err := store.Acquire("s1", "host-b", "sidebar")
	if err != nil {
		t.Fatalf("second acquire error: %v", err)
	}
	if second.OK {
		t.Fatal("second owner should be refused")
	}
	if second.HeldBy == nil || second.HeldBy.OwnerID != "host-a" || second.HeldBy.PID != os.Getpid() {
		t.Errorf("heldBy = %+v", second.HeldBy)
	}
	holder, err := store.ForeignHolder("s1", "host-b")
	if err != nil || holder == nil || holder.OwnerID != "host-a" {
		t.Errorf("foreignHolder host-b = %+v, err=%v", holder, err)
	}
	own, err := store.ForeignHolder("s1", "host-a")
	if err != nil || own != nil {
		t.Errorf("foreignHolder host-a = %+v, err=%v", own, err)
	}
}

func TestSessionLeaseReacquireRefreshes(t *testing.T) {
	store, _, now := newLeaseTestStore(t)
	first, err := store.Acquire("s1", "host-a", "")
	if err != nil || !first.OK {
		t.Fatalf("acquire = %+v, err=%v", first, err)
	}
	*now += 20_000
	again, err := store.Acquire("s1", "host-a", "")
	if err != nil || !again.OK {
		t.Fatalf("re-acquire = %+v, err=%v", again, err)
	}
	if again.Lease == nil || again.Lease.ExpiresAt != *now+30_000 {
		t.Errorf("expiresAt = %+v, want %d", again.Lease, *now+30_000)
	}
}

func TestSessionLeaseHeartbeatAndExpiryTakeover(t *testing.T) {
	store, _, now := newLeaseTestStore(t)
	if res, err := store.Acquire("s1", "host-a", ""); err != nil || !res.OK {
		t.Fatalf("acquire = %+v err=%v", res, err)
	}
	*now += 25_000
	refreshed, err := store.Refresh("s1", "host-a", "")
	if err != nil || refreshed == nil {
		t.Fatalf("refresh = %+v err=%v", refreshed, err)
	}
	*now += 25_000
	if res, err := store.Acquire("s1", "host-b", ""); err != nil || res.OK {
		t.Fatalf("acquire while live = %+v err=%v", res, err)
	}
	*now += 10_000
	takeover, err := store.Acquire("s1", "host-b", "")
	if err != nil || !takeover.OK {
		t.Fatalf("takeover = %+v err=%v", takeover, err)
	}
	lost, err := store.Refresh("s1", "host-a", "")
	if err != nil || lost != nil {
		t.Errorf("old holder refresh = %+v err=%v, want nil", lost, err)
	}
	holder, err := store.ForeignHolder("s1", "host-a")
	if err != nil || holder == nil || holder.OwnerID != "host-b" {
		t.Errorf("foreign holder for host-a = %+v err=%v", holder, err)
	}
}

func TestSessionLeaseReleaseOnlyRemovesOwnersLease(t *testing.T) {
	store, _, _ := newLeaseTestStore(t)
	if res, err := store.Acquire("s1", "host-a", ""); err != nil || !res.OK {
		t.Fatalf("acquire = %+v err=%v", res, err)
	}
	if err := store.Release("s1", "host-b"); err != nil {
		t.Fatalf("release other: %v", err)
	}
	if res, err := store.Acquire("s1", "host-b", ""); err != nil || res.OK {
		t.Fatalf("acquire after foreign release = %+v err=%v", res, err)
	}
	if err := store.Release("s1", "host-a"); err != nil {
		t.Fatalf("release own: %v", err)
	}
	if res, err := store.Acquire("s1", "host-b", ""); err != nil || !res.OK {
		t.Fatalf("acquire after own release = %+v err=%v", res, err)
	}
}

func TestSessionLeaseTakesOverCorruptLease(t *testing.T) {
	store, dir, _ := newLeaseTestStore(t)
	if err := os.WriteFile(filepath.Join(dir, "s1.json"), []byte("{corrupt"), 0o644); err != nil {
		t.Fatalf("write corrupt lease: %v", err)
	}
	if res, err := store.Acquire("s1", "host-a", ""); err != nil || !res.OK {
		t.Fatalf("acquire over corrupt = %+v err=%v", res, err)
	}
}

func TestSessionLeaseListsLiveExcludingOwner(t *testing.T) {
	store, _, now := newLeaseTestStore(t)
	if res, err := store.Acquire("s1", "host-a", ""); err != nil || !res.OK {
		t.Fatalf("acquire s1: %+v %v", res, err)
	}
	if res, err := store.Acquire("s2", "host-b", ""); err != nil || !res.OK {
		t.Fatalf("acquire s2: %+v %v", res, err)
	}
	if res, err := store.Acquire("s3", "host-b", ""); err != nil || !res.OK {
		t.Fatalf("acquire s3: %+v %v", res, err)
	}
	*now += 31_000
	if res, err := store.Acquire("s3", "host-b", ""); err != nil || !res.OK {
		t.Fatalf("refresh s3: %+v %v", res, err)
	}
	excluded := store.ListLive("host-a")
	if len(excluded) != 1 || excluded[0].SessionID != "s3" {
		t.Errorf("listLive(host-a) = %+v", excluded)
	}
	all := store.ListLive("")
	if len(all) != 1 || all[0].SessionID != "s3" {
		t.Errorf("listLive() = %+v", all)
	}
}

func TestSessionLeaseTakesOverDeadHolderPID(t *testing.T) {
	store, dir, now := newLeaseTestStore(t)
	deadLease := fmt.Sprintf(`{"sessionId":"s1","ownerId":"dead-host","pid":2147483000,"surface":"sidebar","acquiredAt":%d,"heartbeatAt":%d,"expiresAt":%d}`,
		*now, *now, *now+30_000)
	if err := os.WriteFile(filepath.Join(dir, "s1.json"), []byte(deadLease), 0o644); err != nil {
		t.Fatalf("write dead lease: %v", err)
	}
	res, err := store.Acquire("s1", "host-b", "sidebar")
	if err != nil || !res.OK {
		t.Fatalf("takeover dead pid = %+v err=%v", res, err)
	}
}

func TestSessionLeaseRejectsInvalidSessionIDs(t *testing.T) {
	store, _, _ := newLeaseTestStore(t)
	for _, id := range []string{"../evil", "a/b"} {
		if _, err := store.Acquire(id, "host-a", ""); err == nil || !strings.Contains(err.Error(), "Invalid session id") {
			t.Errorf("Acquire(%q) error = %v, want Invalid session id", id, err)
		}
	}
}

func TestSessionLeaseReleasesPerSessionMutex(t *testing.T) {
	store, dir, _ := newLeaseTestStore(t)
	if res, err := store.Acquire("s1", "host-a", ""); err != nil || !res.OK {
		t.Fatalf("acquire: %+v %v", res, err)
	}
	if _, err := store.Refresh("s1", "host-a", ""); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if err := store.Release("s1", "host-a"); err != nil {
		t.Fatalf("release: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".mutex") {
			t.Errorf("leftover mutation lock: %s", entry.Name())
		}
	}
}
