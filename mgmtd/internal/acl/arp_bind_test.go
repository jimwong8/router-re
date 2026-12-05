package acl

import (
	"errors"
	"strings"
	"testing"
)

// arpRunner 记录每条命令，并对 `ip -j neigh show` 返回预设 JSON。
type arpRunner struct {
	calls  [][]string
	neigh  string
	delErr error // 仅对 `ip neigh del` 返回的错误
}

func (r *arpRunner) Run(name string, args ...string) (string, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	if name == "ip" && len(args) >= 3 && args[0] == "-j" && args[1] == "neigh" && args[2] == "show" {
		return r.neigh, nil
	}
	if name == "ip" && len(args) >= 2 && args[0] == "neigh" && args[1] == "del" && r.delErr != nil {
		return "", r.delErr
	}
	return "", nil
}

func (r *arpRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return r.Run(name, args...)
}

func (r *arpRunner) only() []string {
	if len(r.calls) != 1 {
		return nil
	}
	return r.calls[0]
}

// ---------- 输入校验：白名单 ----------

// 这些字段会拼进 `ip neigh` 参数。带 shell 元字符 / 空白的值必须在执行前被拒，
// 而且一旦被拒，runner 必须一条命令都没跑（证明不是“跑了才发现错误”）。
func TestArpBindRejectsInjection(t *testing.T) {
	badIface := []string{
		"eth0; touch /tmp/pwned",
		"eth0 && id",
		"eth0|id",
		"$(id)",
		"`id`",
		"eth0\nid",
		"eth0'",
		`eth0"`,
		"eth0 ",
		" eth0",
		"a b",
		"eth0> /etc/passwd",
		"",
		"vvvvvvvvvvvvvvvv", // 16 字符，超过 IFNAMSIZ 上限
		"../../etc/passwd",
		"eth0/1",
		"eth0:1", // 别名不属于真实接口
	}
	for _, name := range badIface {
		r := &arpRunner{}
		if err := Bind(r, name, "192.168.1.10", "aa:bb:cc:dd:ee:ff"); err == nil {
			t.Fatalf("非法 iface %q 通过了 Bind 校验", name)
		}
		if len(r.calls) != 0 {
			t.Fatalf("非法 iface %q 校验失败却执行了命令: %v", name, r.calls)
		}
	}

	for _, ip := range []string{
		"192.168.1.10; touch /tmp/pwned",
		"192.168.1.10 && id",
		"$(id)",
		"`id`",
		"192.168.1.10\n1.2.3.4",
		"not-an-ip",
		"192.168.1.300",
		"",
		" ",
		"::1",
		"fe80::1",
	} {
		r := &arpRunner{}
		if err := Bind(r, "eth0", ip, "aa:bb:cc:dd:ee:ff"); err == nil {
			t.Fatalf("非法 IP %q 通过了 Bind 校验", ip)
		}
		if len(r.calls) != 0 {
			t.Fatalf("非法 IP %q 校验失败却执行了命令: %v", ip, r.calls)
		}
	}

	for _, mac := range []string{
		"aa:bb:cc:dd:ee:ff; touch /tmp/pwned",
		"aa:bb:cc:dd:ee:ff\nPWNED",
		"aa:bb:cc:dd:ee",
		"zz:bb:cc:dd:ee:ff",
		"$(id)",
		"",
		"aa:bb:cc:dd:ee:ff permanent dev eth0", // 想追加参数
		"01:00:5e:00:00:01",                    // 组播
		"00:00:00:00:00:00",
	} {
		r := &arpRunner{}
		if err := Bind(r, "eth0", "192.168.1.10", mac); err == nil {
			t.Fatalf("非法 MAC %q 通过了 Bind 校验", mac)
		}
		if len(r.calls) != 0 {
			t.Fatalf("非法 MAC %q 校验失败却执行了命令: %v", mac, r.calls)
		}
	}
}

func TestValidateBindIPRejectsReserved(t *testing.T) {
	bad := []string{
		"0.0.0.0", "0.1.2.3", // 0/8
		"224.0.0.1", "239.255.255.250", // 组播
		"240.0.0.1", "255.255.255.255", // 保留 / 广播
		"127.0.0.1", "169.254.1.1", // 回环 / 链路本地
	}
	for _, ip := range bad {
		if _, err := ValidateBindIP(ip); err == nil {
			t.Fatalf("保留地址 %q 通过了校验", ip)
		}
	}
	good := []string{"192.168.1.10", "10.0.0.1", "172.16.5.4", "100.64.0.7", "8.8.8.8"}
	for _, ip := range good {
		if _, err := ValidateBindIP(ip); err != nil {
			t.Fatalf("合法地址 %q 被拒: %v", ip, err)
		}
	}
}

