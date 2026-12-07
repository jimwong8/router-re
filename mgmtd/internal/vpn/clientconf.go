package vpn

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

// ClientConfig 描述下发给客户端（手机/PC）的 wg-quick 配置。
//
// PrivateKey 是客户端自己的私钥，PublicKey 是本次为客户端生成的公钥；
// 对端（服务端）公钥保存在未导出的 peerPublicKey 字段里，仅用于渲染 [Peer]。
type ClientConfig struct {
	Name                string   `json:"name"`
	Address             string   `json:"address"`
	PrivateKey          string   `json:"private_key"`
	PublicKey           string   `json:"public_key"`
	DNS                 []string `json:"dns"`
	Endpoint            string   `json:"endpoint"`
	AllowedIPs          []string `json:"allowed_ips"`
	PersistentKeepalive int      `json:"persistent_keepalive"`
	MTU                 int      `json:"mtu"`

	peerPublicKey string // 服务端公钥，不参与 JSON 序列化
}

// 错误码接在现有 10480 段已用最大值（10537）之后顺序使用。
const (
	errCodeClientName = 10538
	errCodeClientAddr = 10539
	errCodeEndpoint   = 10540
	errCodeDNS        = 10541
	errCodeAllowedIP  = 10542
	errCodeKeypair    = 10543
)

var (
	clientNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,32}$`)
	hostPattern       = regexp.MustCompile(`^[A-Za-z0-9.-]+$`)
)

func codeError(code int, format string, args ...interface{}) error {
	return fmt.Errorf("vpn: [%d] %s", code, fmt.Sprintf(format, args...))
}

// NewClientPeer 为名为 name 的客户端生成一份完整的 WireGuard 客户端配置。
//
// serverPubKey 是服务端的公钥，写入渲染后的 [Peer] PublicKey。
// 客户端密钥对由 GenerateKeypair 生成，私钥只留在返回值里，不写磁盘。
func NewClientPeer(name, serverPubKey, endpoint, clientAddr string, dns []string, allowedIPs []string) (ClientConfig, error) {
	if !clientNamePattern.MatchString(name) {
		return ClientConfig{}, codeError(errCodeClientName, "invalid client name %q", name)
	}
	if _, _, err := net.ParseCIDR(clientAddr); err != nil {
		return ClientConfig{}, codeError(errCodeClientAddr, "client address %q is not a CIDR", clientAddr)
	}
	if err := validateEndpoint(endpoint); err != nil {
		return ClientConfig{}, err
	}
	for _, item := range dns {
		if net.ParseIP(item) == nil {
			return ClientConfig{}, codeError(errCodeDNS, "invalid dns %q", item)
		}
	}
	ips := allowedIPs
	if len(ips) == 0 {
		ips = []string{"0.0.0.0/0", "::/0"}
	}
	for _, item := range ips {
		if _, _, err := net.ParseCIDR(item); err != nil {
			return ClientConfig{}, codeError(errCodeAllowedIP, "invalid allowed ip %q", item)
		}
	}
	privateKey, publicKey, err := GenerateKeypair()
	if err != nil {
		return ClientConfig{}, codeError(errCodeKeypair, "generate keypair: %v", err)
	}
	return ClientConfig{
		Name:                name,
		Address:             clientAddr,
		PrivateKey:          privateKey,
		PublicKey:           publicKey,
		DNS:                 dns,
		Endpoint:            endpoint,
		AllowedIPs:          ips,
		PersistentKeepalive: 25,
		MTU:                 1420,
		peerPublicKey:       serverPubKey,
	}, nil
}

// validateEndpoint 校验 endpoint 为 host:port，host 允许域名 / IPv4 / [IPv6]。
func validateEndpoint(endpoint string) error {
	host, portStr, err := net.SplitHostPort(endpoint)
	if err != nil {
		return codeError(errCodeEndpoint, "endpoint %q must be host:port", endpoint)
	}
	if host == "" {
		return codeError(errCodeEndpoint, "endpoint %q has empty host", endpoint)
	}
	// SplitHostPort 会把 [IPv6] 的方括号去掉，这里 net.ParseIP 能识别裸 IPv6。
	if net.ParseIP(host) == nil && !hostPattern.MatchString(host) {
		return codeError(errCodeEndpoint, "endpoint host %q is not a valid domain or IP", host)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return codeError(errCodeEndpoint, "endpoint port %q out of range 1..65535", portStr)
	}
	return nil
}

// sanitizeValue 过滤值里的换行，防配置注入（渲染层二道防线）。
func sanitizeValue(v string) string {
	v = strings.ReplaceAll(v, "\n", "")
	return strings.ReplaceAll(v, "\r", "")
}

// RenderClientConfig 输出标准 wg-quick 客户端配置文本。
func RenderClientConfig(c ClientConfig) string {
	mtu := c.MTU
	if mtu == 0 {
		mtu = 1420
	}
	peerKey := c.peerPublicKey
	if peerKey == "" {
		peerKey = c.PublicKey
	}

	var b strings.Builder
	b.WriteString("[Interface]\n")
	if c.Address != "" {
		b.WriteString("Address = " + sanitizeValue(c.Address) + "\n")
	}
	if c.PrivateKey != "" {
		b.WriteString("PrivateKey = " + sanitizeValue(c.PrivateKey) + "\n")
	}
	if len(c.DNS) > 0 {
		dns := make([]string, 0, len(c.DNS))
		for _, d := range c.DNS {
			dns = append(dns, sanitizeValue(d))
		}
		b.WriteString("DNS = " + strings.Join(dns, ", ") + "\n")
	}
	b.WriteString(fmt.Sprintf("MTU = %d\n", mtu))

	b.WriteString("\n[Peer]\n")
	if peerKey != "" {
		b.WriteString("PublicKey = " + sanitizeValue(peerKey) + "\n")
	}
	if c.Endpoint != "" {
		b.WriteString("Endpoint = " + sanitizeValue(c.Endpoint) + "\n")
	}
	if len(c.AllowedIPs) > 0 {
		ips := make([]string, 0, len(c.AllowedIPs))
		for _, ip := range c.AllowedIPs {
			ips = append(ips, sanitizeValue(ip))
		}
		b.WriteString("AllowedIPs = " + strings.Join(ips, ", ") + "\n")
	}
	if c.PersistentKeepalive != 0 {
		b.WriteString(fmt.Sprintf("PersistentKeepalive = %d\n", c.PersistentKeepalive))
	}
	return b.String()
}

// ConfigAsURL 返回可交给前端二维码库的 wireguard:// 深链。
//
// 服务端不生成二维码：在 Go 侧从零实现一个可扫描的 QR 编码器需要完整的
// Reed-Solomon、掩码与版本选择逻辑，标准库没有，而引入第三方库会污染
// mgmtd 的零依赖约束。因此这里只给出稳定、可复现的文本 URL，
// 由前端用 qrcode 库渲染二维码。
func ConfigAsURL(c ClientConfig) string {
	return "wireguard://" + base64.RawURLEncoding.EncodeToString([]byte(RenderClientConfig(c)))
}

// RenderQRSVG 在当前约束下不可用，保留签名以便调用方显式降级到 ConfigAsURL。
//
// 同样的原因：没有第三方 QR 库时无法生成真正可扫描的矩阵。
func RenderQRSVG(text string, size int) ([]byte, error) {
	return nil, errors.New("qr generation requires frontend qrcode library; use ConfigAsURL")
}
