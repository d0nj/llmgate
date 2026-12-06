package seal

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var (
	fixtureKey           = []byte("0123456789abcdef0123456789abcdef")
	fixtureNonce         = []byte("nonce-123456")
	fixturePlaintext     = "sk-test-provider-key-0123456789"
	fixtureAAD           = "llmgate/provider-key/v1:openai:42"
	fixtureSealed        = "sealed:v1:bm9uY2UtMTIzNDU2RxeU6ZVgp-K-RNk61owWCmzlzbGiLA-9hdJBiptWKQLX6gOeijHp2bD11hYkTYA"
	fixtureKeyCheck      = "e96b9502a71c403f4b0ac42824acce8471341b7cc6e4cbdd3cb16eeb631933ac"
	fixtureFingerprint   = "6c57166e4801e9fdbe4d44c59b16ff388afe5136095d7f51d6a88a48007b3a1a"
	fixtureSessionSecret = "a6bf740c42873f47aba58bd73749bd342f75f8db2f20bbd9a1c0ccbf27d28978"

	otherPlaintext = "sk-ant-test-9876543210"
	otherAAD       = "llmgate/provider-key/v1:anthropic:7"
	otherSealed    = "sealed:v1:YWJjZGVmZ2hpamtsGqfk3qWRQKcGb4Y8M6FvCWkFiC2IsGZRAO2bji5SIyoVDPPJvd8"
)

func TestSealRoundTrip(t *testing.T) {
	sealed, err := Seal(fixtureKey, []byte("provider secret"), fixtureAAD)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sealed, sealedPrefix) {
		t.Fatalf("Seal() = %q, want %q prefix", sealed, sealedPrefix)
	}

	plaintext, err := Open(fixtureKey, sealed, fixtureAAD)
	if err != nil {
		t.Fatal(err)
	}
	if string(plaintext) != "provider secret" {
		t.Fatalf("Open() = %q, want provider secret", plaintext)
	}

	again, err := Seal(fixtureKey, []byte("provider secret"), fixtureAAD)
	if err != nil {
		t.Fatal(err)
	}
	if sealed == again {
		t.Fatal("Seal() reused a nonce")
	}

	empty, err := Seal(fixtureKey, nil, fixtureAAD)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := Open(fixtureKey, empty, fixtureAAD)
	if err != nil {
		t.Fatal(err)
	}
	if len(opened) != 0 {
		t.Fatalf("Open(empty) = %q, want empty", opened)
	}
}

func TestSealFixture(t *testing.T) {
	sealed, err := SealWithNonce(fixtureKey, fixtureNonce, []byte(fixturePlaintext), fixtureAAD)
	if err != nil {
		t.Fatal(err)
	}
	if sealed != fixtureSealed {
		t.Fatalf("SealWithNonce() = %q, want %q", sealed, fixtureSealed)
	}

	for _, fixture := range []struct {
		sealed    string
		plaintext string
		aad       string
	}{
		{fixtureSealed, fixturePlaintext, fixtureAAD},
		{otherSealed, otherPlaintext, otherAAD},
	} {
		plaintext, err := Open(fixtureKey, fixture.sealed, fixture.aad)
		if err != nil {
			t.Fatal(err)
		}
		if string(plaintext) != fixture.plaintext {
			t.Fatalf("Open() = %q, want %q", plaintext, fixture.plaintext)
		}
	}

	if got := KeyCheck(fixtureKey); got != fixtureKeyCheck {
		t.Fatalf("KeyCheck() = %q, want %q", got, fixtureKeyCheck)
	}
	if got := Fingerprint(fixtureKey, "openai", fixturePlaintext); got != fixtureFingerprint {
		t.Fatalf("Fingerprint() = %q, want %q", got, fixtureFingerprint)
	}
	if got := DeriveSessionSecret(fixtureKey); got != fixtureSessionSecret {
		t.Fatalf("DeriveSessionSecret() = %q, want %q", got, fixtureSessionSecret)
	}
}

