// Package updates is the daily GitHub releases check (specs/api.md §2.11,
// configuration.md §2): at most one outbound call a day, the newest
// flungster/thicket release ignoring pre-releases, the result cached in the
// internal setting updates.last_check. The settings API neither returns nor
// accepts that key, and failures keep the previous result.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/db"
)

// checkInterval is how long one cached result stands before the next
// outbound check ("at most once a day", API§2.11).
const checkInterval = 24 * time.Hour

// fetchTimeout bounds one GitHub request; the API is never on the request
// path of a page render beyond this.
const fetchTimeout = 10 * time.Second

// repoAPI is the GitHub releases listing of this project, newest first.
const repoAPI = "https://api.github.com/repos/flungster/thicket/releases?per_page=5"

// CheckEnabledKey is the UI switch (configuration.md §2), ANDed with the
// THICKET_UPDATE_CHECK env var.
const CheckEnabledKey = "updates.check_enabled"

// LastCheckKey is the internal cache key. It is not in the settings
// definitions, so the settings API rejects it on write; Effective skips keys
// outside the definitions so it is never returned either.
const LastCheckKey = "updates.last_check"

// cacheEntry is the stored value of LastCheckKey.
type cacheEntry struct {
	CheckedAt  time.Time `json:"checkedAt"`
	Latest     string    `json:"latest,omitempty"`
	ReleaseURL string    `json:"releaseUrl,omitempty"`
}

// Result is what GET /system/update answers.
type Result struct {
	Latest     string     // empty until a check succeeded
	ReleaseURL string     // empty until a check succeeded
	CheckedAt  *time.Time // when the last check ran, success or failure
}

// store reads and writes the cached result. The production store is the
// settings table; tests use an in-memory one.
type store interface {
	Get(ctx context.Context) (cacheEntry, bool, error)
	Put(ctx context.Context, entry cacheEntry) error
}

// dbStore caches in the settings table under LastCheckKey.
type dbStore struct{ q *db.Queries }

func (s dbStore) Get(ctx context.Context) (cacheEntry, bool, error) {
	row, err := s.q.GetSetting(ctx, LastCheckKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return cacheEntry{}, false, nil
	}
	if err != nil {
		return cacheEntry{}, false, fmt.Errorf("get %s: %w", LastCheckKey, err)
	}
	var entry cacheEntry
	if err := json.Unmarshal(row.Value, &entry); err != nil {
		return cacheEntry{}, false, fmt.Errorf("parse %s: %w", LastCheckKey, err)
	}
	return entry, true, nil
}

func (s dbStore) Put(ctx context.Context, entry cacheEntry) error {
	b, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if err := s.q.UpsertSetting(ctx, db.UpsertSettingParams{Key: LastCheckKey, Value: b}); err != nil {
		return fmt.Errorf("upsert %s: %w", LastCheckKey, err)
	}
	return nil
}

// Checker runs the daily check. current is the running version (main.version)
// and checkEnabled reports the updates.check_enabled setting; envEnabled is
// the THICKET_UPDATE_CHECK env var. Both switches off means no outbound call
// is ever made (API§2.11).
type Checker struct {
	pool         *pgxpool.Pool
	store        store
	checkEnabled func(ctx context.Context) (bool, error)
	envEnabled   bool
	client       *http.Client
	apiBase      string // override for tests
	now          func() time.Time
}

// New builds the Checker over the settings table.
func New(pool *pgxpool.Pool, checkEnabled func(ctx context.Context) (bool, error), envEnabled bool) *Checker {
	return &Checker{
		pool:         pool,
		store:        dbStore{q: db.New(pool)},
		checkEnabled: checkEnabled,
		envEnabled:   envEnabled,
		client:       &http.Client{Timeout: fetchTimeout},
		apiBase:      repoAPI,
		now:          time.Now,
	}
}

// Status returns the current answer: the cache when it is younger than a
// day, a fresh check otherwise. Checks that are off or fail simply leave the
// cached state alone (failures are logged, API§2.11).
func (c *Checker) Status(ctx context.Context) (Result, error) {
	entry, cached, err := c.store.Get(ctx)
	if err != nil {
		return Result{}, err
	}
	result := Result{Latest: entry.Latest, ReleaseURL: entry.ReleaseURL}
	if entry.CheckedAt.IsZero() {
		entry = cacheEntry{}
	} else {
		result.CheckedAt = &entry.CheckedAt
	}

	if !c.enabled(ctx) {
		return result, nil
	}
	if cached && c.now().Sub(entry.CheckedAt) < checkInterval {
		return result, nil
	}

	latest, releaseURL, err := c.fetch(ctx)
	if err != nil {
		// A failure keeps the previous result but still stamps the check
		// time, so the daily budget is not spent retrying a broken network.
		slog.Warn("update check failed", "error", err)
		entry.CheckedAt = c.now()
		if perr := c.store.Put(ctx, entry); perr != nil {
			return Result{}, perr
		}
		return Result{Latest: result.Latest, ReleaseURL: result.ReleaseURL, CheckedAt: &entry.CheckedAt}, nil
	}

	entry = cacheEntry{CheckedAt: c.now(), Latest: latest, ReleaseURL: releaseURL}
	if err := c.store.Put(ctx, entry); err != nil {
		return Result{}, err
	}
	return Result{Latest: latest, ReleaseURL: releaseURL, CheckedAt: &entry.CheckedAt}, nil
}

// enabled reports whether any outbound call may be made.
func (c *Checker) enabled(ctx context.Context) bool {
	if !c.envEnabled {
		return false
	}
	on, err := c.checkEnabled(ctx)
	return err == nil && on
}

// release is one entry of the GitHub releases listing.
type release struct {
	TagName    string `json:"tag_name"`
	HTMLURL    string `json:"html_url"`
	Prerelease bool   `json:"prerelease"`
	Draft      bool   `json:"draft"`
}

// fetch gets the newest release, skipping pre-releases and drafts.
func (c *Checker) fetch(ctx context.Context) (tag, url string, err error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiBase, nil)
	if err != nil {
		return "", "", err
	}
	// No identifying data: a bare product User-Agent (API§2.11).
	req.Header.Set("User-Agent", "thicket")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("github releases: %s", resp.Status)
	}
	var releases []release
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return "", "", fmt.Errorf("decode releases: %w", err)
	}
	for _, r := range releases {
		if r.Prerelease || r.Draft {
			continue
		}
		if r.TagName == "" {
			continue
		}
		return r.TagName, r.HTMLURL, nil
	}
	return "", "", errors.New("no non-prerelease release found")
}

// Newer reports whether latest is a strictly newer version than current.
// The comparison is hand-written semver (no dependency): optional leading
// "v", up to three numeric components compared in order, anything after a
// "-" (a pre-release suffix) ignored. Unparsable versions are never newer.
func Newer(current, latest string) bool {
	a, okA := parseVersion(current)
	b, okB := parseVersion(latest)
	if !okA || !okB {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// parseVersion reads "v1.2.3" (and shorter, and suffix-carrying forms) into
// three numbers.
func parseVersion(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '-'); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
