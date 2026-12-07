# iKuai 配置导入（预览）

## 1. 能力边界

- **只预览，不落盘**：`ikuaiimport` 只读取 iKuai 导出的 SQLite 裸 dump 文本，输出一个 `Plan`（含来源、映射、警告、跳过项）。不会写入 router-re 的任何配置文件或 store。原因是迁移整网段 IP/地址池一旦映射错误会导致断网，必须由人确认后再落地。
- 实现位置：`mgmtd/internal/ikuaiimport`（`Parse` + `BuildPlan`），CLI 入口 `mgmtd/cmd/ikuaiimport`。
- 输入格式：iKuai 后台「系统设置 → 备份/恢复」导出的 `config3721.conf` / `config_db.conf`（纯 SQL 文本，不是二进制 SQLite）。
- 解析器**只做词法解析，不执行任何 SQL**（文件来自外部设备，可能含任意 SQL）。

## 2. 支持的配置段与字段映射

| iKuai 表 | iKuai 字段 | router-re 字段 | 可自动迁移 |
|---|---|---|---|
| dhcp_server | id | source_id | 是 |
| dhcp_server | interface | interface（lanN 形式，需核对） | 是（带警告） |
| dhcp_server | addr_pool (`起始-结束`) | range_start / range_end | 是（仅单段 /24） |
| dhcp_server | netmask | netmask | 是 |
| dhcp_server | gateway | gateway | 是 |
| dhcp_server | dns1/dns2 | dns | 是（非法 IP 忽略） |
| dhcp_server | domain | domain | 是 |
| dhcp_server | lease_time（秒） | lease_time（转 `Nd/Nh/Nm`） | 是 |
| dhcp_server | enabled | enabled | 是 |
| dhcp_server | tagname | comment | 是 |
| dhcp_static | id | source_id | 是 |
| dhcp_static | interface | interface | 是 |
| dhcp_static | mac | mac（小写） | 是 |
| dhcp_static | ip_addr | ip | 是 |
| dhcp_static | cl_name | hostname | 是 |
| dhcp_static | enabled | enabled | 是 |
| dhcp_static | comment | comment | 是 |
| nat_rule | id | source_id | 是 |
| nat_rule | protocol | protocol（tcp/udp） | 是 |
| nat_rule | nat_port | external_port | 是 |
| nat_rule | dst_addr | internal_ip | 是 |
| nat_rule | src_port | internal_port（无则退化为外网端口） | 是（带警告） |
| nat_rule | enabled | enabled | 是 |
| nat_rule | comment | comment | 是 |

## 3. 明确不支持的项及原因

- **AC / Mesh / 无线漫游**：router-re 已按设计移除 AC/Mesh 相关模块，无法迁移。
- **多段/含逗号的地址池**（如 `192.168.1.100,192.168.1.150-192.168.1.200`）：`splitPool` 不猜测，返回空并标「无法解析」，由人处理，避免猜错导致整网段拿不到 IP。
- **非 lanN 接口名**：不阻断，但输出警告，需人工核对物理口。
- **IPv6 地址池 / 多段池**：不支持，标为 blocked。
- **nat_rule 非 tcp/udp 协议**：跳过（blocked）。
- **dhcp_static 缺少 mac 或 ip_addr**：跳过。
- **nat_rule 缺少 dst_addr / nat_port 无效**：跳过。

## 4. 示例

iKuai 导出片段（节选）：

```
CREATE TABLE dhcp_server(
    id integer primary key,
    enabled integer default 1,
    interface varchar(32),
    addr_pool varchar(64),
    netmask varchar(32),
    gateway varchar(32),
    dns1 varchar(32),
    dns2 varchar(32),
    domain varchar(64),
    lease_time integer,
    tagname varchar(64)
);
INSERT INTO "dhcp_server" VALUES(1,1,'lan1','192.168.1.100-192.168.1.200','255.255.255.0','192.168.1.1','8.8.8.8','1.1.1.1','lan','7200','office');
```

预期 preview/Plan 结构（`ikuaiimport.BuildPlan` 输出，JSON 形式）：

```json
{
  "source": { "tables": { "dhcp_server": 1 }, "total": 1 },
  "known_tables": ["dhcp_server"],
  "dhcp_servers": [
    {
      "source_id": 1,
      "interface": "lan1",
      "range_start": "192.168.1.100",
      "range_end": "192.168.1.200",
      "netmask": "255.255.255.0",
      "gateway": "192.168.1.1",
      "dns": ["8.8.8.8", "1.1.1.1"],
      "domain": "lan",
      "lease_time": "2h",
      "enabled": true,
      "comment": "office"
    }
  ],
  "warnings": []
}
```

## 5. 失败排查

- **13801 文件无法读取**：检查路径、权限；确认文件是 iKuai 导出的 `.conf` 文本，不是二进制；以 root/可读用户运行。
- **13802 解析失败**：文件不是合法的 SQLite dump（缺少 `CREATE TABLE`/`INSERT INTO`）或编码异常；确认来自 iKuai「备份/恢复」导出；尝试 `ikuaiimport -file ... -v` 查看跳过详情。
- **13803 方案生成失败/无有效数据**：备份可能只有表结构没有数据行（设备未配置或导出的是默认模板）；或所有行都被 blocked（地址池无法解析、协议不支持等），查看 `skipped` 与 `warnings`。

> 注：以上错误码为规划段落；当前 ikuaiimport 仅提供 CLI/库，HTTP 端点与错误码映射尚未落地，以 `ikuaiimport.Parse`/`BuildPlan` 的返回 error 为准。
EOF
echo written