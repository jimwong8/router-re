package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/config"
	"github.com/jimwong/router-re/mgmtd/internal/netgroup"
)

// newGroupRefServer 造一个只有内存 store 的 Server（不需要 nft/tc）。
func newGroupRefServer(t *testing.T) *Server {
	t.Helper()
	return &Server{store: config.NewMockStore()}
}

// TestGroupRefsCoverAclAndQos 删分组的反向引用表必须覆盖 ACL 与终端限速——
// 只查分流会让 ACL 在删组后静默失去源条件。
func TestGroupRefsCoverAclAndQos(t *testing.T) {
	s := newGroupRefServer(t)

	aclRules := []map[string]interface{}{
		{"id": 1, "name": "拦办公网", "src_groups": []string{"办公网段"}, "proto": "tcp", "action": "drop", "enabled": true},
	}
	b, _ := json.Marshal(aclRules)
	if err := s.store.Set("acl", "rules", string(b)); err != nil {
		t.Fatal(err)
	}
	// 纯分组限速（selector 为空）也必须被读回并参与反向引用检查。
	if err := s.store.Set("qos", "client_limits.0.selector", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Set("qos", "client_limits.0.groups", `["办公终端"]`); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Set("qos", "client_limits.0.download_kbps", "2000"); err != nil {
		t.Fatal(err)
	}

	refs, err := s.groupRefsInUse()
	if err != nil {
		t.Fatalf("groupRefsInUse: %v", err)
	}
	if strings.Join(refs["办公网段"], ",") != "ACL 规则" {
		t.Fatalf("acl ref not collected: %+v", refs)
	}
	if strings.Join(refs["办公终端"], ",") != "终端限速" {
		t.Fatalf("qos ref not collected: %+v", refs)
	}
}

// TestClientLimitsFromStoreReadsGroupOnly 纯分组规则（无 selector）能读回来。
func TestClientLimitsFromStoreReadsGroupOnly(t *testing.T) {
	s := newGroupRefServer(t)
	_ = s.store.Set("qos", "client_limits.0.selector", "")
	_ = s.store.Set("qos", "client_limits.0.groups", `["办公终端"]`)
	_ = s.store.Set("qos", "client_limits.0.download_kbps", "1500")
	limits := s.clientLimitsFromStore()
	if len(limits) != 1 {
		t.Fatalf("expected 1 limit, got %d: %+v", len(limits), limits)
	}
	if len(limits[0].Groups) != 1 || limits[0].Groups[0] != "办公终端" || limits[0].DownloadKbps != 1500 {
		t.Fatalf("limit = %+v", limits[0])
	}
}

// TestGroupKindSanity 引用的 ip 分组对象本身合法（防止测试夹具写错）。
func TestGroupKindSanity(t *testing.T) {
	g := netgroup.Group{Name: "办公网段", Kind: netgroup.KindIP, Items: []string{"10.0.0.0/8"}}
	if err := netgroup.ValidateGroup(g); err != nil {
		t.Fatalf("fixture invalid: %v", err)
	}
}
