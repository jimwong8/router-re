package ddns

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"
)

// independent signature implementation (does not call AliDNSSign)
func aliManualSig(secret string, params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(url.QueryEscape(k))
		b.WriteString("=")
		b.WriteString(url.QueryEscape(params[k]))
		b.WriteString("&")
	}
	qs := strings.TrimSuffix(b.String(), "&")
	canonical := "GET&%2F&" + url.QueryEscape(qs)
	mac := hmac.New(sha1.New, []byte(secret+"&"))
	mac.Write([]byte(canonical))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func TestAliDNSRPCParamsSignature(t *testing.T) {
	ts := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	params, err := AliDNSRPCParams("LTAI5t1234567890abcd", "testsecret1234567890extra", "UpdateDomainRecord", "example.com", "www", "A", "1.2.3.4", "600", ts)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"Action", "Version", "SignatureMethod", "Format", "SignatureNonce", "Timestamp", "Signature"} {
		v, ok := params[k]
		if !ok || v == "" {
			t.Fatalf("missing %s", k)
		}
	}
	if params["Timestamp"] != "2024-01-02T03:04:05Z" {
		t.Fatalf("timestamp=%s", params["Timestamp"])
	}
	// independently compute expected sig over params minus Signature
	sub := make(map[string]string)
	for k, v := range params {
		if k != "Signature" {
			sub[k] = v
		}
	}
	want := aliManualSig("testsecret1234567890extra", sub)
	if params["Signature"] != want {
		t.Fatalf("sig mismatch got %s want %s", params["Signature"], want)
	}
}

func TestAliKeyValidation(t *testing.T) {
	cases := []struct {
		id, secret string
		wantErr    bool
	}{
		{"LTAI5t1234567890abcd", "testsecret1234567890extra", false},
		{"XXXX5t1234567890abcd", "testsecret1234567890extra", true},
		{"LTAIshort", "testsecret1234567890extra", true},
		{"LTAI5t1234567890abcdtoolongxxxxxx", "testsecret1234567890extra", true},
		{"LTAI5t1234567890abcd", "short", true},
		{"LTAI5t1234567890abcd", "has space secret 123456", true},
	}
	for i, c := range cases {
		err := ValidateAliKey(c.id, c.secret)
		if c.wantErr && err == nil {
			t.Errorf("case %d expected error", i)
		}
		if !c.wantErr && err != nil {
			t.Errorf("case %d unexpected error: %v", i, err)
		}
	}
}

func TestAliDNSUpdateURL(t *testing.T) {
	ts := time.Now().UTC()
	params, err := AliDNSRPCParams("LTAI5t1234567890abcd", "testsecret1234567890extra", "UpdateDomainRecord", "example.com", "www", "A", "1.2.3.4", "600", ts)
	if err != nil {
		t.Fatal(err)
	}
	u := BuildAliDNSUpdateURL(params)
	if !strings.Contains(u, "alidns.aliyuncs.com") || !strings.Contains(u, "Signature=") {
		t.Fatalf("bad url: %s", u)
	}
}
