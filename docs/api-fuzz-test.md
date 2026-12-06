# API 输入模糊测试报告

> 生成: 2026-12-07 03:22:22

- 用例总数: 297（其中新增端点严格 4xx 断言 139 条）
- PASS: 245, ACCEPTED(2xx，仅 LEGACY/REACH): 52, FAIL: 0
- HTTP 4xx: 245, HTTP 2xx: 52, HTTP 5xx: 0, HTTP 500: 0, 连接失败: 0
- Go 栈泄露: 0, XSS 反射: 0

## 覆盖端点

- STRICT(POST, 只允许 4xx): /api/v1/tools/iperf/run, /api/v1/tools/capture/start, /api/v1/frp/config, /api/v1/frp/apply, /api/v1/tasks, /api/v1/ha/config, /api/v1/ha/sync, /api/v1/ha/import, /api/v1/auth/sms/send, /api/v1/auth/sms/verify, /api/v1/auth/sms/config, /api/v1/auth/wechat/config, /api/v1/auth/wechat/login, /api/v1/webfilter/apply, /api/v1/acl/mac-filter, /api/v1/security/mac
- REACH(GET/POST, 无 5xx): GET /api/v1/tools/iperf/status, GET /api/v1/tools/capture/status, POST /api/v1/tools/capture/fuzz-nonexistent/stop, GET /api/v1/tools/capture/fuzz-nonexistent/download, GET /api/v1/frp/config, GET /api/v1/frp/status, GET /api/v1/tasks, GET /api/v1/tasks/fuzz-nonexistent, POST /api/v1/tasks/fuzz-nonexistent/cancel, GET /api/v1/ha/config, GET /api/v1/ha/status, GET /api/v1/auth/sms/config, GET /api/v1/auth/wechat/config, GET /api/v1/webfilter/apply-status, GET /api/v1/acl/mac-filter, GET /api/v1/security/mac, POST /api/v1/frp/stop
- LEGACY(POST, 回归): /api/v1/portal/authorize, /api/v1/voucher/generate, /api/v1/ddns/records, /api/v1/linkcheck/targets, /api/v1/qos/limits, /api/v1/firewall/rules, /api/v1/nat/rules, /api/v1/policy/timeschedule, /api/v1/firmware/confirm, /api/v1/acl/rules

