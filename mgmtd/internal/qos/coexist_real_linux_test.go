package qos

// 真机共存验证：在 netns 里用 iproute2 真正跑一遍「先应用限速、再终端限速」，
// 断言两边的类都在。这是把 RenderClientTcCommands 的抽象结论钉在内核上。
//
// 需要 root（建 netns/veth + tc），所以默认 SKIP：
//   sudo MGM_ALLOW_REAL_APPLY=1 go test ./internal/qos/ -run TestRealKernel -v
//
// 绝不碰宿主机接口：所有操作都在一个临时 netns + 临时 veth 里完成，
// 用完连 netns 一起删。

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/htb"
)

const realNS = "qoscoexist"

// nsRunner 把所有 tc/ip 命令前缀上 `ip netns exec <ns>`。
type nsRunner struct{ ns string }

func (r nsRunner) Run(name string, args ...string) (string, error) {
	return runInNS(r.ns, name, args...)
}

func (r nsRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return r.Run(name, args...)
}

func runInNS(ns, name string, args ...string) (string, error) {
	argv := append([]string{"netns", "exec", ns, name}, args...)
	out, err := exec.Command("ip", argv...).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func sh(t *testing.T, argv ...string) {
	t.Helper()
	if out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput(); err != nil {
		t.Fatalf("%v failed: %v\n%s", argv, err, out)
	}
}

// classIDsOn 读 netns 内某接口上实际存在的类号。
func classIDsOn(t *testing.T, ns, dev string) map[int]bool {
	t.Helper()
	out, err := runInNS(ns, "tc", "class", "show", "dev", dev)
	if err != nil {
		t.Fatalf("tc class show: %v", err)
	}
	got := map[int]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] != "class" {
			continue
		}
		for _, tok := range f[2:] {
			if !strings.HasPrefix(tok, "1:") {
				continue
			}
			if id, err := strconv.Atoi(strings.TrimPrefix(tok, "1:")); err == nil {
				got[id] = true
			}
			break
		}
	}
	return got
}

func TestRealKernelCoexist(t *testing.T) {
	if os.Getenv("MGM_ALLOW_REAL_APPLY") != "1" {
		t.Skip("destructive: set MGM_ALLOW_REAL_APPLY=1 (as root) to run against a real kernel")
	}
	if os.Geteuid() != 0 {
		t.Skip("需要 root 才能建 netns / 下发 tc")
	}
	const dev = "vp0"

	// 清理可能残留的 netns，再建一个干净的。
	exec.Command("ip", "netns", "del", realNS).Run()
	sh(t, "ip", "netns", "add", realNS)
	t.Cleanup(func() { exec.Command("ip", "netns", "del", realNS).Run() })
	// veth 的 peer 必须分两次建：先建整对，再把 vp0 那一端挪进 netns
	// （`ip link add ... netns` 会把对端留在当前 netns，且名字对不上）。
	sh(t, "ip", "link", "add", dev, "type", "veth", "peer", "name", "qoshost0")
	sh(t, "ip", "link", "set", dev, "netns", realNS)
	sh(t, "ip", "netns", "exec", realNS, "ip", "link", "set", "lo", "up")
	sh(t, "ip", "netns", "exec", realNS, "ip", "link", "set", dev, "up")

	r := nsRunner{ns: realNS}

	// 第 1 轮：应用限速（真实 RenderScript，含 u32 + fw 两类过滤器）。
	appCfg := htb.Config{
		Iface:        dev,
		RootRateMbit: 1000,
		Enabled:      true,
		Classes: []htb.Class{
			{Name: "bt", RateMbit: 10, CeilMbit: 50, Priority: 2, MatchPorts: []int{6881}, MatchMark: 0x200c8},
			{Name: "video", RateMbit: 20, CeilMbit: 80, Priority: 3, MatchMark: 0x200c9},
		},
	}
	if ok, detail := htb.Apply(r, appCfg); !ok {
		t.Fatalf("应用限速下发失败: %s", detail)
	}
	got := classIDsOn(t, realNS, dev)
	if !got[200] || !got[201] {
		t.Fatalf("应用限速类没建成: %v", keysOfInt(got))
	}

	// 第 2 轮：终端限速（真实 ApplyClientLimits 的 tc 阶段）。
	limits := []ClientLimit{
		{Selector: "ip:192.168.1.10", DownloadKbps: 2000},
		{Selector: "ip:192.168.1.11", DownloadKbps: 3000},
	}
	if _, _, err := htb.EnsureRootQdisc(r, dev, clientRootMbit(limits)); err != nil {
		t.Fatalf("EnsureRootQdisc (client): %v", err)
	}
	if err := RemoveClientClasses(r, dev); err != nil {
		t.Fatalf("RemoveClientClasses: %v", err)
	}
	cmds, err := RenderClientTcCommands(limits, dev)
	if err != nil {
		t.Fatalf("RenderClientTcCommands: %v", err)
	}
	for _, cmd := range cmds {
		f := strings.Fields(cmd)
		if _, err := r.Run(f[0], f[1:]...); err != nil {
			t.Fatalf("执行 %q 失败: %v", cmd, err)
		}
	}

	got = classIDsOn(t, realNS, dev)
	t.Logf("终端限速之后的类集合: %v", keysOfInt(got))
	// ← 核心断言：终端限速下发后，应用的 1:200/1:201 仍然在内核里。
	for _, id := range []int{200, 201} {
		if !got[id] {
			t.Fatalf("终端限速下发后，应用限速的类 1:%d 消失了（现存 %v）", id, keysOfInt(got))
		}
	}
	for _, id := range []int{2, 3} {
		if !got[id] {
			t.Fatalf("终端限速的类 1:%d 没建成（现存 %v）", id, keysOfInt(got))
		}
	}
	out, _ := r.Run("tc", "qdisc", "show", "dev", dev)
	if !strings.Contains(out, "qdisc htb 1: root") {
		t.Fatalf("根 qdisc 不是 1: htb:\n%s", out)
	}

	// 第 3 轮：重新应用应用限速（覆盖旧规则、含 u32 与 fw 精确删除路径）。
	appCfg.Classes[0].MatchPorts = []int{6881, 51413}
	if ok, detail := htb.Apply(r, appCfg); !ok {
		t.Fatalf("第二次应用限速失败（filter 删除/重建路径）: %s", detail)
	}
	got = classIDsOn(t, realNS, dev)
	for _, id := range []int{200, 201, 2, 3} {
		if !got[id] {
			t.Fatalf("重新应用限速后类 1:%d 消失（现存 %v）", id, keysOfInt(got))
		}
	}

	// 第 4 轮：删终端限速，应用限速仍在。
	if err := RemoveClientClasses(r, dev); err != nil {
		t.Fatalf("RemoveClientClasses (delete): %v", err)
	}
	got = classIDsOn(t, realNS, dev)
	for _, id := range []int{200, 201} {
		if !got[id] {
			t.Fatalf("撤销终端限速后，应用限速的类 1:%d 消失了（现存 %v）", id, keysOfInt(got))
		}
	}
	for _, id := range []int{2, 3} {
		if got[id] {
			t.Fatalf("撤销终端限速后，类 1:%d 仍在（现存 %v）", id, keysOfInt(got))
		}
	}
}

func keysOfInt(m map[int]bool) []int {
	out := []int{}
	for k := range m {
		out = append(out, k)
	}
	return out
}

var _ execx.Runner = nsRunner{}
