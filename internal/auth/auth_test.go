package auth

import (
	"strings"
	"testing"
)

func TestPasswords(t *testing.T) {
	h, err := HashPassword("made-up phrase")
	if err != nil {
		t.Fatal(err)
	}
	other, _ := HashPassword("made-up phrase")
	if h == other {
		t.Error("two hashes of one password are the same: no salt")
	}
	if strings.Contains(h, "made-up") || !strings.HasPrefix(h, "$argon2id$") {
		t.Errorf("hash %q", h)
	}
	if !CheckPassword(h, "made-up phrase") || !CheckPassword(other, "made-up phrase") {
		t.Error("the right password is refused")
	}
	for _, pw := range []string{"", "made-up phras", "made-up phrase ", "Made-up phrase"} {
		if CheckPassword(h, pw) {
			t.Errorf("%q is accepted", pw)
		}
	}
	// Anything that is not a whole hash lets nobody in.
	parts := strings.Split(h, "$")
	for _, bad := range []string{"", "made-up phrase", "$argon2id$", strings.Replace(h, "argon2id", "argon2i", 1),
		strings.Replace(h, parts[3], "m=x", 1), strings.Replace(h, parts[4], "*", 1), strings.Replace(h, parts[5], "*", 1),
		strings.Join(parts[:5], "$") + "$", strings.Replace(h, parts[3], "m=0,t=0,p=0", 1)} {
		for _, pw := range []string{"made-up phrase", ""} {
			if CheckPassword(bad, pw) {
				t.Errorf("hash %q accepts %q", bad, pw)
			}
		}
	}
}

func TestPasswordPolicy(t *testing.T) {
	for pw, ok := range map[string]bool{"": false, "1234567": false, "12345678": true,
		strings.Repeat("a", MaxPasswordBytes): true, strings.Repeat("a", MaxPasswordBytes+1): false} {
		if err := ValidatePassword(pw); (err == nil) != ok {
			t.Errorf("%d bytes: %v", len(pw), err)
		}
	}
}

func TestTokens(t *testing.T) {
	a, ah, err := NewToken("p_")
	if err != nil {
		t.Fatal(err)
	}
	b, bh, _ := NewToken("p_")
	if a == b || ah == bh || !strings.HasPrefix(a, "p_") || len(a) < 40 {
		t.Errorf("tokens %q and %q", a, b)
	}
	if HashToken(a) != ah || HashToken(b) == ah || strings.Contains(ah, a[2:]) {
		t.Error("the stored hash is not the token's")
	}
}
