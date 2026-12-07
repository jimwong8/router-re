package ovpn

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRevokeClientBasic(t *testing.T) {
	dir := t.TempDir()
	ca, err := LoadOrCreate(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ca.IssueClient("alice"); err != nil {
		t.Fatal(err)
	}
	if err := ca.RevokeClient("alice", "compromised"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	revoked, err := ca.ListRevoked()
	if err != nil {
		t.Fatal(err)
	}
	if len(revoked) != 1 || revoked[0].CN != "alice" {
		t.Fatalf("revoked: %+v", revoked)
	}
}

func TestRevokeClientAlreadyRevoked(t *testing.T) {
	dir := t.TempDir()
	ca, _ := LoadOrCreate(dir)
	ca.IssueClient("alice")
	ca.RevokeClient("alice", "")
	if err := ca.RevokeClient("alice", ""); err == nil || !strings.Contains(err.Error(), "already revoked") {
		t.Fatalf("expected already revoked, got %v", err)
	}
}

func TestRevokeClientNotFound(t *testing.T) {
	dir := t.TempDir()
	ca, _ := LoadOrCreate(dir)
	if err := ca.RevokeClient("nobody", ""); err == nil || !strings.Contains(err.Error(), "client cert not found") {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestRevokeClientBadReason(t *testing.T) {
	dir := t.TempDir()
	ca, _ := LoadOrCreate(dir)
	ca.IssueClient("alice")
	if err := ca.RevokeClient("alice", "bad\nreason"); err == nil {
		t.Fatal("expected error for bad reason")
	}
}

func TestRevokeClientBadCN(t *testing.T) {
	dir := t.TempDir()
	ca, _ := LoadOrCreate(dir)
	if err := ca.RevokeClient("bad\ncn", ""); err == nil {
		t.Fatal("expected error for bad CN")
	}
}

func TestCRLPEM(t *testing.T) {
	dir := t.TempDir()
	ca, _ := LoadOrCreate(dir)
	ca.IssueClient("alice")
	ca.RevokeClient("alice", "")
	crlPEM, err := ca.CRLPEM()
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(crlPEM)
	if block == nil {
		t.Fatal("no pem block")
	}
	rl, err := x509.ParseRevocationList(block.Bytes)
	if err != nil {
		t.Fatalf("parse crl: %v", err)
	}
	if len(rl.RevokedCertificateEntries) != 1 {
		t.Fatalf("entries = %d, want 1", len(rl.RevokedCertificateEntries))
	}
	if err := rl.CheckSignatureFrom(ca.Certificate()); err != nil {
		t.Fatalf("check sig: %v", err)
	}
}

func TestListRevokedEmpty(t *testing.T) {
	dir := t.TempDir()
	ca, _ := LoadOrCreate(dir)
	revoked, err := ca.ListRevoked()
	if err != nil {
		t.Fatal(err)
	}
	if len(revoked) != 0 {
		t.Fatalf("expected empty, got %d", len(revoked))
	}
}

func TestWriteCRL(t *testing.T) {
	dir := t.TempDir()
	ca, _ := LoadOrCreate(dir)
	ca.IssueClient("alice")
	ca.RevokeClient("alice", "")
	p, err := ca.WriteCRL()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
}

func TestRevokedEntryTime(t *testing.T) {
	dir := t.TempDir()
	ca, _ := LoadOrCreate(dir)
	ca.IssueClient("alice")
	ca.RevokeClient("alice", "")
	revoked, _ := ca.ListRevoked()
	if revoked[0].RevokedAt.IsZero() {
		t.Fatal("revoked_at zero")
	}
	_ = time.Now()
}
