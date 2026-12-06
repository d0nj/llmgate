package auth

import (
	"fmt"
	"testing"
	"time"
)

func acquire(t *testing.T, s *Store, providerID string) *Account {
	t.Helper()
	account, err := s.Acquire(providerID)
	if err != nil {
		t.Fatalf("Acquire(%q): %v", providerID, err)
	}
	return account
}

func acquireFor(t *testing.T, s *Store, providerID, affinity string, exclude map[string]bool) *Account {
	t.Helper()
	account, err := s.AcquireFor(providerID, affinity, exclude)
	if err != nil {
		t.Fatalf("AcquireFor(%q, %q): %v", providerID, affinity, err)
	}
	return account
}

func TestAcquireRotates(t *testing.T) {
	s := NewStore(map[string][]string{"p": {"a", "b", "c"}})
	var got []string
	for i := 0; i < 4; i++ {
		got = append(got, acquire(t, s, "p").Key)
	}
	want := []string{"a", "b", "c", "a"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rotation = %v, want %v", got, want)
		}
	}
}

func TestAcquireForAffinityIsSticky(t *testing.T) {
	s := NewStore(map[string][]string{"p": {"a", "b", "c"}})
	first := acquireFor(t, s, "p", "session:key:1:sticky", nil)
	for i := 0; i < 10; i++ {
		next := acquireFor(t, s, "p", "session:key:1:sticky", nil)
		if next.Key != first.Key {
			t.Fatalf("AcquireFor %d = %q, want sticky %q", i, next.Key, first.Key)
		}
	}
}

func TestAcquireForAffinityDistributes(t *testing.T) {
	s := NewStore(map[string][]string{"p": {"a", "b", "c", "d"}})
	counts := make(map[string]int)
	for i := 0; i < 1000; i++ {
		counts[acquireFor(t, s, "p", fmt.Sprintf("session:key:1:%d", i), nil).Key]++
	}
	for _, key := range []string{"a", "b", "c", "d"} {
		if counts[key] < 150 || counts[key] > 350 {
			t.Errorf("key %q selected %d times out of 1000: %v", key, counts[key], counts)
		}
	}
}

func TestAcquireForAffinityFallsBackWhenCooling(t *testing.T) {
	s := NewStore(map[string][]string{"p": {"a", "b", "c"}})
	scope := "session:key:1:cooling"
	preferred := acquireFor(t, s, "p", scope, nil)
	s.Cool("p", preferred.ID, time.Hour, false)

	fallback := acquireFor(t, s, "p", scope, nil)
	if fallback.Key == preferred.Key {
		t.Fatalf("AcquireFor returned cooling key %q", preferred.Key)
	}
	again := acquireFor(t, s, "p", scope, nil)
	if again.Key != fallback.Key {
		t.Errorf("fallback = %q, want sticky %q", again.Key, fallback.Key)
	}
}

func TestAcquireForAffinitySkipsExcluded(t *testing.T) {
	s := NewStore(map[string][]string{"p": {"a", "b", "c"}})
	scope := "session:key:1:excluded"
	preferred := acquireFor(t, s, "p", scope, nil)
	exclude := map[string]bool{preferred.ID: true}
	next := acquireFor(t, s, "p", scope, exclude)
	if next.Key == preferred.Key {
		t.Fatalf("AcquireFor returned excluded key %q", preferred.Key)
	}

	for _, state := range s.accounts["p"] {
		exclude[state.ID] = true
	}
	if _, err := s.AcquireFor("p", scope, exclude); err == nil {
		t.Error("AcquireFor all excluded returned nil error")
	}
}

func TestAcquireReturnsCopy(t *testing.T) {
	s := NewStore(map[string][]string{"p": {"a"}})
	account := acquire(t, s, "p")
	account.Key = "mutated"
	if next := acquire(t, s, "p"); next.Key != "a" {
		t.Errorf("stored account was mutated: %q", next.Key)
	}
}

