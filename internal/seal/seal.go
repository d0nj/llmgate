package seal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	masterKeyEnv     = "GATEWAY_MASTER_KEY"
	masterKeyFileEnv = "GATEWAY_MASTER_KEY_FILE"
	masterKeyBytes   = 32
	nonceBytes       = 12
	tagBytes         = 16
	sealedPrefix     = "sealed:v1:"
)

var errOpen = errors.New("seal: sealed value cannot be opened")

func MasterKeyPath() (string, error) {
	path, _, err := resolveMasterKeyPath()
	return path, err
}

func LoadMasterKey() ([]byte, error) {
	if value := strings.TrimSpace(os.Getenv(masterKeyEnv)); value != "" {
		return decodeMasterKey(value, masterKeyEnv)
	}

	path, configured, err := resolveMasterKeyPath()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if err == nil {
		return decodeMasterKey(string(data), path)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("seal: read master key file %q: %w", path, err)
	}
	if configured {
		return nil, fmt.Errorf("seal: read master key file %q: %w", path, err)
	}

	return generateMasterKey(path)
}

func KeyCheck(key []byte) string {
	return hmacHex(key, "llmgate/key-check/v1")
}

func Seal(key, plaintext []byte, aad string) (string, error) {
	nonce := make([]byte, nonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("seal: generate nonce: %w", err)
	}
	return SealWithNonce(key, nonce, plaintext, aad)
}

func SealWithNonce(key, nonce, plaintext []byte, aad string) (string, error) {
	if len(key) != masterKeyBytes {
		return "", fmt.Errorf("seal: master key must be %d bytes, got %d", masterKeyBytes, len(key))
	}
	if len(nonce) != nonceBytes {
		return "", fmt.Errorf("seal: nonce must be %d bytes, got %d", nonceBytes, len(nonce))
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("seal: create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("seal: create gcm: %w", err)
	}

	encrypted := gcm.Seal(nil, nonce, plaintext, []byte(aad))
	payload := make([]byte, 0, len(nonce)+len(encrypted))
	payload = append(payload, nonce...)
	payload = append(payload, encrypted...)

	return sealedPrefix + base64.RawURLEncoding.EncodeToString(payload), nil
}

func Open(key []byte, sealed, aad string) ([]byte, error) {
	if len(key) != masterKeyBytes {
		return nil, fmt.Errorf("seal: master key must be %d bytes, got %d", masterKeyBytes, len(key))
	}
	if !strings.HasPrefix(sealed, sealedPrefix) {
		return nil, errOpen
	}

	payload, err := base64.RawURLEncoding.Strict().DecodeString(sealed[len(sealedPrefix):])
	if err != nil || len(payload) < nonceBytes+tagBytes {
		return nil, errOpen
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errOpen
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errOpen
	}

	plaintext, err := gcm.Open(nil, payload[:nonceBytes], payload[nonceBytes:], []byte(aad))
	if err != nil {
		return nil, errOpen
	}
	return plaintext, nil
}

func Fingerprint(key []byte, providerID, plaintext string) string {
	return hmacHex(key, "llmgate/provider-key-fingerprint/v1:"+providerID+":"+plaintext)
}

func DeriveSessionSecret(key []byte) string {
	return hmacHex(key, "llmgate/session-secret/v1")
}

func resolveMasterKeyPath() (string, bool, error) {
	if path := strings.TrimSpace(os.Getenv(masterKeyFileEnv)); path != "" {
		return path, true, nil
	}

	dir, err := os.UserConfigDir()
	if err != nil {
		return "", false, fmt.Errorf("seal: locate user config directory: %w", err)
	}
	return filepath.Join(dir, "llmgate", "master.key"), false, nil
}

func generateMasterKey(path string) ([]byte, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("seal: create master key directory %q: %w", dir, err)
	}

	key := make([]byte, masterKeyBytes)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("seal: generate master key: %w", err)
	}

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil, fmt.Errorf("seal: read master key file %q: %w", path, readErr)
			}
			return decodeMasterKey(string(data), path)
		}
		return nil, fmt.Errorf("seal: create master key file %q: %w", path, err)
	}

	encoded := base64.RawURLEncoding.EncodeToString(key)
	written, err := file.WriteString(encoded)
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("seal: write master key file %q: %w", path, err)
	}
	if written != len(encoded) {
		file.Close()
		return nil, fmt.Errorf("seal: write master key file %q: short write", path)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("seal: write master key file %q: %w", path, err)
	}

	return key, nil
}

func decodeMasterKey(value, source string) ([]byte, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, fmt.Errorf("seal: master key from %s is empty", source)
	}

	if len(value) == 64 {
		if key, err := hex.DecodeString(value); err == nil && len(key) == masterKeyBytes {
			return key, nil
		}
	}

	for _, encoding := range []*base64.Encoding{base64.RawURLEncoding.Strict(), base64.URLEncoding.Strict()} {
		if key, err := encoding.DecodeString(value); err == nil && len(key) == masterKeyBytes {
			return key, nil
		}
	}

	return nil, fmt.Errorf("seal: master key from %s must be %d bytes encoded as base64url or hex", source, masterKeyBytes)
}

func hmacHex(key []byte, message string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}
