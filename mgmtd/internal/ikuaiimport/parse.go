// Package ikuaiimport 解析 iKuai 固件的配置备份，供迁移时读取。
//
// iKuai 的配置备份（config3721.conf / config_db.conf）是 **SQLite 的裸 dump**：
//
//	PRAGMA foreign_keys=OFF;
//	BEGIN TRANSACTION;
//	CREATE TABLE dhcp_server(
//	    id integer primary key,
//	    enabled integer default 1,	---注释
//	    ...
//	);
//	INSERT INTO "dhcp_server" VALUES(1,1,'office','lan1',...);
//	COMMIT;
//
// 直接读文本解析，不引入 sqlite 驱动：文件是纯 SQL 文本，格式简单稳定，
// 而我们只需要读几个表。加一个 CGO/纯 Go 的 sqlite 依赖，为了这点事
// 背上一个几 MB 的库不划算。
//
// 解析器只**读**，不执行任何 SQL。这一点很重要：文件来自外部设备，
// 里面可以有任意 SQL，我们只做词法解析，绝不交给数据库执行。
package ikuaiimport

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Dump 是一个解析后的配置备份。
type Dump struct {
	// Columns 表名 -> 列名（按 CREATE TABLE 里的顺序，INSERT 的 VALUES 依赖它）
	Columns map[string][]string
	// Rows 表名 -> 数据行，每行是 列名 -> 字符串值（NULL 存为空串 + IsNull 标记）
	Rows map[string][]Row
}

// Row 是一行数据。值统一按字符串保存，由调用方按需转换。
// 之所以不用 interface{}：这一层的唯一用途是搬运，过早类型化只会
// 在遇到 iKuai 那些 int/real/text 混用的列时增加判断。
type Row struct {
	Values map[string]string
	Nulls  map[string]bool
}

// Get 取一个字段的字符串值。
func (r Row) Get(col string) string { return r.Values[col] }

// GetInt 取整数字段。解析失败返回 0——iKuai 里大量整型字段实际存的是
// 字符串 '1'，也见过空串表示默认值。
func (r Row) GetInt(col string) int {
	s := strings.TrimSpace(r.Values[col])
	if s == "" {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// IsNull 判断某列是否为 SQL NULL。
func (r Row) IsNull(col string) bool { return r.Nulls[col] }

// Parse 读取 dump 文本。
func Parse(r io.Reader) (*Dump, error) {
	d := &Dump{
		Columns: map[string][]string{},
		Rows:    map[string][]Row{},
	}

	br := bufio.NewReaderSize(r, 1<<20)
	// CREATE TABLE 可能是多行的，所以这里自己管拼接状态。
	var (
		inCreate   bool
		createTbl  string
		createBody strings.Builder
		lineNo     int
	)

	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			lineNo++
			trimmed := strings.TrimSpace(line)

			switch {
			case inCreate:
				// 累积到遇到单独一行的 ");" 为止。
				if strings.HasPrefix(trimmed, ")") {
					d.Columns[createTbl] = parseCreateBody(createBody.String())
					inCreate = false
					createBody.Reset()
				} else {
					createBody.WriteString(line)
				}

			case strings.HasPrefix(trimmed, "CREATE TABLE"):
				name, rest, ok := splitCreateHeader(trimmed)
				if !ok {
					// 不认识的建表语句，跳过整个表定义而不是让整份文件失败：
					// 用户备份里可能有我们根本不关心的表。
					inCreate = false
					continue
				}
				if strings.Contains(rest, ")") {
					// 单行建表：CREATE TABLE t(...);
					if i := strings.LastIndex(rest, ")"); i > 0 {
						d.Columns[name] = parseCreateBody(rest[:i])
					}
				} else {
					inCreate = true
					createTbl = name
				}

			case strings.HasPrefix(trimmed, "INSERT INTO"):
				table, vals, ok := parseInsert(trimmed)
				if !ok {
					continue
				}
				cols, known := d.Columns[table]
				if !known {
					// 表结构没解析出来（可能文件名不同或格式变种），
					// 没法把位置对应到列名，跳过并记录。
					d.Rows[table] = append(d.Rows[table], Row{
						Values: map[string]string{"__unparsed__": strings.Join(vals, "\x00")},
					})
					continue
				}
				d.Rows[table] = append(d.Rows[table], buildRow(cols, vals))
			}
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("读第 %d 行: %w", lineNo, err)
		}
	}
	// 边界检查：非空输入但未识别到任何表结构，说明文件不是合法的
	// iKuai SQL dump（例如截断的 JSON 或非 UTF-8 字节），直接报错而非
	// 返回空 Dump 伪装成功。空输入（lineNo==0）仍按 TestParseEmpty 返回空结果。
	if lineNo > 0 && len(d.Columns) == 0 {
		return nil, fmt.Errorf("未识别到任何表结构（文件不是合法的 iKuai 配置备份，或已损坏）")
	}
	return d, nil
}

