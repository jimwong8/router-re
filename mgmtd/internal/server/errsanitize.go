package server

// w15-err-sanitize：错误响应外发口径收口。
//
// 背景：波14 安全复核 4.2 指出若干 handler 把 err.Error() 原文直接写进响应体。
// 本文件提供两个收口函数，原则：
//
//   - sanitizeErrText / sanitizeErrDetail（管理员鉴权端点）：保留有用的错误摘要，
//     但抹掉文件绝对路径、堆栈行，并限长。运维排障仍能看到 "permission denied"
//     这类关键信息，看不到 /var/lib/... 的内部布局。
//   - publicErrText（未鉴权 / 低权限可见响应，如 captive portal）：在上一层的
//     基础上再隐去上游 URL 与 IP:port —— 访客不该看到网关内部拓扑。
//
// 只改文案口径，不动状态码与错误码语义；调用点必须显式选择其中一个，避免
// 有人再从裸 err.Error() 写回去（tests: errsanitize_test.go）。

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// maxErrDetailRunes 限制外发 detail 的长度：底层错误偶尔会带上整个命令行或
// 超长 JSON 片段，截断后仍保留可读摘要。
const maxErrDetailRunes = 240

var (
	// Go 运行时堆栈行：`\t/usr/local/go/src/net/http/server.go:3436 +0x1d8`
	errStackFrameRe = regexp.MustCompile(`(?m)^\s+\S+\.go:\d+.*$`)
	// 绝对路径（至少两级）：前置字符限定为空白/标点，避免把 URL 里的 /a/b 当成路径。
	errAbsPathRe = regexp.MustCompile(`(^|[\s"'(=,;:：，；（])((?:/[A-Za-z0-9._@%+\-]+){2,})`)
	errURLRe     = regexp.MustCompile(`(?i)\b(?:https?|wss?)://[^\s"']+`)
	errIPv4Re    = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b`)
)

// sanitizeErrText 把一段底层错误文本压成可外发的摘要。
func sanitizeErrText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\r", " ")
	s = errStackFrameRe.ReplaceAllString(s, "")
	s = errAbsPathRe.ReplaceAllStringFunc(s, func(m string) string {
		r, size := utf8.DecodeRuneInString(m)
		path := m[size:]
		return string(r) + filepath.Base(path)
	})
	// 折行合并：错误里常见 "open x: y\n\tz" 形态，多行 detail 在 JSON 里既难读
	// 也容易把调用栈残片带出去。
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxErrDetailRunes {
		s = string([]rune(s)[:maxErrDetailRunes]) + "…"
	}
	return s
}

// sanitizeErrDetail 是管理员鉴权端点的标准 detail 生成器：保留摘要，去路径/堆栈。
func sanitizeErrDetail(err error) string {
	if err == nil {
		return ""
	}
	return sanitizeErrText(err.Error())
}

// publicErrText 用于未鉴权或低权限可见的响应（登录前/访客 portal）：
// 在 sanitizeErrText 基础上再隐去上游 URL 与 IP 地址。返回空串时调用方
// 应当回落到固定的通用提示，绝不能把空 detail 当成"成功"。
func publicErrText(err error) string {
	if err == nil {
		return ""
	}
	s := sanitizeErrText(err.Error())
	s = errURLRe.ReplaceAllString(s, "<upstream>")
	s = errIPv4Re.ReplaceAllString(s, "<host>")
	return s
}

// publicErrOr 是 publicErrText 的兜底版本：原文压不出可读内容时用 fallback，
// 保证响应里不会出现 "授权失败：" 这种半截文案。
func publicErrOr(err error, fallback string) string {
	if s := publicErrText(err); s != "" {
		return s
	}
	return fallback
}
