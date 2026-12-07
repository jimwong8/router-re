package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/ikuaiimport"
)

// iKuai 配置导入预览（wire-ikuaiimport）。
//
// 本功能只做预览：解析 iKuai 导出的 SQLite dump 文本（config3721.conf /
// config_db.conf），把 dhcp_server / dhcp_static / nat_rule 等表映射成
// 导入计划给人确认，恒 applied:false，不落盘、不下发任何配置。
// 真正落地必须由人工核对计划步骤后再走对应配置接口。

const ikuaiPreviewNote = "仅预览，导入需人工确认"

// ikuaiDHCPNote 组 DHCP 步骤说明。缺字段时不能留下「网关 。」这种悬空片段——
// 那会让用户以为网关被解析成了空值，而实际是源配置里没写这一列。
func ikuaiDHCPNote(start, end, gateway string) string {
	parts := make([]string, 0, 3)
	if start != "" || end != "" {
		parts = append(parts, fmt.Sprintf("地址池 %s-%s", start, end))
	}
	if gateway != "" {
		parts = append(parts, "网关 "+gateway)
	}
	if len(parts) == 0 {
		parts = append(parts, "源配置未给出地址池与网关，需人工确认")
	}
	return strings.Join(parts, "，") + "。" + ikuaiPreviewNote
}

func (s *Server) registerIkuaiRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/ikuai/import/preview", s.auth(s.handleIkuaiImportPreview))
	mux.HandleFunc("GET /api/v1/ikuai/import/schema", s.auth(s.handleIkuaiImportSchema))
}

type ikuaiImportDump struct {
	WAN          []map[string]string `json:"wan"`
	LAN          []map[string]string `json:"lan"`
	DHCP         []map[string]string `json:"dhcp"`
	StaticRoutes []map[string]string `json:"static_routes"`
	ACLs         []map[string]string `json:"acls"`
}

type ikuaiPlanStep struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Action string `json:"action"`
	Note   string `json:"note"`
}

type ikuaiImportPlan struct {
	Steps    []ikuaiPlanStep `json:"steps"`
	Warnings []string        `json:"warnings"`
	// Note 与顶层 note 同义，放进 plan 里是为了让只取 plan 子对象的调用方也能看到
	// 「仅预览」这条前提，而不是必须拼到父级字段。
	Note string `json:"note"`
}

// ikuaiGroupTables 是预览 dump 分组到 iKuai 源表的映射。
// 解析器（ikuaiimport.Parse）是通用表解析，表名以 iKuai 实际备份为准；
// 同一组有多个别名时取第一个有数据的表，避免臆造不存在的表名混入结果。
var ikuaiGroupTables = map[string][]string{
	"wan":           {"wan", "wan_config", "waninfo"},
	"lan":           {"lan", "lan_config", "laninfo"},
	"dhcp":          {"dhcp_server"},
	"static_routes": {"static_route", "static_routes", "route_static"},
	"acls":          {"acl", "acl_rule", "acls", "firewall_acl"},
}

func ikuaiRowsOf(d *ikuaiimport.Dump, tables []string) []map[string]string {
	for _, name := range tables {
		rows := d.Table(name)
		if len(rows) == 0 {
			continue
		}
		out := make([]map[string]string, 0, len(rows))
		for _, r := range rows {
			m := make(map[string]string, len(r.Values))
			for k, v := range r.Values {
				m[k] = v
			}
			out = append(out, m)
		}
		return out
	}
	return []map[string]string{}
}

