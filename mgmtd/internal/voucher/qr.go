// Package voucher 实现上网卡密（优惠券）的生成、校验与核销。
//
// 本文件提供凭证 URL / 打印文本 / 批量校验等辅助能力。
// 真正的 QR 矩阵编码需要 Reed-Solomon 纠错与版本/掩码选择，
// 单任务内从零实现不可靠且易出错，因此 EncodeQRPayload 明确返回
// "not implemented"，前端应使用 VoucherURL 生成的链接配合 qrcode 库渲染。
package voucher

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// codeRe 是 VoucherURL / ValidateVoucherBatch 共用的码格式白名单。
var codeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)

// VoucherURL 根据 baseURL 与 code 生成凭证访问链接。
// baseURL 必须为 http(s)://host[:port][/path] 形式；code 必须匹配 [A-Za-z0-9_-]{4,64}。
func VoucherURL(baseURL, code string) (string, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return "", errors.New("baseURL is required")
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("invalid baseURL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("baseURL must use http or https scheme, got %q", u.Scheme)
	}
	if u.User != nil {
		return "", errors.New("baseURL must not contain userinfo")
	}
	host := u.Hostname()
	if host == "" {
		return "", errors.New("baseURL must include host")
	}
	if port := u.Port(); port != "" {
		p, err := strconv.Atoi(port)
		if err != nil || p < 1 || p > 65535 {
			return "", fmt.Errorf("invalid port %q", port)
		}
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("baseURL must not contain query or fragment")
	}
	// 路径允许为空或以 / 开头；拒绝包含控制字符的路径
	if u.Path != "" && !strings.HasPrefix(u.Path, "/") {
		return "", errors.New("baseURL path must start with /")
	}
	for _, r := range u.Path {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("baseURL path contains control characters")
		}
	}
	if !codeRe.MatchString(code) {
		return "", fmt.Errorf("invalid code %q: must match [A-Za-z0-9_-]{4,64}", code)
	}
	trimmed := strings.TrimRight(baseURL, "/")
	return trimmed + "/portal?code=" + url.QueryEscape(code), nil
}

// QRMatrix 是一个仅由 '0'/'1' 字符串组成的方阵，便于前端 canvas 渲染。
type QRMatrix struct {
	Size int      `json:"size"`
	Rows []string `json:"rows"`
}

// EncodeQRPayload 是占位不可行项：真正的 QR 编码需要 Reed-Solomon 纠错、
// 版本与掩码选择、格式信息等，从零实现极易出错且无法在单任务内可靠验证，
// 因此返回 not implemented。请使用 VoucherURL 生成链接并在前端用 qrcode 库渲染。
func EncodeQRPayload(payload string, version int) (QRMatrix, error) {
	_ = payload
	_ = version
	return QRMatrix{}, errors.New("QR matrix encoding not implemented; use VoucherURL + frontend qrcode library")
}

// formatExpiresAt 将 unix 时间戳格式化为可读字符串；0 表示不限。
func formatExpiresAt(ts int64) string {
	if ts == 0 {
		return "不限"
	}
	return time.Unix(ts, 0).In(time.Local).Format("2006-01-02 15:04:05")
}

// VoucherPrintText 返回可打印的纯文本凭证。
func VoucherPrintText(v Voucher) string {
	var b strings.Builder
	b.WriteString("========== 上网凭证 ==========\n")
	fmt.Fprintf(&b, "账号: %s\n", v.Code)
	if v.Password != "" {
		fmt.Fprintf(&b, "密码: %s\n", v.Password)
	}
	fmt.Fprintf(&b, "有效期至: %s\n", formatExpiresAt(v.ExpiresAt))
	info := VoucherPublicInfo(v)
	fmt.Fprintf(&b, "扫码/访问: %s\n", info["url"])
	return b.String()
}

// VoucherPublicInfo 返回凭证的公开信息三键：code / expires_at / url。
func VoucherPublicInfo(v Voucher) map[string]string {
	return map[string]string{
		"code":       v.Code,
		"expires_at": formatExpiresAt(v.ExpiresAt),
		"url":        "/portal?code=" + url.QueryEscape(v.Code),
	}
}

// ValidateVoucherBatch 批量校验码格式与去重，返回第一个错误或 nil。
// 去重按语义（trim + 大小写不敏感）判定，避免仅字符串完全相同才报重。
func ValidateVoucherBatch(codes []string) error {
	seen := make(map[string]bool, len(codes))
	for _, c := range codes {
		if !codeRe.MatchString(c) {
			return fmt.Errorf("invalid code %q: must match [A-Za-z0-9_-]{4,64}", c)
		}
		key := strings.ToUpper(strings.TrimSpace(c))
		if seen[key] {
			return fmt.Errorf("duplicate code %q", c)
		}
		seen[key] = true
	}
	return nil
}