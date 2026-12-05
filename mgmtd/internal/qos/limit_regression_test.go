package qos

import (
	"strings"
	"testing"
)

// 回归：ingress qdisc 若用 add，接口上已有 ffff: 时 tc 报 File exists，
// 使整个 Apply 在第一条就失败；多接口时形成"前面改了后面没改"的半下发。
// ingress qdisc 与 htb root 不同，它支持 replace。
func TestRenderTcCommandsIngressUsesReplace(t *testing.T) {
	cmds := RenderTcCommands([]RateLimit{{
		Interface: "eth0", RateMbps: 10, BurstKB: 64, Direction: "ingress",
	}})
	joined := strings.Join(cmds, "\n")
	if strings.Contains(joined, "qdisc add dev eth0 handle ffff:") {
		t.Fatalf("ingress qdisc 仍用 add，重复下发会失败: %s", joined)
	}
	if !strings.Contains(joined, "tc qdisc replace dev eth0 handle ffff: ingress") {
		t.Fatalf("ingress qdisc 应用 replace: %s", joined)
	}
	// filter 同样需要幂等：replace 或先 del 再 add 都可以。
	if !strings.Contains(joined, "parent ffff:") || !strings.Contains(joined, "police rate") {
		t.Fatalf("ingress police filter 丢失: %s", joined)
	}
	if strings.Contains(joined, "tc filter add dev eth0 parent ffff:") {
		t.Fatalf("filter add 重复下发会失败，应改 replace: %s", joined)
	}
}

// 回归：BurstKB=0 会渲染 burst 0kb，tc 报 Illegal burst 或限成极低吞吐。
// Validate 必须拒绝，不能让无效配置进到 Apply。
func TestValidateRejectsZeroBurst(t *testing.T) {
	for _, burst := range []int{0, -1} {
		err := Validate([]RateLimit{{
			Interface: "eth0", RateMbps: 100, BurstKB: burst, Direction: "egress",
		}})
		if err == nil {
			t.Errorf("BurstKB=%d 应被 Validate 拒绝", burst)
		}
	}
}

// 回归：RenderNftLimit 把 Mbit/s 渲染成 mbytes/second（差 8 倍），
// chain 缺 hook 声明也没有匹配动作，nft 语法非法。虽仅供 API 预览，
// 也不能把错误数值和非法规则展示给运维。
func TestRenderNftLimitUsesMbitAndValidSyntax(t *testing.T) {
	out := RenderNftLimit([]RateLimit{{
		Interface: "eth0", RateMbps: 50, BurstKB: 256, Direction: "egress",
	}})
	if strings.Contains(out, "mbytes/second") {
		t.Fatalf("Mbit/s 被错渲染成 mbytes/second（差 8 倍）: %s", out)
	}
	if !strings.Contains(out, "limit rate over 50 mbit/second drop") {
		t.Fatalf("limit 语句应为 'rate over N mbit/second drop': %s", out)
	}
	if !strings.Contains(out, "type filter hook output priority 0; policy accept;") {
		t.Fatalf("output chain 缺合法 hook/policy 声明: %s", out)
	}
	if !strings.Contains(out, "type filter hook input priority 0; policy accept;") {
		t.Fatalf("input chain 缺合法 hook/policy 声明: %s", out)
	}
}
