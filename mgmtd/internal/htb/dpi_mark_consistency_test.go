package htb

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/dpi"
)

// 这一组测试锁的是「应用限速」两端必须严丝合缝：DPI 打上去的 mark 与 HTB
// 的 fw 过滤器匹配的 mark 必须是同一个值，且过滤器必须带正确掩码。
//
// 历史缺陷：DPI 打裸 mark（200+i），HTB 渲染 `handle 201 fw`（无掩码 →
// iproute2 默认 mask=0xFFFFFFFF），任何带策略路由位域的包（mark=0x1000）
// 都永远匹配不上，界面显示"已下发"而实际完全不限速。

// fwFilterRe 解析渲染出来的 `handle N/M fw flowid 1:X` 行。
var fwFilterRe = regexp.MustCompile(`handle (\d+)/(0x[0-9a-fA-F]+) fw flowid 1:(\d+)`)

// tclassRe 解析 tclass 的分类行为：`handle 1: tclass matchall ... skbedit priority 1:N`。
var tclassRe = regexp.MustCompile(`handle 1: tclass .*skbedit priority 1:(\d+)`)

// dpiMarkSetRe 从 DPI 渲染的 nft 文本里取 `meta mark set <N>`。
var dpiMarkSetRe = regexp.MustCompile(`meta mark set (\d+)`)

// markedRules 返回 DPI 侧真正会打 mark 的规则（drop 规则整条 reject，不打标），
// 与 nft 输出里 `meta mark set` 的出现一一对应。
func markedRules(rules []dpi.MarkRule) []dpi.MarkRule {
	out := make([]dpi.MarkRule, 0, len(rules))
	for _, r := range rules {
		if r.Action != "drop" {
			out = append(out, r)
		}
	}
	return out
}

func dpiMarks(t *testing.T, rules []dpi.MarkRule) []int {
	t.Helper()
	text, err := dpi.RenderMarkNft(rules)
	if err != nil {
		t.Fatalf("RenderMarkNft: %v", err)
	}
	hits := dpiMarkSetRe.FindAllStringSubmatch(text, -1)
	want := markedRules(rules)
	if len(hits) != len(want) {
		t.Fatalf("DPI 打了 %d 个 mark，应打标的规则有 %d 条，数量对不上:\n%s", len(hits), len(want), text)
	}
	out := make([]int, 0, len(hits))
	for _, h := range hits {
		n, err := strconv.Atoi(h[1])
		if err != nil {
			t.Fatalf("mark %q 不是整数", h[1])
		}
		out = append(out, n)
	}
	return out
}

// classOf 从 fw filter 的匹配结果取 flowid 数值（classid 1:N 的 N）。
func classOf(m []string) int { n, _ := strconv.Atoi(m[3]); return n }

