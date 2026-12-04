package cloud

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 设备列表里只写一个裸 IP，"110.73.2.206" 看不出是哪条线、哪个城市。
// 多站点之后每台一个出口，运维要的是"这条是防城港联通还是南宁电信"。
//
// 查一次缓存七天：IP 归属不会天天变，而免费接口有 45 次/分的限额。
// 查询失败绝不影响主流程——拿不到归属就只显示 IP，不报错、不阻塞。

type GeoInfo struct {
	IP      string `json:"ip"`
	Country string `json:"country"`
	Region  string `json:"region"`
	City    string `json:"city"`
	ISP     string `json:"isp"`
	Text    string `json:"text"` // 预拼好的展示串，前端直接用
	Updated int64  `json:"updated"`
}

const geoTTL = 7 * 24 * 3600
const geoFile = "geo.json"

type geoStore struct {
	mu    sync.Mutex
	path  string
	cache map[string]GeoInfo
}

func newGeoStore(dir string) *geoStore {
	g := &geoStore{path: filepath.Join(dir, geoFile), cache: map[string]GeoInfo{}}
	if b, err := os.ReadFile(g.path); err == nil {
		_ = json.Unmarshal(b, &g.cache)
	}
	return g
}

// privateIP 判断是否内网/回环。这类地址查归属没有意义，
// 而且把 127.0.0.1 送出去只会得到一个假的城市。
func privateIP(ip string) bool {
	p := net.ParseIP(ip)
	if p == nil {
		return true
	}
	return p.IsLoopback() || p.IsPrivate() || p.IsLinkLocalUnicast() || p.IsUnspecified()
}

func (g *geoStore) get(ip string) (GeoInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	v, ok := g.cache[ip]
	if !ok || time.Now().Unix()-v.Updated > geoTTL {
		return GeoInfo{}, false
	}
	return v, true
}

func (g *geoStore) put(v GeoInfo) {
	g.mu.Lock()
	g.cache[v.IP] = v
	b, err := json.Marshal(g.cache)
	g.mu.Unlock()
	if err != nil {
		return
	}
	// 先写临时文件再改名，避免进程被杀时留下半个 JSON
	tmp := g.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, g.path)
	}
}

// lookup 只做一次网络查询，调用方负责缓存与异步。
func (g *geoStore) lookup(ip string) (GeoInfo, bool) {
	if privateIP(ip) {
		return GeoInfo{}, false
	}
	type resp struct {
		Status     string `json:"status"`
		Country    string `json:"country"`
		RegionName string `json:"regionName"`
		City       string `json:"city"`
		ISP        string `json:"isp"`
		Query      string `json:"query"`
	}
	body, err := httpGetJSON("http://ip-api.com/json/"+ip+"?lang=zh-CN&fields=status,country,regionName,city,isp,query", 5*time.Second)
	if err != nil {
		return GeoInfo{}, false
	}
	var r resp
	if json.Unmarshal(body, &r) != nil || r.Status != "success" {
		return GeoInfo{}, false
	}
	text := r.Country
	if r.RegionName != "" && r.RegionName != r.Country {
		text += " " + r.RegionName
	}
	if r.City != "" && r.City != r.RegionName {
		text += " " + r.City
	}
	if r.ISP != "" {
		text += " · " + shortenISP(r.ISP)
	}
	v := GeoInfo{
		IP: ip, Country: r.Country, Region: r.RegionName, City: r.City,
		ISP: r.ISP, Text: text, Updated: time.Now().Unix(),
	}
	g.put(v)
	return v, true
}

// shortenISP 把 "China Unicom Guangxi Province Network" 压成 "联通"，
// 原来的串在表格里必然被截断。
func shortenISP(s string) string {
	switch {
	case containsAny(s, "Unicom"):
		return "联通"
	case containsAny(s, "Telecom", "Chinanet"):
		return "电信"
	case containsAny(s, "Mobile", "CMCC"):
		return "移动"
	case containsAny(s, "Broadnet", "Radio and Television"):
		return "广电"
	case containsAny(s, "Education"):
		return "教育网"
	}
	if len(s) > 24 {
		return s[:24]
	}
	return s
}

// resolveGeoAsync 回填设备出口 IP 的归属。
//
// 故意不阻塞：连接建立才是关键的，查归属只是给列表多一列说明。
// 缓存命中就同步填，未命中丢给后台——一个 5 秒超时的 HTTP 请求
// 绝不能卡在隧道握手路径上。
func (s *Service) resolveGeoAsync(devID, ip string) {
	if s.geo == nil || privateIP(ip) {
		return
	}
	// 判断"这个归属是不是还属于这台设备当前的出口"。
	// 不能拿 d.RemoteIP 比：走 SNI 分流时它永远是 127.0.0.1，
	// 而这里传进来的 ip 是设备自报的 exit_ip，两者永远不相等。
	match := func(d *Device) bool {
		cur := d.ExitIP
		if cur == "" {
			cur = d.RemoteIP
		}
		return cur == ip
	}
	if g, ok := s.geo.get(ip); ok {
		s.store.Touch(devID, func(d *Device) {
			if match(d) {
				d.RemoteGeo = g.Text
			}
		})
		return
	}
	go func() {
		g, ok := s.geo.lookup(ip)
		if !ok {
			return
		}
		s.store.Touch(devID, func(d *Device) {
			// 期间出口可能已经变了（宽带重拨），别把旧归属写上去
			if match(d) {
				d.RemoteGeo = g.Text
			}
		})
		_ = s.store.SaveIfDirty()
	}()
}

func containsAny(s string, subs ...string) bool {
	low := strings.ToLower(s)
	for _, sub := range subs {
		if sub != "" && strings.Contains(low, strings.ToLower(sub)) {
			return true
		}
	}
	return false
}

// httpGetJSON 用短超时取一次 JSON。查归属是锦上添花，
// 五秒拿不到就放弃，绝不拖慢隧道连接或设备列表。
func httpGetJSON(url string, timeout time.Duration) ([]byte, error) {
	cli := &http.Client{Timeout: timeout}
	resp, err := cli.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("status " + strconv.Itoa(resp.StatusCode))
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<16))
}
