package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

const ikuaiPreviewSample = `PRAGMA foreign_keys=OFF;
BEGIN TRANSACTION;
CREATE TABLE dhcp_server(
	id integer primary key,
	enabled integer,
	tagname varchar(32),
	interface varchar(16),
	addr_pool text,
	netmask varchar(16),
	gateway varchar(16),
	dns1 varchar(32),
	dns2 varchar(32),
	domain varchar(64),
	lease_time integer
);
CREATE TABLE dhcp_static(
	id integer primary key,
	enabled integer,
	comment varchar(64),
	cl_name varchar(64),
	interface varchar(16),
	ip_addr varchar(16),
	mac varchar(32)
);
INSERT INTO "dhcp_server" VALUES(1,1,'办公室','lan1','192.168.1.100-192.168.1.200','255.255.255.0','192.168.1.1','223.5.5.5','114.114.114.114','office.lan',86400);
INSERT INTO "dhcp_static" VALUES(1,1,'打印机','printer','lan1','192.168.1.50','AA:BB:CC:DD:EE:01');
COMMIT;
`

func TestIkuaiImportPreview(t *testing.T) {
	s := &Server{}
	body, _ := json.Marshal(map[string]string{"content": ikuaiPreviewSample})
	req := httptest.NewRequest("POST", "/api/v1/ikuai/import/preview", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	s.handleIkuaiImportPreview(rr, req)
	if rr.Code != 200 {
		t.Fatalf("code %d: %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		Applied bool `json:"applied"`
		Dump    struct {
			WAN          []map[string]string `json:"wan"`
			DHCP         []map[string]string `json:"dhcp"`
			StaticRoutes []map[string]string `json:"static_routes"`
		} `json:"dump"`
		Counts map[string]int `json:"counts"`
		Plan   struct {
			Steps []struct {
				Kind   string `json:"kind"`
				Target string `json:"target"`
				Action string `json:"action"`
				Note   string `json:"note"`
			} `json:"steps"`
			Warnings []string `json:"warnings"`
		} `json:"plan"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v\n%s", err, rr.Body.String())
	}
	if resp.Applied {
		t.Fatal("预览端点必须恒 applied:false")
	}
	if resp.Dump.WAN == nil || resp.Dump.StaticRoutes == nil {
		t.Fatal("dump 分组必须恒为数组（含空分组），不能为 null")
	}
	if len(resp.Dump.DHCP) != 1 || resp.Dump.DHCP[0]["addr_pool"] != "192.168.1.100-192.168.1.200" {
		t.Fatalf("dump.dhcp 应含 1 条原始 dhcp_server 行，实际 %+v", resp.Dump.DHCP)
	}
	if resp.Counts["dhcp"] != 1 {
		t.Fatalf("counts.dhcp 应为 1，实际 %v", resp.Counts)
	}
	// total 的语义是「各段之和」，不要写死数字：加了新分段后写死的断言会假失败，
	// 而真正要守的是这条不变量。
	sum := 0
	for k, v := range resp.Counts {
		if k != "total" {
			sum += v
		}
	}
	if resp.Counts["total"] != sum {
		t.Fatalf("counts.total 必须等于各段之和：total=%d sum=%d 明细=%v",
			resp.Counts["total"], sum, resp.Counts)
	}
	foundDHCP, foundStatic := false, false
	for _, st := range resp.Plan.Steps {
		if !strings.Contains(st.Note, "仅预览，导入需人工确认") {
			t.Errorf("步骤 note 必须写明仅预览：%+v", st)
		}
		if st.Kind == "dhcp" && st.Target == "lan1" && st.Action == "create" {
			foundDHCP = true
		}
		if st.Kind == "dhcp_static" && st.Action == "create" {
			foundStatic = true
		}
	}
	if !foundDHCP || !foundStatic {
		t.Fatalf("计划应含 dhcp 与 dhcp_static 步骤，实际 %+v", resp.Plan.Steps)
	}
}

func TestIkuaiImportPreviewErrors(t *testing.T) {
	s := &Server{}
	cases := []struct {
		name string
		body string
		code string
	}{
		{"invalid json", `{not json`, "13803"},
		{"empty content", `{"content":"  "}`, "13801"},
		{"unparseable", `{"content":"这不是 iKuai dump，只是普通文本\n第二行\n第三行"}`, "13802"},
	}
	for _, c := range cases {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/v1/ikuai/import/preview", strings.NewReader(c.body))
		s.handleIkuaiImportPreview(rr, req)
		if rr.Code != 422 {
			t.Errorf("%s: 期望 422，实际 %d: %s", c.name, rr.Code, rr.Body.String())
			continue
		}
		if !strings.Contains(rr.Body.String(), `"code":"`+c.code+`"`) {
			t.Errorf("%s: 期望错误码 %s，实际 %s", c.name, c.code, rr.Body.String())
		}
	}
}

func TestIkuaiImportSchema(t *testing.T) {
	s := &Server{}
	rr := httptest.NewRecorder()
	s.handleIkuaiImportSchema(rr, httptest.NewRequest("GET", "/api/v1/ikuai/import/schema", nil))
	if rr.Code != 200 {
		t.Fatalf("code %d: %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		Sections []struct {
			Name     string   `json:"name"`
			Fields   []string `json:"fields"`
			Required []string `json:"required"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	names := map[string]bool{}
	for _, sec := range resp.Sections {
		names[sec.Name] = true
		if len(sec.Fields) == 0 {
			t.Errorf("段 %s 的 fields 为空", sec.Name)
		}
	}
	for _, want := range []string{"wan", "lan", "dhcp", "static_routes", "acls"} {
		if !names[want] {
			t.Errorf("schema 缺少段 %s，实际 %v", want, names)
		}
	}
}
