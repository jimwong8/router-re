package ikuaiimport

import (
	"strings"
	"testing"
)

const sampleDump = `PRAGMA foreign_keys=OFF;
BEGIN TRANSACTION;
CREATE TABLE version(ver integer, sysver integer);
CREATE TABLE dhcp_server(
	id integer primary key,
	enabled	integer default 1,	---启用
	tagname	varchar(32) default '',	---备注
	interface	varchar(16),	---接口
	addr_pool	varchar(64),	---地址池
	netmask	varchar(16),
	gateway	varchar(16),
	dns1	varchar(32),
	dns2	varchar(32),
	lease_time	integer default 7200,
	FOREIGN KEY(some) REFERENCES other(id)
);
INSERT INTO "dhcp_server" VALUES(1,1,'办公室, 主网络','lan1','192.168.1.100-192.168.1.200','255.255.255.0','192.168.1.1','223.5.5.5','',7200);
INSERT INTO "dhcp_server" VALUES(2,0,'O''Brien 的访客','lan2','10.0.0.50-10.0.0.99','255.255.255.0','10.0.0.1','114.114.114.114',NULL,3600);
CREATE TABLE nat_rule(
	id integer primary key,
	enabled integer,
	comment varchar(64),
	nat_port integer,
	protocol varchar(8)
);
INSERT INTO "nat_rule" VALUES(1,1,'web',8080,'tcp');
COMMIT;
`

func parseSample(t *testing.T) *Dump {
	t.Helper()
	d, err := Parse(strings.NewReader(sampleDump))
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	return d
}

func TestParseColumnsSkipConstraints(t *testing.T) {
	d := parseSample(t)
	cols := d.Columns["dhcp_server"]
	want := []string{"id", "enabled", "tagname", "interface", "addr_pool", "netmask", "gateway", "dns1", "dns2", "lease_time"}
	if len(cols) != len(want) {
		t.Fatalf("列数 %d，期望 %d: %v", len(cols), len(want), cols)
	}
	for i := range want {
		if cols[i] != want[i] {
			t.Errorf("第 %d 列是 %q，期望 %q", i, cols[i], want[i])
		}
	}
	// FOREIGN KEY 那行不能被当成列
	for _, c := range cols {
		if strings.EqualFold(c, "FOREIGN") {
			t.Error("FOREIGN KEY 被误当成列")
		}
	}
}

func TestParseRowsAndEscaping(t *testing.T) {
	d := parseSample(t)
	rows := d.Table("dhcp_server")
	if len(rows) != 2 {
		t.Fatalf("应有 2 行，实际 %d", len(rows))
	}

	// 第一行：字符串里有逗号，不能被 split 切断
	r0 := rows[0]
	if got := r0.Get("tagname"); got != "办公室, 主网络" {
		t.Errorf("含逗号的字符串被截断: %q", got)
	}
	if got := r0.Get("addr_pool"); got != "192.168.1.100-192.168.1.200" {
		t.Errorf("地址池解析错误: %q", got)
	}
	if got := r0.GetInt("lease_time"); got != 7200 {
		t.Errorf("lease_time = %d，期望 7200", got)
	}

	// 第二行：单引号转义（'' -> '）和 NULL
	r1 := rows[1]
	if got := r1.Get("tagname"); got != "O'Brien 的访客" {
		t.Errorf("单引号转义解析错误: %q", got)
	}
	if got := r1.GetInt("enabled"); got != 0 {
		t.Errorf("enabled 应为 0，实际 %d", got)
	}
	if got := r1.Get("dns2"); got != "" {
		t.Errorf("NULL 应解析为空串，实际 %q", got)
	}
	if got := r1.GetInt("lease_time"); got != 3600 {
		t.Errorf("lease_time = %d，期望 3600", got)
	}
}

func TestParseNatRule(t *testing.T) {
	d := parseSample(t)
	rows := d.Table("nat_rule")
	if len(rows) != 1 {
		t.Fatalf("应有 1 行，实际 %d", len(rows))
	}
	if got := rows[0].GetInt("nat_port"); got != 8080 {
		t.Errorf("nat_port = %d，期望 8080", got)
	}
	if got := rows[0].Get("protocol"); got != "tcp" {
		t.Errorf("protocol = %q", got)
	}
}

func TestParseSummarize(t *testing.T) {
	d := parseSample(t)
	s := d.Summarize()
	if s.Tables["dhcp_server"] != 2 {
		t.Errorf("dhcp_server 统计 %d，期望 2", s.Tables["dhcp_server"])
	}
	if s.Total != 3 {
		t.Errorf("总数 %d，期望 3", s.Total)
	}
}

// 空输入不能 panic，也不能返回半截数据。
func TestParseEmpty(t *testing.T) {
	d, err := Parse(strings.NewReader(""))
	if err != nil {
		t.Fatalf("空输入不应报错: %v", err)
	}
	if len(d.Columns) != 0 || len(d.Rows) != 0 {
		t.Error("空输入应得到空结果")
	}
}

// 单行建表（CREATE TABLE t(a,b);）也要能解析。
func TestParseSingleLineCreate(t *testing.T) {
	src := "CREATE TABLE t(a integer, b varchar(8));\nINSERT INTO t VALUES(1,'x');\n"
	d, err := Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Columns["t"]) != 2 {
		t.Errorf("单行建表列数错误: %v", d.Columns["t"])
	}
	if len(d.Table("t")) != 1 {
		t.Error("单行建表后应能解析 INSERT")
	}
}
