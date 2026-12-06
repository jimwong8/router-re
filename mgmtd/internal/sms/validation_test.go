package sms

import "testing"

func TestValidPhone(t *testing.T) {
	good := []string{"13800138000", "+8613800138000", "012345"}
	for _, p := range good {
		if !ValidPhone(p) {
			t.Fatalf("合法号码 %q 被拒", p)
		}
	}
	bad := []string{"", "1234", "测试🎉😀", "1380013800a", "138 0013 8000", string(make([]byte, 30))}
	for _, p := range bad {
		if ValidPhone(p) {
			t.Fatalf("畸形号码 %q 被接受", p)
		}
	}
}
