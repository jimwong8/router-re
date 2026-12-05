package vpn

import (
	"encoding/base64"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/crypto/curve25519"
)

// wgAvailable 检测系统是否有 wg 命令。
func wgAvailable() bool {
	_, err := exec.LookPath("wg")
	return err == nil
}

// TestGenerateKeypairReal 仅当 wg 存在时验证真实密钥对生成：
// 公私钥都非空、私钥经 wg pubkey 重算能得到同一公钥。
func TestGenerateKeypairReal(t *testing.T) {
	if !wgAvailable() {
		t.Skip("wg command not found; skipping real keypair test")
	}
	priv, pub, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("GenerateKeypair failed: %v", err)
	}
	if priv == "" {
		t.Fatal("empty private key")
	}
	if pub == "" {
		t.Fatal("empty public key")
	}
	if priv == pub {
		t.Fatal("private key equals public key (impossible)")
	}
	// 用 wg pubkey 重算，验证公钥一致
	cmd := exec.Command("wg", "pubkey")
	cmd.Stdin = strings.NewReader(priv)
	recalc, err := cmd.Output()
	if err != nil {
		t.Fatalf("recalc pubkey failed: %v", err)
	}
	if got := strings.TrimSpace(string(recalc)); got != pub {
		t.Fatalf("derived pubkey mismatch: got %q want %q", got, pub)
	}
}

// TestGenerateKeypairShape 不依赖 wg 也能验证密钥本身的正确性。
//
// 之前的 TestGenerateKeypairReal 在缺 wg 的环境直接 Skip，于是
// 「容器里没有 wg → 生成密钥 500」这个生产故障，测试永远看不见：
// 装了 wg 的机器上测试过、部署到没装 wg 的机器就炸。
// 密钥生成现在是纯 curve25519 运算，不依赖任何外部程序，
// 所以这些断言在任何环境都必须跑。
func TestGenerateKeypairShape(t *testing.T) {
	privB64, pubB64, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("生成失败: %v", err)
	}
	priv, err := base64.StdEncoding.DecodeString(privB64)
	if err != nil {
		t.Fatalf("私钥不是合法 base64: %v", err)
	}
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil {
		t.Fatalf("公钥不是合法 base64: %v", err)
	}
	if len(priv) != 32 || len(pub) != 32 {
		t.Fatalf("密钥长度应为 32 字节，实际 priv=%d pub=%d", len(priv), len(pub))
	}
	// 与 wg genkey 相同的 clamp 规则
	if priv[0]&7 != 0 {
		t.Fatalf("私钥低 3 位未清零: %08b", priv[0])
	}
	if priv[31]&128 != 0 {
		t.Fatalf("私钥最高位未清零: %08b", priv[31])
	}
	if priv[31]&64 == 0 {
		t.Fatalf("私钥次高位未置一: %08b", priv[31])
	}
	want, err := curve25519.X25519(priv, curve25519.Basepoint)
	if err != nil {
		t.Fatalf("推导失败: %v", err)
	}
	if base64.StdEncoding.EncodeToString(want) != pubB64 {
		t.Fatal("公钥与私钥不匹配")
	}
}

// 两次生成必须不同：固定种子会让所有设备共用同一个密钥。
func TestGenerateKeypairRandom(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		priv, _, err := GenerateKeypair()
		if err != nil {
			t.Fatalf("生成失败: %v", err)
		}
		if seen[priv] {
			t.Fatalf("第 %d 次生成了重复私钥", i)
		}
		seen[priv] = true
	}
}

// TestRenderConfig 验证渲染输出包含 [Interface]/[Peer]/AllowedIPs。
func TestRenderConfig(t *testing.T) {
	cfg := WireGuardConfig{
		Interface:  "wg0",
		Address:    "10.0.0.1/24",
		ListenPort: 51820,
		PrivateKey: "SECRET_PRIVKEY",
		Peers: []Peer{
			{
				PublicKey:           "PEER_PUBKEY",
				AllowedIPs:          []string{"10.0.0.2/32", "192.168.2.0/24"},
				Endpoint:            "203.0.113.1:51820",
				PersistentKeepalive: 25,
			},
		},
	}
	out := RenderConfig(cfg)
	for _, want := range []string{
		"[Interface]", "Address = 10.0.0.1/24", "ListenPort = 51820", "PrivateKey = SECRET_PRIVKEY",
		"[Peer]", "PublicKey = PEER_PUBKEY",
		"AllowedIPs = 10.0.0.2/32, 192.168.2.0/24",
		"Endpoint = 203.0.113.1:51820", "PersistentKeepalive = 25",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
}

// TestRenderConfigEmpty 验证空配置渲染不崩且无 [Peer]。
func TestRenderConfigEmpty(t *testing.T) {
	out := RenderConfig(WireGuardConfig{})
	if !strings.Contains(out, "[Interface]") {
		t.Fatalf("empty cfg should still render [Interface]:\n%s", out)
	}
	if strings.Contains(out, "[Peer]") {
		t.Fatalf("empty cfg should not render [Peer]:\n%s", out)
	}
}
