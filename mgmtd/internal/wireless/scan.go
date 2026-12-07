package wireless

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ScanResult 表示单个 AP 的扫描结果
type ScanResult struct {
	BSSID        string `json:"bssid"`
	SSID         string `json:"ssid"`
	Channel      int    `json:"channel"`
	Signal       int    `json:"signal"` // dBm
	Encryption   string `json:"encryption"` // "wpa"/"wpa2"/"open"
	FtEnabled            bool   `json:"ft_enabled,omitempty"`
	MobilityDomain       string `json:"mobility_domain,omitempty"`
	FtReassociationTimeout int   `json:"ft_reassociation_timeout,omitempty"`
}

// ParseScanOutput 解析 iw dev <iface> scan dump 输出
// 返回扫描到的 AP 列表，按信号强度降序排序
func ParseScanOutput(output string) []ScanResult {
	var results []ScanResult
	
	// 按 BSS 块分割 - 使用更可靠的正则
	// iw 输出格式：BSS <bssid> (on <interface>) 或 BSS <bssid>
	bssPattern := regexp.MustCompile(`(?m)^BSS\s+[0-9a-fA-F:]{17}`)
	
	// 查找所有 BSS 起始位置
	indices := bssPattern.FindAllStringIndex(output, -1)
	if len(indices) == 0 {
		return results
	}
	
	// 提取每个 BSS 块
	for i, idx := range indices {
		start := idx[0]
		var end int
		if i+1 < len(indices) {
			end = indices[i+1][0]
		} else {
			end = len(output)
		}
		block := output[start:end]
		ap := parseBSSBlock(block)
		if ap != nil && ap.SSID != "" {
			results = append(results, *ap)
		}
	}
	
	// 按信号强度降序排序
	sort.Slice(results, func(i, j int) bool {
		return results[i].Signal > results[j].Signal
	})
	
	return results
}

func parseBSSBlock(block string) *ScanResult {
	ap := &ScanResult{}
	
	// 解析 BSSID - 从 "BSS xx:xx:xx:xx:xx:xx" 中提取
	if m := regexp.MustCompile(`(?i)BSS\s+([0-9a-fA-F:]{17})`).FindStringSubmatch(block); len(m) > 1 {
		ap.BSSID = strings.ToLower(m[1])
	}
	
	// 解析 SSID
	if m := regexp.MustCompile(`(?m)^\s+SSID:\s*(.+?)\s*$`).FindStringSubmatch(block); len(m) > 1 {
		ap.SSID = strings.TrimSpace(m[1])
	}
	
	// 解析信号强度
	if m := regexp.MustCompile(`(?m)^\s+signal:\s+(-?\d+)\s*dBm\s*$`).FindStringSubmatch(block); len(m) > 1 {
		ap.Signal, _ = strconv.Atoi(m[1])
	}
	
	// 解析信道
	if m := regexp.MustCompile(`(?m)^\s+channel:\s*(\d+)\s*$`).FindStringSubmatch(block); len(m) > 1 {
		ap.Channel, _ = strconv.Atoi(m[1])
	}
	
	// 解析加密方式
	// hostapd/wpa_supplicant 常见的加密指示
	blockLower := strings.ToLower(block)
	if strings.Contains(blockLower, "rsn:") || strings.Contains(blockLower, "wpa2:") {
		ap.Encryption = "wpa2"
	} else if strings.Contains(blockLower, "wpa:") {
		ap.Encryption = "wpa"
	} else {
		ap.Encryption = "open"
	}
	
	// 解析 802.11r 字段
	parseFTFields(block, ap)
	
	// 如果没有找到有效的 AP，直接返回 nil
	if ap.BSSID == "" {
		return nil
	}
	
	return ap
}

func parseFTFields(block string, ap *ScanResult) {
	// hostapd 格式：
	// mobility_domain: 01020304
	// ft_reassociation_timeout: 100
	// ieee80211r: 1
	
	// 解析 mobility_domain - 8 位十六进制 (4 字节)
	if m := regexp.MustCompile(`(?m)^\s*mobility_domain:\s*([0-9a-fA-F]{8})\s*$`).FindStringSubmatch(block); len(m) > 1 {
		ap.MobilityDomain = strings.ToLower(m[1])
		ap.FtEnabled = true
	}
	
	// 解析 ft_reassociation_timeout
	if m := regexp.MustCompile(`(?m)^\s*ft_reassociation_timeout:\s*(\d+)\s*$`).FindStringSubmatch(block); len(m) > 1 {
		ap.FtReassociationTimeout, _ = strconv.Atoi(m[1])
		if ap.MobilityDomain != "" {
			ap.FtEnabled = true
		}
	}
	
	// 检查 ieee80211r 字段
	if strings.Contains(block, "ieee80211r:") || strings.Contains(block, "FT Capability") {
		ap.FtEnabled = true
	}
}