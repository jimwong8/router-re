package server

// DDNS 多云签名预览（aliyun/cloudflare/dnspod）：只生成待发请求与签名供核对，绝不调用上游。
// 硬约束：密钥原文不得出现在响应中，一律经 maskDDNSSecret 只展示后 4 位；派生签名（如阿里云 Signature、DNSPod TC3 Signature）可完整展示。非法参数 → 422 + 13921。
import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/ddns"
)

func (s *Server) registerDDNSMultiRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/ddns/preview", s.auth(s.handleDDNSMultiPreview))
	mux.HandleFunc("GET /api/v1/ddns/providers", s.auth(s.handleDDNSProviders))
}

// maskDDNSSecret 脱敏：密钥只展示后 4 位（长度 <=4 则全掩盖）。
func maskDDNSSecret(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 4 {
		return "****"
	}
	return "****" + s[len(s)-4:]
}
func ddnsPreviewErr(w http.ResponseWriter, detail string) {
	writeJSON(w, http.StatusUnprocessableEntity, errBody(13921, "invalid ddns preview", detail))
}

// handleDDNSProviders 列出支持的服务商及其必需字段。
func (s *Server) handleDDNSProviders(w http.ResponseWriter, r *http.Request) {
	providers := []ddnsProviderInfo{
		{Name: "aliyun", Required: []string{"access_key_id", "access_key_secret", "domain", "rr", "record_type", "value"}, Auth: "access_key_id+access_key_secret"},
		{Name: "cloudflare", Required: []string{"token", "domain", "rr", "record_type", "value"}, Auth: "token (Bearer)"},
		{Name: "dnspod", Required: []string{"domain", "rr", "record_type", "value", "access_key_id", "access_key_secret", "token"}, Auth: "access_key_id+access_key_secret 或 token（二选一）"},
	}
	writeJSON(w, http.StatusOK, providers)
}

// cloudflareFQDN 把 rr+domain 拼成 Cloudflare 的 name（rr 为 @ 或已是全名时原样）。
func cloudflareFQDN(rr, domain string) string {
	rr, domain = strings.TrimSpace(rr), strings.TrimSpace(domain)
	if rr == "" || rr == "@" {
		return domain
	}
	if rr == domain || strings.HasSuffix(rr, "."+domain) {
		return rr
	}
	return rr + "." + domain
}

// ddnsCloudflarePreview 生成 Cloudflare 请求预览：Bearer token 经 maskDDNSSecret 脱敏，body 为 {type,name,content,ttl}；带 zone_id+record_id 时 PUT 更新，否则 POST 新建（zone 用域名占位并在 note 说明）。
func (s *Server) ddnsCloudflarePreview(w http.ResponseWriter, body *ddnsPreviewBody, domain, rr, recordType, value string, ttlInt int) {
	token := body.token()
	if token == "" {
		ddnsPreviewErr(w, "cloudflare 缺少凭据：token 为必填")
		return
	}
	zoneID, recordID := strings.TrimSpace(body.ZoneID), strings.TrimSpace(body.RecordID)
	zone, zoneIsPlaceholder := zoneID, false
	if zone == "" {
		zone, zoneIsPlaceholder = domain, true
	} // 无 zone_id 时用域名占位，真实更新前需换成 zone_id
	base := "https://api.cloudflare.com/client/v4/zones/" + url.PathEscape(zone)
	method, reqURL := http.MethodPost, base+"/dns_records"
	if zoneID != "" && recordID != "" {
		method, reqURL = http.MethodPut, base+"/dns_records/"+url.PathEscape(recordID)
	}
	note := "仅生成预览请求，未调用 Cloudflare 上游；Authorization 仅展示 token 后 4 位。"
	if zoneIsPlaceholder {
		note += "URL 中的 zone 为域名占位，真实更新前需替换为该域名的 zone_id。"
	}
	writeJSON(w, http.StatusOK, ddnsPreviewResp{Provider: "cloudflare", Request: ddnsPreviewRequest{Method: method, URL: reqURL, Headers: map[string]string{"Authorization": "Bearer " + maskDDNSSecret(token), "Content-Type": "application/json"}, Body: map[string]interface{}{"type": strings.ToUpper(recordType), "name": cloudflareFQDN(rr, domain), "content": value, "ttl": ttlInt}}, Note: note})
}

