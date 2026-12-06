package sms

// ValidPhone 只做入口形态校验：可选前导 '+' + 5~20 位数字。
//
// 没有这道校验时，任何非空字符串（"测试🎉"、1MB 的 A）都会被当成手机号
// 一路走到「网关未配置 → 503」。503 在监控上长得像服务端故障，而真正的问题
// 是调用方传了个根本不是号码的东西——应该在入口 422 拒绝。
func ValidPhone(p string) bool {
	if len(p) < 5 || len(p) > 20 {
		return false
	}
	for i, c := range p {
		if c == '+' && i == 0 {
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
