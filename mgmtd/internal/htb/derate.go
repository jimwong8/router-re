package htb

import (
	"fmt"
	"math"
)

// LinkProfile 描述一条上行/下行链路的标称带宽与介质类型。
type LinkProfile struct {
	Name       string  `json:"name"`
	RatedMbit  float64 `json:"rated_mbit"`
	Media      string  `json:"media"`
}

// mediaFactors 是各介质的折算系数（预留缓冲，抑制队列膨胀）。
var mediaFactors = map[string]float64{
	"fiber":    0.98,
	"ethernet": 0.95,
	"pppoe":    0.90,
	"mobile":   0.85,
	"unknown":  0.95,
}

// allowedMedia 返回允许的 media 取值列表（稳定顺序）。
func allowedMedia() []string {
	return []string{"fiber", "ethernet", "pppoe", "mobile", "unknown"}
}

// DerateFactor 返回指定介质的折算系数。
func DerateFactor(media string) (float64, error) {
	f, ok := mediaFactors[media]
	if !ok {
		return 0, fmt.Errorf("不支持的 media %q：允许值 %v", media, allowedMedia())
	}
	return f, nil
}

// UsableRate 计算折算后的可用速率（保留两位小数）。
func UsableRate(ratedMbit float64, media string) (float64, error) {
	if ratedMbit <= 0 {
		return 0, fmt.Errorf("rated_mbit must be > 0, got %g", ratedMbit)
	}
	if ratedMbit > 100000 {
		return 0, fmt.Errorf("rated_mbit %g exceeds 100000 (100G)", ratedMbit)
	}
	if ratedMbit < 0.1 {
		return 0, fmt.Errorf("rated_mbit %g below 0.1", ratedMbit)
	}
	f, err := DerateFactor(media)
	if err != nil {
		return 0, err
	}
	return math.Round(ratedMbit*f*100) / 100, nil
}

// RootRateMbit 返回该链路折算后的根速率。
func (p LinkProfile) RootRateMbit() (float64, error) {
	if p.Name == "" {
		return 0, fmt.Errorf("link profile name must not be empty")
	}
	return UsableRate(p.RatedMbit, p.Media)
}

// ExplainDerate 返回中文说明文本。
func ExplainDerate(ratedMbit float64, media string) string {
	f, err := DerateFactor(media)
	if err != nil {
		return fmt.Sprintf("不支持的 media %q：允许值 %v", media, allowedMedia())
	}
	usable := math.Round(ratedMbit*f*100) / 100
	pct := int(math.Round(f * 100))
	reserve := 100 - pct
	return fmt.Sprintf("标称 %.2f Mbit/s 的 %s 线路，按 %d%% 折算后可用 %.2f Mbit/s（预留 %d%% 抑制缓冲膨胀）",
		ratedMbit, media, pct, usable, reserve)
}