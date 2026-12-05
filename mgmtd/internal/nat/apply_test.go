package nat

import (
	"errors"
	"strings"
	"testing"
)

// recRunner 记录调用，并可让指定的命令失败。
type recRunner struct {
	runs     []string
	inputs   []string
	failRun  bool // Run("nft","list",...) 失败
	failF    bool // RunWithInput 失败
	listOut  string
	lastList []string
}

func (r *recRunner) Run(name string, args ...string) (string, error) {
	r.runs = append(r.runs, name+" "+strings.Join(args, " "))
	r.lastList = append([]string{name}, args...)
	if r.failRun {
		return "", errors.New("list failed")
	}
	return r.listOut, nil
}

func (r *recRunner) RunWithInput(input, name string, args ...string) (string, error) {
	r.inputs = append(r.inputs, input)
	r.runs = append(r.runs, name+" "+strings.Join(args, " "))
	if r.failF {
		return "", errors.New("nft: parse error")
	}
	return "", nil
}

func sampleRules() []NATRule {
	return []NATRule{
		{Type: "masquerade", Interface: "wan0"},
		{Type: "portforward", Proto: "tcp", SrcPort: "8080", DstAddr: "192.168.1.10", DstPort: "80", ToPort: "80"},
	}
}

const listOut = `table ip router_nat {
	chain postrouting {
		type nat hook postrouting priority srcnat; policy accept;
		oifname "wan0" masquerade
	}

	chain prerouting {
		type nat hook prerouting priority dstnat; policy accept;
		tcp dport 8080 dnat to 192.168.1.10:80
	}
}
`

// delete 和 create 必须在同一份 stdin 脚本里，一次 nft -f -。
// 拆成两条命令时中间表不存在，NAT 会空窗；这里直接钉住"只调一次 nft -f -"。
func TestApplySingleAtomicScript(t *testing.T) {
	r := &recRunner{listOut: listOut}
	ok, detail := Apply(r, sampleRules())
	if !ok {
		t.Fatalf("expected ok, got detail=%s", detail)
	}
	if len(r.inputs) != 1 {
		t.Fatalf("expected exactly 1 nft -f - invocation, got %d: %v", len(r.inputs), r.runs)
	}
	script := r.inputs[0]
	di := strings.Index(script, "delete table ip router_nat")
	ci := strings.Index(script, "table ip router_nat {")
	if di < 0 || ci < 0 {
		t.Fatalf("script must contain both table declaration and delete:\n%s", script)
	}
	if di > ci {
		t.Fatalf("delete/declare order wrong (delete must come before the create block):\n%s", script)
	}
	if !strings.HasPrefix(script, "table ip router_nat\n") {
		t.Fatalf("script must declare the table first so delete works on a fresh system:\n%s", script)
	}
	// 不允许动系统的 table ip nat
	if strings.Contains(script, "delete table ip nat\n") || strings.Contains(script, "delete table inet router_nat") {
		t.Fatalf("script must only delete our own table:\n%s", script)
	}
	// 不能有独立的 nft delete 命令
	for _, argv := range r.runs {
		if strings.HasPrefix(argv, "nft delete") {
			t.Fatalf("found a separate nft delete command: %q", argv)
		}
	}
}

func TestApplyFailurePropagates(t *testing.T) {
	r := &recRunner{failF: true}
	ok, detail := Apply(r, sampleRules())
	if ok {
		t.Fatal("expected ok=false when nft -f - fails")
	}
	if !strings.Contains(detail, "parse error") {
		t.Fatalf("error detail lost: %s", detail)
	}
	if !strings.Contains(detail, "原规则仍然生效") {
		t.Fatalf("detail should say old rules are still in effect: %s", detail)
	}
	if len(r.runs) != 1 {
		t.Fatalf("must not run list after a failed apply, runs=%v", r.runs)
	}
}

func TestApplyReadBackMismatch(t *testing.T) {
	// 回读里少了一条 dnat → 必须判失败
	r := &recRunner{listOut: strings.Replace(listOut, "tcp dport 8080 dnat to 192.168.1.10:80", "", 1)}
	ok, detail := Apply(r, sampleRules())
	if ok {
		t.Fatalf("expected ok=false on read-back mismatch, detail=%s", detail)
	}
	if !strings.Contains(detail, "回读不匹配") {
		t.Fatalf("unexpected detail: %s", detail)
	}
}

