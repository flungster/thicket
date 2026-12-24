package auth

// TempPassword is the one temporary-password generator both the admin
// endpoint (ResetPasswordByID) and the CLI reset (thicket-api user
// reset-password → ResetPassword) print (Q-021 #10), so pinning its shape
// here pins both paths (M4 review).

import (
	"regexp"
	"testing"
)

func TestTempPassword(t *testing.T) {
	// 10 random bytes, base64url without padding: exactly 14 URL-safe
	// characters, no "=" or "+/".
	shape := regexp.MustCompile(`^[A-Za-z0-9_-]{14}$`)
	seen := make(map[string]bool, 64)
	for i := 0; i < 64; i++ {
		temp, err := TempPassword()
		if err != nil {
			t.Fatalf("TempPassword: %v", err)
		}
		if !shape.MatchString(temp) {
			t.Fatalf("temp password %q is not 14 base64url characters", temp)
		}
		// It must satisfy the account password rules, or the recipient
		// could not set a new password after first login.
		if err := ValidatePassword(temp); err != nil {
			t.Fatalf("temp password %q violates the password rules: %v", temp, err)
		}
		seen[temp] = true
	}
	if len(seen) < 63 {
		t.Errorf("temp passwords do not look random: %d distinct out of 64", len(seen))
	}
}
