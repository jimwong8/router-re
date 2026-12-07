package accounting

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 样本行格式取自 accounting_test.go 中 ParseConntrackBytes 的既有真实格式：
// 每行两组 src/dst，必须取第一组（请求方向）src/dst 与第一个 bytes=/packets=。
const conntrackSample = `ipv4 2 tcp 6 431992 ESTABLISHED src=10.100.1.18 dst=10.100.1.13 sport=55566 dport=5432 packets=120 bytes=48213 src=10.100.1.13 dst=10.100.1.18 sport=5432 dport=55566 packets=90 bytes=32144 [ASSURED] mark=0 zone=0 use=2
ipv4 2 tcp 6 120 ESTABLISHED src=10.0.0.5 dst=8.8.8.8 sport=1111 dport=53 packets=4 bytes=512 src=8.8.8.8 dst=10.0.0.5 sport=53 dport=1111 packets=2 bytes=256 [ASSURED]
ipv4 2 tcp 6 121 ESTABLISHED src=10.0.0.5 dst=8.8.8.8 sport=2222 dport=53 packets=3 bytes=488 src=8.8.8.8 dst=10.0.0.5 sport=53 dport=2222 packets=1 bytes=100 [ASSURED]
ipv4 2 tcp 6 122 ESTABLISHED src=10.0.0.9 dst=1.1.1.1 sport=3333 dport=443 packets=10 bytes=2048 src=1.1.1.1 dst=10.0.0.9 sport=443 dport=3333 packets=8 bytes=999 [ASSURED]`

func TestSnapshotByIPTopN(t *testing.T) {
	got, err := SnapshotByIP(conntrackSample, 2)
	if err != nil {
		t.Fatal(err)
	}
	// 聚合后共 3 对：48213 > 2048 > 512+488=1000，top2 应为前两条
	if len(got) != 2 {
		t.Fatalf("len=%d (want 2): %+v", len(got), got)
	}
	if got[0].SrcIP != "10.100.1.18" || got[0].DstIP != "10.100.1.13" || got[0].Bytes != 48213 || got[0].Packets != 120 {
		t.Fatalf("got[0]=%+v (want 10.100.1.18->10.100.1.13 bytes=48213 packets=120，取第一组)", got[0])
	}
	if got[1].SrcIP != "10.0.0.9" || got[1].Bytes != 2048 {
		t.Fatalf("got[1]=%+v (want 10.0.0.9 bytes=2048)", got[1])
	}
	// 全量验证聚合：10.0.0.5->8.8.8.8 得 1000 字节 / 7 包，且整体严格按字节降序
	all, err := SnapshotByIP(conntrackSample, 0) // topN<=0 默认 20
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("全量 len=%d (want 3): %+v", len(all), all)
	}
	for i := 0; i+1 < len(all); i++ {
		if all[i].Bytes < all[i+1].Bytes {
			t.Fatalf("未按总字节降序: all[%d]=%d < all[%d]=%d", i, all[i].Bytes, i+1, all[i+1].Bytes)
		}
	}
	if all[0].Bytes != 48213 || all[1].Bytes != 2048 || all[2].Bytes != 1000 {
		t.Fatalf("降序与聚合不符: %+v", all)
	}
	last := all[2]
	if last.SrcIP != "10.0.0.5" || last.DstIP != "8.8.8.8" || last.Bytes != 1000 || last.Packets != 7 {
		t.Fatalf("聚合错误: %+v (want 10.0.0.5->8.8.8.8 bytes=1000 packets=7)", last)
	}
}

func TestSnapshotByIPEndEmpty(t *testing.T) {
	got, err := SnapshotByIP("", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("空输入应返回空切片, got %+v", got)
	}
}

func TestSnapshotByIPMalformedSkipped(t *testing.T) {
	raw := "this is not a conntrack line\n" + conntrackSample + "\nipv4 broken bytes=notanumber\n"
	got, err := SnapshotByIP(raw, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("畸形行应被跳过、其余仍解析, len=%d: %+v", len(got), got)
	}
}

func TestTotalBytes(t *testing.T) {
	total, err := TotalBytes(conntrackSample)
	if err != nil {
		t.Fatal(err)
	}
	// 每条只取请求方向第一个 bytes=：48213+512+488+2048
	if total != 51261 {
		t.Fatalf("total=%d (want 51261)", total)
	}
}

func TestTotalBytesAllMalformed(t *testing.T) {
	if _, err := TotalBytes("foo bar\nbaz qux\n"); err == nil {
		t.Fatal("全畸形输入应返回 error，不能用 0 掩盖失败")
	}
	if _, err := SnapshotByIP("foo bar\nbaz qux\n", 20); err == nil {
		t.Fatal("全畸形输入 SnapshotByIP 应返回 error")
	}
}

func TestHandleSnapshotByIP(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "nf_conntrack")
	if err := os.WriteFile(p, []byte(conntrackSample), 0o644); err != nil {
		t.Fatal(err)
	}
	old := conntrackPath
	conntrackPath = p
	defer func() { conntrackPath = old }()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/accounting/snapshot?topn=1", nil)
	rec := httptest.NewRecorder()
	HandleSnapshotByIP(rec, req)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `"bytes":48213`) || !strings.Contains(body, `"total_bytes":51261`) {
		t.Fatalf("code=%d body=%s", rec.Code, body)
	}
}
