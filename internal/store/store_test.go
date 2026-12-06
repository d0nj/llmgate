package store

import (
	"context"
	"crypto/sha512"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"llmgate/internal/combo"
	"llmgate/internal/provider"
	"llmgate/internal/types"
)

func ptr[T any](value T) *T {
	return &value
}

func applyTestMigrations(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatalf("open for migrations: %v", err)
	}
	defer db.Close()

	var exists int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'settings'`).Scan(&exists); err != nil {
		t.Fatalf("check schema: %v", err)
	}
	if exists > 0 {
		return
	}

	entries, err := os.ReadDir(filepath.Join("..", "..", "drizzle"))
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	var files []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)
	for _, name := range files {
		data, err := os.ReadFile(filepath.Join("..", "..", "drizzle", name))
		if err != nil {
			t.Fatalf("read migration %s: %v", name, err)
		}
		for _, statement := range strings.Split(string(data), "--> statement-breakpoint") {
			statement = strings.TrimSpace(statement)
			if statement == "" {
				continue
			}
			if _, err := db.Exec(statement); err != nil {
				t.Fatalf("apply migration %s: %v", name, err)
			}
		}
	}
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store.db")
	applyTestMigrations(t, path)
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return s
}

func cooldownRemaining(t *testing.T, s *Store, providerID string, id int64) time.Duration {
	t.Helper()
	var until int64
	if err := s.db.QueryRow(`SELECT cooldown_until FROM provider_keys WHERE provider_id = ? AND id = ?`, providerID, id).Scan(&until); err != nil {
		t.Fatalf("query cooldown: %v", err)
	}
	return time.UnixMilli(until).Sub(time.Now())
}

func assertCooldown(t *testing.T, got, want time.Duration) {
	t.Helper()
	if got < want-500*time.Millisecond || got > want+time.Second {
		t.Errorf("cooldown = %v, want about %v", got, want)
	}
}

func TestOpenSchemaAndReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nested", "store.db")
	applyTestMigrations(t, path)

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got := s.Path(); got != path {
		t.Errorf("Path() = %q, want %q", got, path)
	}

	rows, err := s.db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatalf("query schema: %v", err)
	}
	found := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan schema: %v", err)
		}
		found[name] = true
	}
	rows.Close()
	for _, name := range []string{"settings", "providers", "provider_configs", "provider_keys", "client_keys", "aliases", "combos", "combo_models", "usage_events", "request_attempts"} {
		if !found[name] {
			t.Errorf("missing table %q", name)
		}
	}

	sessionSecret, err := s.EnsureSessionSecret(ctx)
	if err != nil {
		t.Fatalf("EnsureSessionSecret: %v", err)
	}
	client, clientKey, err := s.AddClientKey(ctx, ClientKeyInput{Name: "client-a", Key: "sk-client-a"})
	if err != nil {
		t.Fatalf("AddClientKey: %v", err)
	}
	if clientKey != "sk-client-a" {
		t.Errorf("AddClientKey key = %q, want %q", clientKey, "sk-client-a")
	}
	if err := s.SetAlias(ctx, "sonnet", "claude-sonnet"); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}
	if err := s.SetCombo(ctx, "fast", "round-robin", []string{"one", "two"}, combo.Config{}); err != nil {
		t.Fatalf("SetCombo: %v", err)
	}
	if _, err := s.AddProviderKey(ctx, "openai", "sk-1"); err != nil {
		t.Fatalf("AddProviderKey: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	s, err = Open(path)
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	defer s.Close()

	gotSecret, err := s.SessionSecret(ctx)
	if err != nil {
		t.Fatalf("SessionSecret: %v", err)
	}
	if gotSecret != sessionSecret {
		t.Errorf("session secret = %q, want %q", gotSecret, sessionSecret)
	}
	keys, err := s.ClientKeys(ctx)
	if err != nil {
		t.Fatalf("ClientKeys: %v", err)
	}
	if len(keys) != 1 || keys[0].ID != client.ID || keys[0].Name != "client-a" || keys[0].Prefix != client.Prefix {
		t.Errorf("ClientKeys = %v, want %v", keys, client)
	}
	aliases, err := s.Aliases(ctx)
	if err != nil {
		t.Fatalf("Aliases: %v", err)
	}
	if !reflect.DeepEqual(aliases, map[string]string{"sonnet": "claude-sonnet"}) {
		t.Errorf("Aliases = %v", aliases)
	}
	combos, err := s.Combos(ctx)
	if err != nil {
		t.Fatalf("Combos: %v", err)
	}
	if !reflect.DeepEqual(combos["fast"], combo.Combo{Strategy: "round-robin", Models: []string{"one", "two"}}) {
		t.Errorf("Combos[fast] = %+v", combos["fast"])
	}
	key, err := s.FirstProviderKey(ctx, "openai")
	if err != nil {
		t.Fatalf("FirstProviderKey: %v", err)
	}
	if key != "sk-1" {
		t.Errorf("FirstProviderKey = %q, want sk-1", key)
	}
}

func TestSessionSecret(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	secret, err := s.SessionSecret(ctx)
	if err != nil {
		t.Fatalf("SessionSecret: %v", err)
	}
	if secret != "" {
		t.Errorf("SessionSecret = %q, want empty", secret)
	}

	first, err := s.EnsureSessionSecret(ctx)
	if err != nil {
		t.Fatalf("EnsureSessionSecret: %v", err)
	}
	if len(first) != 64 {
		t.Errorf("session secret length = %d, want 64", len(first))
	}
	decoded, err := hex.DecodeString(first)
	if err != nil || len(decoded) != 32 {
		t.Errorf("session secret not 32-byte hex: %q (%v)", first, err)
	}

	second, err := s.EnsureSessionSecret(ctx)
	if err != nil {
		t.Fatalf("EnsureSessionSecret second: %v", err)
	}
	if second != first {
		t.Errorf("second EnsureSessionSecret = %q, want %q", second, first)
	}
}

func TestClientKeys(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	generated, generatedKey, err := s.AddClientKey(ctx, ClientKeyInput{Name: "generated"})
	if err != nil {
		t.Fatalf("AddClientKey generated: %v", err)
	}
	if len(generatedKey) != len("sk-llmgate-")+64 || !strings.HasPrefix(generatedKey, "sk-llmgate-") {
		t.Errorf("generated key = %q, want sk-llmgate- plus 64 hex chars", generatedKey)
	}
	if _, err := hex.DecodeString(generatedKey[len("sk-llmgate-"):]); err != nil {
		t.Errorf("generated key suffix is not hex: %v", err)
	}
	if generated.Prefix != generatedKey[:12]+"…" {
		t.Errorf("prefix = %q, want %q", generated.Prefix, generatedKey[:12]+"…")
	}
	if generated.Revoked {
		t.Error("generated key revoked = true")
	}
	if generated.CreatedAt.UnixMilli() == 0 {
		t.Error("generated key CreatedAt is zero")
	}
	if generated.LastUsedAt.UnixMilli() != 0 {
		t.Errorf("generated key LastUsedAt = %v, want zero", generated.LastUsedAt)
	}
	if len(generated.AllowedModels) != 0 {
		t.Errorf("generated key AllowedModels = %v, want empty", generated.AllowedModels)
	}

	provided, providedKey, err := s.AddClientKey(ctx, ClientKeyInput{Name: "provided", Key: "sk-provided-key"})
	if err != nil {
		t.Fatalf("AddClientKey provided: %v", err)
	}
	if providedKey != "sk-provided-key" {
		t.Errorf("provided key = %q, want %q", providedKey, "sk-provided-key")
	}
	if provided.Prefix != "sk-provided-…" {
		t.Errorf("provided prefix = %q, want %q", provided.Prefix, "sk-provided-…")
	}

	var storedHash string
	if err := s.db.QueryRowContext(ctx, `SELECT key_hash FROM client_keys WHERE id = ?`, provided.ID).Scan(&storedHash); err != nil {
		t.Fatalf("query key_hash: %v", err)
	}
	sum := sha512.Sum512([]byte(providedKey))
	wantHash := clientKeyHashPrefix + hex.EncodeToString(sum[:])
	if storedHash != wantHash {
		t.Errorf("stored key_hash = %q, want %q", storedHash, wantHash)
	}
	if storedHash == providedKey {
		t.Error("stored key_hash contains the plaintext key")
	}
	var plaintextColumns int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('client_keys') WHERE name = 'key'`).Scan(&plaintextColumns); err != nil {
		t.Fatalf("pragma_table_info: %v", err)
	}
	if plaintextColumns != 0 {
		t.Error("client_keys has a plaintext key column")
	}

	count, err := s.ClientKeyCount(ctx)
	if err != nil {
		t.Fatalf("ClientKeyCount: %v", err)
	}
	if count != 2 {
		t.Errorf("ClientKeyCount = %d, want 2", count)
	}
	has, err := s.HasClientKey(ctx, providedKey)
	if err != nil {
		t.Fatalf("HasClientKey: %v", err)
	}
	if !has {
		t.Error("HasClientKey(provided) = false")
	}
	has, err = s.HasClientKey(ctx, "missing")
	if err != nil {
		t.Fatalf("HasClientKey missing: %v", err)
	}
	if has {
		t.Error("HasClientKey(missing) = true")
	}

	keys, err := s.ClientKeys(ctx)
	if err != nil {
		t.Fatalf("ClientKeys: %v", err)
	}
	if len(keys) != 2 || keys[0].ID != generated.ID || keys[1].ID != provided.ID {
		t.Fatalf("ClientKeys ids = %v, want %d, %d", keys, generated.ID, provided.ID)
	}
	if keys[0].Prefix != generated.Prefix || keys[1].Prefix != provided.Prefix {
		t.Errorf("ClientKeys prefixes = %q, %q", keys[0].Prefix, keys[1].Prefix)
	}

	if err := s.DeleteClientKey(ctx, generated.ID); err != nil {
		t.Fatalf("DeleteClientKey: %v", err)
	}
	count, err = s.ClientKeyCount(ctx)
	if err != nil {
		t.Fatalf("ClientKeyCount after delete: %v", err)
	}
	if count != 1 {
		t.Errorf("ClientKeyCount after delete = %d, want 1", count)
	}
	has, err = s.HasClientKey(ctx, generatedKey)
	if err != nil {
		t.Fatalf("HasClientKey after delete: %v", err)
	}
	if has {
		t.Error("HasClientKey(generated) = true after delete")
	}
	keys, err = s.ClientKeys(ctx)
	if err != nil {
		t.Fatalf("ClientKeys after delete: %v", err)
	}
	if len(keys) != 1 || keys[0].ID != provided.ID {
		t.Errorf("ClientKeys after delete = %v, want only %d", keys, provided.ID)
	}
}

