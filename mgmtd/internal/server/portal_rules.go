package server

// applyPortalRules 是 portal 的 nft 规则唯一的落地入口。
//
// 为什么要包一层：authorize / revoke / 超时下线三个地方原来各自调 portal.Apply，
// 都没有检查 portal 是否启用。而 RenderNft 的 forward 链末尾是无条件 drop——
// 这意味着在**没启用** Web 认证的机器上，只要有人调一次 /portal/authorize
// 或 /portal/revoke，就会装上一张带 drop 的 forward 链，把整个局域网的
// 未授权设备全部切断；而且没有 portal 服务在跑，用户连认证页都打不开。
//
// 统一到这里之后，判断只写一次：
//   启用  → 下发规则（失败必须上报）
//   停用  → 摘表，保证不留残余 drop

import (
	"fmt"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
	"github.com/jimwong/router-re/mgmtd/internal/portal"
)

// applyPortalRules 按当前 portal 开关状态同步 nft 规则。
// 返回的错误必须由调用方上报给用户，不能吞掉。
func (s *Server) applyPortalRules(clients []portal.Client) error {
	cfg := s.portalConfigFromStore()
	enabled, _ := cfg["enabled"].(bool)

	if !enabled {
		// 停用状态：确保没有残留的 drop 链。表本来就不存在也不算错。
		if err := portal.Remove(execx.DefaultRunner{}); err != nil {
			return fmt.Errorf("关闭认证页后清理 nft 规则失败: %w", err)
		}
		return nil
	}

	if err := portal.Apply(execx.DefaultRunner{}, clients, s.portalPort()); err != nil {
		return err
	}
	return nil
}