// ddnsDNSPodPreview 分发 DNSPod 凭据：AK/SK 走腾讯云 TC3 签名，仅 token 时走经典 dnsapi.cn 的 login_token。
func (s *Server) ddnsDNSPodPreview(w http.ResponseWriter, body *ddnsPreviewBody, domain, rr, recordType, value string, ttlInt int, ttlStr string) {
	akID, akSecret, token := body.accessKeyID(), body.accessKeySecret(), body.token()
	recordTypeU := strings.ToUpper(recordType)
	if akSecret != "" {
		if akID == "" {
			ddnsPreviewErr(w, "dnspod 缺少凭据：使用 access_key_secret 时 access_key_id 为必填")
			return
		}
		s.ddnsDNSPodTC3Preview(w, body, akID, akSecret, domain, rr, recordTypeU, value, ttlInt)
		return
	}
	if akID != "" && token == "" {
		ddnsPreviewErr(w, "dnspod 缺少凭据：access_key_id 需与 access_key_secret 或 token 配对")
		return
	}
	if token == "" {
		ddnsPreviewErr(w, "dnspod 缺少凭据：请提供 access_key_id+access_key_secret（腾讯云 TC3 签名）或 token（经典 login_token）")
		return
	}
	s.ddnsDNSPodLegacyPreview(w, body, akID, token, domain, rr, recordTypeU, value, ttlStr)
}
func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// tencentTC3Signature 按腾讯云 TC3-HMAC-SHA256 官方规则为 POST 请求签名：
// canonicalRequest（方法/路径/头/payload 哈希）→ stringToSign（算法/时间/
// scope/规范请求哈希）→ TC3+secret 派生的签名密钥链 → hex 签名。
func tencentTC3Signature(secretKey, host, payload string, ts int64) (signature, scope string) {
	date := time.Unix(ts, 0).UTC().Format("2006-01-02")
	scope = date + "/dnspod/tc3_request"
	canonicalRequest := "POST\n/\n\n" +
		"content-type:application/json; charset=utf-8\nhost:" + host + "\n\n" +
		"content-type;host\n" + sha256Hex(payload)
	stringToSign := "TC3-HMAC-SHA256\n" + strconv.FormatInt(ts, 10) + "\n" + scope + "\n" + sha256Hex(canonicalRequest)
	kDate := hmacSHA256([]byte("TC3"+secretKey), date)
	kService := hmacSHA256(kDate, "dnspod")
	kSigning := hmacSHA256(kService, "tc3_request")
	return hex.EncodeToString(hmacSHA256(kSigning, stringToSign)), scope
}

// ddnsDNSPodTC3Preview 生成腾讯云 DNSPod 现行 API 预览：POST
// dnspod.tencentcloudapi.com，Authorization 里 Credential 只显示 AKID
// 后 4 位，Signature 即本条请求的 sign（派生哈希，完整展示供核对）。
func (s *Server) ddnsDNSPodTC3Preview(w http.ResponseWriter, body *ddnsPreviewBody, akID, akSecret, domain, rr, recordTypeU, value string, ttlInt int) {
	const host = "dnspod.tencentcloudapi.com"
	recordLine := strings.TrimSpace(body.RecordLine)
	if recordLine == "" {
		recordLine = "默认"
	}
	payloadBytes, err := json.Marshal(map[string]interface{}{
		"Domain": domain, "SubDomain": rr, "RecordType": recordTypeU,
		"RecordLine": recordLine, "Value": value, "TTL": ttlInt,
	})
	if err != nil {
		ddnsPreviewErr(w, "dnspod 请求体生成失败："+err.Error())
		return
	}
	ts := time.Now().Unix()
	signature, scope := tencentTC3Signature(akSecret, host, string(payloadBytes), ts)
	auth := fmt.Sprintf("TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=content-type;host, Signature=%s",
		maskDDNSSecret(akID), scope, signature)
	writeJSON(w, http.StatusOK, ddnsPreviewResp{
		Provider: "dnspod",
		Request: ddnsPreviewRequest{
			Method: http.MethodPost,
			URL:    "https://" + host + "/",
			Headers: map[string]string{
				"Authorization":  auth,
				"Content-Type":   "application/json; charset=utf-8",
				"Host":           host,
				"X-TC-Action":    "CreateRecord",
				"X-TC-Timestamp": strconv.FormatInt(ts, 10),
				"X-TC-Version":   "2021-03-23",
			},
			Body: json.RawMessage(payloadBytes),
			Sign: signature,
		},
		Note: "仅生成预览请求，未调用 DNSPod 上游；已按腾讯云 TC3-HMAC-SHA256 官方规则生成 sign（Signature），密钥仅展示后 4 位。",
	})
}