| # | 模式 | 端点 | 畸形输入 | 状态 | 判定 | 栈 | XSS | 片段 |
|---|------|------|----------|------|------|-----|-----|------|
| 1 | POST-strict | /api/v1/tools/iperf/run | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 2 | POST-strict | /api/v1/tools/iperf/run | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 3 | POST-strict | /api/v1/tools/iperf/run | huge_1mb | 422 | PASS | - | - | {"code":"10509","detail":"host too long (1048576 \u003e 253)","message":"invalid |
| 4 | POST-strict | /api/v1/tools/iperf/run | deep_nest | 400 | PASS | - | - | {"code":"10508","detail":"invalid character ':' after object key:value pair","me |
| 5 | POST-strict | /api/v1/tools/iperf/run | wrong_type | 400 | PASS | - | - | {"code":"10508","detail":"json: cannot unmarshal number into Go struct field Con |
| 6 | POST-strict | /api/v1/tools/iperf/run | unicode_emoji | 422 | PASS | - | - | {"code":"10509","detail":"host contains invalid character '测'","message":"invali |
| 7 | POST-strict | /api/v1/tools/iperf/run | sql_injection | 422 | PASS | - | - | {"code":"10509","detail":"host contains illegal characters","message":"invalid i |
| 8 | POST-strict | /api/v1/tools/iperf/run | control_chars | 400 | PASS | - | - | {"code":"10508","detail":"invalid character '\\x00' in string literal","message" |
| 9 | POST-strict | /api/v1/tools/iperf/run | array_body | 400 | PASS | - | - | {"code":"10508","detail":"json: cannot unmarshal array into Go value of type ipe |
| 10 | POST-strict | /api/v1/tools/capture/start | empty_object | 422 | PASS | - | - | {"code":"10492","detail":"interface is required","message":"missing interface"}  |
| 11 | POST-strict | /api/v1/tools/capture/start | spaces | 400 | PASS | - | - | {"code":"10491","detail":"EOF","message":"invalid body"}  |
| 12 | POST-strict | /api/v1/tools/capture/start | huge_1mb | 422 | PASS | - | - | {"code":"10518","detail":"网卡名 \"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA |
| 13 | POST-strict | /api/v1/tools/capture/start | deep_nest | 400 | PASS | - | - | {"code":"10491","detail":"invalid character ':' after object key:value pair","me |
| 14 | POST-strict | /api/v1/tools/capture/start | wrong_type | 400 | PASS | - | - | {"code":"10491","detail":"json: cannot unmarshal number into Go struct field .in |
| 15 | POST-strict | /api/v1/tools/capture/start | unicode_emoji | 422 | PASS | - | - | {"code":"10518","detail":"网卡名 \"测试🎉😀\" 非法：只允许字母数字和 - _ . : 且不超过 32 字符","message" |
| 16 | POST-strict | /api/v1/tools/capture/start | sql_injection | 422 | PASS | - | - | {"code":"10518","detail":"网卡名 \"' OR '1'='1\" 非法：只允许字母数字和 - _ . : 且不超过 32 字符","m |
| 17 | POST-strict | /api/v1/tools/capture/start | control_chars | 400 | PASS | - | - | {"code":"10491","detail":"invalid character '\\x00' in string literal","message" |
| 18 | POST-strict | /api/v1/tools/capture/start | array_body | 400 | PASS | - | - | {"code":"10491","detail":"json: cannot unmarshal array into Go value of type str |
| 19 | POST-strict | /api/v1/frp/config | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 20 | POST-strict | /api/v1/frp/config | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 21 | POST-strict | /api/v1/frp/config | huge_1mb | 422 | PASS | - | - | {"code":"10509","detail":"server_addr contains illegal characters: \"AAAAAAAAAAA |
| 22 | POST-strict | /api/v1/frp/config | deep_nest | 400 | PASS | - | - | {"code":"10508","detail":"invalid character ':' after object key:value pair","me |
| 23 | POST-strict | /api/v1/frp/config | wrong_type | 400 | PASS | - | - | {"code":"10508","detail":"json: cannot unmarshal number into Go struct field Con |
| 24 | POST-strict | /api/v1/frp/config | unicode_emoji | 422 | PASS | - | - | {"code":"10509","detail":"server_addr contains illegal characters: \"测试🎉😀\"","me |
| 25 | POST-strict | /api/v1/frp/config | sql_injection | 422 | PASS | - | - | {"code":"10509","detail":"server_addr contains illegal characters: \"' OR '1'='1 |
| 26 | POST-strict | /api/v1/frp/config | control_chars | 400 | PASS | - | - | {"code":"10508","detail":"invalid character '\\x00' in string literal","message" |
| 27 | POST-strict | /api/v1/frp/config | array_body | 400 | PASS | - | - | {"code":"10508","detail":"json: cannot unmarshal array into Go value of type frp |
| 28 | POST-strict | /api/v1/frp/apply | empty_object | 422 | PASS | - | - | {"code":"10510","detail":"server_addr required","message":"validation failed"}  |
| 29 | POST-strict | /api/v1/frp/apply | spaces | 422 | PASS | - | - | {"code":"10510","detail":"server_addr required","message":"validation failed"}  |
| 30 | POST-strict | /api/v1/frp/apply | huge_1mb | 422 | PASS | - | - | {"code":"10510","detail":"server_addr required","message":"validation failed"}  |
| 31 | POST-strict | /api/v1/frp/apply | deep_nest | 422 | PASS | - | - | {"code":"10510","detail":"server_addr required","message":"validation failed"}  |
| 32 | POST-strict | /api/v1/frp/apply | wrong_type | 422 | PASS | - | - | {"code":"10510","detail":"server_addr required","message":"validation failed"}  |
| 33 | POST-strict | /api/v1/frp/apply | unicode_emoji | 422 | PASS | - | - | {"code":"10510","detail":"server_addr required","message":"validation failed"}  |
| 34 | POST-strict | /api/v1/frp/apply | sql_injection | 422 | PASS | - | - | {"code":"10510","detail":"server_addr required","message":"validation failed"}  |
| 35 | POST-strict | /api/v1/frp/apply | control_chars | 422 | PASS | - | - | {"code":"10510","detail":"server_addr required","message":"validation failed"}  |
| 36 | POST-strict | /api/v1/frp/apply | array_body | 422 | PASS | - | - | {"code":"10510","detail":"server_addr required","message":"validation failed"}  |
| 37 | POST-strict | /api/v1/tasks | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 38 | POST-strict | /api/v1/tasks | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 39 | POST-strict | /api/v1/tasks | huge_1mb | 422 | PASS | - | - | {"code":"10514","detail":"task type is required","message":"type required"}  |
| 40 | POST-strict | /api/v1/tasks | deep_nest | 400 | PASS | - | - | {"code":"10513","detail":"invalid character ':' after object key:value pair","me |
| 41 | POST-strict | /api/v1/tasks | wrong_type | 422 | PASS | - | - | {"code":"10514","detail":"task type is required","message":"type required"}  |
| 42 | POST-strict | /api/v1/tasks | unicode_emoji | 422 | PASS | - | - | {"code":"10514","detail":"task type is required","message":"type required"}  |
| 43 | POST-strict | /api/v1/tasks | sql_injection | 422 | PASS | - | - | {"code":"10514","detail":"task type is required","message":"type required"}  |
| 44 | POST-strict | /api/v1/tasks | control_chars | 400 | PASS | - | - | {"code":"10513","detail":"invalid character '\\x00' in string literal","message" |
| 45 | POST-strict | /api/v1/tasks | array_body | 400 | PASS | - | - | {"code":"10513","detail":"json: cannot unmarshal array into Go value of type str |
| 46 | POST-strict | /api/v1/ha/config | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 47 | POST-strict | /api/v1/ha/config | huge_1mb | 422 | PASS | - | - | {"code":"11020","detail":"peer_url 必须是 http(s)://host[:port] 形式","message":"inva |
| 48 | POST-strict | /api/v1/ha/config | deep_nest | 400 | PASS | - | - | {"code":"10995","detail":"invalid character ':' after object key:value pair","me |
| 49 | POST-strict | /api/v1/ha/config | wrong_type | 400 | PASS | - | - | {"code":"10995","detail":"json: cannot unmarshal number into Go struct field Con |
| 50 | POST-strict | /api/v1/ha/config | unicode_emoji | 422 | PASS | - | - | {"code":"11020","detail":"peer_url 必须是 http(s)://host[:port] 形式","message":"inva |
| 51 | POST-strict | /api/v1/ha/config | sql_injection | 422 | PASS | - | - | {"code":"11020","detail":"peer_url 必须是 http(s)://host[:port] 形式","message":"inva |
| 52 | POST-strict | /api/v1/ha/config | control_chars | 400 | PASS | - | - | {"code":"10995","detail":"invalid character '\\x00' in string literal","message" |
| 53 | POST-strict | /api/v1/ha/config | array_body | 400 | PASS | - | - | {"code":"10995","detail":"json: cannot unmarshal array into Go value of type ha. |
| 54 | POST-strict | /api/v1/ha/sync | spaces | 400 | PASS | - | - | {"code":"10996","detail":"peer_url not configured","message":"no peer"}  |
| 55 | POST-strict | /api/v1/ha/sync | huge_1mb | 400 | PASS | - | - | {"code":"10996","detail":"peer_url not configured","message":"no peer"}  |
| 56 | POST-strict | /api/v1/ha/sync | deep_nest | 400 | PASS | - | - | {"code":"10996","detail":"peer_url not configured","message":"no peer"}  |
| 57 | POST-strict | /api/v1/ha/sync | wrong_type | 400 | PASS | - | - | {"code":"10996","detail":"peer_url not configured","message":"no peer"}  |
| 58 | POST-strict | /api/v1/ha/sync | unicode_emoji | 400 | PASS | - | - | {"code":"10996","detail":"peer_url not configured","message":"no peer"}  |
| 59 | POST-strict | /api/v1/ha/sync | sql_injection | 400 | PASS | - | - | {"code":"10996","detail":"peer_url not configured","message":"no peer"}  |
| 60 | POST-strict | /api/v1/ha/sync | control_chars | 400 | PASS | - | - | {"code":"10996","detail":"peer_url not configured","message":"no peer"}  |
| 61 | POST-strict | /api/v1/ha/sync | array_body | 400 | PASS | - | - | {"code":"10996","detail":"peer_url not configured","message":"no peer"}  |
| 62 | POST-strict | /api/v1/ha/import | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 63 | POST-strict | /api/v1/ha/import | huge_1mb | 401 | PASS | - | - | {"code":"11000","detail":"secret mismatch","message":"unauthorized"}  |
| 64 | POST-strict | /api/v1/ha/import | deep_nest | 401 | PASS | - | - | {"code":"11000","detail":"secret mismatch","message":"unauthorized"}  |
| 65 | POST-strict | /api/v1/ha/import | wrong_type | 401 | PASS | - | - | {"code":"11000","detail":"secret mismatch","message":"unauthorized"}  |
| 66 | POST-strict | /api/v1/ha/import | unicode_emoji | 401 | PASS | - | - | {"code":"11000","detail":"secret mismatch","message":"unauthorized"}  |
| 67 | POST-strict | /api/v1/ha/import | sql_injection | 401 | PASS | - | - | {"code":"11000","detail":"secret mismatch","message":"unauthorized"}  |
| 68 | POST-strict | /api/v1/ha/import | control_chars | 401 | PASS | - | - | {"code":"11000","detail":"secret mismatch","message":"unauthorized"}  |
| 69 | POST-strict | /api/v1/ha/import | array_body | 401 | PASS | - | - | {"code":"11000","detail":"secret mismatch","message":"unauthorized"}  |
| 70 | POST-strict | /api/v1/auth/sms/send | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 71 | POST-strict | /api/v1/auth/sms/send | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 72 | POST-strict | /api/v1/auth/sms/send | huge_1mb | 422 | PASS | - | - | {"code":"11021","detail":"phone 必须是 5-20 位数字（可带前导 +）","message":"invalid phone"} |
| 73 | POST-strict | /api/v1/auth/sms/send | deep_nest | 400 | PASS | - | - | {"code":"11003","detail":"invalid character ':' after object key:value pair","me |
| 74 | POST-strict | /api/v1/auth/sms/send | wrong_type | 400 | PASS | - | - | {"code":"11003","detail":"json: cannot unmarshal number into Go struct field .ph |
| 75 | POST-strict | /api/v1/auth/sms/send | unicode_emoji | 422 | PASS | - | - | {"code":"11021","detail":"phone 必须是 5-20 位数字（可带前导 +）","message":"invalid phone"} |
| 76 | POST-strict | /api/v1/auth/sms/send | sql_injection | 422 | PASS | - | - | {"code":"11021","detail":"phone 必须是 5-20 位数字（可带前导 +）","message":"invalid phone"} |
| 77 | POST-strict | /api/v1/auth/sms/send | control_chars | 400 | PASS | - | - | {"code":"11003","detail":"invalid character '\\x00' in string literal","message" |
| 78 | POST-strict | /api/v1/auth/sms/send | array_body | 400 | PASS | - | - | {"code":"11003","detail":"json: cannot unmarshal array into Go value of type str |
| 79 | POST-strict | /api/v1/auth/sms/verify | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 80 | POST-strict | /api/v1/auth/sms/verify | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 81 | POST-strict | /api/v1/auth/sms/verify | huge_1mb | 422 | PASS | - | - | {"code":"11009","detail":"phone and code are required","message":"missing phone  |
| 82 | POST-strict | /api/v1/auth/sms/verify | deep_nest | 400 | PASS | - | - | {"code":"11008","detail":"invalid character ':' after object key:value pair","me |
| 83 | POST-strict | /api/v1/auth/sms/verify | wrong_type | 400 | PASS | - | - | {"code":"11008","detail":"json: cannot unmarshal number into Go struct field .ph |
| 84 | POST-strict | /api/v1/auth/sms/verify | unicode_emoji | 422 | PASS | - | - | {"code":"11009","detail":"phone and code are required","message":"missing phone  |
| 85 | POST-strict | /api/v1/auth/sms/verify | sql_injection | 422 | PASS | - | - | {"code":"11009","detail":"phone and code are required","message":"missing phone  |
| 86 | POST-strict | /api/v1/auth/sms/verify | control_chars | 400 | PASS | - | - | {"code":"11008","detail":"invalid character '\\x00' in string literal","message" |
| 87 | POST-strict | /api/v1/auth/sms/verify | array_body | 400 | PASS | - | - | {"code":"11008","detail":"json: cannot unmarshal array into Go value of type str |
| 88 | POST-strict | /api/v1/auth/sms/config | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 89 | POST-strict | /api/v1/auth/sms/config | huge_1mb | 422 | PASS | - | - | {"code":"11015","detail":"url 必须是 http/https 绝对地址","message":"invalid url"}  |
| 90 | POST-strict | /api/v1/auth/sms/config | deep_nest | 400 | PASS | - | - | {"code":"11013","detail":"invalid character ':' after object key:value pair","me |
| 91 | POST-strict | /api/v1/auth/sms/config | wrong_type | 400 | PASS | - | - | {"code":"11013","detail":"json: cannot unmarshal number into Go struct field sms |
| 92 | POST-strict | /api/v1/auth/sms/config | unicode_emoji | 422 | PASS | - | - | {"code":"11015","detail":"url 必须是 http/https 绝对地址","message":"invalid url"}  |
| 93 | POST-strict | /api/v1/auth/sms/config | sql_injection | 422 | PASS | - | - | {"code":"11015","detail":"url 必须是 http/https 绝对地址","message":"invalid url"}  |
| 94 | POST-strict | /api/v1/auth/sms/config | control_chars | 400 | PASS | - | - | {"code":"11013","detail":"invalid character '\\x00' in string literal","message" |
| 95 | POST-strict | /api/v1/auth/sms/config | array_body | 400 | PASS | - | - | {"code":"11013","detail":"json: cannot unmarshal array into Go value of type ser |
| 96 | POST-strict | /api/v1/auth/wechat/config | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 97 | POST-strict | /api/v1/auth/wechat/config | huge_1mb | 422 | PASS | - | - | {"code":"10502","detail":"appid 形如 wx 开头、共 18 位","message":"invalid appid"}  |
| 98 | POST-strict | /api/v1/auth/wechat/config | deep_nest | 400 | PASS | - | - | {"code":"10497","detail":"invalid character ':' after object key:value pair","me |
| 99 | POST-strict | /api/v1/auth/wechat/config | wrong_type | 400 | PASS | - | - | {"code":"10497","detail":"json: cannot unmarshal number into Go struct field wec |
| 100 | POST-strict | /api/v1/auth/wechat/config | unicode_emoji | 422 | PASS | - | - | {"code":"10502","detail":"appid 形如 wx 开头、共 18 位","message":"invalid appid"}  |
| 101 | POST-strict | /api/v1/auth/wechat/config | sql_injection | 422 | PASS | - | - | {"code":"10502","detail":"appid 形如 wx 开头、共 18 位","message":"invalid appid"}  |
| 102 | POST-strict | /api/v1/auth/wechat/config | control_chars | 400 | PASS | - | - | {"code":"10497","detail":"invalid character '\\x00' in string literal","message" |
| 103 | POST-strict | /api/v1/auth/wechat/config | array_body | 400 | PASS | - | - | {"code":"10497","detail":"json: cannot unmarshal array into Go value of type ser |
| 104 | POST-strict | /api/v1/auth/wechat/login | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 105 | POST-strict | /api/v1/auth/wechat/login | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 106 | POST-strict | /api/v1/auth/wechat/login | huge_1mb | 409 | PASS | - | - | {"code":"10500","detail":"请先配置 appid/appsecret","message":"wechat not configured |
| 107 | POST-strict | /api/v1/auth/wechat/login | deep_nest | 400 | PASS | - | - | {"code":"10497","detail":"invalid character ':' after object key:value pair","me |
| 108 | POST-strict | /api/v1/auth/wechat/login | wrong_type | 400 | PASS | - | - | {"code":"10497","detail":"json: cannot unmarshal number into Go struct field .co |
| 109 | POST-strict | /api/v1/auth/wechat/login | unicode_emoji | 409 | PASS | - | - | {"code":"10500","detail":"请先配置 appid/appsecret","message":"wechat not configured |
| 110 | POST-strict | /api/v1/auth/wechat/login | sql_injection | 409 | PASS | - | - | {"code":"10500","detail":"请先配置 appid/appsecret","message":"wechat not configured |
| 111 | POST-strict | /api/v1/auth/wechat/login | control_chars | 400 | PASS | - | - | {"code":"10497","detail":"invalid character '\\x00' in string literal","message" |
| 112 | POST-strict | /api/v1/auth/wechat/login | array_body | 400 | PASS | - | - | {"code":"10497","detail":"json: cannot unmarshal array into Go value of type str |
| 113 | POST-strict | /api/v1/webfilter/apply | empty_object | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"rules\" array; send [] explicitly  |
| 114 | POST-strict | /api/v1/webfilter/apply | spaces | 400 | PASS | - | - | {"code":"10504","detail":"unexpected end of JSON input","message":"invalid body" |
| 115 | POST-strict | /api/v1/webfilter/apply | huge_1mb | 400 | PASS | - | - | {"code":"10504","detail":"json: cannot unmarshal string into Go value of type [] |
| 116 | POST-strict | /api/v1/webfilter/apply | deep_nest | 400 | PASS | - | - | {"code":"10504","detail":"invalid character ':' after object key:value pair","me |
| 117 | POST-strict | /api/v1/webfilter/apply | wrong_type | 400 | PASS | - | - | {"code":"10504","detail":"json: cannot unmarshal number into Go value of type [] |
| 118 | POST-strict | /api/v1/webfilter/apply | unicode_emoji | 400 | PASS | - | - | {"code":"10504","detail":"json: cannot unmarshal string into Go value of type [] |
| 119 | POST-strict | /api/v1/webfilter/apply | sql_injection | 400 | PASS | - | - | {"code":"10504","detail":"json: cannot unmarshal string into Go value of type [] |
| 120 | POST-strict | /api/v1/webfilter/apply | control_chars | 400 | PASS | - | - | {"code":"10504","detail":"invalid character '\\x00' in string literal","message" |
| 121 | POST-strict | /api/v1/webfilter/apply | array_body | 400 | PASS | - | - | {"code":"10504","detail":"json: cannot unmarshal array into Go value of type map |
| 122 | POST-strict | /api/v1/acl/mac-filter | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 123 | POST-strict | /api/v1/acl/mac-filter | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 124 | POST-strict | /api/v1/acl/mac-filter | huge_1mb | 422 | PASS | - | - | {"code":"10506","detail":"invalid mode \"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA |
| 125 | POST-strict | /api/v1/acl/mac-filter | deep_nest | 400 | PASS | - | - | {"code":"10505","detail":"invalid character ':' after object key:value pair","me |
| 126 | POST-strict | /api/v1/acl/mac-filter | wrong_type | 400 | PASS | - | - | {"code":"10505","detail":"json: cannot unmarshal number into Go struct field Mac |
| 127 | POST-strict | /api/v1/acl/mac-filter | unicode_emoji | 422 | PASS | - | - | {"code":"10506","detail":"invalid mode \"测试🎉😀\": must be blacklist/whitelist","m |
| 128 | POST-strict | /api/v1/acl/mac-filter | sql_injection | 422 | PASS | - | - | {"code":"10506","detail":"invalid mode \"' OR '1'='1\": must be blacklist/whitel |
| 129 | POST-strict | /api/v1/acl/mac-filter | control_chars | 400 | PASS | - | - | {"code":"10505","detail":"invalid character '\\x00' in string literal","message" |
| 130 | POST-strict | /api/v1/acl/mac-filter | array_body | 400 | PASS | - | - | {"code":"10505","detail":"json: cannot unmarshal array into Go value of type acl |
| 131 | POST-strict | /api/v1/security/mac | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 132 | POST-strict | /api/v1/security/mac | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 133 | POST-strict | /api/v1/security/mac | huge_1mb | 422 | PASS | - | - | {"code":"10506","detail":"invalid mode \"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA |
| 134 | POST-strict | /api/v1/security/mac | deep_nest | 400 | PASS | - | - | {"code":"10505","detail":"invalid character ':' after object key:value pair","me |
| 135 | POST-strict | /api/v1/security/mac | wrong_type | 400 | PASS | - | - | {"code":"10505","detail":"json: cannot unmarshal number into Go struct field Mac |
| 136 | POST-strict | /api/v1/security/mac | unicode_emoji | 422 | PASS | - | - | {"code":"10506","detail":"invalid mode \"测试🎉😀\": must be blacklist/whitelist","m |
| 137 | POST-strict | /api/v1/security/mac | sql_injection | 422 | PASS | - | - | {"code":"10506","detail":"invalid mode \"' OR '1'='1\": must be blacklist/whitel |
| 138 | POST-strict | /api/v1/security/mac | control_chars | 400 | PASS | - | - | {"code":"10505","detail":"invalid character '\\x00' in string literal","message" |
| 139 | POST-strict | /api/v1/security/mac | array_body | 400 | PASS | - | - | {"code":"10505","detail":"json: cannot unmarshal array into Go value of type acl |
| 140 | POST-legacy | /api/v1/portal/authorize | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 141 | POST-legacy | /api/v1/portal/authorize | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 142 | POST-legacy | /api/v1/portal/authorize | huge_1mb | 400 | PASS | - | - | {"code":"10048","detail":"address AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA |
| 143 | POST-legacy | /api/v1/portal/authorize | deep_nest | 400 | PASS | - | - | {"code":"10007","detail":"invalid character ':' after object key:value pair","me |
| 144 | POST-legacy | /api/v1/portal/authorize | wrong_type | 400 | PASS | - | - | {"code":"10007","detail":"json: cannot unmarshal number into Go struct field .ma |
| 145 | POST-legacy | /api/v1/portal/authorize | unicode_emoji | 400 | PASS | - | - | {"code":"10048","detail":"address 测试🎉😀: invalid MAC address","message":"invalid  |
| 146 | POST-legacy | /api/v1/portal/authorize | sql_injection | 400 | PASS | - | - | {"code":"10048","detail":"address ' OR '1'='1: invalid MAC address","message":"i |
| 147 | POST-legacy | /api/v1/portal/authorize | control_chars | 400 | PASS | - | - | {"code":"10007","detail":"invalid character '\\x00' in string literal","message" |
| 148 | POST-legacy | /api/v1/portal/authorize | array_body | 400 | PASS | - | - | {"code":"10007","detail":"json: cannot unmarshal array into Go value of type str |
| 149 | POST-legacy | /api/v1/voucher/generate | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 150 | POST-legacy | /api/v1/voucher/generate | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 151 | POST-legacy | /api/v1/voucher/generate | huge_1mb | 400 | PASS | - | - | {"code":"10430","detail":"json: cannot unmarshal string into Go struct field .co |
| 152 | POST-legacy | /api/v1/voucher/generate | deep_nest | 400 | PASS | - | - | {"code":"10430","detail":"invalid character ':' after object key:value pair","me |
| 153 | POST-legacy | /api/v1/voucher/generate | wrong_type | 422 | PASS | - | - | {"code":"10431","detail":"一次最多生成 500 张，避免返回体过大和误操作","message":"count must be 1-5 |
| 154 | POST-legacy | /api/v1/voucher/generate | unicode_emoji | 400 | PASS | - | - | {"code":"10430","detail":"json: cannot unmarshal string into Go struct field .co |
| 155 | POST-legacy | /api/v1/voucher/generate | sql_injection | 400 | PASS | - | - | {"code":"10430","detail":"json: cannot unmarshal string into Go struct field .co |
| 156 | POST-legacy | /api/v1/voucher/generate | control_chars | 400 | PASS | - | - | {"code":"10430","detail":"invalid character '\\x00' in string literal","message" |
| 157 | POST-legacy | /api/v1/voucher/generate | array_body | 400 | PASS | - | - | {"code":"10430","detail":"json: cannot unmarshal array into Go value of type str |
| 158 | POST-legacy | /api/v1/ddns/records | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 159 | POST-legacy | /api/v1/ddns/records | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 160 | POST-legacy | /api/v1/ddns/records | huge_1mb | 422 | PASS | - | - | {"code":"10425","detail":"to clear all ddns records, send {records:[],confirm:tr |
| 161 | POST-legacy | /api/v1/ddns/records | deep_nest | 400 | PASS | - | - | {"code":"10422","detail":"invalid character ':' after object key:value pair","me |
| 162 | POST-legacy | /api/v1/ddns/records | wrong_type | 422 | PASS | - | - | {"code":"10425","detail":"to clear all ddns records, send {records:[],confirm:tr |
| 163 | POST-legacy | /api/v1/ddns/records | unicode_emoji | 422 | PASS | - | - | {"code":"10425","detail":"to clear all ddns records, send {records:[],confirm:tr |
| 164 | POST-legacy | /api/v1/ddns/records | sql_injection | 422 | PASS | - | - | {"code":"10425","detail":"to clear all ddns records, send {records:[],confirm:tr |
| 165 | POST-legacy | /api/v1/ddns/records | control_chars | 400 | PASS | - | - | {"code":"10422","detail":"invalid character '\\x00' in string literal","message" |
| 166 | POST-legacy | /api/v1/ddns/records | array_body | 400 | PASS | - | - | {"code":"10422","detail":"json: cannot unmarshal array into Go value of type str |
| 167 | POST-legacy | /api/v1/linkcheck/targets | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 168 | POST-legacy | /api/v1/linkcheck/targets | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 169 | POST-legacy | /api/v1/linkcheck/targets | huge_1mb | 422 | PASS | - | - | {"code":"10450","detail":"要停用请把 enabled 设为 false，而不是清空列表","message":"targets mus |
| 170 | POST-legacy | /api/v1/linkcheck/targets | deep_nest | 400 | PASS | - | - | {"code":"10452","detail":"invalid character ':' after object key:value pair","me |
| 171 | POST-legacy | /api/v1/linkcheck/targets | wrong_type | 422 | PASS | - | - | {"code":"10450","detail":"要停用请把 enabled 设为 false，而不是清空列表","message":"targets mus |
| 172 | POST-legacy | /api/v1/linkcheck/targets | unicode_emoji | 422 | PASS | - | - | {"code":"10450","detail":"要停用请把 enabled 设为 false，而不是清空列表","message":"targets mus |
| 173 | POST-legacy | /api/v1/linkcheck/targets | sql_injection | 422 | PASS | - | - | {"code":"10450","detail":"要停用请把 enabled 设为 false，而不是清空列表","message":"targets mus |
| 174 | POST-legacy | /api/v1/linkcheck/targets | control_chars | 400 | PASS | - | - | {"code":"10452","detail":"invalid character '\\x00' in string literal","message" |
| 175 | POST-legacy | /api/v1/linkcheck/targets | array_body | 400 | PASS | - | - | {"code":"10452","detail":"json: cannot unmarshal array into Go value of type str |
| 176 | POST-legacy | /api/v1/qos/limits | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 177 | POST-legacy | /api/v1/qos/limits | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 178 | POST-legacy | /api/v1/qos/limits | huge_1mb | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"limits\" array; send [] explicitly |
| 179 | POST-legacy | /api/v1/qos/limits | deep_nest | 400 | PASS | - | - | {"code":"10007","detail":"invalid character ':' after object key:value pair","me |
| 180 | POST-legacy | /api/v1/qos/limits | wrong_type | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"limits\" array; send [] explicitly |
| 181 | POST-legacy | /api/v1/qos/limits | unicode_emoji | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"limits\" array; send [] explicitly |
| 182 | POST-legacy | /api/v1/qos/limits | sql_injection | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"limits\" array; send [] explicitly |
| 183 | POST-legacy | /api/v1/qos/limits | control_chars | 400 | PASS | - | - | {"code":"10007","detail":"invalid character '\\x00' in string literal","message" |
| 184 | POST-legacy | /api/v1/qos/limits | array_body | 400 | PASS | - | - | {"code":"10007","detail":"json: cannot unmarshal array into Go value of type map |
| 185 | POST-legacy | /api/v1/firewall/rules | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 186 | POST-legacy | /api/v1/firewall/rules | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 187 | POST-legacy | /api/v1/firewall/rules | huge_1mb | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"rules\" array; send [] explicitly  |
| 188 | POST-legacy | /api/v1/firewall/rules | deep_nest | 400 | PASS | - | - | {"code":"10007","detail":"invalid character ':' after object key:value pair","me |
| 189 | POST-legacy | /api/v1/firewall/rules | wrong_type | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"rules\" array; send [] explicitly  |
| 190 | POST-legacy | /api/v1/firewall/rules | unicode_emoji | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"rules\" array; send [] explicitly  |
| 191 | POST-legacy | /api/v1/firewall/rules | sql_injection | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"rules\" array; send [] explicitly  |
| 192 | POST-legacy | /api/v1/firewall/rules | control_chars | 400 | PASS | - | - | {"code":"10007","detail":"invalid character '\\x00' in string literal","message" |
| 193 | POST-legacy | /api/v1/firewall/rules | array_body | 400 | PASS | - | - | {"code":"10007","detail":"json: cannot unmarshal array into Go value of type map |
| 194 | POST-legacy | /api/v1/nat/rules | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 195 | POST-legacy | /api/v1/nat/rules | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 196 | POST-legacy | /api/v1/nat/rules | huge_1mb | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"rules\" array; send [] explicitly  |
| 197 | POST-legacy | /api/v1/nat/rules | deep_nest | 400 | PASS | - | - | {"code":"10007","detail":"invalid character ':' after object key:value pair","me |
| 198 | POST-legacy | /api/v1/nat/rules | wrong_type | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"rules\" array; send [] explicitly  |
| 199 | POST-legacy | /api/v1/nat/rules | unicode_emoji | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"rules\" array; send [] explicitly  |
| 200 | POST-legacy | /api/v1/nat/rules | sql_injection | 422 | PASS | - | - | {"code":"10099","detail":"body must contain \"rules\" array; send [] explicitly  |
| 201 | POST-legacy | /api/v1/nat/rules | control_chars | 400 | PASS | - | - | {"code":"10007","detail":"invalid character '\\x00' in string literal","message" |
| 202 | POST-legacy | /api/v1/nat/rules | array_body | 400 | PASS | - | - | {"code":"10007","detail":"json: cannot unmarshal array into Go value of type map |
| 203 | POST-legacy | /api/v1/policy/timeschedule | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 204 | POST-legacy | /api/v1/policy/timeschedule | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 205 | POST-legacy | /api/v1/policy/timeschedule | huge_1mb | 422 | PASS | - | - | {"code":"10403","detail":"to disable all time-based policies, send one rule with |
| 206 | POST-legacy | /api/v1/policy/timeschedule | deep_nest | 400 | PASS | - | - | {"code":"10389","detail":"invalid character ':' after object key:value pair","me |
| 207 | POST-legacy | /api/v1/policy/timeschedule | wrong_type | 422 | PASS | - | - | {"code":"10403","detail":"to disable all time-based policies, send one rule with |
| 208 | POST-legacy | /api/v1/policy/timeschedule | unicode_emoji | 422 | PASS | - | - | {"code":"10403","detail":"to disable all time-based policies, send one rule with |
| 209 | POST-legacy | /api/v1/policy/timeschedule | sql_injection | 422 | PASS | - | - | {"code":"10403","detail":"to disable all time-based policies, send one rule with |
| 210 | POST-legacy | /api/v1/policy/timeschedule | control_chars | 400 | PASS | - | - | {"code":"10389","detail":"invalid character '\\x00' in string literal","message" |
| 211 | POST-legacy | /api/v1/policy/timeschedule | array_body | 400 | PASS | - | - | {"code":"10389","detail":"json: cannot unmarshal array into Go value of type str |
| 212 | POST-legacy | /api/v1/firmware/confirm | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 213 | POST-legacy | /api/v1/firmware/confirm | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 214 | POST-legacy | /api/v1/firmware/confirm | huge_1mb | 422 | PASS | - | - | {"code":"10504","detail":"path points to the firmware image on the server","mess |
| 215 | POST-legacy | /api/v1/firmware/confirm | deep_nest | 422 | PASS | - | - | {"code":"10503","detail":"invalid character ':' after object key:value pair","me |
| 216 | POST-legacy | /api/v1/firmware/confirm | wrong_type | 422 | PASS | - | - | {"code":"10504","detail":"path points to the firmware image on the server","mess |
| 217 | POST-legacy | /api/v1/firmware/confirm | unicode_emoji | 422 | PASS | - | - | {"code":"10504","detail":"path points to the firmware image on the server","mess |
| 218 | POST-legacy | /api/v1/firmware/confirm | sql_injection | 422 | PASS | - | - | {"code":"10504","detail":"path points to the firmware image on the server","mess |
| 219 | POST-legacy | /api/v1/firmware/confirm | control_chars | 422 | PASS | - | - | {"code":"10503","detail":"invalid character '\\x00' in string literal","message" |
| 220 | POST-legacy | /api/v1/firmware/confirm | array_body | 422 | PASS | - | - | {"code":"10503","detail":"json: cannot unmarshal array into Go value of type str |
| 221 | POST-legacy | /api/v1/acl/rules | empty_object | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 222 | POST-legacy | /api/v1/acl/rules | spaces | 422 | PASS | - | - | {"code":"10528","detail":"请求体是空的 JSON 对象 {}，没有任何字段。这个接口会把提交的内容整份覆盖写入，空对象等于把现有配置清 |
| 223 | POST-legacy | /api/v1/acl/rules | huge_1mb | 422 | PASS | - | - | {"code":"10091","detail":"POST /acl/rules must carry at least one rule","message |
| 224 | POST-legacy | /api/v1/acl/rules | deep_nest | 400 | PASS | - | - | {"code":"10090","detail":"invalid character ':' after object key:value pair","me |
| 225 | POST-legacy | /api/v1/acl/rules | wrong_type | 422 | PASS | - | - | {"code":"10091","detail":"POST /acl/rules must carry at least one rule","message |
| 226 | POST-legacy | /api/v1/acl/rules | unicode_emoji | 422 | PASS | - | - | {"code":"10091","detail":"POST /acl/rules must carry at least one rule","message |
| 227 | POST-legacy | /api/v1/acl/rules | sql_injection | 422 | PASS | - | - | {"code":"10091","detail":"POST /acl/rules must carry at least one rule","message |
| 228 | POST-legacy | /api/v1/acl/rules | control_chars | 400 | PASS | - | - | {"code":"10090","detail":"invalid character '\\x00' in string literal","message" |
| 229 | POST-legacy | /api/v1/acl/rules | array_body | 400 | PASS | - | - | {"code":"10090","detail":"json: cannot unmarshal array into Go value of type str |
| 230 | REACH | /api/v1/tools/iperf/status | GET no-query | 200 | ACCEPTED | - | - | {"host":"","port":0,"duration":0,"protocol":"","bandwidth_bps":0,"bytes":0,"retr |
| 231 | REACH | /api/v1/tools/iperf/status | GET ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"host":"","port":0,"duration":0,"protocol":"","bandwidth_bps":0,"bytes":0,"retr |
| 232 | REACH | /api/v1/tools/iperf/status | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"host":"","port":0,"duration":0,"protocol":"","bandwidth_bps":0,"bytes":0,"retr |
| 233 | REACH | /api/v1/tools/iperf/status | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"host":"","port":0,"duration":0,"protocol":"","bandwidth_bps":0,"bytes":0,"retr |
| 234 | REACH | /api/v1/tools/capture/status | GET no-query | 200 | ACCEPTED | - | - | {"captures":[],"count":0}  |
| 235 | REACH | /api/v1/tools/capture/status | GET ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"captures":[],"count":0}  |
| 236 | REACH | /api/v1/tools/capture/status | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"captures":[],"count":0}  |
| 237 | REACH | /api/v1/tools/capture/status | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"captures":[],"count":0}  |
| 238 | REACH | /api/v1/tools/capture/fuzz-nonexistent/stop | POST no-query | 404 | PASS | - | - | {"code":"10493","detail":"no such capture id","message":"capture not found"}  |
| 239 | REACH | /api/v1/tools/capture/fuzz-nonexistent/stop | POST ?limit=abc&offset=-1 | 404 | PASS | - | - | {"code":"10493","detail":"no such capture id","message":"capture not found"}  |
| 240 | REACH | /api/v1/tools/capture/fuzz-nonexistent/stop | POST ?x=%E6%B5%8B%E8%AF%95%F0 | 404 | PASS | - | - | {"code":"10493","detail":"no such capture id","message":"capture not found"}  |
| 241 | REACH | /api/v1/tools/capture/fuzz-nonexistent/stop | POST ?x=AAAAAAAAAAAAAAAAAAAAA | 404 | PASS | - | - | {"code":"10493","detail":"no such capture id","message":"capture not found"}  |
| 242 | REACH | /api/v1/tools/capture/fuzz-nonexistent/download | GET no-query | 404 | PASS | - | - | {"code":"10493","detail":"no such capture id","message":"capture not found"}  |
| 243 | REACH | /api/v1/tools/capture/fuzz-nonexistent/download | GET ?limit=abc&offset=-1 | 404 | PASS | - | - | {"code":"10493","detail":"no such capture id","message":"capture not found"}  |
| 244 | REACH | /api/v1/tools/capture/fuzz-nonexistent/download | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 404 | PASS | - | - | {"code":"10493","detail":"no such capture id","message":"capture not found"}  |
| 245 | REACH | /api/v1/tools/capture/fuzz-nonexistent/download | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 404 | PASS | - | - | {"code":"10493","detail":"no such capture id","message":"capture not found"}  |
| 246 | REACH | /api/v1/frp/config | GET no-query | 200 | ACCEPTED | - | - | {"config":{"server_addr":"","server_port":0,"token":"","tunnels":null}}  |
| 247 | REACH | /api/v1/frp/config | GET ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"config":{"server_addr":"","server_port":0,"token":"","tunnels":null}}  |
| 248 | REACH | /api/v1/frp/config | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"config":{"server_addr":"","server_port":0,"token":"","tunnels":null}}  |
| 249 | REACH | /api/v1/frp/config | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"config":{"server_addr":"","server_port":0,"token":"","tunnels":null}}  |
| 250 | REACH | /api/v1/frp/status | GET no-query | 200 | ACCEPTED | - | - | {"running":false,"pid":0,"binary":"frpc","config":"/etc/frp/frpc.toml","binary_e |
| 251 | REACH | /api/v1/frp/status | GET ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"running":false,"pid":0,"binary":"frpc","config":"/etc/frp/frpc.toml","binary_e |
| 252 | REACH | /api/v1/frp/status | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"running":false,"pid":0,"binary":"frpc","config":"/etc/frp/frpc.toml","binary_e |
| 253 | REACH | /api/v1/frp/status | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"running":false,"pid":0,"binary":"frpc","config":"/etc/frp/frpc.toml","binary_e |
| 254 | REACH | /api/v1/tasks | GET no-query | 200 | ACCEPTED | - | - | {"tasks":[],"total":0}  |
| 255 | REACH | /api/v1/tasks | GET ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"tasks":[],"total":0}  |
| 256 | REACH | /api/v1/tasks | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"tasks":[],"total":0}  |
| 257 | REACH | /api/v1/tasks | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"tasks":[],"total":0}  |
| 258 | REACH | /api/v1/tasks/fuzz-nonexistent | GET no-query | 404 | PASS | - | - | {"code":"10516","detail":"no task with id fuzz-nonexistent","message":"task not  |
| 259 | REACH | /api/v1/tasks/fuzz-nonexistent | GET ?limit=abc&offset=-1 | 404 | PASS | - | - | {"code":"10516","detail":"no task with id fuzz-nonexistent","message":"task not  |
| 260 | REACH | /api/v1/tasks/fuzz-nonexistent | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 404 | PASS | - | - | {"code":"10516","detail":"no task with id fuzz-nonexistent","message":"task not  |
| 261 | REACH | /api/v1/tasks/fuzz-nonexistent | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 404 | PASS | - | - | {"code":"10516","detail":"no task with id fuzz-nonexistent","message":"task not  |
| 262 | REACH | /api/v1/tasks/fuzz-nonexistent/cancel | POST no-query | 409 | PASS | - | - | {"code":"10517","detail":"task \"fuzz-nonexistent\" not found","message":"cancel |
| 263 | REACH | /api/v1/tasks/fuzz-nonexistent/cancel | POST ?limit=abc&offset=-1 | 409 | PASS | - | - | {"code":"10517","detail":"task \"fuzz-nonexistent\" not found","message":"cancel |
| 264 | REACH | /api/v1/tasks/fuzz-nonexistent/cancel | POST ?x=%E6%B5%8B%E8%AF%95%F0 | 409 | PASS | - | - | {"code":"10517","detail":"task \"fuzz-nonexistent\" not found","message":"cancel |
| 265 | REACH | /api/v1/tasks/fuzz-nonexistent/cancel | POST ?x=AAAAAAAAAAAAAAAAAAAAA | 409 | PASS | - | - | {"code":"10517","detail":"task \"fuzz-nonexistent\" not found","message":"cancel |
| 266 | REACH | /api/v1/ha/config | GET no-query | 200 | ACCEPTED | - | - | {"has_secret":false,"peer_url":"","secret":"","sync_keys":null}  |
| 267 | REACH | /api/v1/ha/config | GET ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"has_secret":false,"peer_url":"","secret":"","sync_keys":null}  |
| 268 | REACH | /api/v1/ha/config | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"has_secret":false,"peer_url":"","secret":"","sync_keys":null}  |
| 269 | REACH | /api/v1/ha/config | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"has_secret":false,"peer_url":"","secret":"","sync_keys":null}  |
| 270 | REACH | /api/v1/ha/status | GET no-query | 200 | ACCEPTED | - | - | {"last_error":"","last_result":"","last_sync":"0001-01-01T00:00:00Z","peer_url": |
| 271 | REACH | /api/v1/ha/status | GET ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"last_error":"","last_result":"","last_sync":"0001-01-01T00:00:00Z","peer_url": |
| 272 | REACH | /api/v1/ha/status | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"last_error":"","last_result":"","last_sync":"0001-01-01T00:00:00Z","peer_url": |
| 273 | REACH | /api/v1/ha/status | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"last_error":"","last_result":"","last_sync":"0001-01-01T00:00:00Z","peer_url": |
| 274 | REACH | /api/v1/auth/sms/config | GET no-query | 200 | ACCEPTED | - | - | {"configured":false}  |
| 275 | REACH | /api/v1/auth/sms/config | GET ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"configured":false}  |
| 276 | REACH | /api/v1/auth/sms/config | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"configured":false}  |
| 277 | REACH | /api/v1/auth/sms/config | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"configured":false}  |
| 278 | REACH | /api/v1/auth/wechat/config | GET no-query | 200 | ACCEPTED | - | - | {"appid":"","appsecret":"","secret_set":false}  |
| 279 | REACH | /api/v1/auth/wechat/config | GET ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"appid":"","appsecret":"","secret_set":false}  |
| 280 | REACH | /api/v1/auth/wechat/config | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"appid":"","appsecret":"","secret_set":false}  |
| 281 | REACH | /api/v1/auth/wechat/config | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"appid":"","appsecret":"","secret_set":false}  |
| 282 | REACH | /api/v1/webfilter/apply-status | GET no-query | 200 | ACCEPTED | - | - | {"error":"","ok":false,"script":""}  |
| 283 | REACH | /api/v1/webfilter/apply-status | GET ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"error":"","ok":false,"script":""}  |
| 284 | REACH | /api/v1/webfilter/apply-status | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"error":"","ok":false,"script":""}  |
| 285 | REACH | /api/v1/webfilter/apply-status | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"error":"","ok":false,"script":""}  |
| 286 | REACH | /api/v1/acl/mac-filter | GET no-query | 200 | ACCEPTED | - | - | {"config":{"mode":"blacklist","macs":null}}  |
| 287 | REACH | /api/v1/acl/mac-filter | GET ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"config":{"mode":"blacklist","macs":null}}  |
| 288 | REACH | /api/v1/acl/mac-filter | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"config":{"mode":"blacklist","macs":null}}  |
| 289 | REACH | /api/v1/acl/mac-filter | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"config":{"mode":"blacklist","macs":null}}  |
| 290 | REACH | /api/v1/security/mac | GET no-query | 200 | ACCEPTED | - | - | {"config":{"mode":"blacklist","macs":null}}  |
| 291 | REACH | /api/v1/security/mac | GET ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"config":{"mode":"blacklist","macs":null}}  |
| 292 | REACH | /api/v1/security/mac | GET ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"config":{"mode":"blacklist","macs":null}}  |
| 293 | REACH | /api/v1/security/mac | GET ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"config":{"mode":"blacklist","macs":null}}  |
| 294 | REACH | /api/v1/frp/stop | POST no-query | 200 | ACCEPTED | - | - | {"status":{"running":false,"pid":0,"binary":"frpc","config":"/etc/frp/frpc.toml" |
| 295 | REACH | /api/v1/frp/stop | POST ?limit=abc&offset=-1 | 200 | ACCEPTED | - | - | {"status":{"running":false,"pid":0,"binary":"frpc","config":"/etc/frp/frpc.toml" |
| 296 | REACH | /api/v1/frp/stop | POST ?x=%E6%B5%8B%E8%AF%95%F0 | 200 | ACCEPTED | - | - | {"status":{"running":false,"pid":0,"binary":"frpc","config":"/etc/frp/frpc.toml" |
| 297 | REACH | /api/v1/frp/stop | POST ?x=AAAAAAAAAAAAAAAAAAAAA | 200 | ACCEPTED | - | - | {"status":{"running":false,"pid":0,"binary":"frpc","config":"/etc/frp/frpc.toml" |

## 结论

297 条用例无 5xx、无 500、无 Go 栈泄露、无 XSS 反射；新增端点 139 条全部返回 4xx，LEGACY/REACH 有 52 条 2xx（既有宽容校验，非本轮回归）。