func TestValidateBindMACNormalizes(t *testing.T) {
	got, err := ValidateBindMAC("AA-BB-CC-DD-EE-FF")
	if err != nil {
		t.Fatalf("合法 MAC 被拒: %v", err)
	}
	if got != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("MAC 未归一化: %q", got)
	}
}

func TestValidateBindIfaceAllowsReal(t *testing.T) {
	for _, n := range []string{"eth0", "br-lan", "eth0.2", "wlan0", "wg0", "br_lan", "pppoe-wan", "veth1@if5"} {
		if err := ValidateBindIface(n); err != nil {
			t.Fatalf("合法接口名 %q 被拒: %v", n, err)
		}
	}
}

// ---------- 命令形状 ----------

func TestBindCommandShape(t *testing.T) {
	r := &arpRunner{}
	if err := Bind(r, "br-lan", "192.168.1.10", "AA:BB:CC:DD:EE:01"); err != nil {
		t.Fatalf("Bind: %v", err)
	}
	got := strings.Join(r.only(), " ")
	want := "ip neigh replace 192.168.1.10 lladdr aa:bb:cc:dd:ee:01 nud permanent dev br-lan"
	if got != want {
		t.Fatalf("命令形状不对\n got: %s\nwant: %s", got, want)
	}
}

func TestUnbindCommandShapeAndIdempotent(t *testing.T) {
	r := &arpRunner{}
	already, err := Unbind(r, "br-lan", "192.168.1.10")
	if err != nil || already {
		t.Fatalf("Unbind 正常路径失败: already=%v err=%v", already, err)
	}
	if got, want := strings.Join(r.only(), " "), "ip neigh del 192.168.1.10 dev br-lan"; got != want {
		t.Fatalf("命令形状不对\n got: %s\nwant: %s", got, want)
	}

	// 条目本来就不存在 → 幂等成功
	r2 := &arpRunner{delErr: errors.New("ip neigh del: RTNETLINK answers: No such file or address")}
	already, err = Unbind(r2, "br-lan", "192.168.1.10")
	if err != nil {
		t.Fatalf("不存在的条目应幂等成功，实际 err=%v", err)
	}
	if !already {
		t.Fatal("应标记 already=true")
	}

	// 接口不存在 → 必须上报
	r3 := &arpRunner{delErr: errors.New("ip neigh del: Cannot find device \"eth9\"")}
	if _, err := Unbind(r3, "eth9", "192.168.1.10"); err == nil {
		t.Fatal("接口不存在被吞掉了")
	}
}

// 命令里不能出现 shell 元字符（值已白名单，这里是第二道断言）。
func TestArpBindNoShellMetacharsInArgs(t *testing.T) {
	r := &arpRunner{}
	if err := Bind(r, "eth0", "192.168.1.10", "aa:bb:cc:dd:ee:01"); err != nil {
		t.Fatal(err)
	}
	for _, a := range r.calls[0] {
		if strings.ContainsAny(a, ";|&$`\n\"' ") {
			t.Fatalf("参数里出现元字符: %q", a)
		}
	}
}

// ---------- 列表 ----------

const neighFixture = `[
 {"dev":"br-lan","dst":"192.168.1.10","lladdr":"aa:bb:cc:dd:ee:10","state":["REACHABLE"]},
 {"dev":"br-lan","dst":"192.168.1.11","lladdr":"aa:bb:cc:dd:ee:11","state":["STALE"]},
 {"dev":"br-lan","dst":"192.168.1.12","lladdr":"aa:bb:cc:dd:ee:12","state":["PERMANENT"]},
 {"dev":"br-lan","dst":"192.168.1.13","state":["FAILED"]},
 {"dev":"br-lan","dst":"192.168.1.12","lladdr":"aa:bb:cc:dd:ee:12","state":["REACHABLE"]}
]`

