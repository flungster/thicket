// Package config parses thicket-api environment variables (specs/configuration.md §1.1).
// Invalid values fail startup with a clear message.
package config

import (
	"fmt"
	"net"
	"strings"

	"github.com/caarlos0/env/v11"
)

// Config is the thicket-api configuration. Fields mirror the env table in
// specs/configuration.md §1.1.
type Config struct {
	DatabaseURL    string `env:"DATABASE_URL,required"`
	DataDir        string `env:"THICKET_DATA_DIR" envDefault:"/data"`
	Listen         string `env:"THICKET_LISTEN" envDefault:":8080"`
	BaseURL        string `env:"THICKET_BASE_URL"`
	TrustedProxies string `env:"THICKET_TRUSTED_PROXIES" envDefault:"10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,127.0.0.0/8,::1/128,fc00::/7"`
	AutoMigrate    bool   `env:"THICKET_AUTO_MIGRATE" envDefault:"true"`
	LogLevel       string `env:"THICKET_LOG_LEVEL" envDefault:"info"`
	LogFormat      string `env:"THICKET_LOG_FORMAT" envDefault:"json"`
	MaxUploadMB    int    `env:"THICKET_MAX_UPLOAD_MB" envDefault:"25"`
	MaxImportMB    int    `env:"THICKET_MAX_IMPORT_MB" envDefault:"500"`
	ExportURL      string `env:"THICKET_EXPORT_URL"`
	UpdateCheck    bool   `env:"THICKET_UPDATE_CHECK" envDefault:"true"`
}

// Load parses the environment into a Config.
func Load() (*Config, error) {
	cfg := Config{}
	if err := env.Parse(&cfg); err != nil {
		return nil, err
	}
	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("THICKET_LOG_LEVEL must be debug, info, warn or error, got %q", c.LogLevel)
	}
	switch c.LogFormat {
	case "json", "text":
	default:
		return fmt.Errorf("THICKET_LOG_FORMAT must be json or text, got %q", c.LogFormat)
	}
	if c.MaxUploadMB <= 0 {
		return fmt.Errorf("THICKET_MAX_UPLOAD_MB must be positive, got %d", c.MaxUploadMB)
	}
	if c.MaxImportMB <= 0 {
		return fmt.Errorf("THICKET_MAX_IMPORT_MB must be positive, got %d", c.MaxImportMB)
	}
	for _, p := range strings.Split(c.TrustedProxies, ",") {
		if strings.TrimSpace(p) == "" {
			return fmt.Errorf("THICKET_TRUSTED_PROXIES contains an empty entry")
		}
		if _, _, err := net.ParseCIDR(strings.TrimSpace(p)); err != nil {
			return fmt.Errorf("THICKET_TRUSTED_PROXIES entry %q is not a CIDR", p)
		}
	}
	return nil
}
