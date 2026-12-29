// Command thicket-perf measures /api/v1/search and /api/v1/pages/suggest
// latency (p50/p95) against the database in DATABASE_URL (task M2-T10,
// prd.md §6). Dev only; run it against a seeded database:
//
//	DATABASE_URL=... go run ./cmd/thicket-seed -n 10000
//	DATABASE_URL=... go run ./cmd/thicket-perf -q 50
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/flungster/thicket/apps/api/internal/api"
	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/config"
	"github.com/flungster/thicket/apps/api/internal/database"
	dbq "github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/search"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"

	thicketdb "github.com/flungster/thicket/db"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "thicket-perf:", err)
		os.Exit(1)
	}
}

func run() error {
	fs := flag.NewFlagSet("thicket-perf", flag.ContinueOnError)
	queries := fs.Int("q", 50, "measured queries per endpoint")
	warmup := fs.Int("warmup", 5, "unmeasured warm-up queries per endpoint")
	searchTerms := fs.String("search", "labore,veniam et",
		"comma-separated search terms; the run alternates them pairwise")
	if err := fs.Parse(os.Args[1:]); err != nil {
		return err
	}
	terms := strings.Split(*searchTerms, ",")
	for i := range terms {
		terms[i] = strings.TrimSpace(terms[i])
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	db, err := database.Connect(ctx, cfg.DatabaseURL, thicketdb.Migrations)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Migrate(); err != nil {
		return err
	}
	pool := db.Pool()

	// A dedicated perf user with one session cookie, created straight in
	// the database: the perf run never logs in over HTTP, so the login
	// rate limiter stays out of the measurements.
	q := dbq.New(pool)
	username := fmt.Sprintf("perf%d", time.Now().UnixNano()%1_000_000)
	hash, err := auth.HashPassword("perf-password-not-real")
	if err != nil {
		return err
	}
	userRow, err := q.CreateUser(ctx, dbq.CreateUserParams{
		Email:        pgtype.Text{String: username + "@perf.local", Valid: true},
		Username:     pgtype.Text{String: username, Valid: true},
		DisplayName:  "Perf user",
		PasswordHash: pgtype.Text{String: hash, Valid: true},
		RoleKey:      ref.UserRoleAdmin,
	})
	if err != nil {
		return fmt.Errorf("create perf user: %w", err)
	}

	sett := setting.New(q)
	authSvc := auth.New(q, sett)
	authenticator := auth.NewAuthenticator(authSvc)
	setupSvc := setup.New(pool)
	gate := httpx.NewSetupGate(func() (bool, error) {
		// The gate's lookup answers "is setup complete": Required inverts.
		required, err := setupSvc.Required(ctx)
		return !required, err
	})
	pageSvc := page.New(pool, nil)
	apiSrv := api.NewServer(api.Deps{
		Auth:          authSvc,
		Authenticator: authenticator,
		Limiter:       auth.NewLoginLimiter(),
		Setup:         setup.New(pool),
		Space:         space.New(pool),
		Page:          pageSvc,
		Search:        search.NewHandlers(pool, search.NewPostgres(pool), pageSvc),
		SetupGate:     gate,
	}).Handler()
	r := chi.NewRouter()
	r.Mount("/api/v1", apiSrv)
	srv := httptest.NewServer(r)
	defer srv.Close()

	// The session cookie the measurement requests carry.
	token, _, err := authSvc.CreateSession(ctx, uuid.UUID(userRow.ID.Bytes), "thicket-perf", netip.MustParseAddr("127.0.0.1"))
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	client := srv.Client()
	cookie := auth.SessionCookie(token, false)

	// Measure both endpoints; the queries hit words and titles the seed
	// data contains.
	srvURL := srv.URL
	searchPaths := make([]string, 0, len(terms))
	for _, term := range terms {
		searchPaths = append(searchPaths, "/api/v1/search?q="+url.QueryEscape(term))
	}
	searchSamples, err := measure(ctx, client, cookie, srvURL, *queries, *warmup, searchPaths...)
	if err != nil {
		return err
	}
	suggestSamples, err := measure(ctx, client, cookie, srvURL, *queries, *warmup,
		"/api/v1/pages/suggest?q=Seeded+p", "/api/v1/pages/suggest?q=hub")
	if err != nil {
		return err
	}

	// Page open (prd.md §6, M7-T06): GET /pages/{id} on seeded pages. The
	// ids come from the suggest endpoint, so the tool keeps to the API.
	openPaths, err := seededPagePaths(ctx, client, cookie, srvURL)
	if err != nil {
		return err
	}
	openSamples, err := measure(ctx, client, cookie, srvURL, *queries, *warmup, openPaths...)
	if err != nil {
		return err
	}

	report("search", searchSamples)
	report("suggest", suggestSamples)
	report("page open", openSamples)
	return nil
}

// seededPagePaths collects the open paths of up to ten seeded pages through
// the suggest endpoint and returns /api/v1/pages/{id} URLs for them.
func seededPagePaths(ctx context.Context, client *http.Client, cookie *http.Cookie, srvURL string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		srvURL+"/api/v1/pages/suggest?q=Seeded+page&limit=10", nil)
	if err != nil {
		return nil, err
	}
	req.AddCookie(cookie)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("suggest for page-open ids: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var list struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("decode suggest: %w", err)
	}
	paths := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		paths = append(paths, "/api/v1/pages/"+item.ID)
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no seeded pages found; run thicket-seed first")
	}
	return paths, nil
}

// measure runs GET path on the server, alternating the two query strings,
// and returns the request latencies in milliseconds.
func measure(ctx context.Context, client *http.Client, cookie *http.Cookie, srvURL string, queries, warmup int, paths ...string) ([]float64, error) {
	var samples []float64
	total := queries + warmup
	for i := range total {
		url := srvURL + paths[i%len(paths)]
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.AddCookie(cookie)
		start := time.Now()
		resp, err := client.Do(req)
		elapsed := float64(time.Since(start).Nanoseconds()) / 1e6
		if err != nil {
			return nil, fmt.Errorf("GET %s: %w", url, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("GET %s: status %d", url, resp.StatusCode)
		}
		if i >= warmup {
			samples = append(samples, elapsed)
		}
	}
	return samples, nil
}

// report prints the p50/p95/max of a latency sample.
func report(name string, ms []float64) {
	slices.Sort(ms)
	pct := func(p float64) float64 {
		idx := int(math.Ceil(p/100*float64(len(ms)))) - 1
		if idx < 0 {
			idx = 0
		}
		return ms[idx]
	}
	fmt.Printf("%s: n=%d p50=%.1fms p95=%.1fms max=%.1fms\n",
		name, len(ms), pct(50), pct(95), ms[len(ms)-1])
}