// TestAppLimitMarkEndToEnd 是核心断言：给定应用名 + mark 配置，
// DPI 打的 mark 与 HTB filter 匹配的 mark 必须是同一个值。
func TestAppLimitMarkEndToEnd(t *testing.T) {
	cases := []struct {
		name  string
		rules []dpi.MarkRule
	}{
		{
			name: "默认 mark（未配置）",
			rules: []dpi.MarkRule{
				{App: "video", Protocol: "tcp", DPorts: []int{443}, Action: "limit", RateMbit: 10},
			},
		},
		{
			name: "两条应用限速 + 中间夹一条 drop",
			rules: []dpi.MarkRule{
				{App: "video", Protocol: "tcp", DPorts: []int{443}, Action: "limit", RateMbit: 10},
				{App: "bt", Protocol: "tcp", Action: "drop"},
				{App: "cloud", Protocol: "udp", Action: "limit", RateMbit: 5},
			},
		},
		{
			name: "显式配置 mark",
			rules: []dpi.MarkRule{
				{App: "yt", Protocol: "tcp", DPorts: []int{443}, Action: "limit", Mark: 7, RateMbit: 8},
				{App: "game", Protocol: "udp", Action: "limit", Mark: 0x10, RateMbit: 2},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// 1) DPI 端：nft 实际打上去的 mark。
			got := dpiMarks(t, tc.rules)

			// 2) HTB 端：LimitRulesToHTB 生成的类（只含 limit 规则）。
			cfg := LimitRulesToHTB(tc.rules, "eth0", 100)
			script := RenderScript(cfg)

			wantLimit := 0
			for _, r := range tc.rules {
				if r.Action == "limit" {
					wantLimit++
				}
			}
			if len(cfg.Classes) != wantLimit {
				t.Fatalf("期望 %d 个限速类，实际 %d 个", wantLimit, len(cfg.Classes))
			}

			// 把 HTB 每行 fw 过滤器的 handle/mask 抽出来，按出现顺序对应类。
			fw := fwFilterRe.FindAllStringSubmatch(script, -1)
			if len(fw) != wantLimit {
				t.Fatalf("期望 %d 条 fw 过滤器，实际 %d 条:\n%s", wantLimit, len(fw), script)
			}

			limitIdx := make([]int, 0, wantLimit)
			for i, r := range tc.rules {
				if r.Action == "limit" {
					limitIdx = append(limitIdx, i)
				}
			}

			// got 是按「会打标的规则」顺序排列的，建立 原索引 → got 下标 的映射。
			gotIdx := map[int]int{}
			g := 0
			for i, r := range tc.rules {
				if r.Action == "drop" {
					continue
				}
				gotIdx[i] = g
				g++
			}

			for k, idx := range limitIdx {
				dpiMark := got[gotIdx[idx]]

				// —— 断言 A：两边是同一个值 ——
				fwMark, err := strconv.Atoi(fw[k][1])
				if err != nil {
					t.Fatalf("filter handle %q 不是整数", fw[k][1])
				}
				if dpiMark != fwMark {
					t.Fatalf("应用 %q: DPI 打的 mark=%d，HTB filter 匹配的 mark=%d —— 两边不是同一个值，限速不会生效",
						tc.rules[idx].App, dpiMark, fwMark)
				}

				// —— 断言 B：filter 表达式含正确的掩码 ——
				mv, err := strconv.ParseUint(fw[k][2][2:], 16, 32) // 去掉 "0x"，按 16 进制
				mask := int(mv)
				if err != nil {
					t.Fatalf("filter mask %q 不是整数", fw[k][2])
				}
				if mask != dpi.MarkMask {
					t.Fatalf("应用 %q: filter 掩码是 %#x，必须是 %#x（缺掩码时 iproute2 按 0xffffffff 建 fw_head，高位有别的位域就永远匹配不上）",
						tc.rules[idx].App, mask, dpi.MarkMask)
				}

				// —— 按内核语义重放匹配 ——
				//
				// 内核 cls_fw（net/sched/cls_fw.c fw_classify）对每个 filter 做
				// `skb->mark & mask == id`，命中即停。这里把本路由所有 fw 过滤器
				// 都放进同一个切片，让 DPI 实际打出的 skb->mark 去匹配，必须命中
				// 自己那条并落进自己的类；叠加策略路由的 0x1000 也一样。
				ids := make([]int, len(fw))
				masks := make([]int, len(fw))
				flows := make([]int, len(fw))
				for i := range fw {
					ids[i], _ = strconv.Atoi(fw[i][1])
					// ParseInt 返回 int64，显式转换：ids/masks 用 int 是为了让
					// 下面的按位运算与 skb->mark 的语义（32 位无符号按位与）读起来一致。
					if v, err := strconv.ParseInt(fw[i][2], 0, 32); err == nil {
						masks[i] = int(v)
					}
					flows[i], _ = strconv.Atoi(fw[i][3])
				}
				for _, extra := range []int{0, 0x1000, 0x80000} {
					skbMark := dpiMark | extra
					gotFlow := 0
					for i := range ids {
						if skbMark&masks[i] == ids[i] {
							gotFlow = flows[i]
							break
						}
					}
					if gotFlow != classOf(fw[k]) {
						t.Fatalf("应用 %q: skb->mark=%#x 落到 classid 1:%d（0=没命中），应落进自己的 1:%d",
							tc.rules[idx].App, skbMark, gotFlow, classOf(fw[k]))
					}
				}

				// 掩码必须比 32 位窄：全位匹配时，只要别的功能往 mark 高位
				// 写了东西（策略路由 0x1000/0xff0000），就会静默失配 —— 这正是
				// 「配了不限速」的根因。
				if mask == 0xffffffff {
					t.Fatalf("应用 %q: filter 用了全 32 位掩码，别的位域一进来就匹配不上", tc.rules[idx].App)
				}

				// —— 断言 C：egress 侧要能走到这个类（tclass）——
				// tc fw 在 egress 读的是 skb->priority，不是 skb->mark。
				tcHits := tclassRe.FindAllStringSubmatch(script, -1)
				if len(tcHits) != wantLimit {
					t.Fatalf("期望 %d 条 tclass 分类规则，实际 %d 条:\n%s", wantLimit, len(tcHits), script)
				}
				minor, err := strconv.Atoi(tcHits[k][1])
				if err != nil {
					t.Fatalf("tclass priority %q 不是整数", tcHits[k][1])
				}
				if minor != dpi.AppMarkMinor(dpiMark) {
					t.Fatalf("应用 %q: tclass 指向 1:%d，但 mark 的低半字是 %d",
						tc.rules[idx].App, minor, dpi.AppMarkMinor(dpiMark))
				}
			}
		})
	}
}