func TestAcquireUnknownProvider(t *testing.T) {
	s := NewStore(nil)
	_, err := s.Acquire("missing")
	if err == nil || err.Error() != `no credentials configured for provider "missing"` {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestAcquireSkipsCooled(t *testing.T) {
	s := NewStore(map[string][]string{"p": {"a", "b", "c"}})
	a := acquire(t, s, "p")
	s.Cool("p", a.ID, time.Hour, false)

	var got []string
	for i := 0; i < 4; i++ {
		got = append(got, acquire(t, s, "p").Key)
	}
	want := []string{"b", "c", "b", "c"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rotation = %v, want %v", got, want)
		}
	}
}

func TestCooldownExpires(t *testing.T) {
	s := NewStore(map[string][]string{"p": {"a", "b"}})
	a := acquire(t, s, "p")
	s.Cool("p", a.ID, 10*time.Millisecond, false)

	if got := acquire(t, s, "p").Key; got != "b" {
		t.Fatalf("expected b while a is cooling, got %q", got)
	}
	time.Sleep(20 * time.Millisecond)

	seen := false
	for i := 0; i < 4; i++ {
		if acquire(t, s, "p").Key == "a" {
			seen = true
			break
		}
	}
	if !seen {
		t.Error("account did not return after cooldown")
	}
}

func TestBackoffDurations(t *testing.T) {
	cases := map[int]time.Duration{
		1:  2 * time.Second,
		2:  4 * time.Second,
		3:  8 * time.Second,
		4:  16 * time.Second,
		5:  32 * time.Second,
		6:  64 * time.Second,
		7:  128 * time.Second,
		8:  256 * time.Second,
		9:  300 * time.Second,
		15: 300 * time.Second,
	}
	for level, want := range cases {
		if got := backoffDuration(level); got != want {
			t.Errorf("backoffDuration(%d) = %v, want %v", level, got, want)
		}
	}
}

func TestBackoffLevelsAndCap(t *testing.T) {
	s := NewStore(map[string][]string{"p": {"a"}})
	for want := 1; want <= 9; want++ {
		if got := s.Cool("p", "0", 0, true); got != want {
			t.Fatalf("Cool level = %d, want %d", got, want)
		}
		state := s.accounts["p"][0]
		remaining := time.Until(state.until)
		expected := backoffDuration(want)
		if remaining < expected-200*time.Millisecond || remaining > expected+200*time.Millisecond {
			t.Errorf("level %d cooldown = %v, want %v", want, remaining, expected)
		}
	}
	capped := false
	for i := 0; i < 20; i++ {
		got := s.Cool("p", "0", 0, true)
		if got > backoffMaxLevel {
			t.Fatalf("level exceeded cap: %d", got)
		}
		if got == backoffMaxLevel {
			capped = true
		}
	}
	if !capped {
		t.Fatalf("level never reached cap %d", backoffMaxLevel)
	}
}

func TestNonBackoffKeepsLevel(t *testing.T) {
	s := NewStore(map[string][]string{"p": {"a"}})
	if got := s.Cool("p", "0", 0, true); got != 1 {
		t.Fatalf("level = %d, want 1", got)
	}
	if got := s.Cool("p", "0", 3*time.Second, false); got != 1 {
		t.Errorf("non-backoff changed level to %d", got)
	}
	remaining := time.Until(s.accounts["p"][0].until)
	if remaining < 2*time.Second || remaining > 4*time.Second {
		t.Errorf("non-backoff cooldown = %v, want about 3s", remaining)
	}
	if got := s.Cool("p", "0", 0, true); got != 2 {
		t.Errorf("next backoff level = %d, want 2", got)
	}
}

func TestSucceedClearsCooldown(t *testing.T) {
	s := NewStore(map[string][]string{"p": {"a", "b"}})
	a := acquire(t, s, "p")
	s.Cool("p", a.ID, time.Hour, true)
	s.Succeed("p", a.ID)

	if got := acquire(t, s, "p").Key; got != "b" {
		t.Fatalf("expected b, got %q", got)
	}
	if got := acquire(t, s, "p").Key; got != "a" {
		t.Fatalf("succeeded account not restored, got %q", got)
	}
}

func TestAllCooled(t *testing.T) {
	s := NewStore(map[string][]string{"p": {"a"}})
	a := acquire(t, s, "p")
	s.Cool("p", a.ID, time.Hour, false)
	if _, err := s.Acquire("p"); err == nil {
		t.Fatal("expected all-cooled error")
	}
}
