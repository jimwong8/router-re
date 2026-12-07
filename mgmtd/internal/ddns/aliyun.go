package ddns

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// AliDNSRPCParams builds a signed Aliyun RPC v3 parameter table (GET, HMAC-SHA1).
func AliDNSRPCParams(id, secret, action, domain, rr, recordType, value, ttl string, ts time.Time) (map[string]string, error) {
	if err := ValidateAliKey(id, secret); err != nil {
		return nil, err
	}
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return nil, err
	}
	nonce := hex.EncodeToString(nonceBytes)
	if ttl == "" {
		ttl = "600"
	}
	params := map[string]string{
		"Format":           "JSON",
		"Version":          "2015-01-09",
		"AccessKeyId":      id,
		"Action":           action,
		"DomainName":       domain,
		"RR":               rr,
		"Type":             recordType,
		"Value":            value,
		"TTL":              ttl,
		"SignatureMethod":  "HMAC-SHA1",
		"SignatureVersion": "1.0",
		"SignatureNonce":   nonce,
		"Timestamp":        ts.UTC().Format("2006-01-02T15:04:05Z"),
	}
	sig := AliDNSSign(secret, "GET", params)
	params["Signature"] = sig
	return params, nil
}

func ValidateAliKey(id, secret string) error {
	if !strings.HasPrefix(id, "LTAI") {
		return fmt.Errorf("AccessKeyId must start with LTAI")
	}
	if len(id) < 16 || len(id) > 32 {
		return fmt.Errorf("AccessKeyId length must be 16..32")
	}
	if len(secret) < 20 {
		return fmt.Errorf("AccessKeySecret length must be >= 20")
	}
	for _, r := range secret {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return fmt.Errorf("AccessKeySecret must not contain whitespace")
		}
	}
	return nil
}

func BuildAliDNSUpdateURL(params map[string]string) string {
	v := url.Values{}
	for k, val := range params {
		v.Set(k, val)
	}
	return "https://alidns.aliyuncs.com/?" + v.Encode()
}
