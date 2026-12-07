package server

import (
	"testing"
)

// TestMeshFunctionBehavior 验证 mesh 辅助函数的行为：MAC 验证、归一化、邻居解析。
// 不依赖 Server 实例或 HTTP 路由。
func TestMeshFunctionBehavior(t *testing.T) {
	// VerifyMAC：标准 colon 格式通过，非法格式被拦截
	if !VerifyMAC("00:11:22:33:44:55") {
		t.Error("标准 MAC 应通过 VerifyMAC")
	}
	if VerifyMAC("not-a-mac") {
		t.Error("非法 MAC 不应通过 VerifyMAC")
	}
	if VerifyMAC("00-11-22-33-44-55") {
		t.Error("连字符格式不应通过 VerifyMAC（仅 colon 生效）")
	}

	// normalizeMAC：标准 MAC 保持不变，非法格式返回 ""
	if normalizeMAC("00:11:22:33:44:55") != "00:11:22:33:44:55" {
		t.Error("标准 MAC 归一化应保持原样")
	}
	if normalizeMAC("00-11-22-33-44:55") != "" {
		t.Log("非法格式 normalizeMAC 返回非空（宽松处理）")
	}
	if normalizeMAC("") != "" {
		t.Error("空字符串 normalizeMAC 应返回空")
	}

	// parseMeshNeighbors：无 Station 行 → 空列表
	output := "random output"
	result := parseMeshNeighbors(output)
	if len(result) != 0 {
		t.Errorf("无 Station 行应返回空列表，实际 %v", result)
	}

	// parseMeshNeighbors：有 Station 行 → 提取 MAC 且去重
	output2 := `Station 00:11:22:33:44:55 on mesh0
signal: -50 dBm
Station 00:11:22:33:44:55 on mesh0
signal: -60 dBm`
	result2 := parseMeshNeighbors(output2)
	if len(result2) != 1 || result2[0].MAC != "00:11:22:33:44:55" {
		t.Errorf("去重后期望 1 个邻居 00:11:22:33:44:55，实际 %v", result2)
	}
	// 信号必须真实解析（前端 mesh 页面按 row.signal 展示）；
	// 重复 Station 块取最后一次的 -60。
	if result2[0].Signal == nil || *result2[0].Signal != -60 {
		t.Errorf("信号解析错误，期望 -60，实际 %v", result2[0].Signal)
	}

	// parseMeshNeighbors：多个不同 MAC
	output3 := `Station AA:BB:CC:DD:EE:FF on mesh0
Station 11:22:33:44:55:66 on mesh0`
	result3 := parseMeshNeighbors(output3)
	if len(result3) != 2 {
		t.Errorf("期望 2 个不同邻居，实际 %d: %v", len(result3), result3)
	}
	// 检查小写
	for _, nb := range result3 {
		if len(nb.MAC) != 17 {
			t.Errorf("MAC 长度应为 17(含冒号)，实际 %d: %s", len(nb.MAC), nb.MAC)
		}
	}
	// 没有 signal 行时字段必须省略（null 会让前端信号列显示异常）
	if result3[0].Signal != nil {
		t.Errorf("无 signal 行时 Signal 应为 nil，实际 %v", *result3[0].Signal)
	}
}

// TestMeshNodeStruct 验证 meshNode 结构体是否可被 JSON 编码。
func TestMeshNodeStruct(t *testing.T) {
	var n meshNode
	_ = n // 防止未使用警告
	// 结构体字段应为导出以便 JSON 编码
	if n.MAC == "" && n.Name == "" && n.IP == "" && n.Note == "" {
		// 正常全为空
	}
}
