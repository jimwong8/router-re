package nat

import (
	"encoding/json"
	"testing"
)

// 前端（web/src/views/SecurityPlus.vue 的 NAT Tab）读写用的都是 snake_case。
// 这个测试锁死契约：结构体的 JSON 键一旦被改名，POST 收不到、GET 前端读不到，
// 两个方向同时断——而 build 和原有测试都不会报。
// 曾经真发生过：把 src_port 改成 srcport，前后端双向全空。
func TestNATRuleJSONKeysMatchFrontend(t *testing.T) {
	// 这两个字符串是从前端代码里抄出来的实际格式，不是编的：
	//   读：r.src_port ?? r.SrcPort
	//   写：src_port: r.SrcPort, dst_addr: r.DstAddr, ...
	const frontendBody = `{"type":"portforward","interface":"wan","proto":"tcp",` +
		`"src_port":"8080","dst_addr":"10.0.0.5","dst_port":"80","to_port":"8000"}`
	var r NATRule
	if err := json.Unmarshal([]byte(frontendBody), &r); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if r.SrcPort != "8080" || r.DstAddr != "10.0.0.5" || r.DstPort != "80" || r.ToPort != "8000" {
		t.Fatalf("前端 POST 的字段没被接收：SrcPort=%q DstAddr=%q DstPort=%q ToPort=%q",
			r.SrcPort, r.DstAddr, r.DstPort, r.ToPort)
	}

	// 反过来：GET 返回的 JSON 必须是同样的键，前端才读得到。
	out, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back map[string]interface{}
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatalf("unmarshal back: %v", err)
	}
	for _, key := range []string{"src_port", "dst_addr", "dst_port", "to_port"} {
		if _, ok := back[key]; !ok {
			t.Errorf("GET 响应缺少键 %q（前端读不到这一列），实际键: %v", key, keysOf(back))
		}
	}
	// 同时确认没有残留旧名，否则两套键并存会让排查更乱。
	for _, key := range []string{"srcport", "dstaddr", "dstport", "toport"} {
		if _, ok := back[key]; ok {
			t.Errorf("GET 响应里还有旧键 %q，应只保留 snake_case", key)
		}
	}
}

func keysOf(m map[string]interface{}) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	return ks
}