func TestAuthenticateClientKey(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	generated, generatedKey, err := s.AddClientKey(ctx, ClientKeyInput{Name: "generated"})
	if err != nil {
		t.Fatalf("AddClientKey: %v", err)
	}
	authenticated, err := s.AuthenticateClientKey(ctx, generatedKey)
	if err != nil {
		t.Fatalf("AuthenticateClientKey: %v", err)
	}
	if authenticated == nil {
		t.Fatal("AuthenticateClientKey returned nil for a valid key")
	}
	if authenticated.ID != generated.ID || authenticated.Name != "generated" || authenticated.Prefix != generated.Prefix {
		t.Errorf("authenticated = %+v, want %+v", authenticated, generated)
	}
	if authenticated.LastUsedAt.UnixMilli() == 0 {
		t.Error("authenticated LastUsedAt is zero")
	}
	var lastUsed int64
	if err := s.db.QueryRowContext(ctx, `SELECT last_used_at FROM client_keys WHERE id = ?`, generated.ID).Scan(&lastUsed); err != nil {
		t.Fatalf("query last_used_at: %v", err)
	}
	if lastUsed == 0 {
		t.Error("last_used_at was not touched")
	}

	wrong, err := s.AuthenticateClientKey(ctx, generatedKey+"0")
	if err != nil {
		t.Fatalf("AuthenticateClientKey wrong: %v", err)
	}
	if wrong != nil {
		t.Errorf("AuthenticateClientKey wrong = %+v, want nil", wrong)
	}
	empty, err := s.AuthenticateClientKey(ctx, "")
	if err != nil {
		t.Fatalf("AuthenticateClientKey empty: %v", err)
	}
	if empty != nil {
		t.Errorf("AuthenticateClientKey empty = %+v, want nil", empty)
	}

	revokedKey, revokedPlaintext, err := s.AddClientKey(ctx, ClientKeyInput{Name: "revoked"})
	if err != nil {
		t.Fatalf("AddClientKey revoked: %v", err)
	}
	if err := s.UpdateClientKey(ctx, revokedKey.ID, ClientKeyPatch{Revoked: ptr(true)}); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	revoked, err := s.AuthenticateClientKey(ctx, revokedPlaintext)
	if err != nil {
		t.Fatalf("AuthenticateClientKey revoked: %v", err)
	}
	if revoked != nil {
		t.Errorf("AuthenticateClientKey revoked = %+v, want nil", revoked)
	}

	expired := time.Now().Add(-time.Minute)
	if _, expiredPlaintext, err := s.AddClientKey(ctx, ClientKeyInput{Name: "expired", ExpiresAt: &expired}); err != nil {
		t.Fatalf("AddClientKey expired: %v", err)
	} else if key, err := s.AuthenticateClientKey(ctx, expiredPlaintext); err != nil {
		t.Fatalf("AuthenticateClientKey expired: %v", err)
	} else if key != nil {
		t.Errorf("AuthenticateClientKey expired = %+v, want nil", key)
	}

	future := time.Now().Add(time.Hour).Truncate(time.Millisecond)
	futureKey, futurePlaintext, err := s.AddClientKey(ctx, ClientKeyInput{Name: "future", ExpiresAt: &future})
	if err != nil {
		t.Fatalf("AddClientKey future: %v", err)
	}
	allowed, err := s.AuthenticateClientKey(ctx, futurePlaintext)
	if err != nil {
		t.Fatalf("AuthenticateClientKey future: %v", err)
	}
	if allowed == nil || allowed.ID != futureKey.ID {
		t.Errorf("AuthenticateClientKey future = %+v, want id %d", allowed, futureKey.ID)
	}
	if allowed != nil && (allowed.ExpiresAt == nil || allowed.ExpiresAt.UnixMilli() != future.UnixMilli()) {
		t.Errorf("AuthenticateClientKey future expiry = %v, want %v", allowed.ExpiresAt, future)
	}
}

