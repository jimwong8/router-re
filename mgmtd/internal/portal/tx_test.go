package portal

import (
	"strings"
	"testing"
)

// 单事务前缀必须能让首次应用（表不存在）也成功：
// 先声明 `table inet portal` 保证存在，再 delete，再重建。
// 少了第一行，首次删除不存在的表会让整个 -f 失败。
func TestRenderNftTransactionIsRepeatable(t *testing.T) {
	out := renderNftTransaction([]Client{{MAC: "aa:bb:cc:dd:ee:ff", Authorized: true}}, 8080)
	lines := strings.SplitN(out, "\n", 3)
	if strings.TrimSpace(lines[0]) != "table inet portal" {
		t.Errorf("第一行应声明表存在，实际: %q", lines[0])
	}
	if strings.TrimSpace(lines[1]) != "delete table inet portal" {
		t.Errorf("第二行应删除表，实际: %q", lines[1])
	}
	if !strings.Contains(out, "table inet portal {") {
		t.Error("应包含重建语句")
	}
	// 只动 portal 表，绝不能出现 flush ruleset（会清掉全机规则）
	if strings.Contains(out, "flush ruleset") {
		t.Error("不能出现 flush ruleset")
	}
	// 授权 MAC 应该进集合
	if !strings.Contains(out, "aa:bb:cc:dd:ee:ff") {
		t.Error("授权 MAC 应出现在集合里")
	}
}

// 空授权集合是正常状态（所有人都撤销了），但 nft 不接受 `elements = { }`。
// 生成那样一段会让整个 -f 失败，结果是"撤销了却不生效"——设备仍被放行。
func TestRenderNftOmitsEmptyElements(t *testing.T) {
	out := RenderNft(nil, 8080)
	if strings.Contains(out, "elements = {") {
		t.Errorf("空集合不应出现 elements 行，实际:\n%s", out)
	}
	if !strings.Contains(out, "set authorized") {
		t.Error("集合本身仍应定义")
	}

	// 全部未授权（有 client 但 Authorized=false）同样应省略
	out2 := RenderNft([]Client{{MAC: "aa:bb:cc:dd:ee:ff", Authorized: false}}, 8080)
	if strings.Contains(out2, "elements = {") {
		t.Errorf("全部未授权时也不应有 elements 行，实际:\n%s", out2)
	}

	// 有授权时必须写出来
	out3 := RenderNft([]Client{{MAC: "aa:bb:cc:dd:ee:01", Authorized: true}}, 8080)
	if !strings.Contains(out3, "elements = { aa:bb:cc:dd:ee:01 }") {
		t.Errorf("有授权时应写出 elements，实际:\n%s", out3)
	}
}