// dnspodLegacySign 经典接口的 MD5 sign 规则：口令(login_token 明文) +
// "&" + 排序后参数的 k=v 拼接，取 MD5 hex。经典接口本身靠 login_token
// 鉴权没有 sign 参数，这个 sign 只供核对参数拼接，Body 回显时已脱敏。
func dnspodLegacySign(loginToken string, params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k != "login_token" && k != "sign" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(loginToken)
	for _, k := range keys {
		b.WriteString("&" + k + "=" + params[k])
	}
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// ddnsDNSPodLegacyPreview 生成经典 DNSPod 接口（dnsapi.cn/Record.Create）
// 预览：login_token 形态为 ID,Token，回显时整体脱敏只留后 4 位。
func (s *Server) ddnsDNSPodLegacyPreview(w http.ResponseWriter, body *ddnsPreviewBody, akID, token, domain, rr, recordTypeU, value, ttlStr string) {
	loginToken := token
	if !strings.Contains(token, ",") && strings.TrimSpace(akID) != "" {
		loginToken = strings.TrimSpace(akID) + "," + token
	}
	recordLine := strings.TrimSpace(body.RecordLine)
	if recordLine == "" {
		recordLine = "default"
	}
	params := map[string]string{
		"format": "json", "domain": domain, "sub_domain": rr,
		"record_type": recordTypeU, "record_line": recordLine,
		"value": value, "ttl": ttlStr, "login_token": loginToken,
	}
	sign := dnspodLegacySign(loginToken, params)
	display := make(map[string]string, len(params)+1)
	for k, v := range params {
		display[k] = v
	}
	display["login_token"] = maskDDNSSecret(loginToken)
	display["sign"] = sign
	writeJSON(w, http.StatusOK, ddnsPreviewResp{
		Provider: "dnspod",
		Request: ddnsPreviewRequest{
			Method: http.MethodPost,
			URL:    "https://dnsapi.cn/Record.Create",
			Headers: map[string]string{
				"Content-Type": "application/x-www-form-urlencoded",
				"User-Agent":   "router-re/ddns-preview",
			},
			Body: display,
			Sign: sign,
		},
		Note: "仅生成预览请求，未调用 DNSPod 上游；经典接口以 login_token（ID,Token）鉴权，sign 为口令+排序参数的 MD5 摘要供核对参数拼接，login_token 仅展示后 4 位。",
	})
}

// ddnsAliyunPreview 与既有 /ddns/ali-preview 完全一致：走 ddns.AliDNSRPCParams
// 生成 HMAC-SHA1 签名的 RPC 参数表，再由 BuildAliDNSUpdateURL 拼 URL。
// AccessKeyId 是标识符不是密钥，URL 里照既有行为完整出现；
// access_key_secret 原文不回显，签名是派生哈希。
func (s *Server) ddnsAliyunPreview(w http.ResponseWriter, body *ddnsPreviewBody, domain, rr, recordType, value, ttlStr string) {
	akID := body.accessKeyID()
	akSecret := body.accessKeySecret()
	if akID == "" || akSecret == "" {
		ddnsPreviewErr(w, "aliyun 缺少凭据：access_key_id 与 access_key_secret 为必填")
		return
	}
	params, err := ddns.AliDNSRPCParams(akID, akSecret, "UpdateDomainRecord", domain, rr, recordType, value, ttlStr, time.Now())
	if err != nil {
		ddnsPreviewErr(w, "阿里云参数校验失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ddnsPreviewResp{
		Provider: "aliyun",
		Request: ddnsPreviewRequest{
			Method:  http.MethodGet,
			URL:     ddns.BuildAliDNSUpdateURL(params),
			Headers: map[string]string{},
			Params:  params,
		},
		Note: "仅生成预览请求，未调用阿里云上游；签名与 /ddns/ali-preview 的生成规则一致，access_key_secret 不回显。",
	})
}

// ---- 请求/响应类型与字段归一化 ----

// ddnsProviderInfo 是一个 DDNS 服务商的必填字段清单（GET /ddns/providers）。
type ddnsProviderInfo struct {
	Name     string   `json:"name"`
	Required []string `json:"required"`
	Auth     string   `json:"auth,omitempty"`
}

// ddnsPreviewRequest 是「将要发出的请求」的预览：方法、URL、请求头（脱敏），
// 以及可选的 body/params/sign，便于核对签名与参数拼接。
type ddnsPreviewRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    interface{}       `json:"body,omitempty"`
	Params  map[string]string `json:"params,omitempty"`
	Sign    string            `json:"sign,omitempty"`
}

type ddnsPreviewResp struct {
	Provider string             `json:"provider"`
	Request  ddnsPreviewRequest `json:"request"`
	Note     string             `json:"note"`
}

