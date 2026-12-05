package qos

import (
	"strings"
	"testing"
)

// 回归：UploadKbps 被 API 接受、持久化、GET 回显，却没有任何 tc 命令消费
// postrouting 打出的上传 fwmark —— 界面显示"已设置上传限速"但实际无效。
// 在只改 qos 包的约束下，渲染层和执行层都必须明确拒绝，不能静默忽略。
func TestUploadKbpsRejectedByRender(t *testing.T) {
	limits := []ClientLimit{{
		Selector: "ip:192.168.1.100", DownloadKbps: 5000, UploadKbps: 1000,
	}}
	if _, err := RenderClientTcCommands(limits, "eth0"); err == nil {
		t.Fatal("RenderClientTcCommands 静默接受了未实现的 UploadKbps")
	}
}

func TestUploadKbpsRejectedByApply(t *testing.T) {
	r := &recordingRunner{}
	limits := []ClientLimit{{
		Selector: "ip:192.168.1.100", DownloadKbps: 5000, UploadKbps: 1000,
	}}
	if err := ApplyClientLimits(r, limits, "eth0"); err == nil {
		t.Fatal("ApplyClientLimits 静默接受了未实现的 UploadKbps")
	}
	if len(r.calls) != 0 {
		t.Fatalf("拒绝时不应下发任何命令，实际下发了 %d 条", len(r.calls))
	}
}

// 上传 mark 不应出现在 nft 规则里：没有 tc 类消费它，只会误导排查。
func TestUploadKbpsNotMarked(t *testing.T) {
	limits := []ClientLimit{{
		Selector: "ip:192.168.1.100", DownloadKbps: 5000, UploadKbps: 1000,
	}}
	out, err := RenderClientMarkNft(limits)
	// 上传限速在渲染入口被拒绝，正是我们要的行为：不再打无效 mark。
	if err == nil {
		t.Fatalf("未实现的 UploadKbps 应被拒绝，得到规则:\n%s", out)
	}
	if strings.Contains(out, "mark_postrouting") && strings.Contains(out, "ip daddr") {
		t.Fatalf("仍为未实现的上传限速打 mark: %s", out)
	}
}
