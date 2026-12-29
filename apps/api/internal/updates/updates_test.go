package updates

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// memStore is the in-memory cache for the unit tests.
type memStore struct {
	entry   cacheEntry
	present bool
	err     error
}

func (s *memStore) Get(context.Context) (cacheEntry, bool, error) {
	return s.entry, s.present, s.err
}

func (s *memStore) Put(_ context.Context, entry cacheEntry) error {
	s.entry, s.present = entry, true
	return nil
}

// newTestChecker builds a Checker against a stub releases server. hits
// counts the outbound calls the tests assert on.
func newTestChecker(t *testing.T, respStatus int, body any) (*Checker, *memStore, *int) {
	t.Helper()
	hits := 0
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		if r.Header.Get("User-Agent") != "thicket" {
			t.Errorf("User-Agent = %q, want thicket", r.Header.Get("User-Agent"))
		}
		w.WriteHeader(respStatus)
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)

	store := &memStore{}
	c := &Checker{
		store:        store,
		checkEnabled: func(context.Context) (bool, error) { return true, nil },
		envEnabled:   true,
		client:       srv.Client(),
		apiBase:      srv.URL,
		now:          time.Now,
	}
	return c, store, &hits
}

func TestNewerSemver(t *testing.T) {
	cases := []struct {
		current, latest string
		want            bool
	}{
		{"0.6.0", "0.7.0", true},
		{"0.6.0", "v0.7.0", true},     // leading v
		{"0.6.0", "0.6.1", true},      // patch
		{"1.9.0", "1.10.0", true},     // numbers, not strings
		{"0.6.0", "0.6.0", false},     // equal
		{"0.7.0", "0.6.0", false},     // older
		{"0.6.0", "0.7.0-rc1", true},  // pre-release suffix ignored: 0.7.0 > 0.6.0
		{"0.6.0-rc1", "0.6.0", false}, // suffix ignored: 0.6.0 == 0.6.0
		{"garbage", "0.7.0", false},
		{"0.6.0", "not-a-version", false},
		{"", "0.7.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.current, c.latest); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.current, c.latest, got, c.want)
		}
	}
}

func TestStatusNewerRelease(t *testing.T) {
	c, store, hits := newTestChecker(t, http.StatusOK, []release{
		{TagName: "v0.7.0", HTMLURL: "https://github.com/flungster/thicket/releases/tag/v0.7.0"},
	})
	result, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Latest != "v0.7.0" || result.ReleaseURL == "" {
		t.Errorf("result = %+v", result)
	}
	if result.CheckedAt == nil {
		t.Error("no checkedAt stamped")
	}
	if !Newer("0.6.0", result.Latest) {
		t.Error("0.6.0 should see 0.7.0 as newer")
	}
	if !store.present || store.entry.Latest != "v0.7.0" {
		t.Errorf("cache = %+v, want the release", store.entry)
	}

	// A second call inside the daily budget does not fetch again.
	if _, err := c.Status(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *hits != 1 {
		t.Errorf("hits = %d, want 1 (cached)", *hits)
	}
}

func TestStatusEqualAndOlder(t *testing.T) {
	for _, tag := range []string{"0.6.0", "0.5.0"} {
		c, _, _ := newTestChecker(t, http.StatusOK, []release{{TagName: tag}})
		result, err := c.Status(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if result.Latest != tag {
			t.Errorf("latest = %q, want %q", result.Latest, tag)
		}
		if Newer("0.6.0", result.Latest) {
			t.Errorf("%s must not look newer than 0.6.0", tag)
		}
	}
}

// Pre-releases and drafts are skipped; the newest stable release wins.
func TestStatusSkipsPrereleases(t *testing.T) {
	c, _, _ := newTestChecker(t, http.StatusOK, []release{
		{TagName: "v0.7.0-rc1", Prerelease: true},
		{TagName: "v0.7.0-draft", Draft: true},
		{TagName: "v0.6.1", HTMLURL: "https://example.test/v0.6.1"},
	})
	result, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Latest != "v0.6.1" {
		t.Errorf("latest = %q, want the stable v0.6.1", result.Latest)
	}
}

// A failed check keeps the previous result and still stamps the check time,
// so the daily budget is not spent retrying a broken network.
func TestStatusFailureKeepsPrevious(t *testing.T) {
	c, store, hits := newTestChecker(t, http.StatusOK, []release{{TagName: "v0.7.0", HTMLURL: "https://example.test"}})
	first, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	// Point at a failing stub; age the cache past the interval.
	failHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		failHits++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	c.apiBase = srv.URL
	c.client = srv.Client()
	now := time.Now()
	c.now = func() time.Time { return now.Add(25 * time.Hour) }
	_ = first

	second, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if second.Latest != "v0.7.0" || second.ReleaseURL != "https://example.test" {
		t.Errorf("failure lost the previous result: %+v", second)
	}
	if second.CheckedAt == nil {
		t.Error("no checkedAt stamped on failure")
	}
	if *hits != 1 || failHits != 1 {
		t.Errorf("hits = %d/%d (good/failing stub), want 1/1", *hits, failHits)
	}
	if !store.present || store.entry.Latest != "v0.7.0" {
		t.Errorf("cache = %+v, want the previous release kept", store.entry)
	}
}

// Both off switches suppress the outbound call entirely (API§2.11).
func TestStatusOffSwitches(t *testing.T) {
	newChecker := func(t *testing.T, envEnabled, settingOn bool) (*Checker, *int) {
		t.Helper()
		_, _, hits := newTestChecker(t, http.StatusOK, []release{{TagName: "v0.7.0"}})
		store := &memStore{}
		c := &Checker{
			store:        store,
			checkEnabled: func(context.Context) (bool, error) { return settingOn, nil },
			envEnabled:   envEnabled,
			now:          time.Now,
		}
		return c, hits
	}

	cEnvOff, hitsEnvOff := newChecker(t, false, true)
	cSettingOff, hitsSettingOff := newChecker(t, true, false)
	for name, c := range map[string]*Checker{"env off": cEnvOff, "setting off": cSettingOff} {
		result, err := c.Status(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if result.Latest != "" || result.CheckedAt != nil {
			t.Errorf("%s: result = %+v, want empty", name, result)
		}
	}
	if *hitsEnvOff != 0 || *hitsSettingOff != 0 {
		t.Errorf("outbound calls: env off %d, setting off %d; want 0/0", *hitsEnvOff, *hitsSettingOff)
	}
}

// A failing cache read is a server fault, not swallowed.
func TestStatusStoreError(t *testing.T) {
	c := &Checker{
		store:        &memStore{err: errors.New("db down")},
		checkEnabled: func(context.Context) (bool, error) { return true, nil },
		envEnabled:   true,
		now:          time.Now,
	}
	if _, err := c.Status(context.Background()); err == nil {
		t.Error("store error swallowed")
	}
}
