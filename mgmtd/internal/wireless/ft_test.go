package wireless

import (
	"encoding/json"
	"strings"
	"testing"
)

// 802.11r 快速漫游渲染测试
func TestRenderHostapdFT(t *testing.T) {
	// 测试启用 FT 时的渲染
	ssid := SSID{
		Name:                  "RoamingNet",
		Security:              "wpa2",
		Password:             "secret12345",
		FtEnabled:             true,
		MobilityDomain:       "01020304",
		FtReassociationTimeout: 50,
	}

	hostapd := RenderHostapd(ssid)

	if !strings.Contains(hostapd, "ieee80211r=1") {
		t.Error("FT 模式下应包含 ieee80211r=1")
	}
	if !strings.Contains(hostapd, "mobility_domain=01020304") {
		t.Error("FT 模式下应包含 mobility_domain")
	}
	if !strings.Contains(hostapd, "ft_reassociation_timeout=50") {
		t.Error("FT 模式下应包含 ft_reassociation_timeout")
	}
}

func TestRenderHostapdFTNoTimeout(t *testing.T) {
	// 测试启用 FT 但不设置超时时间
	ssid := SSID{
		Name:                  "RoamingNet",
		Security:              "wpa2",
		Password:             "secret12345",
		FtEnabled:             true,
		MobilityDomain:       "ABCDEF12",
		FtReassociationTimeout: 0, // 0 时不写入
	}

	hostapd := RenderHostapd(ssid)

	if !strings.Contains(hostapd, "ieee80211r=1") {
		t.Error("FT 模式下应包含 ieee80211r=1")
	}
	if !strings.Contains(hostapd, "mobility_domain=ABCDEF12") {
		t.Error("FT 模式下应包含 mobility_domain")
	}
	if strings.Contains(hostapd, "ft_reassociation_timeout") {
		t.Error("ft_reassociation_timeout=0 时不应写入配置")
	}
}

func TestValidateFTValid(t *testing.T) {
	// 有效的 FT 配置
	ssid := SSID{
		Name:                  "RoamingNet",
		Security:              "wpa2",
		Password:             "secret12345",
		FtEnabled:             true,
		MobilityDomain:       "01020304",
		FtReassociationTimeout: 100,
	}

	if err := Validate(ssid); err != nil {
		t.Errorf("有效的 FT 配置应通过校验: %v", err)
	}
}

func TestValidateFTNoMobilityDomain(t *testing.T) {
	// 启用 FT 但没有 mobility_domain
	ssid := SSID{
		Name:      "RoamingNet",
		Security:  "wpa2",
		Password:  "secret12345",
		FtEnabled: true,
	}

	err := Validate(ssid)
	if err == nil {
		t.Error("启用 ft_enabled 但缺少 mobility_domain 应该返回错误")
	}
	if !strings.Contains(err.Error(), "mobility_domain 不能为空") {
		t.Errorf("错误消息应指明 mobility_domain 不能为空: %v", err)
	}
}

func TestValidateFTInvalidMobilityDomainLen(t *testing.T) {
	// 无效的 mobility_domain 长度（6 位）
	ssid := SSID{
		Name:            "RoamingNet",
		Security:       "wpa2",
		Password:       "secret12345",
		FtEnabled:       true,
		MobilityDomain: "0102AB", // 6 位，不是8位
	}

	err := Validate(ssid)
	if err == nil {
		t.Error("6 位 mobility_domain 应该返回错误（需要8位）")
	}
	if !strings.Contains(err.Error(), "4 位") && !strings.Contains(err.Error(), "8 位") && !strings.Contains(err.Error(), "8") {
		t.Errorf("错误消息应指明需要4位: %v", err)
	}
}

func TestValidateFTInvalidMobilityDomainChars(t *testing.T) {
	// 无效的 mobility_domain 字符（包含 G）
	ssid := SSID{
		Name:            "RoamingNet",
		Security:       "wpa2",
		Password:       "secret12345",
		FtEnabled:       true,
		MobilityDomain: "0102030G", // 包含 G
	}

	err := Validate(ssid)
	if err == nil {
		t.Error("包含非十六进制字符的 mobility_domain 应该返回错误")
	}
	if !strings.Contains(err.Error(), "十六进制") {
		t.Errorf("错误消息应指明十六进制: %v", err)
	}
}

func TestValidateFTNegativeTimeout(t *testing.T) {
	// 负数的超时时间
	ssid := SSID{
		Name:                  "RoamingNet",
		Security:              "wpa2",
		FtEnabled:             true,
		MobilityDomain:       "01020304",
		FtReassociationTimeout: -1,
	}

	if err := Validate(ssid); err == nil {
		t.Error("负数的 ft_reassociation_timeout 应该返回错误")
	}
}

func TestSSIDFTJSONTags(t *testing.T) {
	// JSON 字段测试
	ssid := SSID{
		Name:                  "RoamingNet",
		Security:              "wpa2",
		FtEnabled:             true,
		MobilityDomain:       "01020304",
		FtReassociationTimeout: 100,
	}

	data, err := json.Marshal(ssid)
	if err != nil {
		t.Fatalf("JSON 序列化失败: %v", err)
	}

	s := string(data)
	// 检查 ft_enabled 是否在 JSON 中
	if !strings.Contains(s, `"ft_enabled":true`) {
		t.Errorf("JSON 应包含 ft_enabled: %s", s)
	}
	if !strings.Contains(s, `"mobility_domain":"01020304"`) {
		t.Errorf("JSON 应包含 mobility_domain: %s", s)
	}
}