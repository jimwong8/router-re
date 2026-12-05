package qos

import "fmt"

// Validate checks the given limits for basic correctness before application.
func Validate(limits []RateLimit) error {
	for _, l := range limits {
		if l.Interface == "" {
			return fmt.Errorf("interface required")
		}
		if l.RateMbps <= 0 {
			return fmt.Errorf("invalid rate: %d", l.RateMbps)
		}
		// burst 0 会渲染成 "burst 0kb"，tc 报 Illegal burst 或把吞吐限成极低值。
		// 这里拒绝显式传入的无效值；缺省值由调用方按带宽算出后再填入。
		if l.BurstKB <= 0 {
			return fmt.Errorf("invalid burst: %d (must be > 0)", l.BurstKB)
		}
	}
	return nil
}