func TestUpdateClientKey(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	expires := time.Now().Add(24 * time.Hour).Truncate(time.Millisecond)
	original, plaintext, err := s.AddClientKey(ctx, ClientKeyInput{
		Name:             "original",
		Key:              "sk-update-key",
		AllowedModels:    []string{"a", "b"},
		MonthlyBudgetUSD: ptr(10.5),
		RPMLimit:         ptr(60),
		TPMLimit:         ptr(1000),
		ExpiresAt:        &expires,
	})
	if err != nil {
		t.Fatalf("AddClientKey: %v", err)
	}

	stored := singleClientKey(t, s)
	if stored.Name != "original" {
		t.Errorf("Name = %q, want original", stored.Name)
	}
	if !reflect.DeepEqual(stored.AllowedModels, []string{"a", "b"}) {
		t.Errorf("AllowedModels = %v", stored.AllowedModels)
	}
	if stored.MonthlyBudgetUSD == nil || *stored.MonthlyBudgetUSD != 10.5 {
		t.Errorf("MonthlyBudgetUSD = %v, want 10.5", stored.MonthlyBudgetUSD)
	}
	if stored.RPMLimit == nil || *stored.RPMLimit != 60 {
		t.Errorf("RPMLimit = %v, want 60", stored.RPMLimit)
	}
	if stored.TPMLimit == nil || *stored.TPMLimit != 1000 {
		t.Errorf("TPMLimit = %v, want 1000", stored.TPMLimit)
	}
	if stored.ExpiresAt == nil || stored.ExpiresAt.UnixMilli() != expires.UnixMilli() {
		t.Errorf("ExpiresAt = %v, want %v", stored.ExpiresAt, expires)
	}

	newExpiry := time.Now().Add(48 * time.Hour).Truncate(time.Millisecond)
	if err := s.UpdateClientKey(ctx, original.ID, ClientKeyPatch{
		Name:             ptr("renamed"),
		AllowedModels:    &[]string{"c"},
		MonthlyBudgetUSD: ptr(20.25),
		RPMLimit:         ptr(120),
		TPMLimit:         ptr(2000),
		ExpiresAt:        &newExpiry,
		Revoked:          ptr(true),
	}); err != nil {
		t.Fatalf("UpdateClientKey: %v", err)
	}
	stored = singleClientKey(t, s)
	if stored.Name != "renamed" {
		t.Errorf("Name after update = %q, want renamed", stored.Name)
	}
	if !reflect.DeepEqual(stored.AllowedModels, []string{"c"}) {
		t.Errorf("AllowedModels after update = %v", stored.AllowedModels)
	}
	if stored.MonthlyBudgetUSD == nil || *stored.MonthlyBudgetUSD != 20.25 {
		t.Errorf("MonthlyBudgetUSD after update = %v, want 20.25", stored.MonthlyBudgetUSD)
	}
	if stored.RPMLimit == nil || *stored.RPMLimit != 120 {
		t.Errorf("RPMLimit after update = %v, want 120", stored.RPMLimit)
	}
	if stored.TPMLimit == nil || *stored.TPMLimit != 2000 {
		t.Errorf("TPMLimit after update = %v, want 2000", stored.TPMLimit)
	}
	if stored.ExpiresAt == nil || stored.ExpiresAt.UnixMilli() != newExpiry.UnixMilli() {
		t.Errorf("ExpiresAt after update = %v, want %v", stored.ExpiresAt, newExpiry)
	}
	if !stored.Revoked {
		t.Error("Revoked after update = false, want true")
	}
	if stored.CreatedAt.UnixMilli() != original.CreatedAt.UnixMilli() {
		t.Errorf("CreatedAt changed from %v to %v", original.CreatedAt, stored.CreatedAt)
	}

	if err := s.UpdateClientKey(ctx, original.ID, ClientKeyPatch{
		ClearBudget:   true,
		ClearRPM:      true,
		ClearTPM:      true,
		ClearExpiry:   true,
		AllowedModels: &[]string{},
	}); err != nil {
		t.Fatalf("UpdateClientKey clear: %v", err)
	}
	stored = singleClientKey(t, s)
	if stored.MonthlyBudgetUSD != nil {
		t.Errorf("MonthlyBudgetUSD after clear = %v, want nil", stored.MonthlyBudgetUSD)
	}
	if stored.RPMLimit != nil {
		t.Errorf("RPMLimit after clear = %v, want nil", stored.RPMLimit)
	}
	if stored.TPMLimit != nil {
		t.Errorf("TPMLimit after clear = %v, want nil", stored.TPMLimit)
	}
	if stored.ExpiresAt != nil {
		t.Errorf("ExpiresAt after clear = %v, want nil", stored.ExpiresAt)
	}
	if stored.AllowedModels == nil || len(stored.AllowedModels) != 0 {
		t.Errorf("AllowedModels after clear = %v, want empty", stored.AllowedModels)
	}
	if stored.Name != "renamed" || !stored.Revoked {
		t.Errorf("unrelated fields changed: name = %q, revoked = %v", stored.Name, stored.Revoked)
	}

	if err := s.UpdateClientKey(ctx, original.ID, ClientKeyPatch{Revoked: ptr(false)}); err != nil {
		t.Fatalf("UpdateClientKey unrevoke: %v", err)
	}
	authenticated, err := s.AuthenticateClientKey(ctx, plaintext)
	if err != nil {
		t.Fatalf("AuthenticateClientKey after unrevoke: %v", err)
	}
	if authenticated == nil {
		t.Error("AuthenticateClientKey after unrevoke = nil")
	}

	if err := s.UpdateClientKey(ctx, original.ID, ClientKeyPatch{}); err != nil {
		t.Errorf("UpdateClientKey empty patch: %v", err)
	}
	if err := s.UpdateClientKey(ctx, 9999, ClientKeyPatch{Name: ptr("missing")}); err == nil {
		t.Error("UpdateClientKey missing id returned nil error")
	}
	if err := s.UpdateClientKey(ctx, 9999, ClientKeyPatch{}); err == nil {
		t.Error("UpdateClientKey missing id with empty patch returned nil error")
	}
}

func singleClientKey(t *testing.T, s *Store) ClientKey {
	t.Helper()
	keys, err := s.ClientKeys(context.Background())
	if err != nil {
		t.Fatalf("ClientKeys: %v", err)
	}
	if len(keys) != 1 {
		t.Fatalf("ClientKeys length = %d, want 1", len(keys))
	}
	return keys[0]
}

func TestAliases(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	if err := s.SetAlias(ctx, "fast", "gpt-fast"); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}
	if err := s.SetAlias(ctx, "smart", "gpt-smart"); err != nil {
		t.Fatalf("SetAlias: %v", err)
	}
	if err := s.SetAlias(ctx, "fast", "gpt-fast-2"); err != nil {
		t.Fatalf("SetAlias overwrite: %v", err)
	}
	aliases, err := s.Aliases(ctx)
	if err != nil {
		t.Fatalf("Aliases: %v", err)
	}
	want := map[string]string{"fast": "gpt-fast-2", "smart": "gpt-smart"}
	if !reflect.DeepEqual(aliases, want) {
		t.Errorf("Aliases = %v, want %v", aliases, want)
	}

	if err := s.DeleteAlias(ctx, "fast"); err != nil {
		t.Fatalf("DeleteAlias: %v", err)
	}
	aliases, err = s.Aliases(ctx)
	if err != nil {
		t.Fatalf("Aliases after delete: %v", err)
	}
	if !reflect.DeepEqual(aliases, map[string]string{"smart": "gpt-smart"}) {
		t.Errorf("Aliases after delete = %v", aliases)
	}
}

