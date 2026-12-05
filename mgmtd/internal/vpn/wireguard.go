// Package vpn 提供 VPN（WireGuard）配置模型、密钥生成与配置渲染。
//
// 密钥对在本包内用 curve25519 直接生成，不依赖 wg 二进制；
// 配置渲染输出可直接写入 /etc/wireguard/wg0.conf 的文本。
package vpn

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/curve25519"
)

// Peer 描述一个 WireGuard 对端（隧道节点）。
type Peer struct {
	PublicKey           string   `json:"public_key"`                     // 对端公钥
	AllowedIPs          []string `json:"allowed_ips,omitempty"`          // 允许路由到该对端的网段
	Endpoint            string   `json:"endpoint,omitempty"`             // 对端地址:端口
	PersistentKeepalive int      `json:"persistent_keepalive,omitempty"` // 保活间隔（秒），0 表示不设置
}

// WireGuardConfig 描述一个完整的 WireGuard 隧道配置。
type WireGuardConfig struct {
	Interface  string `json:"interface"`       // 网卡名，如 "wg0"
	Address    string `json:"address"`         // 本端隧道地址，如 "10.0.0.1/24"
	ListenPort int    `json:"listen_port"`     // 监听端口
	PrivateKey string `json:"private_key"`     // 本端私钥
	Peers      []Peer `json:"peers,omitempty"` // 对端列表
}

// GenerateKeypair 生成一对 WireGuard 密钥（base64 文本）。
//
// 以前是 exec.Command("wg", "genkey") / ("wg", "pubkey")。这在装了
// wireguard-tools 的机器上没问题，但在容器/精简系统里直接 500：
// 「wg genkey: exec: "wg": executable file not found in $PATH」。
// 密钥生成本身只是 curve25519 的一次标量乘，不需要任何外部程序，
// 所以这里用 Go 实现，行为与 wg genkey 完全一致（同样的 clamp 规则），
// 生成的密钥可以互换使用。
func GenerateKeypair() (privateKey, publicKey string, err error) {
	priv := make([]byte, 32)
	if _, err := rand.Read(priv); err != nil {
		return "", "", fmt.Errorf("生成随机私钥失败: %w", err)
	}
	// 与 wg genkey 相同的位裁剪：低 3 位清零、最高位清零、次高位置一。
	// 不做这一步生成的密钥在数学上仍然可用，但与 wg 工具产出的密钥
	// 格式不一致，混用时容易在排查阶段产生误判。
	priv[0] &= 248
	priv[31] &= 127
	priv[31] |= 64

	pub, err := curve25519.X25519(priv, curve25519.Basepoint)
	if err != nil {
		return "", "", fmt.Errorf("推导公钥失败: %w", err)
	}
	return base64.StdEncoding.EncodeToString(priv),
		base64.StdEncoding.EncodeToString(pub), nil
}

// RenderConfig 将 WireGuardConfig 渲染为 wg0.conf 文本。
//
// 生成的配置包含：
//   - [Interface] 段：Address、ListenPort、PrivateKey
//   - [Peer] 段（每 Peer 一个）：PublicKey、AllowedIPs、Endpoint、PersistentKeepalive
func RenderConfig(cfg WireGuardConfig) string {
	var b strings.Builder

	b.WriteString("[Interface]\n")
	if cfg.Address != "" {
		b.WriteString("Address = " + cfg.Address + "\n")
	}
	if cfg.ListenPort != 0 {
		b.WriteString(fmt.Sprintf("ListenPort = %d\n", cfg.ListenPort))
	}
	if cfg.PrivateKey != "" {
		b.WriteString("PrivateKey = " + cfg.PrivateKey + "\n")
	}

	for _, p := range cfg.Peers {
		b.WriteString("\n[Peer]\n")
		if p.PublicKey != "" {
			b.WriteString("PublicKey = " + p.PublicKey + "\n")
		}
		if len(p.AllowedIPs) > 0 {
			b.WriteString("AllowedIPs = " + strings.Join(p.AllowedIPs, ", ") + "\n")
		}
		if p.Endpoint != "" {
			b.WriteString("Endpoint = " + p.Endpoint + "\n")
		}
		if p.PersistentKeepalive != 0 {
			b.WriteString(fmt.Sprintf("PersistentKeepalive = %d\n", p.PersistentKeepalive))
		}
	}

	return b.String()
}