// ddnsPreviewBody 是 POST /api/v1/ddns/preview 的请求体。
// 别名字段（subdomain/type/api_token/secret_id/secret_key）只是兼容入口，
// 规范字段以约定为准：provider/domain/rr/record_type/value/ttl + 凭据。
type ddnsPreviewBody struct {
	Provider        string          `json:"provider"`
	Domain          string          `json:"domain"`
	RR              string          `json:"rr"`
	SubDomain       string          `json:"subdomain"`
	SubDomain2      string          `json:"sub_domain"`
	Name            string          `json:"name"`
	RecordType      string          `json:"record_type"`
	TypeAlias       string          `json:"type"`
	Value           string          `json:"value"`
	TTL             json.RawMessage `json:"ttl"`
	Token           string          `json:"token"`
	APIToken        string          `json:"api_token"`
	AccessKeyID     string          `json:"access_key_id"`
	AccessKeySecret string          `json:"access_key_secret"`
	SecretID        string          `json:"secret_id"`
	SecretKey       string          `json:"secret_key"`
	ZoneID          string          `json:"zone_id"`
	RecordID        string          `json:"record_id"`
	RecordLine      string          `json:"record_line"`
}

func (b *ddnsPreviewBody) rr() string {
	for _, v := range []string{b.RR, b.SubDomain, b.SubDomain2, b.Name} {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (b *ddnsPreviewBody) recordType() string {
	if strings.TrimSpace(b.RecordType) != "" {
		return strings.TrimSpace(b.RecordType)
	}
	return strings.TrimSpace(b.TypeAlias)
}

func (b *ddnsPreviewBody) token() string {
	if strings.TrimSpace(b.Token) != "" {
		return strings.TrimSpace(b.Token)
	}
	return strings.TrimSpace(b.APIToken)
}

func (b *ddnsPreviewBody) accessKeyID() string {
	if strings.TrimSpace(b.AccessKeyID) != "" {
		return strings.TrimSpace(b.AccessKeyID)
	}
	return strings.TrimSpace(b.SecretID)
}

func (b *ddnsPreviewBody) accessKeySecret() string {
	if strings.TrimSpace(b.AccessKeySecret) != "" {
		return strings.TrimSpace(b.AccessKeySecret)
	}
	return strings.TrimSpace(b.SecretKey)
}

// parseDDNSPreviewTTL 把 ttl（数字或字符串）归一成秒数，缺省/0 视为 600。
func parseDDNSPreviewTTL(raw json.RawMessage) (int, string, error) {
	if len(raw) == 0 {
		return 600, "600", nil
	}
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	s = strings.TrimSpace(s)
	if s == "null" || s == "" {
		return 600, "600", nil
	}
	if n, err := strconv.Atoi(s); err == nil {
		if n == 0 {
			return 600, "600", nil
		}
		if n < 0 {
			return 0, "", fmt.Errorf("ttl 必须为正整数秒，收到 %d", n)
		}
		return n, strconv.Itoa(n), nil
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f == float64(int64(f)) {
		if n := int(f); n > 0 {
			return n, strconv.Itoa(n), nil
		} else if n == 0 {
			return 600, "600", nil
		}
		return 0, "", fmt.Errorf("ttl 必须为正整数秒，收到 %s", s)
	}
	return 0, "", fmt.Errorf("ttl 必须是整数秒（如 600），收到 %s", s)
}

// handleDDNSMultiPreview 按 provider 生成签名与请求预览。绝不调用上游。
func (s *Server) handleDDNSMultiPreview(w http.ResponseWriter, r *http.Request) {
	var body ddnsPreviewBody
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		ddnsPreviewErr(w, "请求体不是合法 JSON，或含未知字段："+err.Error())
		return
	}
	provider := strings.ToLower(strings.TrimSpace(body.Provider))
	switch provider {
	case "aliyun", "cloudflare", "dnspod":
	default:
		ddnsPreviewErr(w, fmt.Sprintf("未知 provider「%s」，仅支持 aliyun、cloudflare、dnspod", body.Provider))
		return
	}
	domain := strings.TrimSpace(body.Domain)
	rr := body.rr()
	recordType := body.recordType()
	value := strings.TrimSpace(body.Value)
	var missing []string
	if domain == "" {
		missing = append(missing, "domain")
	}
	if rr == "" {
		missing = append(missing, "rr")
	}
	if recordType == "" {
		missing = append(missing, "record_type")
	}
	if value == "" {
		missing = append(missing, "value")
	}
	if len(missing) > 0 {
		ddnsPreviewErr(w, "缺少必填字段："+strings.Join(missing, "、"))
		return
	}
	ttlInt, ttlStr, err := parseDDNSPreviewTTL(body.TTL)
	if err != nil {
		ddnsPreviewErr(w, err.Error())
		return
	}
	switch provider {
	case "aliyun":
		s.ddnsAliyunPreview(w, &body, domain, rr, recordType, value, ttlStr)
	case "cloudflare":
		s.ddnsCloudflarePreview(w, &body, domain, rr, recordType, value, ttlInt)
	case "dnspod":
		s.ddnsDNSPodPreview(w, &body, domain, rr, recordType, value, ttlInt, ttlStr)
	}
}
