package auth

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"
)

// cheapHasher makes the tests fast. Only TestTheCostOfThePanel uses the real
// cost.
func cheapHasher() *Hasher { return newHasher(1, 64, 1) }

func TestHashAndVerify(t *testing.T) {
	ctx := context.Background()
	h := cheapHasher()

	first, err := h.Hash(ctx, "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.Hash(ctx, "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Error("two hashes of the same password are equal: the salt is not random")
	}
	if strings.Contains(first, "correct") {
		t.Error("the hash contains the password")
	}

	for _, hash := range []string{first, second} {
		matches, outdated, err := h.Verify(ctx, "correct horse battery staple", hash)
		if err != nil || !matches || outdated {
			t.Errorf("matches = %v, outdated = %v, err = %v", matches, outdated, err)
		}
	}
	for _, wrong := range []string{"", "correct horse battery stapl", "Correct horse battery staple", "correct horse battery staple "} {
		if matches, _, err := h.Verify(ctx, wrong, first); err != nil || matches {
			t.Errorf("%q was accepted: %v", wrong, err)
		}
	}
}

func TestAHashWithAnotherCostStillWorksAndIsOutdated(t *testing.T) {
	ctx := context.Background()
	old, err := newHasher(1, 32, 1).Hash(ctx, "a password of before")
	if err != nil {
		t.Fatal(err)
	}
	matches, outdated, err := cheapHasher().Verify(ctx, "a password of before", old)
	if err != nil || !matches || !outdated {
		t.Errorf("matches = %v, outdated = %v, err = %v", matches, outdated, err)
	}
}

func TestTheCostOfThePanel(t *testing.T) {
	ctx := context.Background()
	h := NewHasher()
	hash, err := h.Hash(ctx, "the cost that the ADR promises")
	if err != nil {
		t.Fatal(err)
	}
	// The second option of RFC 9106: 64 MiB, 3 passes, 4 threads.
	format := regexp.MustCompile(`^\$argon2id\$v=19\$m=65536,t=3,p=4\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$`)
	if !format.MatchString(hash) {
		t.Errorf("unexpected hash: %s", hash)
	}
	if matches, outdated, err := h.Verify(ctx, "the cost that the ADR promises", hash); err != nil || !matches || outdated {
		t.Errorf("matches = %v, outdated = %v, err = %v", matches, outdated, err)
	}
}

func TestDamagedHashesAreRefused(t *testing.T) {
	ctx := context.Background()
	h := cheapHasher()
	valid, err := h.Hash(ctx, "a password of twelve")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(valid, "$")
	replace := func(index int, value string) string {
		changed := append([]string(nil), parts...)
		changed[index] = value
		return strings.Join(changed, "$")
	}
	for name, hash := range map[string]string{
		"empty":             "",
		"plain text":        "a password of twelve",
		"another algorithm": replace(1, "argon2i"),
		"another version":   replace(2, "v=16"),
		"no cost":           replace(3, "m=64"),
		"huge memory":       replace(3, "m=4294967295,t=1,p=1"),
		"no passes":         replace(3, "m=64,t=0,p=1"),
		"damaged salt":      replace(4, "***"),
		"short key":         replace(5, "AAAA"),
		"too many parts":    valid + "$extra",
	} {
		if matches, _, err := h.Verify(ctx, "a password of twelve", hash); err == nil || matches {
			t.Errorf("%s: matches = %v, err = %v; want an error", name, matches, err)
		}
	}
}

func TestWasteTakesAsLongAsARealCheck(t *testing.T) {
	// It cannot be measured reliably in a test. It must at least run the
	// same code, which a hash that cannot be decoded would not.
	h := cheapHasher()
	if _, _, _, err := decodeHash(h.dummy); err != nil {
		t.Fatalf("the hash that Waste uses is not valid: %v", err)
	}
	if matches, _, _ := h.Verify(context.Background(), "no user has this password", h.dummy); !matches {
		t.Error("the hash that Waste uses is not a real hash")
	}
	h.Waste(context.Background(), "anything")
}

func TestHashingWaitsForAFreeSlotAndGivesUpWithTheContext(t *testing.T) {
	h := cheapHasher()
	for range hashingSlots {
		if err := h.acquire(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := h.Hash(ctx, "a password of twelve"); err == nil {
		t.Error("a hash ran although every slot was busy")
	}
	h.release()
	if _, err := h.Hash(context.Background(), "a password of twelve"); err != nil {
		t.Errorf("a hash did not run with a free slot: %v", err)
	}
}

func TestCheckPassword(t *testing.T) {
	cases := []struct {
		password string
		email    string
		want     string
	}{
		{"correct horse battery staple", "ana", ""},
		{"exactly12chr", "ana", ""},
		{"contraseña-ñandú", "ana", ""},
		{"eleven chrs", "ana", PasswordTooShort},
		{"", "ana", PasswordTooShort},
		{"ñññññññññññ", "ana", PasswordTooShort},
		{strings.Repeat("ab", 64), "ana", ""},
		{strings.Repeat("ab", 64) + "c", "ana", PasswordTooLong},
		{"administrator", "administrator", PasswordIsTheEmail},
		{"Administrator", "administrator", PasswordIsTheEmail},
		{"Administrator", "administrator@example.com", PasswordIsTheEmail},
		{"administrator@Example.com", "administrator@example.com", PasswordIsTheEmail},
		{"aaaaaaaaaaaaaaaa", "ana", PasswordIsOneCharacter},
		{"ññññññññññññ", "ana", PasswordIsOneCharacter},
	}
	for _, tc := range cases {
		if got := CheckPassword(tc.password, tc.email); got != tc.want {
			t.Errorf("CheckPassword(%q, %q) = %q, want %q", tc.password, tc.email, got, tc.want)
		}
	}
}