// TestMarkRulesForTCMatchesDPI 锁住给「策略路由式 mark」用的 tc 渲染也带掩码。
func TestMarkRulesForTCMatchesDPI(t *testing.T) {
	rules := []dpi.MarkRule{
		{App: "video", Protocol: "tcp", Action: "mark", Mark: 30},
	}
	text, err := dpi.RenderMarkNft(rules)
	if err != nil {
		t.Fatal(err)
	}
	// MarkRulesForTC 只处理 mark 动作；这里断言它跟 RenderMarkNft 同源同值。
	cmds := dpi.MarkRulesForTC(rules)
	if len(cmds) != 1 {
		t.Fatalf("期望 1 条 tc 命令，实际 %d", len(cmds))
	}
	if !strings.Contains(cmds[0], fmt.Sprintf("handle %d/%#x fw", dpi.MustMarkForApp(30, 0), dpi.MarkMask)) {
		t.Fatalf("tc 命令缺带掩码的 handle: %s", cmds[0])
	}
	if !strings.Contains(text, fmt.Sprintf("meta mark set %d", dpi.MustMarkForApp(30, 0))) {
		t.Fatalf("DPI 没打同一个值:\n%s", text)
	}
}

// TestLimitRulesToHTBKeepsConfiguredMark 保证显式 mark 不会被本地算法改写。
func TestLimitRulesToHTBKeepsConfiguredMark(t *testing.T) {
	cfg := LimitRulesToHTB([]dpi.MarkRule{
		{App: "yt", Action: "limit", Mark: 7, RateMbit: 5},
	}, "eth0", 100)
	if len(cfg.Classes) != 1 {
		t.Fatalf("期望 1 个类，得 %d", len(cfg.Classes))
	}
	if cfg.Classes[0].MatchMark != dpi.MustMarkForApp(7, 0) {
		t.Fatalf("MatchMark=%d，期望 %d", cfg.Classes[0].MatchMark, dpi.MustMarkForApp(7, 0))
	}
	if !dpi.MarkWithinMask(cfg.Classes[0].MatchMark) {
		t.Fatalf("MatchMark %#x 没落在 MarkMask 位域里", cfg.Classes[0].MatchMark)
	}
}

// TestOutOfRangeMarkIsRejected 保证"打得出、匹配不上"的 mark 在下发前被拒绝，
// 而不是渲染出一条永远不命中的 filter。
func TestOutOfRangeMarkIsRejected(t *testing.T) {
	rules := []dpi.MarkRule{
		{App: "big", Protocol: "tcp", Action: "limit", Mark: 777, RateMbit: 5},
	}
	if _, err := dpi.RenderMarkNft(rules); err == nil {
		t.Fatal("超位域的 mark 必须在渲染前报错")
	}
	cfg := LimitRulesToHTB(rules, "eth0", 100)
	script := RenderScript(cfg)
	if strings.Contains(script, " fw flowid ") {
		t.Fatalf("超位域 mark 不应生成 fw 过滤器:\n%s", script)
	}
}
