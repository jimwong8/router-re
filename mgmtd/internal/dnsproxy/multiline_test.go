package dnsproxy

import (
	"encoding/json"
	"strings"
	"testing"
)

func mlBase() MultiLineConfig {
	return MultiLineConfig{
		Enabled: true,
		Lines: []LineUpstream{
			{Line: "telecom", Interface: "pppoe-wan1", Servers: []string{"202.96.128.86"}, Enabled: true},
			{Line: "unicom", Interface: "pppoe-wan2", Servers: []string{"221.6.4.66", "221.6.4.67"}, Enabled: true},
		},
	}
}

func TestValidateMultiLineOK(t *testing.T) {
	if err := ValidateMultiLine(mlBase()); err != nil {
		t.Fatalf("合法配置被拒: %v", err)
	}
}

func TestValidateMultiLineErrors(t *testing.T) {
	c := mlBase()
	c.Lines = nil
	if err := ValidateMultiLine(c); err == nil {
		t.Fatal("启用但无线路应报错")
	}

	c = mlBase()
	c.Lines[1].Line = "telecom"
	if err := ValidateMultiLine(c); err == nil {
		t.Fatal("线路名重复应报错")
	}

	c = mlBase()
	c.Lines[0].Servers = []string{"abc"}
	if err := ValidateMultiLine(c); err == nil {
		t.Fatal("坏上游应报错")
	}

	c = mlBase()
	c.Lines[0].Domains = []string{"bad domain.com"}
	if err := ValidateMultiLine(c); err == nil {
		t.Fatal("含空格的域名应报错")
	}

	c = mlBase()
	c.Lines[0].Interface = "pppoe-wan1\nno-resolv"
	if err := ValidateMultiLine(c); err == nil {
		t.Fatal("接口名带换行应报错（会写出新的 dnsmasq 指令）")
	}

	c = mlBase()
	c.Lines[0].Interface = "eth0 8.8.8.8"
	if err := ValidateMultiLine(c); err == nil {
		t.Fatal("接口名带空格应报错（dnsmasq 会把它当成额外上游）")
	}

	c = mlBase()
	c.Lines[0].Line = "wan1\nserver=/evil.com/1.2.3.4"
	if err := ValidateMultiLine(c); err == nil {
		t.Fatal("线路名带换行应报错")
	}

	c = mlBase()
	c.Lines = append(c.Lines, LineUpstream{Line: "a"}, LineUpstream{Line: "b"},
		LineUpstream{Line: "c"}, LineUpstream{Line: "d"}, LineUpstream{Line: "e"},
		LineUpstream{Line: "f"}, LineUpstream{Line: "g"})
	if err := ValidateMultiLine(c); err == nil {
		t.Fatal("超过 8 条线路应报错")
	}
}

// 主配置（dnsproxy.RenderDnsmasq）已经写了不带 @ 的全局 server=<ip>，并配 no-resolv。
// 多线路片段若再出一条不带域名、不带接口的 server=<ip>，dnsmasq 就有两套全局上游
// （按域名的 server=/d/... 规则优先，其余并行查询），"默认线路"只会被稀释，
// 比现状更难排查。这条测试把"绝不出现第二条全局上游"钉死。
func TestRenderMultiLineNoSecondGlobalUpstream(t *testing.T) {
	// 绑定接口的、按域名的、以及两者都有的线路都能正常渲染
	ok := MultiLineConfig{Enabled: true, Lines: []LineUpstream{
		{Line: "wan1", Interface: "pppoe-wan1", Servers: []string{"202.96.128.86"}, Enabled: true},
		{Line: "wan2", Interface: "pppoe-wan2", Servers: []string{"221.6.4.66"}, Domains: []string{"corp.example.com"}, Enabled: true},
		{Line: "wan3", Servers: []string{"1.1.1.1"}, Domains: []string{"intra.example.com"}, Enabled: true},
	}}
	out, err := RenderMultiLine(ok)
	if err != nil {
		t.Fatalf("合法线路被拒: %v", err)
	}
	// 与主配置合并后统计"全局上游"（不带域名、不带 @）：只允许主配置那 1 条。
	mainCfg := Config{Enabled: true, Upstreams: []Upstream{{Address: "223.5.5.5", Port: 53}}, CacheSize: 150}
	combined := RenderDnsmasq(mainCfg) + out
	var bare []string
	for _, line := range strings.Split(combined, "\n") {
		if !strings.HasPrefix(line, "server=") {
			continue
		}
		v := strings.TrimPrefix(line, "server=")
		if !strings.HasPrefix(v, "/") && !strings.Contains(v, "@") {
			bare = append(bare, line)
		}
	}
	if len(bare) != 1 || bare[0] != "server=223.5.5.5#53" {
		t.Fatalf("全局上游应只有主配置的一条，实际 %v:\n%s", bare, combined)
	}

	// 无接口 + 无域名 = 无任何约束 → 必须被拒，而不是静默变成第二条全局上游
	bad := MultiLineConfig{Enabled: true, Lines: []LineUpstream{
		{Line: "wan3", Servers: []string{"1.1.1.1"}, Enabled: true},
	}}
	if _, err := RenderMultiLine(bad); err == nil {
		t.Fatal("无接口且无域名的线路应被拒绝")
	}
}