func TestListBindingsMergesAndMarksBound(t *testing.T) {
	r := &arpRunner{neigh: neighFixture}
	rows, err := ListBindings(r)
	if err != nil {
		t.Fatalf("ListBindings: %v", err)
	}
	byIP := map[string]BindingRow{}
	for _, row := range rows {
		byIP[row.IP] = row
	}
	if len(rows) != 3 {
		t.Fatalf("应返回 3 条（FAILED 过滤、11.12 去重），实际 %d: %+v", len(rows), rows)
	}
	if !byIP["192.168.1.12"].Bound || byIP["192.168.1.12"].State != "PERMANENT" {
		t.Errorf("11.12 应标记 bound/PERMANENT: %+v", byIP["192.168.1.12"])
	}
	if byIP["192.168.1.10"].Bound || byIP["192.168.1.10"].State != "REACHABLE" {
		t.Errorf("11.10 应为 REACHABLE 未绑定: %+v", byIP["192.168.1.10"])
	}
	if byIP["192.168.1.11"].State != "STALE" {
		t.Errorf("11.11 应为 STALE: %+v", byIP["192.168.1.11"])
	}
}

func TestParseNeighBindingsKeepsPermanentWithoutMAC(t *testing.T) {
	rows, err := ParseNeighBindings(`[{"dev":"eth0","dst":"10.0.0.9","state":["PERMANENT"]}]`)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !rows[0].Bound || rows[0].State != "PERMANENT" {
		t.Fatalf("无 lladdr 的 permanent 条目应保留: %+v", rows)
	}
}

func TestParseNeighBindingsSkipsLocalAddrs(t *testing.T) {
	rows, err := ParseNeighBindings(`[
	 {"dev":"eth0","dst":"192.168.1.1","state":["NOARP"]},
	 {"dev":"eth0","dst":"192.168.1.20","lladdr":"aa:bb:cc:dd:ee:20","state":["STALE"]}]`)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].IP != "192.168.1.20" {
		t.Fatalf("本机地址 NOARP 应被跳过: %+v", rows)
	}
}

func TestListBindingsBadJSON(t *testing.T) {
	r := &arpRunner{neigh: "not json"}
	if _, err := ListBindings(r); err == nil {
		t.Fatal("坏 JSON 应返回错误")
	}
}

// ---------- 批量 ----------

func TestBindManyPerItemResult(t *testing.T) {
	r := &arpRunner{}
	items := []Binding{
		{Iface: "br-lan", IP: "192.168.1.10", MAC: "aa:bb:cc:dd:ee:10"},
		{Iface: "br-lan; id", IP: "192.168.1.11", MAC: "aa:bb:cc:dd:ee:11"},
		{Iface: "br-lan", IP: "192.168.1.12", MAC: "bad-mac"},
		{Iface: "br-lan", IP: "192.168.1.13", MAC: "aa:bb:cc:dd:ee:13"},
	}
	res := BindMany(r, items, 0)
	if len(res) != 4 {
		t.Fatalf("结果条数应等于输入条数: %d", len(res))
	}
	want := []bool{true, false, false, true}
	for i, w := range want {
		if res[i].OK != w {
			t.Errorf("第 %d 条期望 ok=%v 实际 %v (%s)", i, w, res[i].OK, res[i].Error)
		}
		if !w && res[i].Error == "" {
			t.Errorf("第 %d 条失败但没有错误信息", i)
		}
	}
	// 只有 2 条合法 → 只应执行 2 次
	if len(r.calls) != 2 {
		t.Fatalf("应只执行 2 条命令，实际 %d: %v", len(r.calls), r.calls)
	}
}

func TestBindManyRespectsMax(t *testing.T) {
	r := &arpRunner{}
	items := []Binding{
		{Iface: "eth0", IP: "192.168.1.10", MAC: "aa:bb:cc:dd:ee:10"},
		{Iface: "eth0", IP: "192.168.1.11", MAC: "aa:bb:cc:dd:ee:11"},
	}
	res := BindMany(r, items, 1)
	if res[0].OK != true || res[1].OK != false {
		t.Fatalf("超出上限的条目应失败: %+v", res)
	}
	if len(r.calls) != 1 {
		t.Fatalf("超限条目不应执行命令: %v", r.calls)
	}
}

func TestUnbindManyPerItemResult(t *testing.T) {
	r := &arpRunner{}
	items := []Binding{
		{Iface: "eth0", IP: "192.168.1.10"},
		{Iface: "eth0", IP: "192.168.1.300"},
	}
	res := UnbindMany(r, items, 0)
	if !res[0].OK || res[1].OK {
		t.Fatalf("解绑结果不对: %+v", res)
	}
}
