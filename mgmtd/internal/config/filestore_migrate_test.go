// mgmtd/internal/config/filestore_migrate_test.go
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// writeConfig 将 keys 写入 dir/config.json 并返回路径。
func writeConfig(t *testing.T, dir string, keys map[string]string) string {
	t.Helper()
	b, err := json.MarshalIndent(keys, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "config.json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// readDiskKeys 读取磁盘上 config.json 的全部 key（不含 value）。
func readDiskKeys(t *testing.T, p string) map[string]bool {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]string
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	out := make(map[string]bool, len(raw))
	for k := range raw {
		out[k] = true
	}
	return out
}

// A: 仅旧 key "dhcp.dhcp/server" 有值 → 迁移后 Get("dhcp","server") == 原值，
// Get("dhcp","dhcp/server") 为空，磁盘 JSON 已更新（新 key 在、旧 key 不在）。
func TestMigrateLegacyKey_OnlyOld(t *testing.T) {
	dir := t.TempDir()
	const oldVal = `{"interface":"br-lan","enabled":true}`
	p := writeConfig(t, dir, map[string]string{
		"dhcp.dhcp/server": oldVal,
		"dns.proxy":        "1.1.1.1",
	})

	fs, err := NewFileStore(p)
	if err != nil {
		t.Fatal(err)
	}

	// 新 key 可读，值等于旧值
	v, _ := fs.Get("dhcp", "server")
	if v != oldVal {
		t.Fatalf("Get(dhcp,server) = %q, want %q", v, oldVal)
	}
	// 旧 key 已清
	if oldV, _ := fs.Get("dhcp", "dhcp/server"); oldV != "" {
		t.Fatalf("Get(dhcp,dhcp/server) = %q, want empty", oldV)
	}
	// 其他 key 不受影响
	if dnsV, _ := fs.Get("dns", "proxy"); dnsV != "1.1.1.1" {
		t.Fatalf("Get(dns,proxy) = %q, want 1.1.1.1", dnsV)
	}
	// 磁盘验证
	disk := readDiskKeys(t, p)
	if !disk["dhcp.server"] {
		t.Error("disk JSON missing dhcp.server")
	}
	if disk["dhcp.dhcp/server"] {
		t.Error("disk JSON still has dhcp.dhcp/server")
	}
	if !disk["dns.proxy"] {
		t.Error("disk JSON lost dns.proxy")
	}
}

// B: 新旧 key 同时存在 → 新 key 值不变（不被覆盖），旧 key 保留。
func TestMigrateLegacyKey_BothPresent(t *testing.T) {
	dir := t.TempDir()
	p := writeConfig(t, dir, map[string]string{
		"dhcp.dhcp/server": `{"old":true}`,
		"dhcp.server":      `{"new":true}`,
	})

	fs, err := NewFileStore(p)
	if err != nil {
		t.Fatal(err)
	}

	// 新 key 值不变
	if v, _ := fs.Get("dhcp", "server"); v != `{"new":true}` {
		t.Fatalf("Get(dhcp,server) = %q, want new value (not overwritten)", v)
	}
	// 旧 key 保留
	if oldV, _ := fs.Get("dhcp", "dhcp/server"); oldV != `{"old":true}` {
		t.Fatalf("Get(dhcp,dhcp/server) = %q, want old value (preserved)", oldV)
	}
	// 磁盘两个 key 都在
	disk := readDiskKeys(t, p)
	if !disk["dhcp.dhcp/server"] || !disk["dhcp.server"] {
		t.Errorf("both keys should be on disk, got: %v", disk)
	}
}

// C: 连续两次 NewFileStore → 第二次无任何迁移写盘（磁盘内容不变）。
func TestMigrateLegacyKey_Idempotent(t *testing.T) {
	dir := t.TempDir()
	const val = `{"interface":"eth1"}`
	p := writeConfig(t, dir, map[string]string{
		"dhcp.dhcp/server": val,
	})

	// 第一次：迁移发生，磁盘更新
	_, err := NewFileStore(p)
	if err != nil {
		t.Fatal(err)
	}
	b1, _ := os.ReadFile(p)

	// 第二次：old key 已消失，不应再写盘
	_, err = NewFileStore(p)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := os.ReadFile(p)

	if string(b1) != string(b2) {
		t.Errorf("second NewFileStore changed disk content:\nfirst:  %s\nsecond: %s", b1, b2)
	}

	// 第二次后新 key 仍可读
	fs2, _ := NewFileStore(p)
	if v, _ := fs2.Get("dhcp", "server"); v != val {
		t.Fatalf("Get(dhcp,server) after second load = %q, want %q", v, val)
	}
}

// D: 空文件 / 文件不存在 → 迁移不 panic，NewFileStore 正常返回空 store。
func TestMigrateLegacyKey_EmptyAndMissing(t *testing.T) {
	// 空文件
	dir := t.TempDir()
	emptyPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(emptyPath, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	fs, err := NewFileStore(emptyPath)
	if err != nil {
		t.Fatalf("empty file: unexpected error %v", err)
	}
	if v, _ := fs.Get("dhcp", "server"); v != "" {
		t.Errorf("empty file: Get(dhcp,server) = %q, want empty", v)
	}

	// 文件不存在
	missingDir := t.TempDir()
	missingPath := filepath.Join(missingDir, "config.json")
	fs2, err := NewFileStore(missingPath)
	if err != nil {
		t.Fatalf("missing file: unexpected error %v", err)
	}
	if v, _ := fs2.Get("dhcp", "server"); v != "" {
		t.Errorf("missing file: Get(dhcp,server) = %q, want empty", v)
	}
}
