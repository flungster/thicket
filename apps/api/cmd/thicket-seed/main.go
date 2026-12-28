// Command thicket-seed generates development seed data (task M2-T10):
// N pages of realistic Markdown — lorem prose, wiki links to earlier pages
// and front-matter tags — spread across a few spaces. Dev only; the binary
// is not part of the API image. Usage:
//
//	DATABASE_URL=... go run ./cmd/thicket-seed -n 10000
package main

import (
	"context"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	thicketdb "github.com/flungster/thicket/db"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/config"
	"github.com/flungster/thicket/apps/api/internal/database"
	dbq "github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"
)

// lorem feeds the generated prose; the distinctive words double as search
// test terms in cmd/thicket-perf.
var lorem = strings.Fields(`
lorem ipsum dolor sit amet consectetur adipiscing elit sed do eiusmod
tempor incididunt ut labore et dolore magna aliqua enim ad minim veniam
quis nostrud exercitation ullamco laboris nisi aliquip ex ea commodo
duis aute irure in reprehenderit voluptate velit esse cillum fugiat
excepteur sint occaecat cupidatat non proident sunt culpa qui officia
deserunt mollit anim id est laborum nascetur ridiculus mus curabitur
sagittis tellus ac cursus commodo luctus venenatis massa mi auctor neque
`)

// tagVocabulary is the closed set of front-matter tags seed pages draw from.
var tagVocabulary = []string{
	"notes", "reference", "meeting", "project", "homelab", "network",
	"backup", "ideas", "howto", "troubleshooting",
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "thicket-seed:", err)
		os.Exit(1)
	}
}

func run() error {
	fs := flag.NewFlagSet("thicket-seed", flag.ContinueOnError)
	count := fs.Int("n", 10_000, "number of pages to generate")
	spaces := fs.Int("spaces", 5, "number of spaces to spread the pages across")
	workers := fs.Int("workers", 8, "parallel page inserts")
	if err := fs.Parse(os.Args[1:]); err != nil {
		return err
	}
	if *count <= 0 || *spaces <= 0 || *workers <= 0 {
		return fmt.Errorf("-n, -spaces and -workers must be positive")
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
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
	runID := time.Now().Format("20060102-150405")

	// The seed user owns every seeded space.
	userRow, err := dbq.New(pool).CreateUser(ctx, dbq.CreateUserParams{
		Email:       fmt.Sprintf("seed-%s@thicket.local", runID),
		Username:    fmt.Sprintf("seed%s", runID),
		DisplayName: "Seed user",
		RoleKey:     ref.UserRoleAdmin,
	})
	if err != nil {
		return fmt.Errorf("create seed user: %w", err)
	}
	actor := auth.User{
		ID:       uuid.UUID(userRow.ID.Bytes),
		Username: fmt.Sprintf("seed%s", runID),
		Role:     ref.UserRoleAdmin,
	}

	spaceSvc := space.New(pool)
	pageSvc := page.New(pool, nil)

	// Hub pages first: the generated pages link to them, so their links
	// resolve and the backlinks stay meaningful.
	var spaceIDs []uuid.UUID
	for i := range *spaces {
		sp, err := spaceSvc.Create(ctx, actor, space.CreateInput{
			Name: fmt.Sprintf("Seeded %d (%s)", i+1, runID),
		})
		if err != nil {
			return fmt.Errorf("create space %d: %w", i+1, err)
		}
		spaceIDs = append(spaceIDs, sp.ID)
	}

	hubs := make([]hub, 0, 2**spaces)
	for s, spaceID := range spaceIDs {
		for h := range 2 {
			p, err := pageSvc.Create(ctx, actor, page.CreateInput{
				SpaceID:        spaceID,
				Title:          fmt.Sprintf("Seeded hub %d-%d (%s)", s+1, h+1, runID),
				FrontmatterRaw: "tags:\n  - reference",
				ContentMD:      paragraph(rand.New(rand.NewSource(int64(s*2+h))), 3),
			})
			if err != nil {
				return fmt.Errorf("create hub: %w", err)
			}
			hubs = append(hubs, hub{title: p.Title})
		}
	}

	start := time.Now()
	var done atomic.Int64
	var mu sync.Mutex
	var firstErr error

	work := make(chan int, *workers*2)
	var wg sync.WaitGroup
	for w := range *workers {
		wg.Add(1)
		go func(seed int64) {
			defer wg.Done()
			rnd := rand.New(rand.NewSource(seed))
			for i := range work {
				mu.Lock()
				stopped := firstErr != nil
				mu.Unlock()
				if stopped {
					return
				}
				if err := seedPage(ctx, pageSvc, actor, spaceIDs, hubs, i, rnd); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("page %d: %w", i, err)
					}
					mu.Unlock()
					return
				}
				if n := done.Add(1); n%500 == 0 {
					fmt.Printf("seeded %d/%d pages\n", n, *count)
				}
			}
		}(int64(w) + 1)
	}
	// Feeding runs in its own goroutine: a worker that gives up stops
	// reading the channel, and main must still reach wg.Wait and report
	// firstErr instead of blocking on the send forever.
	go func() {
		for i := range *count {
			select {
			case work <- i:
			case <-ctx.Done():
				return
			}
		}
		close(work)
	}()
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}

	fmt.Printf("seeded %d pages across %d spaces in %s\n",
		done.Load(), *spaces, time.Since(start).Round(time.Millisecond))
	return nil
}

// hub is a pre-created page the generated pages can link to.
type hub struct {
	title string
}

// seedPage creates one lorem page with tags and wiki links to random hubs.
func seedPage(
	ctx context.Context,
	svc *page.Service,
	actor auth.User,
	spaceIDs []uuid.UUID,
	hubs []hub,
	i int,
	rnd *rand.Rand,
) error {
	spaceID := spaceIDs[i%len(spaceIDs)]
	var links []string
	for range 2 + rnd.Intn(2) {
		links = append(links, fmt.Sprintf("[[%s]]", hubs[rnd.Intn(len(hubs))].title))
	}
	tags := []string{tagVocabulary[rnd.Intn(len(tagVocabulary))]}
	for range rnd.Intn(2) {
		tag := tagVocabulary[rnd.Intn(len(tagVocabulary))]
		if tag != tags[0] {
			tags = append(tags, tag)
		}
	}
	fm := "tags:\n  - " + strings.Join(tags, "\n  - ")
	in := page.CreateInput{
		SpaceID:        spaceID,
		Title:          fmt.Sprintf("Seeded page %06d", i),
		FrontmatterRaw: fm,
		ContentMD: fmt.Sprintf("%s\n\nSee %s for the rest.\n",
			paragraph(rnd, 3), strings.Join(links, ", ")),
	}
	// Concurrent appends to the same space root keep losing the sibling
	// position race; a short jittered retry absorbs it.
	for attempt := range 50 {
		_, err := svc.Create(ctx, actor, in)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return err
		}
		if attempt == 49 {
			return fmt.Errorf("page %d: %w", i, err)
		}
		time.Sleep(time.Duration(5+rnd.Intn(1+attempt*5)) * time.Millisecond)
	}
	return nil
}

// paragraph writes n lorem sentences starting at a random offset.
func paragraph(rnd *rand.Rand, n int) string {
	start := rnd.Intn(len(lorem) - 40)
	var words []string
	for range n * 8 {
		words = append(words, lorem[(start+len(words))%len(lorem)])
	}
	return strings.Join(words, " ") + "."
}