func TestApplyReadBackError(t *testing.T) {
	r := &recRunner{failRun: true}
	ok, _ := Apply(r, sampleRules())
	if ok {
		t.Fatal("expected ok=false when nft list fails")
	}
}

func TestApplyEmptyRulesKeepsEmptyTable(t *testing.T) {
	r := &recRunner{listOut: `table ip router_nat {
	chain postrouting {
		type nat hook postrouting priority srcnat; policy accept;
	}
	chain prerouting {
		type nat hook prerouting priority dstnat; policy accept;
	}
}`}
	ok, detail := Apply(r, nil)
	if !ok {
		t.Fatalf("empty apply should replace table with an empty one, detail=%s", detail)
	}
	if !strings.Contains(r.inputs[0], "table ip router_nat {") {
		t.Fatalf("expected an empty table to be created:\n%s", r.inputs[0])
	}
}

func TestValidate(t *testing.T) {
	// snat/dnat 是 portforward/masquerade 的别名，老接口和测试都用过。
	// dnat 不带 dst_addr 时只能渲染成 `tcp dport 80 dnat to` —— nft 直接
	// 语法报错，整份事务被拒。所以 dnat 必须有合法目标地址。
	if err := Validate([]NATRule{{Type: "dnat", Proto: "tcp", SrcPort: "80", DstAddr: "10.0.0.5"}}); err != nil {
		t.Fatalf("dnat alias with dst_addr rejected: %v", err)
	}
	if err := Validate([]NATRule{{Type: "snat", Interface: "wan"}}); err != nil {
		t.Fatalf("snat alias rejected: %v", err)
	}
	if err := Validate([]NATRule{{Type: "dnat", Proto: "tcp", SrcPort: "80"}}); err == nil {
		t.Fatal("dnat without dst_addr renders `dnat to` (syntax error) and must be rejected")
	}
	if err := Validate([]NATRule{{Type: "portforward", Proto: "tcp", SrcPort: "80"}}); err == nil {
		t.Fatal("portforward without dst_addr must be rejected")
	}
	if err := Validate([]NATRule{{Type: "dnat", Proto: "tcp", SrcPort: "80", DstAddr: "10.0.0.5, 1.1.1.1"}}); err == nil {
		t.Fatal("dnat with a comma-list dst_addr must be rejected")
	}
	bad := []NATRule{
		{Type: "portforward", Proto: "tcp", SrcPort: "8080", DstAddr: "192.168.1.10, 1.1.1.1"},
		{Type: "portforward", Proto: "tcp", SrcPort: "8080", DstAddr: "not-an-ip"},
		{Type: "portforward", Proto: "tcp", SrcPort: "99999", DstAddr: "10.0.0.1"},
		{Type: "portforward", SrcPort: "8080", DstAddr: "10.0.0.1"},
		{Type: "masquerade", Interface: "wan0; drop"},
		{Type: "masquerade", DstAddr: "10.0.0.1"},
		{Type: "bogus"},
		{},
	}
	for i, r := range bad {
		if err := Validate([]NATRule{r}); err == nil {
			t.Errorf("bad rule %d should fail validation: %+v", i, r)
		}
	}
	good := []NATRule{
		{Type: "masquerade", Interface: "wan0"},
		{Type: "masquerade", Interface: "br-lan", Proto: "udp", SrcPort: "500"},
		{Type: "portforward", Proto: "tcp", SrcPort: "80", DstAddr: "10.0.0.5", ToPort: "8080"},
		{Type: "portforward", Proto: "udp", SrcPort: "5000-5100", DstAddr: "10.0.0.5"},
	}
	if err := Validate(good); err != nil {
		t.Fatalf("valid rules rejected: %v", err)
	}
}

func TestCountInList(t *testing.T) {
	m, d := countInList(listOut)
	if m != 1 || d != 1 {
		t.Fatalf("expected 1/1, got %d/%d", m, d)
	}
}
