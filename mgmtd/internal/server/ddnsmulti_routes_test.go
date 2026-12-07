package server

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/ddns"
)

type ddnsPreviewTestResp struct {
	Provider string `json:"provider"`
	Request  struct {
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    json.RawMessage   `json:"body"`
		Params  map[string]string `json:"params"`
		Sign    string            `json:"sign"`
	} `json:"request"`
	Note string `json:"note"`
	Code string `json:"code"`
}

func ddnsMultiTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	s := New(Config{
		Addr:               ":8080",
		SecretKey:          []byte("0123456789abcdef0123456789abcdef"),
		SkipAsyncReconcile: true,
	})
	return s, loginTokenAs(t, s, "admin", "admin123")
}

func ddnsMultiDo(t *testing.T, s *Server, tok, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rd *strings.Reader
	if body != "" {
		rd = strings.NewReader(body)
	} else {
		rd = strings.NewReader("")
	}
	req := httptest.NewRequest(http.MethodPost, path, rd)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	return rr
}

func assertSecretNotLeaked(t *testing.T, rr *httptest.ResponseRecorder, secrets ...string) {
	t.Helper()
	raw := rr.Body.String()
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		if strings.Contains(raw, secret) {
			t.Fatalf("响应泄露了完整密钥 %q：%s", secret, raw)
		}
		if len(secret) > 4 && !strings.Contains(raw, secret[len(secret)-4:]) {
			t.Fatalf("响应应展示密钥后4位 ****%s，响应：%s", secret[len(secret)-4:], raw)
		}
	}
}

