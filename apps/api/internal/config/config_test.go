package config

import (
	"strings"
	"testing"
)

func TestDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://thicket:thicket@localhost:5432/thicket?sslmode=disable")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataDir != "/data" {
		t.Errorf("DataDir default = %q", cfg.DataDir)
	}
	if cfg.Listen != ":8080" {
		t.Errorf("Listen default = %q", cfg.Listen)
	}
	if !cfg.AutoMigrate || !cfg.UpdateCheck {
		t.Error("AutoMigrate/UpdateCheck should default to true")
	}
	if cfg.LogLevel != "info" || cfg.LogFormat != "json" {
		t.Errorf("log defaults = %q/%q", cfg.LogLevel, cfg.LogFormat)
	}
	if cfg.MaxUploadMB != 25 {
		t.Errorf("MaxUploadMB default = %d", cfg.MaxUploadMB)
	}
	if !strings.Contains(cfg.TrustedProxies, "127.0.0.0/8") {
		t.Errorf("TrustedProxies default = %q", cfg.TrustedProxies)
	}
}

func TestDatabaseURLRequired(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected an error when DATABASE_URL is unset")
	}
}

func TestInvalidValuesFail(t *testing.T) {
	cases := []struct{ key, value, want string }{
		{"THICKET_LOG_LEVEL", "loud", "THICKET_LOG_LEVEL"},
		{"THICKET_LOG_FORMAT", "xml", "THICKET_LOG_FORMAT"},
		{"THICKET_MAX_UPLOAD_MB", "0", "THICKET_MAX_UPLOAD_MB"},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://x@localhost/db")
			t.Setenv(tc.key, tc.value)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error mentioning %q, got %v", tc.want, err)
			}
		})
	}
}

func TestOverrides(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x@localhost/db")
	t.Setenv("THICKET_LISTEN", "127.0.0.1:9999")
	t.Setenv("THICKET_AUTO_MIGRATE", "false")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "127.0.0.1:9999" || cfg.AutoMigrate {
		t.Errorf("overrides not applied: %+v", cfg)
	}
}

func TestInvalidTrustedProxyFailsStartup(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://thicket:thicket@localhost:5432/thicket?sslmode=disable")
	t.Setenv("THICKET_TRUSTED_PROXIES", "10.0.0.0/8,10.0.0.1")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "THICKET_TRUSTED_PROXIES") {
		t.Errorf("err = %v, want a THICKET_TRUSTED_PROXIES error", err)
	}
}
