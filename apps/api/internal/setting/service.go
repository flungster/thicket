package setting

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// Service reads and writes settings. Defaults live in code (definition.go) and
// are returned when no row exists; a row is written only on Set
// (specs/configuration.md §2).
type Service struct {
	q *db.Queries
}

// New builds the settings service over sqlc queries.
func New(q *db.Queries) *Service {
	return &Service{q: q}
}

// Item is one non-secret setting as returned by List.
type Item struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

// raw returns the stored JSON value for key, or the code-side default when no
// row exists.
func (s *Service) raw(ctx context.Context, key string) (json.RawMessage, error) {
	row, err := s.q.GetSetting(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		def, ok := Default(key)
		if !ok {
			return nil, fmt.Errorf("unknown setting %q", key)
		}
		b, err := json.Marshal(def)
		if err != nil {
			return nil, fmt.Errorf("marshal default %s: %w", key, err)
		}
		return b, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get setting %s: %w", key, err)
	}
	return json.RawMessage(row.Value), nil
}

func get[T any](ctx context.Context, s *Service, key string) (T, error) {
	var zero T
	raw, err := s.raw(ctx, key)
	if err != nil {
		return zero, err
	}
	if err := json.Unmarshal(raw, &zero); err != nil {
		return zero, fmt.Errorf("setting %s has invalid stored value: %w", key, err)
	}
	return zero, nil
}

// GetString returns a string setting (e.g. workspace.name).
func (s *Service) GetString(ctx context.Context, key string) (string, error) {
	return get[string](ctx, s, key)
}

// GetInt returns an integer setting (days, keep counts).
func (s *Service) GetInt(ctx context.Context, key string) (int, error) {
	n, err := get[float64](ctx, s, key)
	return int(n), err
}

// GetBool returns a boolean setting.
func (s *Service) GetBool(ctx context.Context, key string) (bool, error) {
	return get[bool](ctx, s, key)
}

// Set validates and stores a setting. Only called when an admin changes a
// value (configuration.md §2). The value is normalized through JSON first so
// validation always sees the stored form (numbers arrive as float64).
func (s *Service) Set(ctx context.Context, key string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("marshal setting %s: %w", key, err)
	}
	var normalized any
	if err := json.Unmarshal(b, &normalized); err != nil {
		return fmt.Errorf("marshal setting %s: %w", key, err)
	}
	if err := Validate(key, normalized); err != nil {
		return err
	}
	if err := s.q.UpsertSetting(ctx, db.UpsertSettingParams{Key: key, Value: b}); err != nil {
		return fmt.Errorf("upsert setting %s: %w", key, err)
	}
	return nil
}

// List returns every non-secret setting. Secrets are filtered in SQL and can
// never reach the API (configuration.md §2).
func (s *Service) List(ctx context.Context) ([]Item, error) {
	rows, err := s.q.ListSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("list settings: %w", err)
	}
	items := make([]Item, 0, len(rows))
	for _, r := range rows {
		items = append(items, Item{Key: r.Key, Value: json.RawMessage(r.Value)})
	}
	return items, nil
}

// Effective returns every known non-secret key with its code-side default
// applied and stored values overriding (specs/api.md §2.7: GET /settings).
func (s *Service) Effective(ctx context.Context) (map[string]any, error) {
	out := make(map[string]any, len(definitions))
	for key, def := range definitions {
		out[key] = def.def
	}
	items, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if _, known := definitions[item.Key]; !known {
			// Internal keys outside the definitions (updates.last_check,
			// configuration.md §2) are never returned by the settings API.
			continue
		}
		var value any
		if err := json.Unmarshal(item.Value, &value); err != nil {
			return nil, fmt.Errorf("setting %s: %w", item.Key, err)
		}
		out[item.Key] = value
	}
	return out, nil
}

// SetMany validates and stores a batch of settings (PATCH /settings). An
// unknown key or an invalid value fails the whole batch before any write,
// so a bad PATCH never leaves half the settings applied. Those failures are
// validation.Errors; any other error is a server fault.
func (s *Service) SetMany(ctx context.Context, values map[string]any) error {
	invalid := validation.Errors{}
	for key, value := range values {
		if _, ok := definitions[key]; !ok {
			invalid[key] = "unknown setting"
		} else if err := Validate(key, value); err != nil {
			invalid[key] = err.Error()
		}
	}
	if err := invalid.Err(); err != nil {
		return err
	}
	for key, value := range values {
		if err := s.Set(ctx, key, value); err != nil {
			return err
		}
	}
	return nil
}

// EnsureSecrets generates secret.session_pepper (32 random bytes, base64) on
// first start and is a no-op afterwards (configuration.md §2).
func (s *Service) EnsureSecrets(ctx context.Context) error {
	_, err := s.q.GetSetting(ctx, SecretSessionPepper)
	if err == nil {
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("check %s: %w", SecretSessionPepper, err)
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return fmt.Errorf("generate %s: %w", SecretSessionPepper, err)
	}
	pepper, err := json.Marshal(base64.StdEncoding.EncodeToString(b))
	if err != nil {
		return fmt.Errorf("encode %s: %w", SecretSessionPepper, err)
	}
	if err := s.q.UpsertSetting(ctx, db.UpsertSettingParams{Key: SecretSessionPepper, Value: pepper}); err != nil {
		return fmt.Errorf("store %s: %w", SecretSessionPepper, err)
	}
	return nil
}