func (s *Server) handleIkuaiImportPreview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content string `json:"content"`
	}
	// 先在传输层限大小再解码，防止超大请求体先被完整读进内存。
	r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&body); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, 422, errBody(13802, "content too large",
				"请求体超过 20MB 上限：请确认上传的是单个 iKuai 备份文件，未被重复粘贴或拼入其它内容"))
			return
		}
		writeJSON(w, 422, errBody(13803, "invalid json body",
			"请求体不是合法 JSON："+err.Error()+"；请发送 {\"content\":\"<iKuai 配置文本>\"}"))
		return
	}
	// 拒绝尾部多余 JSON（两个对象拼在一起之类的畸形请求体）。
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		writeJSON(w, 422, errBody(13803, "invalid json body",
			"请求体包含多余内容：只允许一个 {\"content\":\"<iKuai 配置文本>\"} JSON 对象"))
		return
	}
	if strings.TrimSpace(body.Content) == "" {
		writeJSON(w, 422, errBody(13801, "content empty",
			"content 不能为空：请粘贴 iKuai 导出的 config3721.conf/config_db.conf 原始文本后重试"))
		return
	}

	dump, err := ikuaiimport.Parse(strings.NewReader(body.Content))
	if err != nil {
		writeJSON(w, 422, errBody(13802, "parse failed", "解析失败："+err.Error()))
		return
	}
	if len(dump.Columns) == 0 {
		lineCount := strings.Count(body.Content, "\n") + 1
		writeJSON(w, 422, errBody(13802, "parse failed",
			fmt.Sprintf("在第 1-%d 行内未解析出任何 CREATE TABLE 表结构：请确认 content 是 iKuai config3721.conf/config_db.conf 的 SQLite dump 原始文本（以 PRAGMA/BEGIN TRANSACTION/CREATE TABLE 开头），而不是压缩包、二进制 .db 文件或已编辑过的片段", lineCount)))
		return
	}

	plan := ikuaiimport.BuildPlan(dump)

	out := ikuaiImportDump{
		WAN:          ikuaiRowsOf(dump, ikuaiGroupTables["wan"]),
		LAN:          ikuaiRowsOf(dump, ikuaiGroupTables["lan"]),
		DHCP:         ikuaiRowsOf(dump, ikuaiGroupTables["dhcp"]),
		StaticRoutes: ikuaiRowsOf(dump, ikuaiGroupTables["static_routes"]),
		ACLs:         ikuaiRowsOf(dump, ikuaiGroupTables["acls"]),
	}
	counts := map[string]int{
		"wan":           len(out.WAN),
		"lan":           len(out.LAN),
		"dhcp":          len(out.DHCP),
		"static_routes": len(out.StaticRoutes),
		"acls":          len(out.ACLs),
		// dhcp_static / nat_rule 不在 dump 分组里（它们直接进计划），
		// 但用户看到的 total 必须等于各段之和，否则会出现"列了 2 条却写 total=1"。
		"dhcp_static": len(plan.StaticLeases),
		"nat_rule":    len(plan.PortForwards),
	}
	counts["total"] = counts["wan"] + counts["lan"] + counts["dhcp"] +
		counts["static_routes"] + counts["acls"] + counts["dhcp_static"] + counts["nat_rule"]

	steps := []ikuaiPlanStep{}
	for _, d := range plan.DHCPServers {
		target := d.Interface
		if target == "" {
			target = fmt.Sprintf("dhcp_server#%d", d.SourceID)
		}
		steps = append(steps, ikuaiPlanStep{
			Kind:   "dhcp",
			Target: target,
			Action: "create",
			Note:   ikuaiDHCPNote(d.RangeStart, d.RangeEnd, d.Gateway),
		})
	}
	for _, l := range plan.StaticLeases {
		steps = append(steps, ikuaiPlanStep{
			Kind:   "dhcp_static",
			Target: fmt.Sprintf("%s (%s)", l.IP, l.MAC),
			Action: "create",
			Note:   "静态绑定 IP 与 MAC。仅预览，导入需人工确认",
		})
	}
	for _, f := range plan.PortForwards {
		steps = append(steps, ikuaiPlanStep{
			Kind:   "nat_rule",
			Target: fmt.Sprintf("%s:%d->%s:%d", f.Protocol, f.External, f.Internal, f.InternalP),
			Action: "create",
			Note:   "端口映射。仅预览，导入需人工确认",
		})
	}
	warnings := append([]string{}, plan.Warnings...)
	for _, sk := range plan.Skipped {
		steps = append(steps, ikuaiPlanStep{
			Kind:   sk.Table,
			Target: fmt.Sprintf("%s#%d", sk.Table, sk.ID),
			Action: "skip",
			Note:   sk.Reason + "。仅预览，导入需人工确认",
		})
		warnings = append(warnings, fmt.Sprintf("%s id=%d 已跳过：%s", sk.Table, sk.ID, sk.Reason))
	}

	writeJSON(w, 200, map[string]interface{}{
		"applied": false,
		"note":    ikuaiPreviewNote,
		"dump":    out,
		"counts":  counts,
		"plan":    ikuaiImportPlan{Steps: steps, Warnings: warnings, Note: ikuaiPreviewNote},
	})
}

type ikuaiSchemaSection struct {
	Name     string   `json:"name"`
	Fields   []string `json:"fields"`
	Required []string `json:"required"`
}

func (s *Server) handleIkuaiImportSchema(w http.ResponseWriter, r *http.Request) {
	// dhcp / dhcp_static / nat_rule 的字段来自 BuildPlan 实际消费的列；
	// wan / lan / static_routes / acls 在解析层做原始行透传，列名以源表
	// 的 CREATE TABLE 为准，用 "*" 表示不限制列集合。
	writeJSON(w, 200, map[string]interface{}{
		"sections": []ikuaiSchemaSection{
			{Name: "wan", Fields: []string{"*"}, Required: []string{}},
			{Name: "lan", Fields: []string{"*"}, Required: []string{}},
			{Name: "dhcp", Fields: []string{"id", "enabled", "tagname", "interface", "addr_pool", "netmask", "gateway", "dns1", "dns2", "domain", "lease_time"}, Required: []string{"interface", "addr_pool"}},
			{Name: "static_routes", Fields: []string{"*"}, Required: []string{}},
			{Name: "acls", Fields: []string{"*"}, Required: []string{}},
			{Name: "dhcp_static", Fields: []string{"id", "enabled", "comment", "cl_name", "interface", "ip_addr", "mac", "gateway", "dns1", "dns2"}, Required: []string{"ip_addr", "mac"}},
			{Name: "nat_rule", Fields: []string{"id", "enabled", "comment", "protocol", "nat_port", "src_port", "dst_addr"}, Required: []string{"protocol", "nat_port", "dst_addr"}},
		},
		"note": ikuaiPreviewNote,
	})
}
