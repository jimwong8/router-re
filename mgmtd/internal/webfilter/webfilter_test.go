package webfilter

import (
	"os"
	"strings"
	"testing"
)

type fakeRunner struct{ cmds []string }

func (f *fakeRunner) Run(name string, args ...string) (string, error) {
	f.cmds = append(f.cmds, name+" "+strings.Join(args, " "))
	return "", nil
}
func (f *fakeRunner) RunWithInput(input, name string, args ...string) (string, error) {
	f.cmds = append(f.cmds, name+" "+strings.Join(args, " "))
	return "", nil
}

func TestValidateFailures(t *testing.T) {
	cases := []struct {
		name string
		rule Rule
	}{
		{"empty domain", Rule{Domain: "", Action: "block"}},
		{"space", Rule{Domain: "a b.com", Action: "block"}},
		{"comma", Rule{Domain: "a,b.com", Action: "block"}},
		{"leading dot", Rule{Domain: ".example.com", Action: "block"}},
		{"too long", Rule{Domain: strings.Repeat("a", 254) + ".com", Action: "block"}},
		{"bad action", Rule{Domain: "example.com", Action: "whitelist"}},
	}
	for _, c := range cases {
		if err := Validate([]Rule{c.rule}); err == nil {
			t.Errorf("%s: expected error", c.name)
		}
	}
}

func TestValidateOK(t *testing.T) {
	if err := Validate([]Rule{{Domain: "example.com", Action: "block", Enabled: true}}); err != nil {
		t.Fatalf("valid rule rejected: %v", err)
	}
}

func TestRenderDnsmasq(t *testing.T) {
	rs := []Rule{
		{Domain: "ads.example.com", Action: "block", Enabled: true},
		{Domain: "tracker.example.net", Action: "block", Enabled: true},
		{Domain: "good.example.org", Action: "allow", Enabled: true},
		{Domain: "disabled.example.com", Action: "block", Enabled: false},
	}
	out := RenderDnsmasq(rs)
	if !strings.Contains(out, "address=/ads.example.com/0.0.0.0") {
		t.Errorf("missing ipv4 block line:\n%s", out)
	}
	if !strings.Contains(out, "address=/ads.example.com/::") {
		t.Errorf("missing ipv6 block line:\n%s", out)
	}
	if !strings.Contains(out, "address=/tracker.example.net/0.0.0.0") {
		t.Errorf("missing second domain ipv4 line:\n%s", out)
	}
	// disabled block must not render
	if strings.Contains(out, "disabled.example.com") {
		t.Errorf("disabled rule rendered:\n%s", out)
	}
	// allow 必须真下发为 dnsmasq 放行指令，不能只写注释。
	// server=/<domain>/# 表示该域回退到标准上游解析，可覆盖更宽泛的
	// address=/<父域>/0.0.0.0 拦截，这是 dnsmasq 官方的白名单写法。
	if !strings.Contains(out, "server=/good.example.org/#") {
		t.Errorf("allow 未渲染为 server= 放行指令:\n%s", out)
	}
	if strings.Contains(out, "address=/good.example.org/") {
		t.Errorf("allow 不应渲染成 address 拦截行:\n%s", out)
	}
	if strings.Contains(out, "# allow good.example.org") {
		t.Errorf("allow 仍是纯注释，未真正下发:\n%s", out)
	}
}

// 同域同时存在 block 与 allow 时，allow 必须赢（显式例外）。
func TestRenderDnsmasqAllowOverridesBlockSameDomain(t *testing.T) {
	out := RenderDnsmasq([]Rule{
		{Domain: "example.com", Action: "block", Enabled: true},
		{Domain: "example.com", Action: "allow", Enabled: true},
	})
	if strings.Contains(out, "address=/example.com/0.0.0.0") {
		t.Errorf("allow 存在时不应再输出该域拦截行:\n%s", out)
	}
	if !strings.Contains(out, "server=/example.com/#") {
		t.Errorf("allow 未下发 server= 放行指令:\n%s", out)
	}
}

func TestApplyWritesAndRestarts(t *testing.T) {
	fr := &fakeRunner{}
	path := t.TempDir() + "/dnsmasq.d/webfilter.conf"
	rs := []Rule{{Domain: "ads.example.com", Action: "block", Enabled: true}}
	if err := Apply(fr, rs, path); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if len(fr.cmds) == 0 {
		t.Fatal("expected dnsmasq restart command")
	}
	if !strings.Contains(fr.cmds[0], "systemctl restart dnsmasq") {
		t.Errorf("expected systemctl restart first, got: %v", fr.cmds)
	}
	// verify file content
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if !strings.Contains(string(content), "address=/ads.example.com/0.0.0.0") {
		t.Errorf("config file missing block line: %s", content)
	}
}