// 历史配置里的 default_line 必须能被加载（不炸、不丢线路），并且渲染结果
// 与不带该字段时完全一致——它不再影响任何输出。
func TestMultiLineLegacyDefaultLineIgnored(t *testing.T) {
	legacy := `{"enabled":true,"default_line":"telecom","lines":[
		{"line":"telecom","interface":"pppoe-wan1","servers":["202.96.128.86"],"enabled":true}]}`
	var c MultiLineConfig
	if err := json.Unmarshal([]byte(legacy), &c); err != nil {
		t.Fatalf("旧配置应能加载: %v", err)
	}
	if len(c.Lines) != 1 || c.Lines[0].Line != "telecom" {
		t.Fatalf("旧配置线路丢失: %+v", c)
	}
	out, err := RenderMultiLine(c)
	if err != nil {
		t.Fatal(err)
	}

	var plain MultiLineConfig
	if err := json.Unmarshal([]byte(`{"enabled":true,"lines":[
		{"line":"telecom","interface":"pppoe-wan1","servers":["202.96.128.86"],"enabled":true}]}`), &plain); err != nil {
		t.Fatal(err)
	}
	outPlain, _ := RenderMultiLine(plain)
	if out != outPlain {
		t.Fatalf("default_line 仍影响了渲染:\n%s\n---\n%s", out, outPlain)
	}

	// 序列化时不回写 default_line，前端不会看到一个其实无效的键
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "default_line") {
		t.Fatalf("序列化不应再输出 default_line: %s", b)
	}
}

func TestRenderMultiLineGlobal(t *testing.T) {
	c := MultiLineConfig{Enabled: true, Lines: []LineUpstream{
		{Line: "wan1", Interface: "eth0", Servers: []string{"1.1.1.1"}, Enabled: true},
	}}
	out, err := RenderMultiLine(c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "server=1.1.1.1@eth0") {
		t.Fatalf("无域名时应输出全局 server 且带接口:\n%s", out)
	}
	if !strings.Contains(out, "# router-re multi-line dns") {
		t.Fatalf("缺少头部注释:\n%s", out)
	}
	if !strings.Contains(out, "# line wan1") {
		t.Fatalf("缺少线路注释:\n%s", out)
	}
}

func TestRenderMultiLineDomains(t *testing.T) {
	// 限定域名的线路即使没绑接口也不得退化成裸全局上游：server=/a.com/ 同样有效，
	// 只是不保证从哪条线路发出。用户想要"全局兜底"就应该去主配置页配。
	c := MultiLineConfig{Enabled: true, Lines: []LineUpstream{
		{Line: "wan1", Servers: []string{"1.1.1.1"}, Domains: []string{"a.com", "*.b.com"}, Enabled: true},
	}}
	out, err := RenderMultiLine(c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "server=/a.com/1.1.1.1") {
		t.Fatalf("缺少域名上游行:\n%s", out)
	}
	if !strings.Contains(out, "server=/*.b.com/1.1.1.1") {
		t.Fatalf("通配域名应原样输出:\n%s", out)
	}
	if strings.Contains(out, "\nserver=1.1.1.1\n") {
		t.Fatalf("有域名时不应再输出全局 server:\n%s", out)
	}
	// 未绑定接口但没限定域名 → 明确拒绝，而不是静默写出一条全局上游
	c.Lines[0].Domains = nil
	if _, err := RenderMultiLine(c); err == nil {
		t.Fatal("无接口且无域名的线路应被拒绝（否则会成为第二个全局上游）")
	}
}

func TestRenderMultiLineDisabled(t *testing.T) {
	out, err := RenderMultiLine(MultiLineConfig{Enabled: false, Lines: mlBase().Lines})
	if err != nil || out != "" {
		t.Fatalf("未启用应返回空串: out=%q err=%v", out, err)
	}
}

func TestRenderMultiLineStable(t *testing.T) {
	c := mlBase()
	a, _ := RenderMultiLine(c)
	b, _ := RenderMultiLine(c)
	if a != b {
		t.Fatal("两次渲染结果应完全相同（顺序稳定）")
	}
}

func TestRenderParseRoundTrip(t *testing.T) {
	c := mlBase()
	c.Lines[0].Domains = []string{"corp.example.com", "intra.example.com"}
	out, err := RenderMultiLine(c)
	if err != nil {
		t.Fatal(err)
	}
	got, perr := ParseMultiLine(out)
	if perr != nil {
		t.Fatalf("解析自己的输出不应出错: %v", perr)
	}
	if len(got.Lines) != len(c.Lines) {
		t.Fatalf("线路数不一致: got %d want %d", len(got.Lines), len(c.Lines))
	}
	for i := range got.Lines {
		if got.Lines[i].Line != c.Lines[i].Line {
			t.Fatalf("第 %d 条线路名不一致: %s vs %s", i, got.Lines[i].Line, c.Lines[i].Line)
		}
		if got.Lines[i].Interface != c.Lines[i].Interface {
			t.Fatalf("第 %d 条接口不一致: %q vs %q", i, got.Lines[i].Interface, c.Lines[i].Interface)
		}
		if len(got.Lines[i].Domains) != len(c.Lines[i].Domains) {
			t.Fatalf("第 %d 条域名数不一致: %d vs %d", i, len(got.Lines[i].Domains), len(c.Lines[i].Domains))
		}
		// 同一上游被多个域名重复引用，解析后应去重成一份
		if len(got.Lines[i].Servers) != len(c.Lines[i].Servers) {
			t.Fatalf("第 %d 条上游数不一致: %d vs %d", i, len(got.Lines[i].Servers), len(c.Lines[i].Servers))
		}
	}
}

func TestParseMultiLineBadLine(t *testing.T) {
	text := "# router-re multi-line dns\n# line wan1\nserver=1.1.1.1\nthis is garbage\n"
	c, err := ParseMultiLine(text)
	if err == nil {
		t.Fatal("非法行应返回错误")
	}
	if len(c.Lines) != 1 {
		t.Fatalf("已解析部分应保留: %d", len(c.Lines))
	}
}