// splitCreateHeader 从 "CREATE TABLE xxx(" 里取出表名和括号后的剩余部分。
func splitCreateHeader(s string) (name, rest string, ok bool) {
	s = strings.TrimPrefix(s, "CREATE TABLE")
	s = strings.TrimSpace(s)
	// 可能有 IF NOT EXISTS
	if strings.HasPrefix(strings.ToUpper(s), "IF NOT EXISTS") {
		s = strings.TrimSpace(s[13:])
	}
	// 表名可能带引号
	open := strings.IndexAny(s, "(\"")
	if open < 0 {
		return "", "", false
	}
	head := strings.TrimSpace(s[:open])
	head = strings.Trim(head, "\"`[]")
	if head == "" {
		return "", "", false
	}
	if open < len(s) && s[open] == '"' {
		// 引号表名，找结束引号
		endq := strings.Index(s[open+1:], "\"")
		if endq < 0 {
			return "", "", false
		}
		name = s[open+1 : open+1+endq]
		rest = strings.TrimSpace(s[open+1+endq+1:])
		return name, rest, true
	}
	return head, strings.TrimSpace(s[open+1:]), true
}

// parseCreateBody 从列定义里抽列名。
//
// 每行形如：
//
//	id integer primary key,
//	enabled integer default 1,	---注释
//
// 约束行（PRIMARY KEY/FOREIGN KEY/UNIQUE/CONSTRAINT）不是列，跳过。
//
// 也要处理单行建表 `CREATE TABLE t(a integer, b varchar(8))`——
// 那种写法整段只有一行，按换行分只能拿到第一列。所以统一先按逗号切
// （跟踪括号深度，避免 varchar(8) 之类被误切），再逐段取首词。
func parseCreateBody(body string) []string {
	// 先去掉 --- 注释，但保留换行（注释可能吞掉行尾逗号）
	var cleaned strings.Builder
	for _, line := range strings.Split(body, "\n") {
		if i := strings.Index(line, "---"); i >= 0 {
			line = line[:i]
		}
		cleaned.WriteString(line)
		cleaned.WriteByte('\n')
	}

	var cols []string
	for _, piece := range splitTopLevel(strings.TrimPrefix(cleaned.String(), "(")) {
		piece = strings.TrimSpace(piece)
		piece = strings.TrimSuffix(piece, ",")
		piece = strings.TrimSpace(piece)
		if piece == "" {
			continue
		}
		fields := strings.Fields(piece)
		if len(fields) == 0 {
			continue
		}
		first := strings.Trim(fields[0], "\"`[]")
		first = strings.TrimPrefix(first, "(")
		if first == "" {
			continue
		}
		switch strings.ToUpper(first) {
		case "PRIMARY", "FOREIGN", "UNIQUE", "CONSTRAINT", "CHECK", "KEY":
			continue
		}
		cols = append(cols, first)
	}
	return cols
}

