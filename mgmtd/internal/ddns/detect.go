package ddns

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// sources to probe for public IP.
var publicIPSources = []string{
	"https://api.ipify.org",
	"https://ifconfig.me/ip",
	"https://ipinfo.io/ip",
}

// 公网 IP 在几十秒内不会变，而调用方（/ddns/check、DDNS 定时任务）是分钟级的。
// 不加缓存时每次都要出网：断网环境下每个源都要等满超时，接口能卡到十几秒。
const publicIPCacheTTL = 60 * time.Second

var (
	cacheMu sync.Mutex
	cacheIP string
	cacheAt time.Time
)

// isPublicIP rejects private/link-local/loopback/multicast ranges.
func isPublicIP(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsPrivate() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	return true
}

// DetectPublicIP probes several services and returns the first public IPv4.
//
// 并发而不是串行：串行时"第一个源被墙/被拒"的代价要整个等满超时才轮到下一个，
// 实测某台机器上 api.ipify.org 的 443 直接被拒，串行光第一次尝试就烧掉 1.25s。
// 并发之后总耗时 = 最快的成功源，全失败时 = 单个超时而不是 N 倍。
func DetectPublicIP(client *http.Client) (string, error) {
	if client == nil {
		// 2.5s 足够拿到一个正常的 IP 响应；原来 10s 会让断网场景卡死调用方。
		client = &http.Client{Timeout: 2500 * time.Millisecond}
	}

	cacheMu.Lock()
	if cacheIP != "" && time.Since(cacheAt) < publicIPCacheTTL {
		ip := cacheIP
		cacheMu.Unlock()
		return ip, nil
	}
	cacheMu.Unlock()

	type result struct{ ip, err string }
	ch := make(chan result, len(publicIPSources))
	for _, src := range publicIPSources {
		go func(src string) {
			ch <- probePublicIP(client, src)
		}(src)
	}

	var errs []string
	for range publicIPSources {
		r := <-ch
		if r.ip != "" {
			cacheMu.Lock()
			cacheIP, cacheAt = r.ip, time.Now()
			cacheMu.Unlock()
			return r.ip, nil
		}
		errs = append(errs, r.err)
	}
	return "", fmt.Errorf("all public IP sources failed: %s", strings.Join(errs, "; "))
}

func probePublicIP(client *http.Client, src string) (res struct{ ip, err string }) {
	resp, err := client.Get(src)
	if err != nil {
		res.err = fmt.Sprintf("%s: %v", src, err)
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	resp.Body.Close()
	if err != nil {
		res.err = fmt.Sprintf("%s: %v", src, err)
		return
	}
	ip := strings.TrimSpace(string(data))
	if !isPublicIP(ip) {
		res.err = fmt.Sprintf("%s: rejected non-public IP %q", src, ip)
		return
	}
	res.ip = ip
	return
}
