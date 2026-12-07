package wireless

import (
	"testing"
)

// 实际 iw dev scan dump 输出样例
const sampleIWSample = `BSS 00:11:22:33:44:55 (on wlan0)
	SSID: MyNetwork
	capabilities: 0x1831 (18513) 
	wowlan:
	signal: -45 dBm
	channel: 6 (2437 MHz)
	...
	HT operation:
		secondary_channel: 1
	WPA2:
		PSK: password123

BSS aa:bb:cc:dd:ee:ff (on wlan0)
	SSID: GuestNetwork
	capabilities: 0x1831 (18513) 
	signal: -65 dBm
	channel: 11 (2462 MHz)
	...
	RSN:
		PSK: guestpass

BSS 11:22:33:44:55:66 (on wlan0)
	SSID: FTMobilityNet
	signal: -55 dBm
	channel: 36
	capabilities: 0x1831 
	mobility_domain: 01020304
	ft_reassociation_timeout: 100
	ieee80211r: 1
	WPA2:
		PSK: secret1234
`

// 802.11r 扫描样例（包含 mobility_domain）
const sampleFTSample = `BSS 22:33:44:55:66:77 (on wlan0)
	SSID: FastRoamingNet
	signal: -40 dBm
	channel: 1
	capabilities: 0x1831 
	mobility_domain: abc12345
	ft_reassociation_timeout: 50
	ieee80211r: 1
	WPA2:
		PSK: testpass123
`

func TestParseScanOutput(t *testing.T) {
	aps := ParseScanOutput(sampleIWSample)
	
	if len(aps) != 3 {
		t.Fatalf("期望 3 个 AP，实际 %d 个", len(aps))
	}
	
	// 按信号排序（-45 > -55 > -65）
	expectedOrder := []string{"MyNetwork", "FTMobilityNet", "GuestNetwork"}
	for i, expectedSSID := range expectedOrder {
		if aps[i].SSID != expectedSSID {
			t.Errorf("排序错误：位置 %d 期望 SSID=%s，实际=%s", i, expectedSSID, aps[i].SSID)
		}
	}
}

func TestParseScanOutputWithFT(t *testing.T) {
	aps := ParseScanOutput(sampleFTSample)
	
	if len(aps) != 1 {
		t.Fatalf("期望 1 个 AP，实际 %d 个", len(aps))
	}
	
	ap := aps[0]
	if ap.SSID != "FastRoamingNet" {
		t.Errorf("SSID 错误：期望 FastRoamingNet，实际 %s", ap.SSID)
	}
	
	if !ap.FtEnabled {
		t.Error("FtEnabled 应该为 true")
	}
	
	if ap.MobilityDomain != "abc12345" {
		t.Errorf("MobilityDomain 错误：期望 abc12345，实际 %s", ap.MobilityDomain)
	}
	
	if ap.FtReassociationTimeout != 50 {
		t.Errorf("FtReassociationTimeout 错误：期望 50，实际 %d", ap.FtReassociationTimeout)
	}
}

func TestParseScanOutputEmpty(t *testing.T) {
	aps := ParseScanOutput("")
	if len(aps) != 0 {
		t.Errorf("空输入应返回空列表，实际 %d 个", len(aps))
	}
}

func TestParseScanOutputNoResults(t *testing.T) {
	// 测试没有有效 BSS 的输出（如 iw 未安装或无无线设备）
	aps := ParseScanOutput("Some random output without BSS blocks")
	if len(aps) != 0 {
		t.Errorf("无效输入应返回空列表，实际 %d 个", len(aps))
	}
}

func TestParseScanOutputOpenNetwork(t *testing.T) {
	output := `BSS 33:44:55:66:77:88 (on wlan0)
	SSID: OpenNetwork
	signal: -30 dBm
	channel: 1
`
	aps := ParseScanOutput(output)
	
	if len(aps) != 1 {
		t.Fatalf("期望 1 个 AP，实际 %d 个", len(aps))
	}
	
	if aps[0].Encryption != "open" {
		t.Errorf("开放网络加密错误：期望 open，实际 %s", aps[0].Encryption)
	}
}

func TestParseScanOutputWPA2Network(t *testing.T) {
	output := `BSS 44:55:66:77:88:99 (on wlan0)
	SSID: WPA2Network
	WPA2:
		PSK: password
`
	aps := ParseScanOutput(output)
	
	if len(aps) != 1 {
		t.Fatalf("期望 1 个 AP，实际 %d 个", len(aps))
	}
	
	if aps[0].Encryption != "wpa2" {
		t.Errorf("WPA2 网络加密错误：期望 wpa2，实际 %s", aps[0].Encryption)
	}
}