func TestCombos(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	fastConfig := combo.Config{
		MinQuality:       0.8,
		MaxBlendedPrice:  3.25,
		MinContextWindow: 128000,
		Capabilities:     []string{"vision", "tools"},
		SortBy:           "speed",
		SortDesc:         true,
	}
	if err := s.SetCombo(ctx, "fast", "ROUND-ROBIN", []string{"a", "", "b"}, fastConfig); err != nil {
		t.Fatalf("SetCombo: %v", err)
	}
	if err := s.SetCombo(ctx, "empty", "", nil, combo.Config{}); err != nil {
		t.Fatalf("SetCombo empty: %v", err)
	}
	if err := s.SetCombo(ctx, "fallback", "", []string{"x", "y", "z"}, combo.Config{MaxBlendedPrice: 1.5}); err != nil {
		t.Fatalf("SetCombo fallback: %v", err)
	}

	combos, err := s.Combos(ctx)
	if err != nil {
		t.Fatalf("Combos: %v", err)
	}
	want := map[string]combo.Combo{
		"fast":     {Strategy: "round-robin", Models: []string{"a", "b"}, Config: fastConfig},
		"fallback": {Strategy: "fallback", Models: []string{"x", "y", "z"}, Config: combo.Config{MaxBlendedPrice: 1.5}},
	}
	if !reflect.DeepEqual(combos, want) {
		t.Errorf("Combos = %+v, want %+v", combos, want)
	}

	if err := s.SetCombo(ctx, "fast", "fallback", []string{"c", "d"}, combo.Config{}); err != nil {
		t.Fatalf("SetCombo overwrite: %v", err)
	}
	combos, err = s.Combos(ctx)
	if err != nil {
		t.Fatalf("Combos overwrite: %v", err)
	}
	if !reflect.DeepEqual(combos["fast"], combo.Combo{Strategy: "fallback", Models: []string{"c", "d"}}) {
		t.Errorf("Combos[fast] = %+v", combos["fast"])
	}

	if err := s.DeleteCombo(ctx, "fast"); err != nil {
		t.Fatalf("DeleteCombo: %v", err)
	}
	var models int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM combo_models WHERE combo_name = 'fast'`).Scan(&models); err != nil {
		t.Fatalf("count combo models: %v", err)
	}
	if models != 0 {
		t.Errorf("combo_models after delete = %d, want 0", models)
	}
	combos, err = s.Combos(ctx)
	if err != nil {
		t.Fatalf("Combos after delete: %v", err)
	}
	if _, ok := combos["fast"]; ok {
		t.Error("Combos still contains deleted combo")
	}
}

func TestProviderDefinition(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	missing, err := s.ProviderDefinition(ctx, "missing")
	if err != nil {
		t.Fatalf("ProviderDefinition missing: %v", err)
	}
	if missing != nil {
		t.Errorf("ProviderDefinition missing = %+v, want nil", missing)
	}

	definition := provider.Provider{
		ID:       "openai",
		Alias:    "oa",
		Category: "api",
		AuthType: "bearer",
		BaseURL:  "https://api.openai.com",
		Format:   types.FormatOpenAI,
		Auth:     provider.Auth{Header: "Authorization", Scheme: "Bearer"},
		Models: []provider.Model{{
			ID:            "gpt-4o",
			Name:          "GPT-4o",
			Kind:          "chat",
			ContextWindow: 128000,
			Capabilities:  []string{"vision"},
			InputPrice:    2.5,
			OutputPrice:   10,
		}},
	}
	if err := s.SaveProvider(ctx, definition); err != nil {
		t.Fatalf("SaveProvider: %v", err)
	}
	got, err := s.ProviderDefinition(ctx, definition.ID)
	if err != nil {
		t.Fatalf("ProviderDefinition: %v", err)
	}
	if !reflect.DeepEqual(got, &definition) {
		t.Errorf("ProviderDefinition = %+v, want %+v", got, definition)
	}

	definitions, err := s.ProviderDefinitions(ctx)
	if err != nil {
		t.Fatalf("ProviderDefinitions: %v", err)
	}
	if len(definitions) != 1 || !reflect.DeepEqual(definitions[0], definition) {
		t.Errorf("ProviderDefinitions = %+v, want %+v", definitions, definition)
	}
}

func TestConnectProvider(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	definition := provider.Provider{
		ID:          "connect",
		DisplayName: "Connect AI",
		Alias:       "connect",
		BaseURL:     "https://api.connect.test/v1/chat/completions",
		Format:      types.FormatOpenAI,
		Auth:        provider.Auth{Header: "Authorization", Scheme: "bearer"},
		Models:      []provider.Model{{ID: "connect-1", Name: "Connect 1", Kind: "llm"}},
	}
	stored, err := s.ConnectProvider(ctx, definition, "  sk-connect  ")
	if err != nil {
		t.Fatalf("ConnectProvider: %v", err)
	}
	if stored.ID <= 0 || stored.Key != "sk-connect" {
		t.Errorf("stored key = %+v", stored)
	}
	got, err := s.ProviderDefinition(ctx, definition.ID)
	if err != nil {
		t.Fatalf("ProviderDefinition: %v", err)
	}
	if !reflect.DeepEqual(got, &definition) {
		t.Errorf("ProviderDefinition = %+v, want %+v", got, definition)
	}
	count, err := s.ProviderKeyCount(ctx, definition.ID)
	if err != nil {
		t.Fatalf("ProviderKeyCount: %v", err)
	}
	if count != 1 {
		t.Errorf("key count = %d, want 1", count)
	}
	key, err := s.FirstProviderKey(ctx, definition.ID)
	if err != nil {
		t.Fatalf("FirstProviderKey: %v", err)
	}
	if key != "sk-connect" {
		t.Errorf("FirstProviderKey = %q", key)
	}
}

func TestConnectProviderRollsBackOnEmptyKey(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	definition := provider.Provider{
		ID:      "rollback",
		BaseURL: "https://api.rollback.test/v1/chat/completions",
		Format:  types.FormatOpenAI,
	}
	if _, err := s.ConnectProvider(ctx, definition, "   "); err == nil {
		t.Fatal("ConnectProvider accepted an empty key")
	}
	got, err := s.ProviderDefinition(ctx, definition.ID)
	if err != nil {
		t.Fatalf("ProviderDefinition: %v", err)
	}
	if got != nil {
		t.Errorf("provider config survived rollback: %+v", got)
	}
	count, err := s.ProviderKeyCount(ctx, definition.ID)
	if err != nil {
		t.Fatalf("ProviderKeyCount: %v", err)
	}
	if count != 0 {
		t.Errorf("key count = %d, want 0", count)
	}
	var providers int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM providers WHERE id = ?`, definition.ID).Scan(&providers); err != nil {
		t.Fatalf("count providers: %v", err)
	}
	if providers != 0 {
		t.Errorf("provider row survived rollback")
	}
}

