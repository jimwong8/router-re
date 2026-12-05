// ikuaiimport 读取 iKuai 配置备份，输出可迁移的配置方案。
//
//	iKuai 后台「系统设置 → 备份/恢复」导出的文件（config3721.conf 或
//	config_db.conf）是 SQLite 的裸 dump 文本，直接喂给这个工具即可。
//
// 用法：
//
//	ikuaiimport -file /path/to/config_db.conf          # 人读格式
//	ikuaiimport -file /path/to/config_db.conf -json    # 机器读
//
// 这个工具**只读不写**：输出的是"我们读到了什么、准备怎么映射、哪些没读明白"。
// 迁移一个路由器意味着整网段的设备要重新拿 IP，地址池或网关错一位就是断网，
// 所以最后一步必须由人确认后再落地，不做"一键迁移"。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/ikuaiimport"
)

func main() {
	var (
		file    = flag.String("file", "", "iKuai 配置备份文件（config3721.conf / config_db.conf）")
		asJSON  = flag.Bool("json", false, "输出 JSON（供脚本消费）")
		verbose = flag.Bool("v", false, "列出被跳过的每一行的完整原因")
	)
	flag.Parse()

	if *file == "" {
		fmt.Fprintln(os.Stderr, "缺少 -file。用法：ikuaiimport -file /path/to/config_db.conf")
		os.Exit(2)
	}

	f, err := os.Open(*file)
	if err != nil {
		fmt.Fprintf(os.Stderr, "打开 %s 失败：%v\n", *file, err)
		os.Exit(1)
	}
	defer f.Close()

	d, err := ikuaiimport.Parse(f)
	if err != nil {
		fmt.Fprintf(os.Stderr, "解析失败：%v\n", err)
		os.Exit(1)
	}

	plan := ikuaiimport.BuildPlan(d)

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(plan); err != nil {
			fmt.Fprintf(os.Stderr, "输出 JSON 失败：%v\n", err)
			os.Exit(1)
		}
		return
	}

	printHuman(plan, *verbose)
}

func printHuman(p *ikuaiimport.Plan, verbose bool) {
	// ---- 概况 ----
	fmt.Println("== 读取概况")
	if p.Source.Total == 0 {
		fmt.Println("  文件里没有任何数据行。")
		fmt.Println("  如果是固件自带的默认模板（只有 CREATE TABLE 没有 INSERT），")
		fmt.Println("  那是正常的——真正的配置要从你的 iKuai 设备上导出。")
	} else {
		fmt.Printf("  共 %d 行，涉及 %d 张表\n", p.Source.Total, len(p.Source.Tables))
		known := map[string]bool{}
		for _, t := range p.KnownTables {
			known[t] = true
		}
		for _, t := range []string{"dhcp_server", "dhcp_static", "nat_rule"} {
			n := p.Source.Tables[t]
			switch {
			case !known[t]:
				fmt.Printf("  %-14s 备份里没有这张表（可能是版本差异）\n", t)
			case n == 0:
				fmt.Printf("  %-14s 有表结构但 0 行（设备上确实没配）\n", t)
			default:
				fmt.Printf("  %-14s %d 行\n", t, n)
			}
		}
	}

	// ---- DHCP 服务 ----
	fmt.Println("\n== DHCP 服务")
	if len(p.DHCPServers) == 0 {
		fmt.Println("  （无）")
	}
	for _, d := range p.DHCPServers {
		fmt.Printf("  [id=%d] %s  %s - %s\n", d.SourceID, d.Interface, d.RangeStart, d.RangeEnd)
		fmt.Printf("         掩码 %s  网关 %s  租期 %s  %s\n",
			orDash(d.Netmask), orDash(d.Gateway), orDash(d.LeaseTime), enabledText(d.Enabled))
		if len(d.DNS) > 0 {
			fmt.Printf("         DNS %s\n", strings.Join(d.DNS, ", "))
		}
		if d.Domain != "" {
			fmt.Printf("         域名 %s\n", d.Domain)
		}
		if d.Comment != "" {
			fmt.Printf("         备注 %s\n", d.Comment)
		}
	}

	// ---- 静态绑定 ----
	fmt.Println("\n== 静态绑定（DHCP 固定分配）")
	if len(p.StaticLeases) == 0 {
		fmt.Println("  （无）")
	}
	for _, s := range p.StaticLeases {
		fmt.Printf("  %-18s → %-16s %s  %s %s\n",
			s.MAC, s.IP, orDash(s.Hostname), s.Interface, enabledText(s.Enabled))
	}

	// ---- 端口映射 ----
	fmt.Println("\n== 端口映射")
	if len(p.PortForwards) == 0 {
		fmt.Println("  （无）")
	}
	for _, f := range p.PortForwards {
		fmt.Printf("  %s %d → %s:%d  %s %s\n",
			strings.ToUpper(f.Protocol), f.External, f.Internal, f.InternalP,
			enabledText(f.Enabled), f.Comment)
	}

	// ---- 警告 ----
	if len(p.Warnings) > 0 {
		fmt.Printf("\n== 需要注意（%d 条）\n", len(p.Warnings))
		for _, w := range p.Warnings {
			fmt.Printf("  ! %s\n", w)
		}
	}

	// ---- 跳过 ----
	if len(p.Skipped) > 0 {
		fmt.Printf("\n== 未导入（%d 项）\n", len(p.Skipped))
		shown := 0
		for _, s := range p.Skipped {
			if !verbose && shown >= 10 {
				fmt.Printf("  ... 还有 %d 项，加 -v 看全部\n", len(p.Skipped)-shown)
				break
			}
			fmt.Printf("  %s id=%d: %s\n", s.Table, s.ID, s.Reason)
			shown++
		}
	}

	fmt.Println("\n== 说明")
	fmt.Println("  本工具只读，未修改任何配置。")
	fmt.Println("  地址池/网关/接口名请对着本机实际情况核对后再录入：")
	fmt.Println("  接口名 lan1/lan2 在原设备上对应哪个物理口，需要通过端口连接情况确认。")
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func enabledText(b bool) string {
	if b {
		return "启用"
	}
	return "停用"
}
