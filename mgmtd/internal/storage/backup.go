package storage

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"time"
)

// BackupManifest describes a backup's metadata and integrity anchor.
type BackupManifest struct {
	Version        int      `json:"version"`
	CreatedAt      time.Time `json:"created_at"`
	Schema         string   `json:"schema"`
	Modules        []string `json:"modules"`
	PayloadSHA256  string   `json:"payload_sha256"`
	Encrypted      bool     `json:"encrypted"`
	KDF            string   `json:"kdf"`
}

// BackupBundle is a (possibly encrypted) backup.
type BackupBundle struct {
	Manifest BackupManifest `json:"manifest"`
	Payload  []byte         `json:"payload"`
	Nonce    []byte         `json:"nonce"`
	Salt     []byte         `json:"salt"`
}

// BuildBackup assembles an unencrypted backup bundle.
func BuildBackup(payload []byte, modules []string, createdAt time.Time) BackupBundle {
	seen := map[string]struct{}{}
	var uniq []string
	for _, m := range modules {
		if _, ok := seen[m]; ok {
			continue
		}
		seen[m] = struct{}{}
		uniq = append(uniq, m)
	}
	sort.Strings(uniq)
	h := sha256.Sum256(payload)
	return BackupBundle{
		Manifest: BackupManifest{
			Version:       1,
			CreatedAt:     createdAt,
			Schema:        "router-re/backup/v1",
			Modules:       uniq,
			PayloadSHA256: hex.EncodeToString(h[:]),
			Encrypted:     false,
		},
		Payload: append([]byte(nil), payload...),
	}
}

// pbkdf2HMACSHA256 derives keyLen bytes using PBKDF2-HMAC-SHA256.
func pbkdf2HMACSHA256(password, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(sha256.New, password)
	numBlocks := (keyLen + 31) / 32
	dk := make([]byte, 0, numBlocks*32)
	for i := 1; i <= numBlocks; i++ {
		prf.Reset()
		prf.Write(salt)
		prf.Write([]byte{byte(i >> 24), byte(i >> 16), byte(i >> 8), byte(i)})
		u := prf.Sum(nil)
		t := make([]byte, len(u))
		copy(t, u)
		for j := 2; j <= iter; j++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(nil)
			for k := range t {
				t[k] ^= u[k]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

// EncryptBackup encrypts the bundle's payload with AES-256-GCM.
func EncryptBackup(b BackupBundle, passphrase string) (BackupBundle, error) {
	if len(passphrase) < 8 || len(passphrase) > 256 {
		return BackupBundle{}, errors.New("passphrase must be 8..256 bytes")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return BackupBundle{}, err
	}
	key := pbkdf2HMACSHA256([]byte(passphrase), salt, 210000, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return BackupBundle{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return BackupBundle{}, err
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return BackupBundle{}, err
	}
	aad := []byte(b.Manifest.PayloadSHA256)
	ciphertext := gcm.Seal(nil, nonce, b.Payload, aad)

	out := b
	out.Payload = append([]byte(nil), ciphertext...)
	out.Nonce = nonce
	out.Salt = salt
	out.Manifest.Encrypted = true
	out.Manifest.KDF = "pbkdf2-sha256-210000"
	return out, nil
}

// DecryptBackup decrypts and verifies integrity.
func DecryptBackup(b BackupBundle, passphrase string) ([]byte, error) {
	if !b.Manifest.Encrypted {
		return nil, errors.New("backup is not encrypted")
	}
	key := pbkdf2HMACSHA256([]byte(passphrase), b.Salt, 210000, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("decrypt failed: wrong passphrase or corrupted data")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("decrypt failed: wrong passphrase or corrupted data")
	}
	aad := []byte(b.Manifest.PayloadSHA256)
	plaintext, err := gcm.Open(nil, b.Nonce, b.Payload, aad)
	if err != nil {
		return nil, errors.New("decrypt failed: wrong passphrase or corrupted data")
	}
	h := sha256.Sum256(plaintext)
	if hex.EncodeToString(h[:]) != b.Manifest.PayloadSHA256 {
		return nil, errors.New("integrity check failed")
	}
	return plaintext, nil
}

// VerifyBackup checks plaintext integrity (encrypted bundles pass).
func VerifyBackup(b BackupBundle) error {
	if b.Manifest.Encrypted {
		return nil
	}
	h := sha256.Sum256(b.Payload)
	if hex.EncodeToString(h[:]) != b.Manifest.PayloadSHA256 {
		return fmt.Errorf("integrity check failed")
	}
	return nil
}