func TestOpenRejectsInvalidValues(t *testing.T) {
	wrongKey := bytes.Repeat([]byte{0x42}, masterKeyBytes)
	raw, err := base64.RawURLEncoding.DecodeString(fixtureSealed[len(sealedPrefix):])
	if err != nil {
		t.Fatal(err)
	}
	mutate := func(index int) string {
		changed := append([]byte(nil), raw...)
		changed[index] ^= 0x01
		return sealedPrefix + base64.RawURLEncoding.EncodeToString(changed)
	}

	tests := []struct {
		name   string
		key    []byte
		sealed string
		aad    string
	}{
		{name: "wrong key", key: wrongKey, sealed: fixtureSealed, aad: fixtureAAD},
		{name: "wrong aad", key: fixtureKey, sealed: fixtureSealed, aad: fixtureAAD + "x"},
		{name: "tampered nonce", key: fixtureKey, sealed: mutate(0), aad: fixtureAAD},
		{name: "tampered ciphertext", key: fixtureKey, sealed: mutate(nonceBytes), aad: fixtureAAD},
		{name: "tampered tag", key: fixtureKey, sealed: mutate(len(raw) - 1), aad: fixtureAAD},
		{name: "empty", key: fixtureKey, sealed: "", aad: fixtureAAD},
		{name: "missing payload", key: fixtureKey, sealed: sealedPrefix, aad: fixtureAAD},
		{name: "wrong version", key: fixtureKey, sealed: "sealed:v2:" + fixtureSealed[len(sealedPrefix):], aad: fixtureAAD},
		{name: "invalid base64", key: fixtureKey, sealed: sealedPrefix + "!!!!", aad: fixtureAAD},
		{name: "short payload", key: fixtureKey, sealed: sealedPrefix + base64.RawURLEncoding.EncodeToString(make([]byte, nonceBytes+tagBytes-1)), aad: fixtureAAD},
		{name: "padded payload", key: fixtureKey, sealed: sealedPrefix + base64.URLEncoding.EncodeToString(raw), aad: fixtureAAD},
		{name: "leading space", key: fixtureKey, sealed: " " + fixtureSealed, aad: fixtureAAD},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Open(tt.key, tt.sealed, tt.aad); err == nil {
				t.Fatal("Open() succeeded, want error")
			}
		})
	}
}

func TestOpenFailureIsConstant(t *testing.T) {
	raw, err := base64.RawURLEncoding.DecodeString(fixtureSealed[len(sealedPrefix):])
	if err != nil {
		t.Fatal(err)
	}
	tampered := append([]byte(nil), raw...)
	tampered[0] ^= 0x01
	wrongKey := bytes.Repeat([]byte{0x42}, masterKeyBytes)
	tests := []struct {
		name   string
		key    []byte
		sealed string
		aad    string
	}{
		{name: "tampered", key: fixtureKey, sealed: sealedPrefix + base64.RawURLEncoding.EncodeToString(tampered), aad: fixtureAAD},
		{name: "wrong key", key: wrongKey, sealed: fixtureSealed, aad: fixtureAAD},
		{name: "wrong aad", key: fixtureKey, sealed: fixtureSealed, aad: fixtureAAD + "x"},
		{name: "wrong key and aad", key: wrongKey, sealed: fixtureSealed, aad: fixtureAAD + "x"},
		{name: "invalid base64", key: fixtureKey, sealed: sealedPrefix + "!!!!", aad: fixtureAAD},
		{name: "wrong version", key: wrongKey, sealed: "sealed:v2:abc", aad: fixtureAAD + "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Open(tt.key, tt.sealed, tt.aad); !errors.Is(err, errOpen) {
				t.Fatalf("Open() error = %v, want %v", err, errOpen)
			}
		})
	}
}

