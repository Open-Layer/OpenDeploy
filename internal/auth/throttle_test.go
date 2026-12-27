package auth

import (
	"bytes"
	"crypto/sha256"
	"regexp"
	"strconv"
	"sync"
	"testing"
	"time"
)

// testClock is a clock that only moves when a test says so.
type testClock struct {
	mu      sync.Mutex
	current time.Time
}

func newTestClock() *testClock {
	return &testClock{current: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.current
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.current = c.current.Add(d)
}

func TestThrottleWaitsAfterTheFreeFailuresAndDoublesTheWait(t *testing.T) {
	clock := newTestClock()
	th := newThrottle(clock.Now, 3)

	for attempt := 1; attempt <= 3; attempt++ {
		th.fail("ana")
		if wait := th.wait("ana"); wait != 0 {
			t.Fatalf("failure %d caused a wait of %v", attempt, wait)
		}
	}
	for _, want := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute} {
		th.fail("ana")
		if wait := th.wait("ana"); wait != want {
			t.Fatalf("wait = %v, want %v", wait, want)
		}
		clock.Advance(want)
		if wait := th.wait("ana"); wait != 0 {
			t.Fatalf("the wait of %v did not end: %v left", want, wait)
		}
	}
}

func TestThrottleKeysAreIndependentAndTheLongestWaitCounts(t *testing.T) {
	clock := newTestClock()
	th := newThrottle(clock.Now, 1)
	th.fail("ana")
	th.fail("ana")
	if th.wait("bob") != 0 {
		t.Error("the failures of one key made another one wait")
	}
	if got := th.wait("bob", "ana", "carol"); got != 30*time.Second {
		t.Errorf("wait = %v, want the one of the key that failed", got)
	}
}

func TestThrottleForgetsAfterASuccessOrAQuietWindow(t *testing.T) {
	clock := newTestClock()
	th := newThrottle(clock.Now, 2)

	th.fail("ana")
	th.fail("ana")
	th.succeed("ana")
	th.fail("ana")
	th.fail("ana")
	if th.wait("ana") != 0 {
		t.Error("the failures before a success still count")
	}

	clock.Advance(th.window + time.Second)
	th.fail("ana")
	if th.wait("ana") != 0 {
		t.Error("the failures of before a quiet window still count")
	}
}

func TestThrottleDoesNotOverflowAfterManyFailures(t *testing.T) {
	clock := newTestClock()
	th := newThrottle(clock.Now, 0)
	for range 200 {
		th.fail("ana")
	}
	if wait := th.wait("ana"); wait != th.longest {
		t.Errorf("wait = %v, want %v", wait, th.longest)
	}
}

func TestThrottleKeepsItsMemoryBounded(t *testing.T) {
	clock := newTestClock()
	th := newThrottle(clock.Now, 5)
	th.capacity = 100
	for i := range 1000 {
		th.fail("key-" + strconv.Itoa(i))
		clock.Advance(time.Millisecond)
	}
	if got := len(th.entries); got > th.capacity {
		t.Errorf("the throttle remembers %d keys, more than its capacity of %d", got, th.capacity)
	}
	if _, kept := th.entries["key-999"]; !kept {
		t.Error("the newest key was forgotten")
	}
}

func TestSessionTokens(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		token, hash := newSessionToken()
		if len(token) != 43 {
			t.Fatalf("the token has %d characters, want 43 for 256 bits", len(token))
		}
		if seen[token] {
			t.Fatal("two tokens are equal")
		}
		seen[token] = true
		want := sha256.Sum256([]byte(token))
		if !bytes.Equal(hash, want[:]) || !bytes.Equal(hashToken(token), hash) {
			t.Fatal("the hash is not the SHA-256 of the token")
		}
	}
}

func TestSetupTokens(t *testing.T) {
	format := regexp.MustCompile(`^[A-HJ-NP-Z2-9]{5}(-[A-HJ-NP-Z2-9]{5}){3}$`)
	seen := map[string]bool{}
	for range 100 {
		token := newSetupToken()
		if !format.MatchString(token) {
			t.Fatalf("unexpected token: %q", token)
		}
		if seen[token] {
			t.Fatal("two tokens are equal")
		}
		seen[token] = true
	}

	expected := "K7QWX-2MNPA-9RTBC-HJ4LE"
	for _, given := range []string{expected, "k7qwx-2mnpa-9rtbc-hj4le", "K7QWX2MNPA9RTBCHJ4LE", " K7QWX 2MNPA 9RTBC HJ4LE\n"} {
		if !sameSetupToken(given, expected) {
			t.Errorf("%q was refused", given)
		}
	}
	for _, given := range []string{"", "K7QWX-2MNPA-9RTBC-HJ4LF", "K7QWX-2MNPA-9RTBC", expected + "A"} {
		if sameSetupToken(given, expected) {
			t.Errorf("%q was accepted", given)
		}
	}
	if sameSetupToken("", "") || sameSetupToken("anything", "") {
		t.Error("a panel without a setup token accepted one")
	}
}

func TestRecoveryPasswordsAreAcceptable(t *testing.T) {
	for range 20 {
		password := newPassword()
		if len(password) != 24 || CheckPassword(password, "ana") != "" {
			t.Fatalf("unexpected password of %d characters", len(password))
		}
	}
}
