// Package secretbox encrypts Storage secret fields stored in Hosting's app.db (ADR-0015).
// Each value uses AES-256-GCM with a random nonce, a key derived via HKDF-SHA256 from the
// master key, and the Storage name plus field name as associated data.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	// MasterKeyEnv holds a base64-encoded 32-byte master key directly in the environment.
	MasterKeyEnv = "AUDIOBOOK_MASTER_KEY"
	// MasterKeyFileEnv points to a file containing the base64-encoded 32-byte master key.
	MasterKeyFileEnv = "AUDIOBOOK_MASTER_KEY_FILE"

	keyLen       = 32
	checkLen     = 8
	envelopeVer  = byte(1)
	maxKeyFileSz = 4 << 10
	encKeyInfo   = "audiobook-storage-secrets-v1"
	checkKeyInfo = "audiobook-storage-keycheck-v1"
)

var (
	// ErrWrongKey reports that the sealed value was encrypted with a different master key.
	ErrWrongKey = errors.New("wrong master key")
	// ErrDamaged reports that the sealed value is truncated, corrupted, or bound to another row or field.
	ErrDamaged = errors.New("damaged encrypted secret")
)

// Box encrypts and decrypts Storage secret fields using a single master key.
type Box struct {
	aead  cipher.AEAD
	check [checkLen]byte
}

// New derives an AES-256-GCM key and a short key-check tag from masterKey (exactly 32 bytes).
func New(masterKey []byte) (*Box, error) {
	if len(masterKey) != keyLen {
		return nil, fmt.Errorf("master key must be %d bytes", keyLen)
	}
	encKey, err := hkdf.Key(sha256.New, masterKey, nil, encKeyInfo, keyLen)
	if err != nil {
		return nil, fmt.Errorf("derive encryption key: %w", err)
	}
	defer clear(encKey)
	checkKey, err := hkdf.Key(sha256.New, masterKey, nil, checkKeyInfo, checkLen)
	if err != nil {
		return nil, fmt.Errorf("derive key check: %w", err)
	}
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	b := &Box{aead: aead}
	copy(b.check[:], checkKey)
	return b, nil
}

// LoadKey loads the master key from AUDIOBOOK_MASTER_KEY or AUDIOBOOK_MASTER_KEY_FILE.
// When neither is set, it returns (nil, nil). Setting both is an error.
// Key files must be regular files with no group or other permission bits set.
// Errors never echo the key value.
func LoadKey(getenv func(string) string) (*Box, error) {
	inline := strings.TrimSpace(getenv(MasterKeyEnv))
	filePath := strings.TrimSpace(getenv(MasterKeyFileEnv))
	if inline != "" && filePath != "" {
		return nil, fmt.Errorf("set only one of %s or %s", MasterKeyEnv, MasterKeyFileEnv)
	}
	if inline == "" && filePath == "" {
		return nil, nil
	}
	encoded := inline
	source := MasterKeyEnv
	if filePath != "" {
		source = MasterKeyFileEnv
		raw, err := readKeyFile(filePath)
		if err != nil {
			return nil, err
		}
		encoded = raw
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != keyLen {
		clear(key)
		return nil, fmt.Errorf("%s must be %d random bytes encoded in base64", source, keyLen)
	}
	defer clear(key)
	return New(key)
}

func readKeyFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("%s: cannot open key file", MasterKeyFileEnv)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("%s: cannot stat key file", MasterKeyFileEnv)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s: key file must be a regular file", MasterKeyFileEnv)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s: key file must not be readable or writable by group or others (use chmod 600)", MasterKeyFileEnv)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxKeyFileSz+1))
	if err != nil {
		return "", fmt.Errorf("%s: cannot read key file", MasterKeyFileEnv)
	}
	if len(data) > maxKeyFileSz {
		return "", fmt.Errorf("%s: key file is too large", MasterKeyFileEnv)
	}
	return strings.TrimSpace(string(data)), nil
}

// Seal encrypts plaintext bound to storageName and fieldName.
// Envelope layout: [version:1][keyCheck:checkLen][nonce:12][ciphertext+tag].
func (b *Box) Seal(storageName, fieldName, plaintext string) ([]byte, error) {
	nonceSize := b.aead.NonceSize()
	nonce := make([]byte, nonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	aad := makeAAD(envelopeVer, storageName, fieldName)
	out := make([]byte, 0, 1+checkLen+nonceSize+len(plaintext)+b.aead.Overhead())
	out = append(out, envelopeVer)
	out = append(out, b.check[:]...)
	out = append(out, nonce...)
	out = b.aead.Seal(out, nonce, []byte(plaintext), aad)
	return out, nil
}

// Open decrypts a sealed value created by Seal for the same storageName and fieldName.
// It returns ErrWrongKey if the key check tag differs from this Box, and ErrDamaged if the
// envelope is truncated, corrupted, or bound to a different Storage or field.
func (b *Box) Open(storageName, fieldName string, sealed []byte) (string, error) {
	nonceSize := b.aead.NonceSize()
	headerLen := 1 + checkLen + nonceSize
	if len(sealed) < headerLen+b.aead.Overhead() || sealed[0] != envelopeVer {
		return "", ErrDamaged
	}
	if !hmac.Equal(sealed[1:1+checkLen], b.check[:]) {
		return "", ErrWrongKey
	}
	nonce := sealed[1+checkLen : headerLen]
	ct := sealed[headerLen:]
	pt, err := b.aead.Open(nil, nonce, ct, makeAAD(sealed[0], storageName, fieldName))
	if err != nil {
		return "", ErrDamaged
	}
	return string(pt), nil
}

// makeAAD binds the envelope version and length-prefixes both names so ("ab", "c") and ("a", "bc")
// produce distinct values and version bytes cannot be tampered with.
func makeAAD(version byte, storageName, fieldName string) []byte {
	out := make([]byte, 1+4+len(storageName)+4+len(fieldName))
	out[0] = version
	binary.BigEndian.PutUint32(out[1:5], uint32(len(storageName)))
	copy(out[5:], storageName)
	off := 5 + len(storageName)
	binary.BigEndian.PutUint32(out[off:off+4], uint32(len(fieldName)))
	copy(out[off+4:], fieldName)
	return out
}