func TestSealValidatesInputs(t *testing.T) {
	shortKey := fixtureKey[:masterKeyBytes-1]
	longKey := append(append([]byte(nil), fixtureKey...), 0x00)
	for _, tt := range []struct {
		name string
		key  []byte
	}{
		{name: "short key", key: shortKey},
		{name: "long key", key: longKey},
		{name: "nil key", key: nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := SealWithNonce(tt.key, fixtureNonce, []byte("secret"), fixtureAAD); err == nil {
				t.Fatal("SealWithNonce() succeeded, want error")
			}
			if _, err := Seal(tt.key, []byte("secret"), fixtureAAD); err == nil {
				t.Fatal("Seal() succeeded, want error")
			}
			if _, err := Open(tt.key, fixtureSealed, fixtureAAD); err == nil {
				t.Fatal("Open() succeeded, want error")
			}
		})
	}

	for _, tt := range []struct {
		name  string
		nonce []byte
	}{
		{name: "short nonce", nonce: fixtureNonce[:nonceBytes-1]},
		{name: "long nonce", nonce: append(append([]byte(nil), fixtureNonce...), 0x00)},
		{name: "nil nonce", nonce: nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := SealWithNonce(fixtureKey, tt.nonce, []byte("secret"), fixtureAAD); err == nil {
				t.Fatal("SealWithNonce() succeeded, want error")
			}
		})
	}
}

func TestLoadMasterKeyFromEnv(t *testing.T) {
	key := bytes.Repeat([]byte{0xab}, masterKeyBytes)
	tests := []struct {
		name  string
		value string
	}{
		{name: "hex", value: hex.EncodeToString(key)},
		{name: "base64url", value: base64.RawURLEncoding.EncodeToString(key)},
		{name: "padded base64url", value: base64.URLEncoding.EncodeToString(key)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setTempConfig(t)
			t.Setenv(masterKeyEnv, tt.value)
			loaded, err := LoadMasterKey()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(loaded, key) {
				t.Fatalf("LoadMasterKey() = %x, want %x", loaded, key)
			}
		})
	}
}

func TestLoadMasterKeyFromFile(t *testing.T) {
	key := bytes.Repeat([]byte{0xcd}, masterKeyBytes)
	tests := []struct {
		name    string
		content string
	}{
		{name: "base64url with newline", content: base64.RawURLEncoding.EncodeToString(key) + "\n"},
		{name: "hex with whitespace", content: "  " + hex.EncodeToString(key) + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := setTempConfig(t)
			path := filepath.Join(dir, "master.key")
			if err := os.WriteFile(path, []byte(tt.content), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv(masterKeyFileEnv, path)
			loaded, err := LoadMasterKey()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(loaded, key) {
				t.Fatalf("LoadMasterKey() = %x, want %x", loaded, key)
			}
		})
	}
}

func TestLoadMasterKeyPrecedence(t *testing.T) {
	dir := setTempConfig(t)
	fileKey := bytes.Repeat([]byte{0x11}, masterKeyBytes)
	envKey := bytes.Repeat([]byte{0x22}, masterKeyBytes)
	path := filepath.Join(dir, "master.key")
	if err := os.WriteFile(path, []byte(base64.RawURLEncoding.EncodeToString(fileKey)), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(masterKeyFileEnv, path)
	t.Setenv(masterKeyEnv, hex.EncodeToString(envKey))

	loaded, err := LoadMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(loaded, envKey) {
		t.Fatalf("LoadMasterKey() = %x, want env key %x", loaded, envKey)
	}
}

func TestLoadMasterKeyRejectsInvalidValues(t *testing.T) {
	values := []string{
		"abcd",
		strings.Repeat("0", 62),
		strings.Repeat("0", 66),
		"not base64!",
		base64.RawURLEncoding.EncodeToString(make([]byte, masterKeyBytes-1)),
	}
	for _, value := range values {
		t.Run(value, func(t *testing.T) {
			setTempConfig(t)
			t.Setenv(masterKeyEnv, value)
			if _, err := LoadMasterKey(); err == nil || !strings.Contains(err.Error(), masterKeyEnv) {
				t.Fatalf("LoadMasterKey() error = %v, want error naming %s", err, masterKeyEnv)
			}
		})
	}
}

func TestLoadMasterKeyRejectsInvalidFile(t *testing.T) {
	dir := setTempConfig(t)
	path := filepath.Join(dir, "master.key")
	if err := os.WriteFile(path, []byte("abcd"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(masterKeyFileEnv, path)
	if _, err := LoadMasterKey(); err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("LoadMasterKey() error = %v, want error naming %s", err, path)
	}
}

func TestLoadMasterKeyMissingConfiguredFile(t *testing.T) {
	dir := setTempConfig(t)
	path := filepath.Join(dir, "missing.key")
	t.Setenv(masterKeyFileEnv, path)

	if _, err := LoadMasterKey(); err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("LoadMasterKey() error = %v, want error naming %s", err, path)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("LoadMasterKey() created %s for a configured missing file", path)
	}
}

func TestLoadMasterKeyGeneratesFile(t *testing.T) {
	dir := setTempConfig(t)
	path, err := MasterKeyPath()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(path, dir) {
		t.Fatalf("MasterKeyPath() = %q, want path under %q", path, dir)
	}

	key, err := LoadMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	if len(key) != masterKeyBytes {
		t.Fatalf("LoadMasterKey() length = %d, want %d", len(key), masterKeyBytes)
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasSuffix(string(contents), "\n") {
		t.Fatalf("master key file ends with a newline: %q", contents)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(string(contents))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decoded, key) {
		t.Fatalf("master key file = %x, want %x", decoded, key)
	}

	again, err := LoadMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, key) {
		t.Fatalf("LoadMasterKey() changed the generated key")
	}

	if runtime.GOOS == "windows" {
		return
	}
	fileInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o600 {
		t.Fatalf("master key file mode = %o, want 600", got)
	}
	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("master key directory mode = %o, want 700", got)
	}
}

