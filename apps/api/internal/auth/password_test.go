package auth

import (
	"strings"
	"testing"
)

func TestHashVerify(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("unexpected PHC prefix: %s", hash)
	}
	if !VerifyPassword(hash, "correct horse battery") {
		t.Error("correct password should verify")
	}
	if VerifyPassword(hash, "Correct horse battery") {
		t.Error("wrong password must not verify")
	}
	if VerifyPassword(hash, "") {
		t.Error("empty password must not verify")
	}
}

// Two hashes of the same password differ (random salt) and both verify.
func TestHashSalted(t *testing.T) {
	a, err := HashPassword("same password")
	if err != nil {
		t.Fatal(err)
	}
	b, err := HashPassword("same password")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Error("hashes should be salted differently")
	}
	if !VerifyPassword(a, "same password") || !VerifyPassword(b, "same password") {
		t.Error("both hashes should verify")
	}
}

func TestPasswordLengthBounds(t *testing.T) {
	if _, err := HashPassword(strings.Repeat("x", MinPasswordLength-1)); err == nil {
		t.Error("too-short password should fail")
	}
	if _, err := HashPassword(strings.Repeat("x", MaxPasswordLength+1)); err == nil {
		t.Error("too-long password should fail")
	}
	if _, err := HashPassword(strings.Repeat("x", MinPasswordLength)); err != nil {
		t.Errorf("minimum-length password should pass: %v", err)
	}
}

func TestParsePHC(t *testing.T) {
	good := "$argon2id$v=19$m=19456,t=2,p=1$ZG91c2FsdGRvZG91c2FsdA$MDEyMzQ1Njc4OWFiY2RlZg=="
	p, err := parsePHC(good)
	if err != nil {
		t.Fatal(err)
	}
	if p.memoryKiB != 19456 || p.timeCost != 2 || p.parallelism != 1 {
		t.Errorf("params = %+v", p)
	}
	if len(p.salt) != 16 || len(p.key) != 16 {
		t.Errorf("salt/key lengths = %d/%d", len(p.salt), len(p.key))
	}

	bad := []string{
		"",
		"argon2id$v=19$m=1,t=1,p=1$c2FsdA$a2V5",  // missing leading $
		"$argon2i$v=19$m=1,t=1,p=1$c2FsdA$a2V5",  // wrong variant
		"$argon2id$v=13$m=1,t=1,p=1$c2FsdA$a2V5", // wrong version
		"$argon2id$v=19$m=1,t=1$c2FsdA$a2V5",     // only 5 parts
		"$argon2id$v=19$x=1,t=1,p=1$c2FsdA$a2V5", // unknown param
		"$argon2id$v=19$m=1,t=1,p=1$!!!$a2V5",    // bad base64
		"$argon2id$v=19$m=1,t=1,p=1$c2FsdA$",     // empty hash
		"$argon2id$v=19$m=0,t=1,p=1$c2FsdA$a2V5", // m=0
	}
	for _, s := range bad {
		if _, err := parsePHC(s); err == nil {
			t.Errorf("parsePHC(%q) should fail", s)
		}
	}
}

// A malformed or foreign stored hash never verifies and never panics.
func TestVerifyMalformed(t *testing.T) {
	for _, s := range []string{"", "not-a-hash", "$argon2id$v=19$m=1,t=1,p=1$!!!$???"} {
		if VerifyPassword(s, "whatever") {
			t.Errorf("VerifyPassword(%q) should be false", s)
		}
	}
}
