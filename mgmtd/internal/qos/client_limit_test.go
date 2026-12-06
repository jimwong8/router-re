package qos

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// --- ParseSelector ---

func TestParseSelectorValid(t *testing.T) {
	cases := []struct {
		in       string
		wantKind string
		wantVal  string
	}{
		{"ip:192.168.1.100", "ip", "192.168.1.100"},
		{"ip:10.0.0.1", "ip", "10.0.0.1"},
		{"mac:aa:bb:cc:dd:ee:ff", "mac", "aa:bb:cc:dd:ee:ff"},
		{"mac:AA:BB:CC:DD:EE:FF", "mac", "AA:BB:CC:DD:EE:FF"},
	}
	for _, c := range cases {
		kind, val, err := ParseSelector(c.in)
		if err != nil {
			t.Errorf("ParseSelector(%q) error: %v", c.in, err)
			continue
		}
		if kind != c.wantKind || val != c.wantVal {
			t.Errorf("ParseSelector(%q) = (%q,%q), want (%q,%q)", c.in, kind, val, c.wantKind, c.wantVal)
		}
	}
}

func TestParseSelectorInvalid(t *testing.T) {
	bad := []string{
		"",            // empty
		"192.168.1.1", // no prefix
		"ip:notanip",  // bad IP
		"mac:zz:zz",   // bad MAC
		"foo:1.2.3.4", // bad kind
		"ip:",         // empty value
	}
	for _, s := range bad {
		if _, _, err := ParseSelector(s); err == nil {
			t.Errorf("ParseSelector(%q) expected error, got nil", s)
		}
	}
}

// --- RenderClientMarkNft ---

func TestRenderClientMarkNft(t *testing.T) {
	limits := []ClientLimit{
		{Selector: "ip:192.168.1.100", DownloadKbps: 5000},
		{Selector: "mac:aa:bb:cc:dd:ee:ff", DownloadKbps: 3000},
	}
	out, err := RenderClientMarkNft(limits)
	if err != nil {
		t.Fatalf("RenderClientMarkNft error: %v", err)
	}
	// 表结构
	if !strings.Contains(out, "table inet router_client_qos") {
		t.Fatalf("missing table declaration:\n%s", out)
	}
	if !strings.Contains(out, "chain mark_prerouting") {
		t.Fatalf("missing prerouting chain:\n%s", out)
	}
	// postrouting chain 已移除：没有 tc 类消费上传 mark，留着只会误导。
	if strings.Contains(out, "mark_postrouting") {
		t.Fatalf("不应再出现上传 mark chain:\n%s", out)
	}
	// IP 选择的下载方向（prerouting saddr）
	if !strings.Contains(out, "ip saddr 192.168.1.100") {
		t.Fatalf("missing ip saddr rule:\n%s", out)
	}
	// MAC 选择的下载方向（prerouting ether saddr）
	if !strings.Contains(out, "ether saddr aa:bb:cc:dd:ee:ff") {
		t.Fatalf("missing ether saddr rule:\n%s", out)
	}
	// 上传 mark 已移除：未实现的 upload_kbps 不应再产生 postrouting 规则。
	if strings.Contains(out, "mark_postrouting") || strings.Contains(out, "ip daddr") {
		t.Fatalf("不应再出现上传 mark 规则:\n%s", out)
	}
	// mark = 0x20000 | 0x100 | 编号(i+1)，第一条为 0x20001
	if !strings.Contains(out, "meta mark set 0x20001") {
		t.Fatalf("missing mark 0x20001:\n%s", out)
	}
	// 第二条 mark = 0x20002，且必须与第一条不同（不能共用一位抢同一类）
	if !strings.Contains(out, "meta mark set 0x20002") {
		t.Fatalf("missing mark 0x20002:\n%s", out)
	}
}

func TestRenderClientMarkNftBadSelector(t *testing.T) {
	limits := []ClientLimit{{Selector: "bad:nope", DownloadKbps: 1000}}
	if _, err := RenderClientMarkNft(limits); err == nil {
		t.Fatal("expected error for bad selector")
	}
}

// --- RenderClientTcCommands ---

func TestRenderClientTcCommands(t *testing.T) {
	limits := []ClientLimit{
		{Selector: "ip:192.168.1.100", DownloadKbps: 5000, Comment: "laptop"},
		{Selector: "mac:aa:bb:cc:dd:ee:ff", DownloadKbps: 3000},
	}
	cmds, err := RenderClientTcCommands(limits, "eth0")
	if err != nil {
		t.Fatalf("RenderClientTcCommands error: %v", err)
	}
	if len(cmds) == 0 {
		t.Fatal("empty commands")
	}
	joined := strings.Join(cmds, "\n")
	// 绝不出现根 qdisc 的 del/add：根 qdisc 与应用限速共用，由 EnsureRootQdisc 负责。
	// 曾经这里是 `tc qdisc del root` + `add ... default 9999`，后配的一套会把
	// 先配的那套的类全部清空。
	if strings.Contains(joined, "qdisc del") || strings.Contains(joined, "qdisc add") || strings.Contains(joined, "qdisc replace") {
		t.Fatalf("client tc commands must not touch the root qdisc; got:\n%s", joined)
	}
	// 类挂根类 1:1 下，叶类从 1:2 起（1:1 是共用的根类）
	if !strings.Contains(joined, "tc class replace dev eth0 parent 1:1 classid 1:2 htb rate 5000kbit") {
		t.Fatalf("missing leaf class 1:2 under root class 1:1:\n%s", joined)
	}
	// fw filter 必须带掩码：缺 /0x200ff 时内核按全 32 位比较，DPI 位域一位
	// 不同就永远匹配不上，配了不限速。
	if !strings.Contains(joined, "handle 0x20001/0x200ff fw flowid 1:2") {
		t.Fatalf("missing fw filter 0x20001/0x200ff:\n%s", joined)
	}
	// 第二条 classid 1:3
	if !strings.Contains(joined, "classid 1:3 htb rate 3000kbit") {
		t.Fatalf("missing class 1:3:\n%s", joined)
	}
}