func TestLoadMasterKeyDoesNotOverwriteFile(t *testing.T) {
	setTempConfig(t)
	path, err := MasterKeyPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{0xef}, masterKeyBytes)
	contents := base64.RawURLEncoding.EncodeToString(key) + "\n"
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(loaded, key) {
		t.Fatalf("LoadMasterKey() = %x, want %x", loaded, key)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != contents {
		t.Fatalf("LoadMasterKey() rewrote the existing file: %q", after)
	}
}

func TestMasterKeyPath(t *testing.T) {
	dir := setTempConfig(t)
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(configDir, "llmgate", "master.key")
	path, err := MasterKeyPath()
	if err != nil {
		t.Fatal(err)
	}
	if path != want {
		t.Fatalf("MasterKeyPath() = %q, want %q", path, want)
	}

	custom := filepath.Join(dir, "custom.key")
	t.Setenv(masterKeyFileEnv, "  "+custom+"  ")
	path, err = MasterKeyPath()
	if err != nil {
		t.Fatal(err)
	}
	if path != custom {
		t.Fatalf("MasterKeyPath() = %q, want %q", path, custom)
	}
}

func TestMissingConfigDirectory(t *testing.T) {
	t.Setenv(masterKeyEnv, "")
	t.Setenv(masterKeyFileEnv, "")
	t.Setenv("APPDATA", "")
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	if _, err := MasterKeyPath(); err == nil {
		t.Fatal("MasterKeyPath() succeeded without a config directory")
	}
	if _, err := LoadMasterKey(); err == nil {
		t.Fatal("LoadMasterKey() succeeded without a config directory")
	}
}

func TestRelativeConfigDirectory(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("relative XDG_CONFIG_HOME is only rejected on unix")
	}
	t.Setenv(masterKeyEnv, "")
	t.Setenv(masterKeyFileEnv, "")
	t.Setenv("XDG_CONFIG_HOME", "relative")
	t.Setenv("HOME", t.TempDir())

	if _, err := MasterKeyPath(); err == nil {
		t.Fatal("MasterKeyPath() succeeded with a relative XDG_CONFIG_HOME")
	}
	if _, err := LoadMasterKey(); err == nil {
		t.Fatal("LoadMasterKey() succeeded with a relative XDG_CONFIG_HOME")
	}
}

func setTempConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(masterKeyEnv, "")
	t.Setenv(masterKeyFileEnv, "")
	t.Setenv("APPDATA", dir)
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	return dir
}
