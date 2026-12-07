package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"
)

func TestBuildBackupSHA256(t *testing.T) {
	payload := []byte("hello world")
	b := BuildBackup(payload, []string{"b", "a", "a"}, time.Now())
	if b.Manifest.Version != 1 {
		t.Fatalf("version %d", b.Manifest.Version)
	}
	if b.Manifest.Schema != "router-re/backup/v1" {
		t.Fatalf("schema %s", b.Manifest.Schema)
	}
	if len(b.Manifest.Modules) != 2 || b.Manifest.Modules[0] != "a" || b.Manifest.Modules[1] != "b" {
		t.Fatalf("modules %v", b.Manifest.Modules)
	}
	h := sha256.Sum256(payload)
	if b.Manifest.PayloadSHA256 != hex.EncodeToString(h[:]) {
		t.Fatalf("sha mismatch")
	}
	if b.Manifest.Encrypted {
		t.Fatal("should not be encrypted")
	}
	if err := VerifyBackup(b); err != nil {
		t.Fatal(err)
	}
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	payload := []byte("secret data")
	b := BuildBackup(payload, []string{"m"}, time.Now())
	enc, err := EncryptBackup(b, "passphrase123")
	if err != nil {
		t.Fatal(err)
	}
	if !enc.Manifest.Encrypted {
		t.Fatal("not encrypted")
	}
	if enc.Manifest.KDF != "pbkdf2-sha256-210000" {
		t.Fatalf("kdf %s", enc.Manifest.KDF)
	}
	pt, err := DecryptBackup(enc, "passphrase123")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pt, payload) {
		t.Fatalf("roundtrip mismatch")
	}
}

func TestEncryptNondeterministic(t *testing.T) {
	payload := []byte("data")
	b := BuildBackup(payload, nil, time.Now())
	e1, _ := EncryptBackup(b, "passphrase123")
	e2, _ := EncryptBackup(b, "passphrase123")
	if bytes.Equal(e1.Payload, e2.Payload) {
		t.Fatal("ciphertext should differ")
	}
}

func TestDecryptWrongPassphrase(t *testing.T) {
	b := BuildBackup([]byte("data"), nil, time.Now())
	enc, _ := EncryptBackup(b, "passphrase123")
	if _, err := DecryptBackup(enc, "wrongpass"); err == nil {
		t.Fatal("expected error")
	} else if err.Error() != "decrypt failed: wrong passphrase or corrupted data" {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestDecryptTamperPayload(t *testing.T) {
	b := BuildBackup([]byte("data"), nil, time.Now())
	enc, _ := EncryptBackup(b, "passphrase123")
	enc.Payload[0] ^= 0xff
	if _, err := DecryptBackup(enc, "passphrase123"); err == nil {
		t.Fatal("expected error")
	}
}

func TestDecryptTamperAAD(t *testing.T) {
	b := BuildBackup([]byte("data"), nil, time.Now())
	enc, _ := EncryptBackup(b, "passphrase123")
	enc.Manifest.PayloadSHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
	if _, err := DecryptBackup(enc, "passphrase123"); err == nil {
		t.Fatal("expected error")
	}
}

func TestEncryptShortPassphrase(t *testing.T) {
	b := BuildBackup([]byte("data"), nil, time.Now())
	if _, err := EncryptBackup(b, "abc"); err == nil {
		t.Fatal("expected error for short passphrase")
	}
}

func TestVerifyBackupPlaintext(t *testing.T) {
	payload := []byte("data")
	b := BuildBackup(payload, nil, time.Now())
	if err := VerifyBackup(b); err != nil {
		t.Fatal(err)
	}
	b.Payload[0] ^= 0xff
	if err := VerifyBackup(b); err == nil {
		t.Fatal("expected failure")
	}
}

func TestDecryptNotEncrypted(t *testing.T) {
	b := BuildBackup([]byte("data"), nil, time.Now())
	if _, err := DecryptBackup(b, "passphrase123"); err == nil || err.Error() != "backup is not encrypted" {
		t.Fatalf("expected not encrypted error, got %v", err)
	}
}
