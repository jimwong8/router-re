package firewall

import (
	"os/exec"
	"strings"
	"testing"
)

// 真实内核验证：这是「失败时旧表保留」唯一的实现级证据。
//
// 假 nftRunner 只能证明我们「发了什么」，证明不了 nft 拿到这份脚本之后内核
// 实际变成什么样。这条测试用独立表 routersbx（绝不碰生产 router 表）：
//
//  1. 预置旧规则（dport 22），确认在内核里；
//  2. 下发一份同一事务里 delete 在前、后面一条**内核必然拒绝**的脚本
//     （dport 99999），确认 nft 退出非零；
//  3. 回读：旧规则仍在，没有半成品。
//
// 无 nft 或没有写权限时 skip（并把真实原因打出来，不要假装通过）。
func TestAtomicApplyKeepsOldRulesOnFailureRealNft(t *testing.T) {
	if _, err := exec.LookPath("nft"); err != nil {
		t.Skip("nft 未安装")
	}
	probe := "table inet routersbx\ndelete table inet routersbx\ntable inet routersbx {\n  chain input {\n    type filter hook input priority 0; policy accept;\n  }\n}\n"
	if err := runNftRaw([]string{"-f", "-"}, probe); err != nil {
		t.Skipf("nft 需要 root/写权限（或 netlink 不可用），跳过真实内核测试: %v", err)
	}
	t.Cleanup(func() { _ = runNftRaw([]string{"delete", "table", "inet", "routersbx"}, "") })

	seed := "table inet routersbx\ndelete table inet routersbx\n" +
		"table inet routersbx {\n  chain input {\n    type filter hook input priority 0; policy accept;\n    tcp dport 22 accept\n  }\n}\n"
	if err := runNftRaw([]string{"-f", "-"}, seed); err != nil {
		t.Fatalf("预置旧规则失败: %v", err)
	}
	before, err := nftListRaw("routersbx")
	if err != nil {
		t.Skipf("回读内核状态失败: %v", err)
	}
	if !strings.Contains(before, "tcp dport 22 accept") {
		t.Fatalf("预置后内核里没有旧规则:\n%s", before)
	}

	// 同一事务：delete 在前，后面一条内核必然拒绝（端口超出 1-65535）。
	bad := "table inet routersbx\ndelete table inet routersbx\n" +
		"table inet routersbx {\n  chain input {\n    type filter hook input priority 0; policy accept;\n    tcp dport 99999 accept\n  }\n}\n"
	if err := runNftRaw([]string{"-f", "-"}, bad); err == nil {
		t.Fatal("非法端口 99999 竟然下发成功，测试前提不成立")
	}

	after, err := nftListRaw("routersbx")
	if err != nil {
		t.Fatalf("失败事务后表不见了（旧规则随 delete 一起丢了）: %v", err)
	}
	if !strings.Contains(after, "tcp dport 22 accept") {
		t.Fatalf("失败事务后旧规则丢失，内核实际:\n%s", after)
	}
	if strings.Contains(after, "99999") {
		t.Fatalf("失败事务留下半成品规则:\n%s", after)
	}
}

// 同一条链、同一份脚本的成功路径：替换生效且不产生重复规则
// （验证首行 table 声明不会让 delete 把新表也删掉）。
func TestAtomicApplyReplacesWithoutDuplicatesRealNft(t *testing.T) {
	if _, err := exec.LookPath("nft"); err != nil {
		t.Skip("nft 未安装")
	}
	script := func(port string) string {
		return "table inet routersbx\ndelete table inet routersbx\n" +
			"table inet routersbx {\n  chain input {\n    type filter hook input priority 0; policy accept;\n" +
			"    tcp dport " + port + " accept\n  }\n}\n"
	}
	if err := runNftRaw([]string{"-f", "-"}, script("22")); err != nil {
		t.Skipf("nft 需要 root/写权限，跳过: %v", err)
	}
	t.Cleanup(func() { _ = runNftRaw([]string{"delete", "table", "inet", "routersbx"}, "") })

	if err := runNftRaw([]string{"-f", "-"}, script("8080")); err != nil {
		t.Fatalf("第二次下发失败: %v", err)
	}
	out, err := nftListRaw("routersbx")
	if err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	if n := strings.Count(out, "tcp dport"); n != 1 {
		t.Fatalf("替换后应恰好 1 条规则，实际 %d 条:\n%s", n, out)
	}
	if !strings.Contains(out, "tcp dport 8080 accept") || strings.Contains(out, "tcp dport 22 ") {
		t.Fatalf("新规则未生效或旧规则残留:\n%s", out)
	}
}

// runNftRaw 走 runNft 的真实实现（含 sudo -n 兜底），但绕过 nftRunner，
// 避免别的测试改动间接层后互相干扰。
func runNftRaw(args []string, stdin string) error { return runNft(args, stdin) }

func nftListRaw(table string) (string, error) {
	bin := nftBin()
	cmd := exec.Command(bin, "list", "table", "inet", table)
	out, err := cmd.CombinedOutput()
	if err != nil {
		// 权限兜底：与 runNft 同策略。
		if sudoBin, e := exec.LookPath("sudo"); e == nil {
			cmd2 := exec.Command(sudoBin, "-n", bin, "list", "table", "inet", table)
			out2, err2 := cmd2.CombinedOutput()
			if err2 == nil {
				return string(out2), nil
			}
		}
		return string(out), err
	}
	return string(out), nil
}
