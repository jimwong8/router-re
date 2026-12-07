package ovpn

import (
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
)

// RevokedEntry 记录一条被吊销的客户端证书。
type RevokedEntry struct {
	Serial    string    `json:"serial"`
	CN        string    `json:"cn"`
	RevokedAt time.Time `json:"revoked_at"`
	Reason    string    `json:"reason"`
}

var reasonPattern = regexp.MustCompile(`^[a-zA-Z0-9 _-]{0,64}$`)

// RevokeClient 吊销指定 CN 的客户端证书。
func (ca *CA) RevokeClient(commonName, reason string) error {
	if ca == nil || ca.cert == nil || ca.key == nil {
		return fmt.Errorf("ovpn: CA not initialized")
	}
	if err := ValidateCN(commonName); err != nil {
		return err
	}
	if !reasonPattern.MatchString(reason) {
		return fmt.Errorf("ovpn: reason %q illegal", reason)
	}
	if ca.dir == "" {
		return fmt.Errorf("ovpn: CA has no directory")
	}

	// 在 issued 目录找到该 CN 的证书，取序列号。
	serial, err := findClientSerial(ca.dir, commonName)
	if err != nil {
		return err
	}

	lockPath := filepath.Join(ca.dir, ".lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return fmt.Errorf("ovpn: open lock: %w", err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("ovpn: flock: %w", err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)

	revokedPath := filepath.Join(ca.dir, "revoked.json")
	entries, _ := readRevoked(revokedPath)
	for _, e := range entries {
		if e.Serial == serial {
			return fmt.Errorf("ovpn: already revoked")
		}
	}
	entries = append(entries, RevokedEntry{
		Serial:    serial,
		CN:        commonName,
		RevokedAt: time.Now().UTC(),
		Reason:    reason,
	})
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return fmt.Errorf("ovpn: marshal revoked: %w", err)
	}
	if err := os.WriteFile(revokedPath, data, 0o644); err != nil {
		return fmt.Errorf("ovpn: write revoked: %w", err)
	}
	return nil
}

func findClientSerial(dir, cn string) (string, error) {
	issuedPath := filepath.Join(dir, issuedDir)
	entries, err := os.ReadDir(issuedPath)
	if err != nil {
		return "", fmt.Errorf("ovpn: client cert not found")
	}
	for _, e := range entries {
		if e.IsDir() || !hasSuffix(e.Name(), ".crt") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(issuedPath, e.Name()))
		if err != nil {
			continue
		}
		block, _ := pem.Decode(b)
		if block == nil {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			continue
		}
		if cert.Subject.CommonName == cn {
			return cert.SerialNumber.String(), nil
		}
	}
	return "", fmt.Errorf("ovpn: client cert not found")
}

func hasSuffix(name, suf string) bool {
	return len(name) >= len(suf) && name[len(name)-len(suf):] == suf
}

func readRevoked(path string) ([]RevokedEntry, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []RevokedEntry{}, nil
		}
		return nil, err
	}
	var entries []RevokedEntry
	if err := json.Unmarshal(b, &entries); err != nil {
		return []RevokedEntry{}, nil
	}
	if entries == nil {
		entries = []RevokedEntry{}
	}
	return entries, nil
}

// ListRevoked 返回所有已吊销条目；文件不存在返回空切片。
func (ca *CA) ListRevoked() ([]RevokedEntry, error) {
	if ca == nil || ca.dir == "" {
		return []RevokedEntry{}, nil
	}
	entries, err := readRevoked(filepath.Join(ca.dir, "revoked.json"))
	if err != nil {
		return nil, err
	}
	if entries == nil {
		entries = []RevokedEntry{}
	}
	return entries, nil
}

// CRLPEM 生成 CRL 的 PEM 编码。
func (ca *CA) CRLPEM() ([]byte, error) {
	if ca == nil || ca.cert == nil || ca.key == nil {
		return nil, fmt.Errorf("ovpn: CA not initialized")
	}
	if ca.cert.KeyUsage&x509.KeyUsageCRLSign == 0 {
		return nil, fmt.Errorf("ovpn: CA lacks CRLSign key usage")
	}
	entries, err := ca.ListRevoked()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	revokedEntries := make([]x509.RevocationListEntry, 0, len(entries))
	for _, e := range entries {
		// serial string -> big.Int
		sn := new(big.Int)
		if _, ok := sn.SetString(e.Serial, 10); !ok {
			continue
		}
		revokedEntries = append(revokedEntries, x509.RevocationListEntry{
			SerialNumber:   sn,
			RevocationTime: e.RevokedAt.UTC(),
		})
	}
	template := &x509.RevocationList{
		Number:                   big.NewInt(now.UnixNano()),
		ThisUpdate:               now,
		NextUpdate:               now.Add(7 * 24 * time.Hour),
		RevokedCertificates:      nil,
		RevokedCertificateEntries: revokedEntries,
		SignatureAlgorithm:       x509.SHA256WithRSA,
	}
	der, err := x509.CreateRevocationList(rand.Reader, template, ca.cert, ca.key)
	if err != nil {
		return nil, fmt.Errorf("ovpn: create crl: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "X509 CRL", Bytes: der}), nil
}

// WriteCRL 把 CRL 写到 ca.Dir()/crl.pem，返回路径。
func (ca *CA) WriteCRL() (string, error) {
	if ca == nil || ca.dir == "" {
		return "", fmt.Errorf("ovpn: CA has no directory")
	}
	pemBytes, err := ca.CRLPEM()
	if err != nil {
		return "", err
	}
	path := filepath.Join(ca.dir, "crl.pem")
	if err := os.WriteFile(path, pemBytes, 0o644); err != nil {
		return "", fmt.Errorf("ovpn: write crl: %w", err)
	}
	return path, nil
}