func TestDDNSProviders(t *testing.T) {
	s, tok := ddnsMultiTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/ddns/providers", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rr := httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("providers: got %d body=%s", rr.Code, rr.Body.String())
	}
	var providers []struct {
		Name     string   `json:"name"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &providers); err != nil {
		t.Fatalf("providers 不是数组: %v body=%s", err, rr.Body.String())
	}
	got := map[string][]string{}
	for _, p := range providers {
		got[p.Name] = p.Required
	}
	for _, want := range []string{"aliyun", "cloudflare", "dnspod"} {
		reqFields, ok := got[want]
		if !ok {
			t.Fatalf("providers 缺 %s，实际 %v", want, got)
		}
		if len(reqFields) == 0 {
			t.Fatalf("%s required 为空", want)
		}
	}
	contains := func(list []string, v string) bool {
		for _, x := range list {
			if x == v {
				return true
			}
		}
		return false
	}
	if !contains(got["aliyun"], "access_key_id") || !contains(got["aliyun"], "access_key_secret") {
		t.Fatalf("aliyun required=%v", got["aliyun"])
	}
	if !contains(got["cloudflare"], "token") {
		t.Fatalf("cloudflare required=%v", got["cloudflare"])
	}
	if !contains(got["dnspod"], "access_key_id") || !contains(got["dnspod"], "token") {
		t.Fatalf("dnspod required=%v", got["dnspod"])
	}

	// 未鉴权必须 401。
	req = httptest.NewRequest(http.MethodGet, "/api/v1/ddns/providers", nil)
	rr = httptest.NewRecorder()
	s.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("providers 未鉴权: got %d", rr.Code)
	}
}

func TestDDNSPreviewCloudflareMasksToken(t *testing.T) {
	s, tok := ddnsMultiTestServer(t)
	token := "cf-token-SECRETvalue1234wxyz"

	body := fmt.Sprintf(`{"provider":"cloudflare","domain":"example.com","rr":"www","record_type":"A","value":"1.2.3.4","ttl":600,"token":%q}`, token)
	rr := ddnsMultiDo(t, s, tok, "/api/v1/ddns/preview", body)
	if rr.Code != http.StatusOK {
		t.Fatalf("cloudflare preview: got %d body=%s", rr.Code, rr.Body.String())
	}
	assertSecretNotLeaked(t, rr, token)

	var resp ddnsPreviewTestResp
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Provider != "cloudflare" {
		t.Fatalf("provider=%q", resp.Provider)
	}
	if resp.Request.Method != http.MethodPost {
		t.Fatalf("method=%q", resp.Request.Method)
	}
	if !strings.Contains(resp.Request.URL, "api.cloudflare.com/client/v4/zones/") || !strings.Contains(resp.Request.URL, "dns_records") {
		t.Fatalf("url=%q", resp.Request.URL)
	}
	if resp.Request.Headers["Authorization"] != "Bearer ****wxyz" {
		t.Fatalf("Authorization=%q", resp.Request.Headers["Authorization"])
	}
	if resp.Note == "" {
		t.Fatal("note 为空")
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(resp.Request.Body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["name"] != "www.example.com" || payload["content"] != "1.2.3.4" || payload["type"] != "A" {
		t.Fatalf("body=%v", payload)
	}

	// 带 zone_id+record_id 时走 PUT 更新已有记录。
	body = fmt.Sprintf(`{"provider":"cloudflare","domain":"example.com","rr":"www","record_type":"A","value":"5.6.7.8","token":%q,"zone_id":"zone123","record_id":"rec456"}`, token)
	rr = ddnsMultiDo(t, s, tok, "/api/v1/ddns/preview", body)
	if rr.Code != http.StatusOK {
		t.Fatalf("cloudflare PUT preview: got %d body=%s", rr.Code, rr.Body.String())
	}
	assertSecretNotLeaked(t, rr, token)
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Request.Method != http.MethodPut || !strings.Contains(resp.Request.URL, "/zones/zone123/dns_records/rec456") {
		t.Fatalf("PUT 预览异常: %+v", resp.Request)
	}
}

func testTC3Sign(secretKey, payload string, ts int64) string {
	const host = "dnspod.tencentcloudapi.com"
	const service = "dnspod"
	tStr := strconv.FormatInt(ts, 10)
	date := time.Unix(ts, 0).UTC().Format("2006-01-02")
	scope := date + "/" + service + "/tc3_request"
	shaHex := func(b []byte) string { return hex.EncodeToString(b) }
	payloadHash := sha256.Sum256([]byte(payload))
	canonical := "POST\n/\n\ncontent-type:application/json; charset=utf-8\nhost:" + host + "\n\ncontent-type;host\n" + hex.EncodeToString(payloadHash[:])
	canonHash := sha256.Sum256([]byte(canonical))
	toSign := "TC3-HMAC-SHA256\n" + tStr + "\n" + scope + "\n" + hex.EncodeToString(canonHash[:])
	_ = shaHex
	mac := func(key []byte, data string) []byte {
		m := hmac.New(sha256.New, key)
		m.Write([]byte(data))
		return m.Sum(nil)
	}
	kDate := mac([]byte("TC3"+secretKey), date)
	kService := mac(kDate, service)
	kSigning := mac(kService, "tc3_request")
	return hex.EncodeToString(mac(kSigning, toSign))
}

func TestDDNSPreviewDNSPodTC3Sign(t *testing.T) {
	s, tok := ddnsMultiTestServer(t)
	akID := "AKIDdnspod1234567890wxyz"
	secret := "dnspodSecretKey-abcdef1234567890ZZZZ"

	body := fmt.Sprintf(`{"provider":"dnspod","domain":"example.com","rr":"www","record_type":"A","value":"1.2.3.4","ttl":600,"access_key_id":%q,"access_key_secret":%q}`, akID, secret)
	rr := ddnsMultiDo(t, s, tok, "/api/v1/ddns/preview", body)
	if rr.Code != http.StatusOK {
		t.Fatalf("dnspod TC3 preview: got %d body=%s", rr.Code, rr.Body.String())
	}
	// secret 与完整 AKID 都不得出现；secret 后4位也无需展示（只断言不泄露原文）。
	raw := rr.Body.String()
	if strings.Contains(raw, secret) {
		t.Fatalf("泄露 access_key_secret: %s", raw)
	}
	if strings.Contains(raw, akID) {
		t.Fatalf("泄露完整 access_key_id: %s", raw)
	}
	if !strings.Contains(raw, "****"+akID[len(akID)-4:]) {
		t.Fatalf("Authorization 应只展示 AKID 后4位: %s", raw)
	}

	var resp ddnsPreviewTestResp
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Provider != "dnspod" || resp.Request.Method != http.MethodPost {
		t.Fatalf("resp=%+v", resp)
	}
	if !strings.Contains(resp.Request.URL, "dnspod.tencentcloudapi.com") {
		t.Fatalf("url=%q", resp.Request.URL)
	}
	if len(resp.Request.Sign) != 64 {
		t.Fatalf("sign 应为 64 位 TC3 签名，got %q", resp.Request.Sign)
	}
	if _, err := hex.DecodeString(resp.Request.Sign); err != nil {
		t.Fatalf("sign 非 hex: %v", err)
	}
	auth := resp.Request.Headers["Authorization"]
	if !strings.Contains(auth, "TC3-HMAC-SHA256 Credential=****") || !strings.Contains(auth, "Signature="+resp.Request.Sign) {
		t.Fatalf("Authorization=%q", auth)
	}
	if resp.Request.Headers["X-TC-Action"] != "CreateRecord" {
		t.Fatalf("X-TC-Action=%q", resp.Request.Headers["X-TC-Action"])
	}

	// 用响应里的 timestamp 与 body 独立重算 TC3 签名，必须一致。
	ts, err := strconv.ParseInt(resp.Request.Headers["X-TC-Timestamp"], 10, 64)
	if err != nil {
		t.Fatalf("timestamp: %v", err)
	}
	var payloadMap map[string]interface{}
	if err := json.Unmarshal(resp.Request.Body, &payloadMap); err != nil {
		t.Fatal(err)
	}
	if payloadMap["Domain"] != "example.com" || payloadMap["SubDomain"] != "www" || payloadMap["Value"] != "1.2.3.4" {
		t.Fatalf("payload=%v", payloadMap)
	}
	payloadBytes, _ := json.Marshal(payloadMap)
	want := testTC3Sign(secret, string(payloadBytes), ts)
	if want != resp.Request.Sign {
		t.Fatalf("TC3 sign 不匹配:\n got %s\nwant %s\npayload=%s", resp.Request.Sign, want, payloadBytes)
	}
}

func TestDDNSPreviewDNSPodLegacyToken(t *testing.T) {
	s, tok := ddnsMultiTestServer(t)
	token := "legacyTokenSECRET9876abcd"

	body := fmt.Sprintf(`{"provider":"dnspod","domain":"example.com","rr":"www","record_type":"A","value":"9.9.9.9","token":%q}`, token)
	rr := ddnsMultiDo(t, s, tok, "/api/v1/ddns/preview", body)
	if rr.Code != http.StatusOK {
		t.Fatalf("dnspod legacy preview: got %d body=%s", rr.Code, rr.Body.String())
	}
	assertSecretNotLeaked(t, rr, token)

	var resp ddnsPreviewTestResp
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Request.Method != http.MethodPost || !strings.Contains(resp.Request.URL, "dnsapi.cn/Record.Create") {
		t.Fatalf("request=%+v", resp.Request)
	}
	if len(resp.Request.Sign) != 32 {
		t.Fatalf("legacy sign 应为 32 位 MD5，got %q", resp.Request.Sign)
	}
	var form map[string]string
	if err := json.Unmarshal(resp.Request.Body, &form); err != nil {
		t.Fatal(err)
	}
	if form["login_token"] != "****abcd" {
		t.Fatalf("login_token 脱敏=%q", form["login_token"])
	}
	if form["sign"] != resp.Request.Sign {
		t.Fatalf("body sign 与 request.sign 不一致")
	}
	// 独立重算 MD5 口令+排序参数。
	keys := make([]string, 0, len(form))
	for k := range form {
		if k == "login_token" || k == "sign" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(token)
	for _, k := range keys {
		b.WriteString("&" + k + "=" + form[k])
	}
	sum := md5.Sum([]byte(b.String()))
	if hex.EncodeToString(sum[:]) != resp.Request.Sign {
		t.Fatalf("legacy sign 重算不一致: got %s", resp.Request.Sign)
	}
}

func TestDDNSPreviewAliyunConsistentWithAliPreview(t *testing.T) {
	s, tok := ddnsMultiTestServer(t)
	akID := "LTAI5t1234567890abcd"
	secret := "testsecret9876543210extraSECRET"

	body := fmt.Sprintf(`{"provider":"aliyun","domain":"example.com","rr":"www","record_type":"A","value":"1.2.3.4","ttl":600,"access_key_id":%q,"access_key_secret":%q}`, akID, secret)
	rr := ddnsMultiDo(t, s, tok, "/api/v1/ddns/preview", body)
	if rr.Code != http.StatusOK {
		t.Fatalf("aliyun preview: got %d body=%s", rr.Code, rr.Body.String())
	}
	// access_key_secret 原文不能出现（AccessKeyId 是标识符，按既有 ali-preview 行为在 URL 中）。
	if strings.Contains(rr.Body.String(), secret) {
		t.Fatalf("泄露 access_key_secret: %s", rr.Body.String())
	}

	var resp ddnsPreviewTestResp
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Provider != "aliyun" || resp.Request.Method != http.MethodGet {
		t.Fatalf("resp=%+v", resp)
	}
	if !strings.Contains(resp.Request.URL, "alidns.aliyuncs.com") || !strings.Contains(resp.Request.URL, "Signature=") {
		t.Fatalf("url=%q", resp.Request.URL)
	}
	// 用 URL 参数独立复算签名（与既有 AliDNSSign 同规则）：参数表去掉 Signature。
	u, err := url.Parse(resp.Request.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	sig := q.Get("Signature")
	params := map[string]string{}
	for k, vs := range q {
		if k == "Signature" {
			continue
		}
		params[k] = vs[0]
	}
	if want := ddns.AliDNSSign(secret, "GET", params); want != sig {
		t.Fatalf("阿里云签名与既有规则不一致:\n got %s\nwant %s", sig, want)
	}
	if params["Action"] != "UpdateDomainRecord" || params["DomainName"] != "example.com" || params["RR"] != "www" {
		t.Fatalf("params=%v", params)
	}
}

func TestDDNSPreviewErrors(t *testing.T) {
	s, tok := ddnsMultiTestServer(t)

	// 未知 provider → 422 + 13921（带中文原因）。
	body := `{"provider":"route53","domain":"example.com","rr":"www","record_type":"A","value":"1.2.3.4","token":"x12345678"}`
	rr := ddnsMultiDo(t, s, tok, "/api/v1/ddns/preview", body)
	if rr.Code != 422 {
		t.Fatalf("未知 provider: got %d body=%s", rr.Code, rr.Body.String())
	}
	var ebody map[string]string
	_ = json.Unmarshal(rr.Body.Bytes(), &ebody)
	if ebody["code"] != "13921" {
		t.Fatalf("未知 provider code=%v body=%s", ebody["code"], rr.Body.String())
	}
	if !strings.Contains(ebody["detail"], "未知 provider") {
		t.Fatalf("未知 provider detail 应含中文原因，got %q", ebody["detail"])
	}

	// 缺凭据 → 422 + 13921，且不泄露任何东西。
	body = `{"provider":"cloudflare","domain":"example.com","rr":"www","record_type":"A","value":"1.2.3.4"}`
	rr = ddnsMultiDo(t, s, tok, "/api/v1/ddns/preview", body)
	if rr.Code != 422 {
		t.Fatalf("cloudflare 缺 token: got %d body=%s", rr.Code, rr.Body.String())
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &ebody)
	if ebody["code"] != "13921" {
		t.Fatalf("缺 token code=%v", ebody["code"])
	}

	// 缺必填字段 → 422 + 13921。
	body = `{"provider":"cloudflare","token":"tok12345678"}`
	rr = ddnsMultiDo(t, s, tok, "/api/v1/ddns/preview", body)
	if rr.Code != 422 {
		t.Fatalf("缺字段: got %d body=%s", rr.Code, rr.Body.String())
	}

	// 未鉴权 → 401。
	rr = ddnsMultiDo(t, s, "", "/api/v1/ddns/preview", `{"provider":"cloudflare"}`)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("preview 未鉴权: got %d", rr.Code)
	}
}
