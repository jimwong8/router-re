package ikuaiimport

import (
	"os"
	"testing"
)

func TestParseRealSchemaFile(t *testing.T) {
	f, err := os.Open("/home/jimwong/projects/ikuai-re/work/mnt/etc/defaults/config_db.conf")
	if err != nil {
		t.Skip("固件样本不在本机")
	}
	defer f.Close()
	d, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Columns) < 100 {
		t.Errorf("应解析出上百张表，实际 %d", len(d.Columns))
	}
	for _, tbl := range []string{"dhcp_server", "dhcp_static", "nat_rule"} {
		if !d.Has(tbl) {
			t.Errorf("缺少表 %s", tbl)
		}
	}
	cols := d.Columns["dhcp_server"]
	if len(cols) < 20 {
		t.Errorf("dhcp_server 列数异常: %d", len(cols))
	}
	// 约束行不应被当成列
	for _, c := range cols {
		switch c {
		case "PRIMARY", "FOREIGN", "UNIQUE", "CONSTRAINT", "KEY":
			t.Errorf("约束被误当成列: %s", c)
		}
	}
	t.Logf("解析 %d 张表，dhcp_server %d 列: %v", len(d.Columns), len(cols), cols[:8])
}