func TestRecordAttempts(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	keyID := int64(7)
	errorText := "upstream unavailable"
	events := []AttemptEvent{
		{
			RequestID:    "req-1",
			Attempt:      1,
			ProviderID:   "openai",
			Model:        "gpt-a",
			KeyID:        &keyID,
			Status:       503,
			Outcome:      "retry",
			ErrorClass:   "transient",
			LatencyMS:    12,
			TTFBMS:       5,
			RetryAfterMS: 2000,
			Error:        &errorText,
			CreatedAt:    1000,
		},
		{
			RequestID:  "req-1",
			Attempt:    2,
			ProviderID: "groq",
			Model:      "llama",
			Status:     200,
			Outcome:    "success",
			LatencyMS:  40,
			TTFBMS:     20,
			CreatedAt:  1001,
		},
	}
	if err := s.RecordAttempts(ctx, events); err != nil {
		t.Fatalf("RecordAttempts: %v", err)
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT request_id, attempt, provider_id, model, key_id, status, outcome,
			error_class, latency_ms, ttfb_ms, retry_after_ms, error, created_at
		FROM request_attempts ORDER BY attempt`)
	if err != nil {
		t.Fatalf("query attempts: %v", err)
	}
	defer rows.Close()

	var stored []AttemptEvent
	for rows.Next() {
		var event AttemptEvent
		var key sql.NullInt64
		var errorValue sql.NullString
		if err := rows.Scan(&event.RequestID, &event.Attempt, &event.ProviderID, &event.Model,
			&key, &event.Status, &event.Outcome, &event.ErrorClass, &event.LatencyMS, &event.TTFBMS,
			&event.RetryAfterMS, &errorValue, &event.CreatedAt); err != nil {
			t.Fatalf("scan attempt: %v", err)
		}
		if key.Valid {
			value := key.Int64
			event.KeyID = &value
		}
		if errorValue.Valid {
			value := errorValue.String
			event.Error = &value
		}
		stored = append(stored, event)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if !reflect.DeepEqual(stored, events) {
		t.Errorf("attempts = %+v, want %+v", stored, events)
	}
}

func TestRecordAttemptsClipsLongFields(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	long := strings.Repeat("a", 4096)
	errorText := long
	if err := s.RecordAttempts(ctx, []AttemptEvent{{
		RequestID: "req-1", Attempt: 1, ProviderID: "p", Model: long,
		Outcome: long, ErrorClass: long, Error: &errorText, CreatedAt: 1,
	}}); err != nil {
		t.Fatalf("RecordAttempts: %v", err)
	}

	var model, outcome, errorClass, errorValue int
	err := s.db.QueryRowContext(ctx, `
		SELECT LENGTH(CAST(model AS BLOB)), LENGTH(CAST(outcome AS BLOB)),
			LENGTH(CAST(error_class AS BLOB)), LENGTH(CAST(error AS BLOB))
		FROM request_attempts WHERE request_id = 'req-1'`).Scan(&model, &outcome, &errorClass, &errorValue)
	if err != nil {
		t.Fatalf("query clipped lengths: %v", err)
	}
	if model != 256 || outcome != 32 || errorClass != 32 || errorValue != 1024 {
		t.Errorf("clipped lengths = %d, %d, %d, %d", model, outcome, errorClass, errorValue)
	}
}

func TestRecordUsageClipsLongFields(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	long := strings.Repeat("a", 4096)
	errorText := long
	sessionID := long
	if err := s.RecordUsage(ctx, UsageEvent{
		ID: "u1", CreatedAt: 1, ProviderID: long, Model: long, RequestedModel: long,
		Strategy: long, Error: &errorText, SessionID: &sessionID,
	}); err != nil {
		t.Fatalf("RecordUsage: %v", err)
	}

	var providerID, model, requestedModel, strategy, errorValue, sessionIDValue int
	err := s.db.QueryRowContext(ctx, `
		SELECT LENGTH(CAST(provider_id AS BLOB)), LENGTH(CAST(model AS BLOB)),
			LENGTH(CAST(requested_model AS BLOB)), LENGTH(CAST(strategy AS BLOB)),
			LENGTH(CAST(error AS BLOB)), LENGTH(CAST(session_id AS BLOB))
		FROM usage_events WHERE id = 'u1'`).Scan(
		&providerID, &model, &requestedModel, &strategy, &errorValue, &sessionIDValue)
	if err != nil {
		t.Fatalf("query clipped lengths: %v", err)
	}
	if providerID != 64 || model != 256 || requestedModel != 256 || strategy != 32 ||
		errorValue != 1024 || sessionIDValue != 128 {
		t.Errorf("clipped lengths = %d, %d, %d, %d, %d, %d",
			providerID, model, requestedModel, strategy, errorValue, sessionIDValue)
	}
}

func TestPruneUsage(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	for _, event := range []UsageEvent{
		{ID: "old-1", CreatedAt: 100},
		{ID: "old-2", CreatedAt: 200},
		{ID: "current", CreatedAt: 300},
	} {
		if err := s.RecordUsage(ctx, event); err != nil {
			t.Fatalf("RecordUsage %s: %v", event.ID, err)
		}
	}
	if err := s.RecordAttempts(ctx, []AttemptEvent{
		{RequestID: "old", Attempt: 1, CreatedAt: 100},
		{RequestID: "current", Attempt: 1, CreatedAt: 300},
	}); err != nil {
		t.Fatalf("RecordAttempts: %v", err)
	}

	deleted, err := s.PruneUsage(ctx, 300)
	if err != nil {
		t.Fatalf("PruneUsage: %v", err)
	}
	if deleted != 2 {
		t.Errorf("PruneUsage deleted = %d, want 2", deleted)
	}

	var usageIDs []string
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM usage_events ORDER BY id`)
	if err != nil {
		t.Fatalf("query usage_events: %v", err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatalf("scan usage_events: %v", err)
		}
		usageIDs = append(usageIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatalf("usage_events rows: %v", err)
	}
	if !reflect.DeepEqual(usageIDs, []string{"current"}) {
		t.Errorf("usage_events after prune = %v, want [current]", usageIDs)
	}

	var requestIDs []string
	rows, err = s.db.QueryContext(ctx, `SELECT request_id FROM request_attempts ORDER BY request_id`)
	if err != nil {
		t.Fatalf("query request_attempts: %v", err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatalf("scan request_attempts: %v", err)
		}
		requestIDs = append(requestIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatalf("request_attempts rows: %v", err)
	}
	if !reflect.DeepEqual(requestIDs, []string{"current"}) {
		t.Errorf("request_attempts after prune = %v, want [current]", requestIDs)
	}
}

func TestUsageEvents(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	first, _, err := s.AddClientKey(ctx, ClientKeyInput{Name: "first"})
	if err != nil {
		t.Fatalf("AddClientKey first: %v", err)
	}
	second, _, err := s.AddClientKey(ctx, ClientKeyInput{Name: "second"})
	if err != nil {
		t.Fatalf("AddClientKey second: %v", err)
	}

	base := time.Now().Add(-time.Hour).UnixMilli()
	errorText := "upstream failed"
	sessionID := "session-1"
	events := []UsageEvent{
		{
			ID: "u1", CreatedAt: base, ClientKeyID: &first.ID, ProviderID: "openai", Model: "gpt-4o",
			RequestedModel: "fast", Strategy: "fallback", Status: 200, PromptTokens: 10, CompletionTokens: 20,
			CachedTokens: 4, CostUSD: 0.5, LatencyMS: 120, Stream: true,
		},
		{
			ID: "u2", CreatedAt: base + 1, ClientKeyID: &first.ID, ProviderID: "openai", Model: "gpt-4o-mini",
			RequestedModel: "smart", Strategy: "fallback", Status: 200, PromptTokens: 5, CompletionTokens: 7,
			CachedTokens: 1, CostUSD: 0.25, LatencyMS: 80, Estimated: true,
		},
		{
			ID: "u3", CreatedAt: base + 2, ClientKeyID: &second.ID, ProviderID: "anthropic", Model: "claude",
			RequestedModel: "other", Strategy: "round-robin", Status: 500, CostUSD: 0,
			LatencyMS: 300, Fallback: true, Error: &errorText, SessionID: &sessionID,
		},
		{
			ID: "u4", CreatedAt: base + 3, ProviderID: "openai", Model: "gpt-4o",
			RequestedModel: "unattributed", Status: 200, PromptTokens: 2, CompletionTokens: 3,
			CostUSD: 0.125, LatencyMS: 50,
		},
	}
	for _, event := range events {
		if err := s.RecordUsage(ctx, event); err != nil {
			t.Fatalf("RecordUsage %s: %v", event.ID, err)
		}
	}

	totals, err := s.UsageTotalsSince(ctx, base, nil)
	if err != nil {
		t.Fatalf("UsageTotalsSince all: %v", err)
	}
	wantTotals := UsageTotals{Requests: 4, PromptTokens: 17, CompletionTokens: 30, CachedTokens: 5, CostUSD: 0.875}
	if totals != wantTotals {
		t.Errorf("UsageTotalsSince all = %+v, want %+v", totals, wantTotals)
	}

	totals, err = s.UsageTotalsSince(ctx, base+1, nil)
	if err != nil {
		t.Fatalf("UsageTotalsSince window: %v", err)
	}
	wantTotals = UsageTotals{Requests: 3, PromptTokens: 7, CompletionTokens: 10, CachedTokens: 1, CostUSD: 0.375}
	if totals != wantTotals {
		t.Errorf("UsageTotalsSince window = %+v, want %+v", totals, wantTotals)
	}

	totals, err = s.UsageTotalsSince(ctx, base, &first.ID)
	if err != nil {
		t.Fatalf("UsageTotalsSince first: %v", err)
	}
	wantTotals = UsageTotals{Requests: 2, PromptTokens: 15, CompletionTokens: 27, CachedTokens: 5, CostUSD: 0.75}
	if totals != wantTotals {
		t.Errorf("UsageTotalsSince first = %+v, want %+v", totals, wantTotals)
	}

	totals, err = s.UsageTotalsSince(ctx, base, &second.ID)
	if err != nil {
		t.Fatalf("UsageTotalsSince second: %v", err)
	}
	wantTotals = UsageTotals{Requests: 1}
	if totals != wantTotals {
		t.Errorf("UsageTotalsSince second = %+v, want %+v", totals, wantTotals)
	}

	totals, err = s.UsageTotalsSince(ctx, base+10, nil)
	if err != nil {
		t.Fatalf("UsageTotalsSince empty: %v", err)
	}
	if totals != (UsageTotals{}) {
		t.Errorf("UsageTotalsSince empty = %+v, want zero", totals)
	}

	recent, err := s.RecentUsage(ctx, base, nil, 0)
	if err != nil {
		t.Fatalf("RecentUsage: %v", err)
	}
	ids := make([]string, len(recent))
	for i, event := range recent {
		ids[i] = event.ID
	}
	if !reflect.DeepEqual(ids, []string{"u4", "u3", "u2", "u1"}) {
		t.Errorf("RecentUsage ids = %v, want newest first", ids)
	}
	for _, event := range recent {
		switch event.ID {
		case "u1":
			if event.Stream != true || event.Estimated || event.Fallback || event.CostUSD != 0.5 || event.LatencyMS != 120 {
				t.Errorf("RecentUsage u1 = %+v", event)
			}
		case "u2":
			if !event.Estimated || event.Stream || event.Fallback {
				t.Errorf("RecentUsage u2 flags = %+v", event)
			}
		case "u3":
			if event.ClientKeyID == nil || *event.ClientKeyID != second.ID {
				t.Errorf("RecentUsage u3 client key = %v", event.ClientKeyID)
			}
			if event.Error == nil || *event.Error != errorText {
				t.Errorf("RecentUsage u3 error = %v", event.Error)
			}
			if event.SessionID == nil || *event.SessionID != sessionID {
				t.Errorf("RecentUsage u3 session = %v", event.SessionID)
			}
			if !event.Fallback || event.Stream || event.Estimated || event.Status != 500 {
				t.Errorf("RecentUsage u3 = %+v", event)
			}
		case "u4":
			if event.ClientKeyID != nil {
				t.Errorf("RecentUsage u4 client key = %v, want nil", event.ClientKeyID)
			}
			if event.Error != nil || event.SessionID != nil {
				t.Errorf("RecentUsage u4 nullable fields = %v, %v", event.Error, event.SessionID)
			}
		}
	}

	recent, err = s.RecentUsage(ctx, base, &first.ID, 1)
	if err != nil {
		t.Fatalf("RecentUsage first: %v", err)
	}
	if len(recent) != 1 || recent[0].ID != "u2" {
		t.Errorf("RecentUsage first limit = %+v, want only u2", recent)
	}

	recent, err = s.RecentUsage(ctx, base+100, nil, 10)
	if err != nil {
		t.Fatalf("RecentUsage empty: %v", err)
	}
	if len(recent) != 0 {
		t.Errorf("RecentUsage empty = %+v, want none", recent)
	}

	requests, tokens, err := s.KeyUsageWindow(ctx, first.ID, base)
	if err != nil {
		t.Fatalf("KeyUsageWindow first: %v", err)
	}
	if requests != 2 || tokens != 42 {
		t.Errorf("KeyUsageWindow first = %d, %d, want 2, 42", requests, tokens)
	}
	requests, tokens, err = s.KeyUsageWindow(ctx, first.ID, base+1)
	if err != nil {
		t.Fatalf("KeyUsageWindow first window: %v", err)
	}
	if requests != 1 || tokens != 12 {
		t.Errorf("KeyUsageWindow first window = %d, %d, want 1, 12", requests, tokens)
	}
	requests, tokens, err = s.KeyUsageWindow(ctx, second.ID, base)
	if err != nil {
		t.Fatalf("KeyUsageWindow second: %v", err)
	}
	if requests != 1 || tokens != 0 {
		t.Errorf("KeyUsageWindow second = %d, %d, want 1, 0", requests, tokens)
	}
	requests, tokens, err = s.KeyUsageWindow(ctx, second.ID, base+3)
	if err != nil {
		t.Fatalf("KeyUsageWindow empty: %v", err)
	}
	if requests != 0 || tokens != 0 {
		t.Errorf("KeyUsageWindow empty = %d, %d, want 0, 0", requests, tokens)
	}
}

func TestProviderKeys(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	b1, err := s.AddProviderKey(ctx, "b", "  b-key-1  ")
	if err != nil {
		t.Fatalf("AddProviderKey: %v", err)
	}
	if b1.Key != "b-key-1" {
		t.Errorf("key = %q, want trimmed %q", b1.Key, "b-key-1")
	}
	again, err := s.AddProviderKey(ctx, "b", "b-key-1")
	if err != nil {
		t.Fatalf("AddProviderKey duplicate: %v", err)
	}
	if again.ID != b1.ID {
		t.Errorf("duplicate id = %d, want %d", again.ID, b1.ID)
	}
	b2, err := s.AddProviderKey(ctx, "b", "b-key-2")
	if err != nil {
		t.Fatalf("AddProviderKey second: %v", err)
	}
	a1, err := s.AddProviderKey(ctx, "a", "a-key-1")
	if err != nil {
		t.Fatalf("AddProviderKey other provider: %v", err)
	}

	count, err := s.ProviderKeyCount(ctx, "b")
	if err != nil {
		t.Fatalf("ProviderKeyCount: %v", err)
	}
	if count != 2 {
		t.Errorf("ProviderKeyCount(b) = %d, want 2", count)
	}

	var keyIDs []int64
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM provider_keys WHERE provider_id = 'b' ORDER BY id`)
	if err != nil {
		t.Fatalf("query keys: %v", err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatalf("scan key: %v", err)
		}
		keyIDs = append(keyIDs, id)
	}
	rows.Close()
	if !reflect.DeepEqual(keyIDs, []int64{b1.ID, b2.ID}) {
		t.Errorf("key order = %v, want %v", keyIDs, []int64{b1.ID, b2.ID})
	}

	if err := s.DeleteProviderKey(ctx, a1.ID); err != nil {
		t.Fatalf("DeleteProviderKey: %v", err)
	}
	count, err = s.ProviderKeyCount(ctx, "a")
	if err != nil {
		t.Fatalf("ProviderKeyCount(a): %v", err)
	}
	if count != 0 {
		t.Errorf("ProviderKeyCount(a) after delete = %d, want 0", count)
	}
	if err := s.DeleteProviderKey(ctx, b1.ID); err != nil {
		t.Fatalf("DeleteProviderKey: %v", err)
	}
	if err := s.DeleteProviderKey(ctx, b2.ID); err != nil {
		t.Fatalf("DeleteProviderKey: %v", err)
	}
	count, err = s.ProviderKeyCount(ctx, "b")
	if err != nil {
		t.Fatalf("ProviderKeyCount after delete: %v", err)
	}
	if count != 0 {
		t.Errorf("ProviderKeyCount after delete = %d, want 0", count)
	}
}

func TestAcquireAlternates(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	first, err := s.AddProviderKey(ctx, "p", "k1")
	if err != nil {
		t.Fatalf("AddProviderKey: %v", err)
	}
	second, err := s.AddProviderKey(ctx, "p", "k2")
	if err != nil {
		t.Fatalf("AddProviderKey: %v", err)
	}

	acquired1, err := s.Acquire(ctx, "p")
	if err != nil {
		t.Fatalf("Acquire 1: %v", err)
	}
	acquired2, err := s.Acquire(ctx, "p")
	if err != nil {
		t.Fatalf("Acquire 2: %v", err)
	}
	if acquired1.ID == acquired2.ID {
		t.Fatalf("Acquire returned same id twice: %d", acquired1.ID)
	}
	if acquired1.ID != first.ID && acquired1.ID != second.ID {
		t.Errorf("Acquire 1 id = %d, not a configured key", acquired1.ID)
	}
	acquired3, err := s.Acquire(ctx, "p")
	if err != nil {
		t.Fatalf("Acquire 3: %v", err)
	}
	if acquired3.ID != acquired1.ID {
		t.Errorf("Acquire 3 id = %d, want least recently used %d", acquired3.ID, acquired1.ID)
	}
}

func TestAcquireForAffinityIsSticky(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	keys := make(map[int64]bool)
	for _, key := range []string{"k1", "k2", "k3"} {
		added, err := s.AddProviderKey(ctx, "p", key)
		if err != nil {
			t.Fatalf("AddProviderKey: %v", err)
		}
		keys[added.ID] = true
	}

	scope := "session:key:1:sticky"
	first, err := s.AcquireFor(ctx, "p", scope, nil)
	if err != nil {
		t.Fatalf("AcquireFor: %v", err)
	}
	if !keys[first.ID] {
		t.Fatalf("AcquireFor id = %d, not a configured key", first.ID)
	}
	for i := 0; i < 10; i++ {
		next, err := s.AcquireFor(ctx, "p", scope, nil)
		if err != nil {
			t.Fatalf("AcquireFor %d: %v", i, err)
		}
		if next.ID != first.ID {
			t.Fatalf("AcquireFor %d id = %d, want sticky %d", i, next.ID, first.ID)
		}
	}
}

func TestAcquireForAffinityDistributes(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	for _, key := range []string{"k1", "k2", "k3", "k4"} {
		if _, err := s.AddProviderKey(ctx, "p", key); err != nil {
			t.Fatalf("AddProviderKey: %v", err)
		}
	}

	counts := make(map[int64]int)
	for i := 0; i < 200; i++ {
		account, err := s.AcquireFor(ctx, "p", fmt.Sprintf("session:key:1:%d", i), nil)
		if err != nil {
			t.Fatalf("AcquireFor %d: %v", i, err)
		}
		counts[account.ID]++
	}
	if len(counts) != 4 {
		t.Fatalf("used %d keys, want all 4: %v", len(counts), counts)
	}
	for id, count := range counts {
		if count < 15 || count > 100 {
			t.Errorf("key %d selected %d times out of 200: %v", id, count, counts)
		}
	}
}

func TestAcquireForAffinityFallsBackWhenCooling(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	for _, key := range []string{"k1", "k2", "k3"} {
		if _, err := s.AddProviderKey(ctx, "p", key); err != nil {
			t.Fatalf("AddProviderKey: %v", err)
		}
	}

	scope := "session:key:1:cooling"
	preferred, err := s.AcquireFor(ctx, "p", scope, nil)
	if err != nil {
		t.Fatalf("AcquireFor: %v", err)
	}
	if _, err := s.Cool(ctx, "p", preferred.ID, time.Hour, false); err != nil {
		t.Fatalf("Cool: %v", err)
	}

	fallback, err := s.AcquireFor(ctx, "p", scope, nil)
	if err != nil {
		t.Fatalf("AcquireFor after cool: %v", err)
	}
	if fallback.ID == preferred.ID {
		t.Fatalf("AcquireFor returned cooling key %d", preferred.ID)
	}
	again, err := s.AcquireFor(ctx, "p", scope, nil)
	if err != nil {
		t.Fatalf("AcquireFor second fallback: %v", err)
	}
	if again.ID != fallback.ID {
		t.Errorf("fallback id = %d, want sticky %d", again.ID, fallback.ID)
	}
}

func TestAcquireForAffinitySkipsExcluded(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	var ids []int64
	for _, key := range []string{"k1", "k2", "k3"} {
		added, err := s.AddProviderKey(ctx, "p", key)
		if err != nil {
			t.Fatalf("AddProviderKey: %v", err)
		}
		ids = append(ids, added.ID)
	}

	scope := "session:key:1:excluded"
	preferred, err := s.AcquireFor(ctx, "p", scope, nil)
	if err != nil {
		t.Fatalf("AcquireFor: %v", err)
	}
	exclude := map[string]bool{strconv.FormatInt(preferred.ID, 10): true}
	next, err := s.AcquireFor(ctx, "p", scope, exclude)
	if err != nil {
		t.Fatalf("AcquireFor excluded: %v", err)
	}
	if next.ID == preferred.ID {
		t.Fatalf("AcquireFor returned excluded key %d", preferred.ID)
	}

	for _, id := range ids {
		exclude[strconv.FormatInt(id, 10)] = true
	}
	if _, err := s.AcquireFor(ctx, "p", scope, exclude); err == nil || !strings.Contains(err.Error(), "no available keys") {
		t.Errorf("AcquireFor all excluded error = %v", err)
	}
}

func TestAcquireSkipsCooled(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	first, err := s.AddProviderKey(ctx, "p", "k1")
	if err != nil {
		t.Fatalf("AddProviderKey: %v", err)
	}
	second, err := s.AddProviderKey(ctx, "p", "k2")
	if err != nil {
		t.Fatalf("AddProviderKey: %v", err)
	}

	acquired, err := s.Acquire(ctx, "p")
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if acquired.ID != first.ID {
		t.Fatalf("first Acquire id = %d, want %d", acquired.ID, first.ID)
	}
	if _, err := s.Cool(ctx, "p", first.ID, time.Second, false); err != nil {
		t.Fatalf("Cool: %v", err)
	}
	acquired, err = s.Acquire(ctx, "p")
	if err != nil {
		t.Fatalf("Acquire after cool: %v", err)
	}
	if acquired.ID != second.ID {
		t.Errorf("Acquire after cool id = %d, want %d", acquired.ID, second.ID)
	}
}

func TestAcquireShortCooldownExpires(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	key, err := s.AddProviderKey(ctx, "p", "k1")
	if err != nil {
		t.Fatalf("AddProviderKey: %v", err)
	}
	until := time.Now().Add(50 * time.Millisecond).UnixMilli()
	if _, err := s.db.ExecContext(ctx, `UPDATE provider_keys SET cooldown_until = ? WHERE id = ?`, until, key.ID); err != nil {
		t.Fatalf("set cooldown: %v", err)
	}
	time.Sleep(60 * time.Millisecond)
	acquired, err := s.Acquire(ctx, "p")
	if err != nil {
		t.Fatalf("Acquire after expiry: %v", err)
	}
	if acquired.ID != key.ID {
		t.Errorf("Acquire id = %d, want %d", acquired.ID, key.ID)
	}
}

func TestCoolBackoff(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	key, err := s.AddProviderKey(ctx, "p", "k1")
	if err != nil {
		t.Fatalf("AddProviderKey: %v", err)
	}

	level, err := s.Cool(ctx, "p", key.ID, 0, true)
	if err != nil {
		t.Fatalf("Cool: %v", err)
	}
	if level != 1 {
		t.Errorf("level = %d, want 1", level)
	}
	assertCooldown(t, cooldownRemaining(t, s, "p", key.ID), 2*time.Second)

	level, err = s.Cool(ctx, "p", key.ID, 0, true)
	if err != nil {
		t.Fatalf("Cool second: %v", err)
	}
	if level != 2 {
		t.Errorf("level = %d, want 2", level)
	}
	assertCooldown(t, cooldownRemaining(t, s, "p", key.ID), 4*time.Second)

	for i := 0; i < 13; i++ {
		level, err = s.Cool(ctx, "p", key.ID, 0, true)
		if err != nil {
			t.Fatalf("Cool loop: %v", err)
		}
	}
	if level != 15 {
		t.Errorf("level after cap = %d, want 15", level)
	}
	assertCooldown(t, cooldownRemaining(t, s, "p", key.ID), 5*time.Minute)

	if _, err := s.Cool(ctx, "missing", key.ID, 0, true); err == nil {
		t.Error("Cool missing key returned nil error")
	}
}

func TestCoolFixedAndSucceed(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	key, err := s.AddProviderKey(ctx, "p", "k1")
	if err != nil {
		t.Fatalf("AddProviderKey: %v", err)
	}

	level, err := s.Cool(ctx, "p", key.ID, 90*time.Second, false)
	if err != nil {
		t.Fatalf("Cool: %v", err)
	}
	if level != 0 {
		t.Errorf("level = %d, want 0", level)
	}
	assertCooldown(t, cooldownRemaining(t, s, "p", key.ID), 90*time.Second)

	level, err = s.Cool(ctx, "p", key.ID, 50*time.Millisecond, false)
	if err != nil {
		t.Fatalf("Cool short: %v", err)
	}
	if level != 0 {
		t.Errorf("level = %d, want 0", level)
	}
	assertCooldown(t, cooldownRemaining(t, s, "p", key.ID), time.Second)

	level, err = s.Cool(ctx, "p", key.ID, 0, false)
	if err != nil {
		t.Fatalf("Cool default: %v", err)
	}
	if level != 0 {
		t.Errorf("level = %d, want 0", level)
	}
	assertCooldown(t, cooldownRemaining(t, s, "p", key.ID), 30*time.Second)

	if _, err := s.Cool(ctx, "p", key.ID, 0, true); err != nil {
		t.Fatalf("Cool backoff: %v", err)
	}
	if _, err := s.Cool(ctx, "p", key.ID, 0, true); err != nil {
		t.Fatalf("Cool backoff: %v", err)
	}
	if err := s.Succeed(ctx, "p", key.ID); err != nil {
		t.Fatalf("Succeed: %v", err)
	}
	var cooldownUntil, backoffLevel int64
	if err := s.db.QueryRowContext(ctx, `SELECT cooldown_until, backoff_level FROM provider_keys WHERE id = ?`, key.ID).Scan(&cooldownUntil, &backoffLevel); err != nil {
		t.Fatalf("query after Succeed: %v", err)
	}
	if cooldownUntil != 0 || backoffLevel != 0 {
		t.Errorf("after Succeed cooldown_until = %d, backoff_level = %d, want 0, 0", cooldownUntil, backoffLevel)
	}

	level, err = s.Cool(ctx, "p", key.ID, 0, true)
	if err != nil {
		t.Fatalf("Cool after Succeed: %v", err)
	}
	if level != 1 {
		t.Errorf("level after Succeed = %d, want 1", level)
	}
	assertCooldown(t, cooldownRemaining(t, s, "p", key.ID), 2*time.Second)
}

func TestAcquireErrors(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	_, err := s.Acquire(ctx, "nope")
	if err == nil || err.Error() != `no credentials configured for provider "nope"` {
		t.Errorf("Acquire no keys error = %v", err)
	}

	key, err := s.AddProviderKey(ctx, "p", "k1")
	if err != nil {
		t.Fatalf("AddProviderKey: %v", err)
	}
	if _, err := s.Cool(ctx, "p", key.ID, time.Minute, false); err != nil {
		t.Fatalf("Cool: %v", err)
	}
	_, err = s.Acquire(ctx, "p")
	if err == nil || err.Error() != `all keys for provider "p" are cooling down` {
		t.Errorf("Acquire all cooling error = %v", err)
	}
}
