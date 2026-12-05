package server

// DHCP 服务端配置的读取辅助。
//
// 三个入口（/dhcp/server、/dhcp/config、/dhcp/v6）现在都往同一个 store 键
// 里写整份 ServerConfig。任何一个入口只提交了部分字段时，都必须先把当前
// 配置读出来、只覆盖自己负责的那部分，否则会把别人配的东西清掉——
// 这是"v6 页面保存一次，v4 地址池消失"的根因。

import (
	"encoding/json"

	"github.com/jimwong/router-re/mgmtd/internal/dhcp"
)

// loadDHCPServerConfig 读出当前持久化的 ServerConfig。
// 没有存过或解析失败时返回零值（Enabled=false），由调用方决定怎么补默认值。
func (s *Server) loadDHCPServerConfig() (dhcp.ServerConfig, bool) {
	raw, _ := s.store.Get("dhcp", dhcpServerStoreKey)
	if raw == "" {
		return dhcp.ServerConfig{}, false
	}
	var cfg dhcp.ServerConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return dhcp.ServerConfig{}, false
	}
	return cfg, true
}