// 终端限速的类号必须落在 1:2-1:127，绝不占用 1:1（根类）与 1:128+ 的其它区间。
func TestRenderClientTcCommandsClassRange(t *testing.T) {
	const maxIdx = ClassIDHi - ClassIDLo // 0..125 → 1:2..1:127
	for i := 0; i <= maxIdx; i++ {
		id, err := ClassID(i)
		if err != nil {
			t.Fatalf("ClassID(%d) unexpected error: %v", i, err)
		}
		if id < ClassIDLo || id > ClassIDHi {
			t.Fatalf("ClassID(%d) = 1:%d outside client range 1:%d-1:%d", i, id, ClassIDLo, ClassIDHi)
		}
	}
	if _, err := ClassID(maxIdx + 1); err == nil {
		t.Fatalf("ClassID(%d) must exceed the client range and error", maxIdx+1)
	}
	// 第一条叶类绝不能是 1:1：那是根类，覆盖它等于把整棵树改相。
	if id, _ := ClassID(0); id == 1 {
		t.Fatal("ClassID(0) must not be 1:1 (reserved for the root class)")
	}
}

// --- ApplyClientLimits ---

// recordingRunner 记录所有调用供断言命令序列。
type recordingRunner struct {
	calls []recCall
}

type recCall struct {
	input string
	name  string
	args  []string
}

func (r *recordingRunner) Run(name string, args ...string) (string, error) {
	r.calls = append(r.calls, recCall{name: name, args: append([]string(nil), args...)})
	return "", nil
}

func (r *recordingRunner) RunWithInput(input, name string, args ...string) (string, error) {
	r.calls = append(r.calls, recCall{input: input, name: name, args: append([]string(nil), args...)})
	return "", nil
}

func TestApplyClientLimitsOrder(t *testing.T) {
	r := &recordingRunner{}
	limits := []ClientLimit{
		{Selector: "ip:192.168.1.100", DownloadKbps: 5000},
	}
	if err := ApplyClientLimits(r, limits, "eth0"); err != nil {
		t.Fatalf("ApplyClientLimits error: %v", err)
	}
	if len(r.calls) < 3 {
		t.Fatalf("expected >= 3 calls, got %d", len(r.calls))
	}
	// 第一条必须是 nft delete table
	first := r.calls[0]
	if first.name != "nft" || first.args[0] != "delete" {
		t.Fatalf("first call should be 'nft delete table', got name=%q args=%v", first.name, first.args)
	}
	// 第二条是 nft -f -（带 stdin 输入）
	second := r.calls[1]
	if second.name != "nft" || second.args[0] != "-f" || second.args[1] != "-" {
		t.Fatalf("second call should be 'nft -f -', got name=%q args=%v", second.name, second.args)
	}
	if second.input == "" {
		t.Fatal("nft -f - should have non-empty stdin input")
	}
	if !strings.Contains(second.input, "table inet router_client_qos") {
		t.Fatalf("nft stdin should contain table declaration:\n%s", second.input)
	}
	// 后续是 tc 命令（至少一条）
	hasTc := false
	for _, c := range r.calls[2:] {
		if c.name == "tc" {
			hasTc = true
			break
		}
	}
	if !hasTc {
		t.Fatal("expected at least one tc command after nft calls")
	}
}

func TestApplyClientLimitsEmpty(t *testing.T) {
	r := &recordingRunner{}
	if err := ApplyClientLimits(r, nil, "eth0"); err == nil {
		t.Fatal("expected error for empty limits")
	}
}

// nft delete table 的"表不存在"可忽略，其它错误必须上报，不能静默吞掉。
type errRunner struct{ deleteErr error }

func (r *errRunner) Run(name string, args ...string) (string, error) {
	return "", r.deleteErr
}
func (r *errRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return "", r.deleteErr
}

func TestApplyClientLimitsDeleteTableErrors(t *testing.T) {
	limits := []ClientLimit{{Selector: "ip:192.168.1.100", DownloadKbps: 1000}}
	for _, tc := range []struct {
		err    error
		wantOK bool
	}{
		{fmt.Errorf("line 1: no such file or directory"), true},
		{fmt.Errorf("permission denied"), false},
	} {
		r := &errRunner{deleteErr: tc.err}
		err := ApplyClientLimits(r, limits, "eth0")
		if tc.wantOK {
			// "表不存在"可忽略：不应因此中断，后续 nft/tc 调用照常进行。
			if err != nil && strings.Contains(err.Error(), "nft delete table") {
				t.Errorf("表不存在不应中断 Apply: %v", err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "nft delete table") {
			t.Errorf("%v: 真实错误必须上报，得到 %v", tc.err, err)
		}
	}
}

// 确保实现了 execx.Runner 接口（编译期检查）
var _ execx.Runner = (*recordingRunner)(nil)
