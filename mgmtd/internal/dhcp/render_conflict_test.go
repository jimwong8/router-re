package dhcp

import (
	"strings"
	"testing"
)

// 两个写入口（/dhcp/config 与 /dhcp/server）写的是同一个文件
// /etc/dnsmasq.d/router-re.conf，但历史上用了两个不同的渲染器：
//
//	Applier.Apply(DHCPConfig)   → 包级 RenderDnsmasq(Config{DHCPConfig})
//	ServerConfig.RenderDnsmasq() → 方法版，含 domain / dhcp-host / enable-ra
//
// 这个测试固定住差异：如果两者输出的字段集合仍然不同，说明"从 /dhcp/config
// 保存一次就会把静态租约清掉"这个坑还在。
func TestTwoRenderersProduceSameFile(t *testing.T) {
	server := ServerConfig{
		DHCPConfig: DHCPConfig{
			Interface:  "lan",
			RangeStart: "192.168.1.100",
			RangeEnd:   "192.168.1.200",
			Netmask:    "255.255.255.0",
			Gateway:    "192.168.1.1",
			LeaseTime:  "12h",
			DNS:        []string{"223.5.5.5"},
		},
		Domain: "office.lan",
		StaticLeases: []StaticLease{
			{MAC: "aa:bb:cc:dd:ee:ff", IP: "192.168.1.50", Hostname: "printer"},
		},
		Enabled: true,
	}

	full := server.RenderDnsmasq()
	partial := RenderDnsmasq(Config{DHCPConfig: server.DHCPConfig, Domain: server.Domain, StaticLeases: server.StaticLeases, Enabled: true})

	// 方法版包含的静态租约，包级版必须也有——否则用它保存会把这些条目清掉
	for _, want := range []string{"dhcp-host", "printer", "office.lan"} {
		if !strings.Contains(full, want) {
			t.Errorf("ServerConfig.RenderDnsmasq 缺少 %q:\n%s", want, full)
		}
		if !strings.Contains(partial, want) {
			t.Errorf("包级 RenderDnsmasq 缺少 %q（用它保存会清掉对方的配置）:\n%s", want, partial)
		}
	}

	if full != partial {
		t.Errorf("两个渲染器输出不一致：\n=== ServerConfig.RenderDnsmasq ===\n%s\n=== RenderDnsmasq(Config) ===\n%s", full, partial)
	}
}
