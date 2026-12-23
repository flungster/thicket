package setting

import "testing"

func TestIntSettingsRejectFractions(t *testing.T) {
	if err := Validate("retention.trash_days", 1.5); err == nil {
		t.Error("1.5 accepted for an integer setting")
	}
	if err := Validate("retention.trash_days", float64(2)); err != nil {
		t.Errorf("2 rejected: %v", err)
	}
}
