package voucher

import (
	"strings"
	"testing"
)

func TestVoucherURLValid(t *testing.T) {
	u, err := VoucherURL("https://example.com/base/", "abc-123")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !strings.Contains(u, "/portal?code=") {
		t.Fatalf("missing portal path: %s", u)
	}
	if !strings.HasPrefix(u, "https://example.com/base/portal?code=") {
		t.Fatalf("unexpected url: %s", u)
	}
}

func TestVoucherURLNoScheme(t *testing.T) {
	if _, err := VoucherURL("example.com/foo", "abc123"); err == nil {
		t.Fatal("expected error for missing scheme")
	}
}

func TestVoucherURLCodeWithSpace(t *testing.T) {
	if _, err := VoucherURL("https://example.com", "a b"); err == nil {
		t.Fatal("expected error for code with space")
	}
}

func TestEncodeQRPayloadNotImplemented(t *testing.T) {
	m, err := EncodeQRPayload("hello", 1)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "not implemented") {
		t.Fatalf("error should mention not implemented: %v", err)
	}
	if m.Size != 0 || m.Rows != nil {
		t.Fatalf("expected zero matrix, got %+v", m)
	}
}

func TestVoucherPrintTextContains(t *testing.T) {
	v := validVoucher()
	v.Code = "CODE123"
	txt := VoucherPrintText(v)
	if !strings.Contains(txt, "上网凭证") {
		t.Fatalf("missing header: %s", txt)
	}
	if !strings.Contains(txt, v.Code) {
		t.Fatalf("missing code: %s", txt)
	}
}

func TestValidateVoucherBatchDuplicate(t *testing.T) {
	if err := ValidateVoucherBatch([]string{"abc123", "abc123"}); err == nil {
		t.Fatal("expected duplicate error")
	}
}

func TestValidateVoucherBatchBadFormat(t *testing.T) {
	if err := ValidateVoucherBatch([]string{"abc123", "bad code"}); err == nil {
		t.Fatal("expected format error")
	}
}

func TestVoucherPublicInfoKeys(t *testing.T) {
	v := validVoucher()
	v.Code = "CODE123"
	info := VoucherPublicInfo(v)
	for _, k := range []string{"code", "expires_at", "url"} {
		if _, ok := info[k]; !ok {
			t.Fatalf("missing key %s", k)
		}
	}
	if info["code"] != v.Code {
		t.Fatalf("code mismatch: %s", info["code"])
	}
}