// splitTopLevel 按逗号切分，括号内的逗号不切。
func splitTopLevel(s string) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	inStr := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			cur.WriteByte(c)
			if c == '\'' {
				inStr = false
			}
			continue
		}
		switch c {
		case '\'':
			inStr = true
			cur.WriteByte(c)
		case '(':
			depth++
			cur.WriteByte(c)
		case ')':
			depth--
			cur.WriteByte(c)
		case ',':
			if depth == 0 {
				out = append(out, cur.String())
				cur.Reset()
			} else {
				cur.WriteByte(c)
			}
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// parseInsert 从 `INSERT INTO t VALUES(...);` 里取出表名和值的原始文本列表。
//
// 表名可能有三种写法：
//
//	INSERT INTO t VALUES(...)
//	INSERT INTO "t" VALUES(...)
//	INSERT INTO t(a,b) VALUES(...)
//
// 第一版把整段当表名（TrimSuffix 找 "VALUES" 失败），结果所有行都进了
// __unparsed__，表里一行数据都没有。
func parseInsert(s string) (table string, vals []string, ok bool) {
	s = strings.TrimSpace(strings.TrimPrefix(s, "INSERT INTO"))
	up := strings.ToUpper(s)
	vIdx := strings.Index(up, "VALUES")
	if vIdx < 0 {
		return "", nil, false
	}
	head := strings.TrimSpace(s[:vIdx])
	// 去掉可选的列名列表：t(a,b) -> t
	if i := strings.Index(head, "("); i >= 0 {
		head = strings.TrimSpace(head[:i])
	}
	table = strings.Trim(head, "\"`[] ")
	if table == "" {
		return "", nil, false
	}

	rest := strings.TrimSpace(s[vIdx+6:])
	rest = strings.TrimSuffix(strings.TrimSpace(rest), ";")
	vals, ok = splitValues(rest)
	if !ok {
		return "", nil, false
	}
	return table, vals, true
}

// splitValues 解析 (a,b,'c”d',NULL) 里的每一项。
//
// SQLite 的字符串用单引号，内部单引号写成两个单引号。
// 不能简单按逗号 split：字符串里可以有逗号和括号。
func splitValues(s string) ([]string, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "(") {
		return nil, false
	}
	if !strings.HasSuffix(s, ")") {
		return nil, false
	}
	s = s[1 : len(s)-1]

	var out []string
	var cur strings.Builder
	inStr := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			if c == '\'' {
				// '' 是转义的单引号
				if i+1 < len(s) && s[i+1] == '\'' {
					cur.WriteByte('\'')
					i++
					continue
				}
				inStr = false
				continue
			}
			cur.WriteByte(c)
			continue
		}
		switch c {
		case '\'':
			inStr = true
		case ',':
			out = append(out, finalizeValue(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	// 最后一项
	out = append(out, finalizeValue(cur.String()))
	return out, true
}

// finalizeValue 把原始 token 规范化：去空白，NULL 转成空串（由 buildRow 标记）。
func finalizeValue(s string) string {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "NULL") {
		return ""
	}
	return s
}

// buildRow 把值按列顺序对齐。
func buildRow(cols, vals []string) Row {
	r := Row{
		Values: make(map[string]string, len(cols)),
		Nulls:  make(map[string]bool),
	}
	for i, col := range cols {
		if i >= len(vals) {
			// 值比列少：说明 dump 用了不带列名的 INSERT 但行本身短，
			// 缺的列留空，不 panic。
			r.Nulls[col] = true
			continue
		}
		v := vals[i]
		if strings.EqualFold(strings.TrimSpace(v), "") {
			// 无法区分"空字符串"和 NULL（前面 finalizeValue 已经归一）。
			// 对这个用途影响不大：调用方都是空值当没配。
			r.Nulls[col] = true
		}
		r.Values[col] = v
	}
	return r
}

// Table 返回某表的全部行。表不存在返回 nil。
func (d *Dump) Table(name string) []Row { return d.Rows[name] }

// Has 判断 dump 里是否有某张表。
func (d *Dump) Has(name string) bool {
	_, ok := d.Columns[name]
	return ok
}

// Summary 返回解析概况，用于向用户展示"读到了什么"，避免什么都不说就导入。
type Summary struct {
	Tables map[string]int `json:"tables"` // 表名 -> 行数
	Total  int            `json:"total"`
}

// Summarize 统计各表行数。
func (d *Dump) Summarize() Summary {
	s := Summary{Tables: map[string]int{}}
	for name, rows := range d.Rows {
		if len(rows) > 0 {
			s.Tables[name] = len(rows)
			s.Total += len(rows)
		}
	}
	return s
}