// 域名必须走 dnsmasq，绝不能塞进 nft 的 ipv4_addr 集合。
// 原实现正是把它塞进去的：nft 加载报语法错，面板却显示成功。
func TestApplyWebfilterDomainGoesToDnsmasq(t *testing.T) {
	r := &fakeRunner{}
	out, err := ApplyWebfilterTo(r, []Rule{{Domain: "example.com", Action: "block", Enabled: true}}, t.TempDir()+"/wf.conf")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !strings.Contains(out, "address=/example.com/0.0.0.0") {
		t.Fatalf("域名应写入 dnsmasq 配置，got %q", out)
	}
	if strings.Contains(out, "ipv4_addr") || strings.Contains(out, "example.com }") {
		t.Fatalf("域名不能出现在 nft 集合里，got %q", out)
	}
	joined := strings.Join(r.cmds, ";")
	if !strings.Contains(joined, "systemctl restart dnsmasq") {
		t.Fatalf("应重启 dnsmasq，cmds=%s", joined)
	}
}

// 字面 IP 走 nft，集合类型必须是 ipv4_addr，且 chain 要 drop。
func TestApplyWebfilterIPGoesToNft(t *testing.T) {
	r := &fakeRunner{}
	out, err := ApplyWebfilterTo(r, []Rule{{Domain: "203.0.113.7", Action: "block", Enabled: true}}, t.TempDir()+"/wf.conf")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !strings.Contains(out, "type ipv4_addr") || !strings.Contains(out, "203.0.113.7") {
		t.Fatalf("IP 规则应生成 nft ipv4_addr 集合，got %q", out)
	}
	if !strings.Contains(out, "ip daddr @blocked_ips drop") {
		t.Fatalf("chain 应 drop，got %q", out)
	}
	if !strings.Contains(strings.Join(r.cmds, ";"), "nft -f -") {
		t.Fatalf("应实际下发 nft，cmds=%s", strings.Join(r.cmds, ";"))
	}
}

// 混合规则：域名和 IP 各走各的通道，互不干扰。
func TestApplyWebfilterMixed(t *testing.T) {
	r := &fakeRunner{}
	out, err := ApplyWebfilterTo(r, []Rule{
		{Domain: "ads.example.com", Action: "block", Enabled: true},
		{Domain: "198.51.100.9", Action: "block", Enabled: true},
		{Domain: "skip.me", Action: "block", Enabled: false},
	}, t.TempDir()+"/wf.conf")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !strings.Contains(out, "address=/ads.example.com/0.0.0.0") {
		t.Fatalf("域名部分缺失: %q", out)
	}
	if !strings.Contains(out, "198.51.100.9") || !strings.Contains(out, "type ipv4_addr") {
		t.Fatalf("IP 部分缺失: %q", out)
	}
	if strings.Contains(out, "skip.me") {
		t.Fatalf("未启用规则不应生效: %q", out)
	}
}

// allow 的 IP 规则必须与 block 对称地下发到 nft：进入 allowed_ips 集合，
// 且在 drop 之前 accept，否则 allow 只是空转。
func TestApplyWebfilterAllowIPGoesToNft(t *testing.T) {
	r := &fakeRunner{}
	out, err := ApplyWebfilterTo(r, []Rule{
		{Domain: "203.0.113.7", Action: "block", Enabled: true},
		{Domain: "198.51.100.9", Action: "allow", Enabled: true},
	}, t.TempDir()+"/wf.conf")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !strings.Contains(out, "set allowed_ips") || !strings.Contains(out, "198.51.100.9") {
		t.Fatalf("allow IP 应进入 allowed_ips 集合，got %q", out)
	}
	if !strings.Contains(out, "ip daddr @allowed_ips accept") {
		t.Fatalf("allow IP 应生成 accept 规则，got %q", out)
	}
	if !strings.Contains(out, "ip daddr @blocked_ips drop") {
		t.Fatalf("block IP 应生成 drop 规则，got %q", out)
	}
	ai := strings.Index(out, "ip daddr @allowed_ips accept")
	di := strings.Index(out, "ip daddr @blocked_ips drop")
	if ai < 0 || di < 0 || ai > di {
		t.Fatalf("accept 必须在 drop 之前，allowed@%d blocked@%d", ai, di)
	}
	if !strings.Contains(strings.Join(r.cmds, ";"), "nft -f -") {
		t.Fatalf("应实际下发 nft，cmds=%s", strings.Join(r.cmds, ";"))
	}
}

// 只有 allow 规则时不能被当成“无规则”清空：dnsmasq 配置必须写出放行指令。
func TestApplyWebfilterAllowOnlyIsNotWiped(t *testing.T) {
	conf := t.TempDir() + "/wf.conf"
	r := &fakeRunner{}
	_, err := ApplyWebfilterTo(r, []Rule{{Domain: "good.example.org", Action: "allow", Enabled: true}}, conf)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	content, err := os.ReadFile(conf)
	if err != nil {
		t.Fatalf("read conf: %v", err)
	}
	if !strings.Contains(string(content), "server=/good.example.org/#") {
		t.Fatalf("allow-only 规则被清空或未下发: %q", content)
	}
	if strings.Contains(string(content), "无启用规则") {
		t.Fatalf("allow-only 被误判为无规则: %q", content)
	}
}
