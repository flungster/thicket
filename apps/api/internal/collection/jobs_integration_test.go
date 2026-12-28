//go:build integration

package collection_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"
)

// setupCollection converts a page and stores the initial schema with the
// given properties, returning the page id and the schema version.
func setupCollection(t *testing.T, f *fixture, props []collection.Property) uuid.UUID {
	t.Helper()
	pageID := f.newPage(t, "Projects", nil)
	if _, _, err := f.svc.Convert(f.ctx, f.actor, pageID); err != nil {
		t.Fatalf("convert: %v", err)
	}
	v := 1
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v,
		collection.PutInput{Schema: collection.Schema{Properties: props}}); err != nil {
		t.Fatalf("put schema: %v", err)
	}
	return pageID
}

func rowProps(t *testing.T, f *fixture, pageID uuid.UUID) map[string]any {
	t.Helper()
	row, err := db.New(f.pool).GetPage(f.ctx, pgutil.UUID(pageID))
	if err != nil {
		t.Fatal(err)
	}
	props := map[string]any{}
	if err := json.Unmarshal(row.Properties, &props); err != nil {
		t.Fatal(err)
	}
	return props
}

func rowVersion(t *testing.T, f *fixture, pageID uuid.UUID) int32 {
	t.Helper()
	row, err := db.New(f.pool).GetPage(f.ctx, pgutil.UUID(pageID))
	if err != nil {
		t.Fatal(err)
	}
	return row.Version
}

func countRevisions(t *testing.T, f *fixture, pageID uuid.UUID) int {
	t.Helper()
	var n int
	err := f.pool.QueryRow(f.ctx,
		`SELECT count(*) FROM page_revisions WHERE page_id = $1`, pageID).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// jobCount counts the jobs of kind in this fixture database.
func jobCount(t *testing.T, f *fixture, kind ref.JobKind) int {
	t.Helper()
	jobs, err := db.New(f.pool).ListJobsByKind(f.ctx, kind)
	if err != nil {
		t.Fatal(err)
	}
	return len(jobs)
}

// liveTags lists the tag names linked to a page through live page_tags rows.
func liveTags(t *testing.T, f *fixture, pageID uuid.UUID) []string {
	t.Helper()
	rowsQ, err := f.pool.Query(f.ctx, `SELECT t.name FROM page_tags pt JOIN tags t ON t.id = pt.tag_id
		WHERE pt.page_id = $1 AND pt.deleted_at IS NULL`, pageID)
	if err != nil {
		t.Fatal(err)
	}
	defer rowsQ.Close()
	names := []string{}
	for rowsQ.Next() {
		var name string
		if err := rowsQ.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return names
}

// an option rename on the reserved tags column updates page_tags
// through the shared save path and writes no revision.
func TestOptionRenameReconcilesTags(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := setupCollection(t, f, []collection.Property{{Key: "tags", Name: "Tags", Type: ref.PropertyTypeMultiSelect,
		Options: []collection.Option{{Value: "A", Color: ref.OptionColorGray}, {Value: "C", Color: ref.OptionColorBlue}}}})
	row := f.newPage(t, "Row", &pageID)
	setProps(t, f, row, map[string]any{"tags": []any{"A"}})

	baseRevisions := countRevisions(t, f, row)
	payload := fmt.Sprintf(`{"collectionId":"%s","key":"tags","from":"A","to":"B"}`, pageID)
	if _, err := f.svc.OptionRenameHandler(f.ctx, db.New(f.pool), json.RawMessage(payload)); err != nil {
		t.Fatalf("rename job: %v", err)
	}

	props := rowProps(t, f, row)
	if tagsAny, _ := props["tags"].([]any); !slices.Equal(tagsOf(tagsAny), []string{"B"}) {
		t.Errorf("tags = %#v, want [B]", props["tags"])
	}
	if names := liveTags(t, f, row); !slices.Equal(names, []string{"B"}) {
		t.Errorf("page_tags = %v, want [B]", names)
	}
	if got := countRevisions(t, f, row); got != baseRevisions {
		t.Errorf("revisions = %d, want %d (jobs write none)", got, baseRevisions)
	}
}

// The row job loads its actor like ImportHandler does: an admin who is not a
// member of the linked page's space still writes with that role, so links to
// pages there stay resolved (COL§2.3).
func TestRowJobLoadsActorRole(t *testing.T) {
	t.Parallel()
	f := newFixture(t) // ann owns Notes...

	q := db.New(f.pool)
	adminRow, err := q.CreateUser(f.ctx, db.CreateUserParams{ // ... and admin belongs to no space...
		Email: "root@example.com", Username: "root", DisplayName: "root", RoleKey: "ADMIN"})
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	admin := auth.User{ID: uuid.UUID(adminRow.ID.Bytes), Username: "root", Role: ref.UserRoleAdmin}

	spaces := space.New(f.pool)
	other, err := spaces.Create(f.ctx, f.actor, space.CreateInput{Name: "Other"}) // ann's private space...
	if err != nil {                                                               // ... admin is not in it.
		t.Fatalf("create space: %v", err)
	}
	pages := page.New(f.pool)
	target, err := pages.Create(f.ctx, f.actor, page.CreateInput{SpaceID: other.ID, Title: "Target"})
	if err != nil {
		t.Fatalf("create target: %v", err)
	}

	pageID := setupCollection(t, f, []collection.Property{ // the collection lives in Notes...
		{Key: "status", Name: "Status", Type: ref.PropertyTypeSelect, Options: []collection.Option{{Value: "Old", Color: ref.OptionColorGray}}},
	})
	rowPage, err := pages.Create(f.ctx, f.actor, page.CreateInput{ // the row links to Target across spaces... (COL§2.3).
		SpaceID: f.spaceI, ParentID: &pageID, Title: "Row", ContentMD: "[[Target]]"})
	if err != nil { // ann can read both spaces, so the link resolves on create... (COL§2.3).
		t.Fatalf("create row: %v", err)
	}

	setProps(t, f, rowPage.ID, map[string]any{"status": "Old"}) // and stays resolved on this write... (COL§2.3).

	payload := fmt.Sprintf(`{"collectionId":"%s","key":"status","from":"Old","to":"New","userId":"%s"}`, pageID, admin.ID)
	if _, err := f.svc.OptionRenameHandler(f.ctx, db.New(f.pool), json.RawMessage(payload)); err != nil {
		t.Fatalf("rename job: %v", err) // the admin runs it... (COL§2.3).
	}

	if got := rowProps(t, f, rowPage.ID)["status"]; got != "New" {
		t.Errorf("row status = %v, want New", got) // the rename applied... (COL§2.3).
	}

	links, err := q.ListPageLinksForPage(f.ctx, pgutil.UUID(rowPage.ID)) // ... and the write kept its role... (COL§2.3).
	if err != nil {                                                      // ... so the link stays resolved... (COL§2.3).
		t.Fatalf("list links: %v", err) // ... not dropped or left dangling. (COL§2.3)
	}
	if len(links) != 1 || !links[0].TargetPageID.Valid { // ... not dropped or left dangling. (COL§2.3)
		t.Fatalf("links = %+v, want the resolved target", links)
	}
	if pgutil.FromUUID(links[0].TargetPageID) != target.ID {
		t.Errorf("link target = %v, want %s", pgutil.FromUUID(links[0].TargetPageID), target.ID)
	}
}

// userLookupDown fails every query for the user, like a dropped connection.
type userLookupDown struct{ db.DBTX }

type failedRow struct{}

func (failedRow) Scan(...any) error { return errors.New("connection lost") }

func (d userLookupDown) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "name: GetUserByID ") {
		return failedRow{}
	}
	return d.DBTX.QueryRow(ctx, sql, args...)
}

// Running on with no role would drop the links only the user may resolve, so a
// failed lookup must fail the job; the retry has the role again.
func TestRowJobFailsWhenTheUserCannotBeLoaded(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := setupCollection(t, f, []collection.Property{{Key: "status", Name: "Status", Type: ref.PropertyTypeText}})
	row := f.newPage(t, "Row", &pageID)
	setProps(t, f, row, map[string]any{"status": "Todo"})
	payload, err := json.Marshal(map[string]string{
		"collectionId": pageID.String(), "key": "status", "from": "Todo", "to": "Done", "userId": f.actor.ID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.OptionRenameHandler(f.ctx, db.New(userLookupDown{f.pool}), payload); err == nil {
		t.Error("the job succeeded without its user")
	}
	if got := rowProps(t, f, row)["status"]; got != "Todo" {
		t.Errorf("status = %v, want Todo until the retry", got)
	}
}

func TestRetypeJobConvertsCleanValues(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := setupCollection(t, f, []collection.Property{
		{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeText},
	})

	// Rows: one convertible ("3"), one not ("abc"), one with no value.
	good := f.newPage(t, "Good", &pageID)
	bad := f.newPage(t, "Bad", &pageID)
	f.newPage(t, "Empty", &pageID)
	setProps(t, f, good, map[string]any{"estimate": "3"})
	setProps(t, f, bad, map[string]any{"estimate": "abc"})

	revisionsBefore := countRevisions(t, f, good) + countRevisions(t, f, bad)

	// The type change enqueues a COLLECTION_RETYPE job.
	v := 2
	_, _, jobIDs, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{
			{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber},
		}},
	})
	if err != nil {
		t.Fatalf("put schema: %v", err)
	}
	if len(jobIDs) != 1 {
		t.Fatalf("jobIds = %v, want one retype job", jobIDs)
	}
	jobs, err := db.New(f.pool).ListJobsByKind(f.ctx, ref.JobKindCollectionRetype)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("retype jobs: %v (%d)", err, len(jobs))
	}
	var payload map[string]any
	if err := json.Unmarshal(jobs[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["collectionId"] != pageID.String() || payload["key"] != "estimate" ||
		payload["from"] != "TEXT" || payload["to"] != "NUMBER" {
		t.Errorf("payload = %v", payload)
	}

	// Run the job by hand: the worker is not part of this test.
	result, err := f.svc.RetypeHandler(f.ctx, db.New(f.pool), jobs[0].Payload)
	if err != nil {
		t.Fatalf("retype handler: %v", err)
	}
	var res struct {
		Converted         int      `json:"converted"`
		Unconverted       int      `json:"unconverted"`
		UnconvertedRowIDs []string `json:"unconvertedRowIds"`
	}
	if err := json.Unmarshal(result, &res); err != nil {
		t.Fatal(err)
	}
	if res.Converted != 1 || res.Unconverted != 1 {
		t.Fatalf("result = %+v, want 1 converted, 1 unconverted", res)
	}
	if len(res.UnconvertedRowIDs) != 1 || res.UnconvertedRowIDs[0] != bad.String() {
		t.Errorf("unconvertedRowIds = %v, want [%s]", res.UnconvertedRowIDs, bad)
	}

	if got := rowProps(t, f, good)["estimate"]; got != float64(3) {
		t.Errorf(`"3" must become 3, got %#v`, got)
	}
	if got := rowProps(t, f, bad)["estimate"]; got != "abc" {
		t.Errorf(`"abc" must stay, got %#v`, got)
	}
	if rowVersion(t, f, good) != 3 { // created (1) + property set (2) + retype (3)
		t.Errorf("converted row version = %d, want 3", rowVersion(t, f, good))
	}
	after := countRevisions(t, f, good) + countRevisions(t, f, bad)
	if after != revisionsBefore {
		t.Errorf("retype wrote %d revisions, want none", after-revisionsBefore)
	}
}

// TestRetypeRejectsNonFiniteNumbers is "inf" and "NaN" parse as
// float64 but are not JSON numbers, so a TEXT → NUMBER job must report them
// unconverted and leave the row's properties intact.
func TestRetypeRejectsNonFiniteNumbers(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"inf", "NaN"} {
		value := value
		t.Run(value, func(t *testing.T) {
			f := newFixture(t)
			pageID := setupCollection(t, f, []collection.Property{
				{Key: "v", Name: "V", Type: ref.PropertyTypeText},
			})
			row := f.newPage(t, "Row", &pageID)
			setProps(t, f, row, map[string]any{"d": "keep", "v": value})

			v := 2
			_, _, jobIDs, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
				Schema: collection.Schema{Properties: []collection.Property{
					{Key: "v", Name: "V", Type: ref.PropertyTypeNumber},
				}},
			})
			if err != nil {
				t.Fatalf("put schema: %v", err)
			}
			if len(jobIDs) != 1 {
				t.Fatalf("jobIds = %v, want one retype job", jobIDs)
			}
			jobs, err := db.New(f.pool).ListJobsByKind(f.ctx, ref.JobKindCollectionRetype)
			if err != nil || len(jobs) != 1 {
				t.Fatalf("retype jobs: %v (%d)", err, len(jobs))
			}

			result, err := f.svc.RetypeHandler(f.ctx, db.New(f.pool), jobs[0].Payload)
			if err != nil {
				t.Fatalf("retype handler: %v", err)
			}
			var res struct {
				Converted         int      `json:"converted"`
				Unconverted       int      `json:"unconverted"`
				UnconvertedRowIDs []string `json:"unconvertedRowIds"`
			}
			if err := json.Unmarshal(result, &res); err != nil {
				t.Fatal(err)
			}
			if res.Converted != 0 || res.Unconverted != 1 {
				t.Fatalf("result = %+v, want 0 converted, 1 unconverted", res)
			}
			props := rowProps(t, f, row)
			if props["v"] != value || props["d"] != "keep" {
				t.Errorf("properties = %#v, want both values intact (%q and keep)", props, value)
			}
			if rowVersion(t, f, row) != 2 { // created (1) + property set (2); never patched
				t.Errorf("version = %d, want 2", rowVersion(t, f, row))
			}
		})
	}
}

// TestRetypeValidatesDateAndLinkFormats is DATE accepts only
// YYYY-MM-DD or RFC 3339 and PAGE_LINK only "[[Title|uuid]]"; anything else
// stays unchanged and is counted.
func TestRetypeValidatesDateAndLinkFormats(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := setupCollection(t, f, []collection.Property{
		{Key: "v", Name: "V", Type: ref.PropertyTypeText},
	})

	good := f.newPage(t, "Good", &pageID) // RFC 3339 converts to DATE
	bad := f.newPage(t, "Bad", &pageID)   // a word does not
	f.newPage(t, "Empty", &pageID)        // no value at all
	setProps(t, f, good, map[string]any{"v": "2027-01-20T10:30:00Z"})
	setProps(t, f, bad, map[string]any{"v": "tomorrow"})

	v := 2
	_, _, jobIDs, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{
			{Key: "v", Name: "V", Type: ref.PropertyTypeDate},
		}},
	})
	if err != nil {
		t.Fatalf("put schema: %v", err)
	}
	if len(jobIDs) != 1 {
		t.Fatalf("jobIds = %v, want one retype job", jobIDs)
	}
	jobs, err := db.New(f.pool).ListJobsByKind(f.ctx, ref.JobKindCollectionRetype)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("retype jobs: %v (%d)", err, len(jobs))
	}

	result, err := f.svc.RetypeHandler(f.ctx, db.New(f.pool), jobs[0].Payload)
	if err != nil {
		t.Fatalf("retype handler: %v", err)
	}
	var res struct {
		Converted         int      `json:"converted"`
		Unconverted       int      `json:"unconverted"`
		UnconvertedRowIDs []string `json:"unconvertedRowIds"`
	}
	if err := json.Unmarshal(result, &res); err != nil {
		t.Fatal(err)
	}
	if res.Converted != 1 || res.Unconverted != 1 {
		t.Fatalf("result = %+v, want 1 converted (RFC 3339), 1 unconverted", res)
	}

	if got := rowProps(t, f, good)["v"]; got != "2027-01-20T10:30:00Z" {
		t.Errorf("RFC 3339 value = %#v, want kept as-is", got)
	}
	if got := rowProps(t, f, bad)["v"]; got != "tomorrow" {
		t.Errorf(`invalid date must stay, got %#v`, got)
	}

	// The same job shape applies to PAGE_LINK: only the stored link form is
	// accepted, a bare URL is not.
	linkColl := setupCollection(t, f, []collection.Property{
		{Key: "site", Name: "Site", Type: ref.PropertyTypeText},
	})
	linkGood := f.newPage(t, "Link good", &linkColl)
	linkBad := f.newPage(t, "Link bad", &linkColl)
	setProps(t, f, linkGood, map[string]any{"site": "[[Note|deadbeef-1234-5678-9abc-def012345678]]"})
	setProps(t, f, linkBad, map[string]any{"site": "https://x.io"})

	v = 2 // linkColl's schema is also at version 2 after setupCollection.
	_, _, jobIDs, err = f.svc.PutSchema(f.ctx, f.actor, linkColl, &v, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{
			{Key: "site", Name: "Site", Type: ref.PropertyTypePageLink},
		}},
	})
	if err != nil {
		t.Fatalf("put schema: %v", err)
	}
	retypeJobs, err := db.New(f.pool).ListJobsByKind(f.ctx, ref.JobKindCollectionRetype)
	if err != nil || len(retypeJobs) != 2 {
		t.Fatalf("retype jobs: %v (%d)", err, len(retypeJobs))
	}

	result2, err := f.svc.RetypeHandler(f.ctx, db.New(f.pool), retypeJobs[1].Payload)
	if err != nil {
		t.Fatalf("retype handler: %v", err)
	}
	var res2 struct {
		Converted   int `json:"converted"`
		Unconverted int `json:"unconverted"`
	}
	if err := json.Unmarshal(result2, &res2); err != nil {
		t.Fatal(err)
	}
	if res2.Converted != 1 || res2.Unconverted != 1 {
		t.Fatalf("link result = %+v, want the [[...]] kept and the URL left", res2)
	}
	if got := rowProps(t, f, linkBad)["site"]; got != "https://x.io" {
		t.Errorf(`bare URL must stay, got %#v`, got)
	}
}

func TestOptionRenameReachesRowsAndViews(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	props := []collection.Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus, Options: []collection.Option{
			{Value: "Todo", Color: ref.OptionColorGray},
			{Value: "Doing", Color: ref.OptionColorBlue},
		}},
	}
	pageID := setupCollection(t, f, props)

	todoRow := f.newPage(t, "Todo row", &pageID)
	otherRow := f.newPage(t, "Other row", &pageID)
	setProps(t, f, todoRow, map[string]any{"status": "Todo"})
	setProps(t, f, otherRow, map[string]any{"status": "Doing"})

	// A saved view that uses the old value in a filter and a board column
	// order: the rename must reach it in the same transaction.
	viewID := f.addView(t, pageID, `{
	  "filter": { "and": [ { "property": "status", "op": "NEQ", "value": "Todo" } ] },
	  "groupBy": "status",
	  "board": { "columnOrder": ["Todo", "Doing"] }
	}`)

	// Rename Todo → Backlog: the new schema carries the new option and the
	// request says which rename it is.
	v := 2
	_, _, jobIDs, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{
			{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus, Options: []collection.Option{
				{Value: "Backlog", Color: ref.OptionColorGray},
				{Value: "Doing", Color: ref.OptionColorBlue},
			}},
		}},
		OptionRenames: []collection.OptionRename{{Key: "status", From: "Todo", To: "Backlog"}},
	})
	if err != nil {
		t.Fatalf("put schema: %v", err)
	}
	if len(jobIDs) != 1 {
		t.Fatalf("jobIds = %v, want one rename job", jobIDs)
	}

	// The view changed with the schema, before any job ran.
	var raw []byte
	if err := f.pool.QueryRow(f.ctx, `SELECT definition FROM collection_views WHERE id = $1`, pgutil.UUID(viewID)).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	def := map[string]any{}
	if err := json.Unmarshal(raw, &def); err != nil {
		t.Fatal(err)
	}
	filter := def["filter"].(map[string]any)
	cond := filter["and"].([]any)[0].(map[string]any)
	if cond["value"] != "Backlog" {
		t.Errorf("view filter value = %v, want Backlog", cond["value"])
	}
	order := def["board"].(map[string]any)["columnOrder"].([]any)
	if order[0] != "Backlog" || order[1] != "Doing" {
		t.Errorf("columnOrder = %v", order)
	}

	// The job updates the rows.
	renameJobs, err := db.New(f.pool).ListJobsByKind(f.ctx, ref.JobKindCollectionOptionRename)
	if err != nil || len(renameJobs) != 1 {
		t.Fatalf("rename jobs: %v (%d)", err, len(renameJobs))
	}
	if _, err := f.svc.OptionRenameHandler(f.ctx, db.New(f.pool), renameJobs[0].Payload); err != nil {
		t.Fatalf("rename handler: %v", err)
	}
	if got := rowProps(t, f, todoRow)["status"]; got != "Backlog" {
		t.Errorf("row status = %v, want Backlog", got)
	}
	if got := rowProps(t, f, otherRow)["status"]; got != "Doing" {
		t.Errorf("untouched row status = %v, want Doing", got)
	}
}

// Two renames in one save can swap values (Todo ↔ Doing). The saved views must
// take every replacement from the original value, all at once: applying them
// one after another collapses both into a single option.
func TestOptionRenameSwapKeepsBothViewValues(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	props := []collection.Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus, Options: []collection.Option{
			{Value: "Todo", Color: ref.OptionColorGray},
			{Value: "Doing", Color: ref.OptionColorBlue},
		}},
	}
	pageID := setupCollection(t, f, props)

	viewID := f.addView(t, pageID, `{
	  "filter": { "and": [ { "property": "status", "op": "NEQ", "value": "Doing" } ] },
	  "groupBy": "status",
	  "board": { "columnOrder": ["Todo", "Doing"] }
	}`)

	v := 2
	// The option set is unchanged; only the two names trade places.
	_, _, jobIDs, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{
			{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus, Options: []collection.Option{
				{Value: "Todo", Color: ref.OptionColorGray},
				{Value: "Doing", Color: ref.OptionColorBlue},
			}},
		}},
		OptionRenames: []collection.OptionRename{
			{Key: "status", From: "Todo", To: "Doing"},
			{Key: "status", From: "Doing", To: "Todo"},
		},
	})
	if err != nil {
		t.Fatalf("put schema: %v", err)
	}
	if len(jobIDs) != 1 {
		t.Fatalf("jobIds = %v, want one job for the property", jobIDs)
	}

	var raw []byte
	if err := f.pool.QueryRow(f.ctx, `SELECT definition FROM collection_views WHERE id = $1`, pgutil.UUID(viewID)).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	def := map[string]any{}
	if err := json.Unmarshal(raw, &def); err != nil {
		t.Fatal(err)
	}
	filter := def["filter"].(map[string]any)
	cond := filter["and"].([]any)[0].(map[string]any)
	if cond["value"] != "Todo" {
		t.Errorf("view filter value = %v, want Todo", cond["value"])
	}
	order := def["board"].(map[string]any)["columnOrder"].([]any)
	if order[0] != "Doing" || order[1] != "Todo" {
		t.Errorf("columnOrder = %v, want [Doing Todo]", order)
	}
}

// swapFixture holds a SELECT and a MULTI_SELECT column whose options A and B
// trade names in one save. It returns the rows and the queued rename payloads.
func swapFixture(t *testing.T, f *fixture) (rows map[string]uuid.UUID, payloads []json.RawMessage) {
	t.Helper()
	options := []collection.Option{{Value: "A", Color: ref.OptionColorGray}, {Value: "B", Color: ref.OptionColorBlue}}
	props := []collection.Property{
		{Key: "one", Name: "One", Type: ref.PropertyTypeSelect, Options: options},
		{Key: "many", Name: "Many", Type: ref.PropertyTypeMultiSelect, Options: options},
	}
	pageID := setupCollection(t, f, props)
	rows = map[string]uuid.UUID{}
	for _, row := range []struct {
		title  string
		values map[string]any
	}{ // "a" is last in the collection's order.
		{"both", map[string]any{"many": []any{"A", "B"}}},
		{"b", map[string]any{"one": "B", "many": []any{"B"}}},
		{"a", map[string]any{"one": "A", "many": []any{"A"}}},
	} {
		rows[row.title] = f.newPage(t, row.title, &pageID)
		setProps(t, f, rows[row.title], row.values)
	}
	v := 2
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: props},
		OptionRenames: []collection.OptionRename{
			{Key: "one", From: "A", To: "B"}, {Key: "many", From: "A", To: "B"},
			{Key: "one", From: "B", To: "A"}, {Key: "many", From: "B", To: "A"},
		},
	}); err != nil {
		t.Fatalf("put schema: %v", err)
	}
	jobs, err := db.New(f.pool).ListJobsByKind(f.ctx, ref.JobKindCollectionOptionRename)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		payloads = append(payloads, j.Payload)
	}
	return rows, payloads
}

func assertSwapped(t *testing.T, f *fixture, rows map[string]uuid.UUID) {
	t.Helper()
	for title, want := range map[string]map[string]any{
		"a":    {"one": "B", "many": []any{"B"}},
		"b":    {"one": "A", "many": []any{"A"}},
		"both": {"many": []any{"B", "A"}},
	} {
		if got := rowProps(t, f, rows[title]); !reflect.DeepEqual(got, want) {
			t.Errorf("row %s = %v, want %v", title, got, want)
		}
	}
}

func TestOptionRenameSwapExchangesRows(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	rows, payloads := swapFixture(t, f)
	for _, payload := range payloads {
		if _, err := f.svc.OptionRenameHandler(f.ctx, db.New(f.pool), payload); err != nil {
			t.Fatalf("rename handler: %v", err)
		}
	}
	assertSwapped(t, f, rows)
}

// Running a swap twice undoes it, so a run that fails halfway must leave no row
// changed: the retry would swap the finished rows back.
func TestOptionRenameSwapSurvivesRetry(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	rows, payloads := swapFixture(t, f)

	// Row "a" holds both columns and comes last: both jobs fail on it, after
	// they reached the other rows.
	if _, err := f.pool.Exec(f.ctx, `CREATE FUNCTION fail_row() RETURNS trigger AS $$
BEGIN RAISE EXCEPTION 'forced failure'; END;$$ LANGUAGE plpgsql`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, fmt.Sprintf(`CREATE TRIGGER fail_row BEFORE UPDATE ON pages
FOR EACH ROW WHEN (NEW.id = '%s') EXECUTE FUNCTION fail_row()`, rows["a"])); err != nil {
		t.Fatal(err)
	}
	for _, payload := range payloads {
		if _, err := f.svc.OptionRenameHandler(f.ctx, db.New(f.pool), payload); err == nil {
			t.Fatal("job succeeded, want the forced failure")
		}
	}
	if _, err := f.pool.Exec(f.ctx, `DROP TRIGGER fail_row ON pages`); err != nil {
		t.Fatal(err)
	}
	for _, payload := range payloads {
		if _, err := f.svc.OptionRenameHandler(f.ctx, db.New(f.pool), payload); err != nil {
			t.Fatalf("retry: %v", err)
		}
	}
	assertSwapped(t, f, rows)
}

// A row without the renamed option is neither converted nor unconverted (COL§2.3):
// only rows carrying the old value are rewritten, and the report says so.
func TestOptionRenameSkipsUnaffectedRows(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := setupCollection(t, f, []collection.Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeSelect, Options: []collection.Option{
			{Value: "Todo", Color: ref.OptionColorGray},
			{Value: "Doing", Color: ref.OptionColorBlue},
		}},
	})

	todoRow := f.newPage(t, "Todo row", &pageID)
	otherRow := f.newPage(t, "Other row", &pageID)
	setProps(t, f, todoRow, map[string]any{"status": "Todo"})
	setProps(t, f, otherRow, map[string]any{"status": "Doing"})

	v := 2
	_, _, jobIDs, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{
			{Key: "status", Name: "Status", Type: ref.PropertyTypeSelect, Options: []collection.Option{
				{Value: "Backlog", Color: ref.OptionColorGray},
				{Value: "Doing", Color: ref.OptionColorBlue},
			}},
		}},
		OptionRenames: []collection.OptionRename{{Key: "status", From: "Todo", To: "Backlog"}},
	})
	if err != nil {
		t.Fatalf("put schema: %v", err)
	}
	if len(jobIDs) != 1 {
		t.Fatalf("jobIds = %v, want one rename job", jobIDs)
	}

	renameJobs, err := db.New(f.pool).ListJobsByKind(f.ctx, ref.JobKindCollectionOptionRename)
	if err != nil || len(renameJobs) != 1 {
		t.Fatalf("rename jobs: %v (%d)", err, len(renameJobs))
	}
	result, err := f.svc.OptionRenameHandler(f.ctx, db.New(f.pool), renameJobs[0].Payload)
	if err != nil {
		t.Fatalf("rename handler: %v", err)
	}

	var res struct {
		Converted   int `json:"converted"`
		Unconverted int `json:"unconverted"`
	}
	if err := json.Unmarshal(result, &res); err != nil {
		t.Fatal(err)
	}
	// The Doing row carries no "Todo" value, so it is skipped: 1 converted
	// and 0 unconverted (COL§2.3).
	if res.Converted != 1 || res.Unconverted != 0 {
		t.Fatalf("result = %+v, want 1 converted and 0 unconverted", res)
	}

	if got := rowProps(t, f, todoRow)["status"]; got != "Backlog" {
		t.Errorf("todo row status = %v, want Backlog", got)
	}
	if got := rowProps(t, f, otherRow)["status"]; got != "Doing" {
		t.Errorf("other row status = %v, want Doing", got)
	}
}
func TestPutSchemaRejectsBogusRenames(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := setupCollection(t, f, []collection.Property{
		{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus, Options: []collection.Option{
			{Value: "Todo", Color: ref.OptionColorGray},
		}},
	})
	v := 2
	_, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{
			{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus, Options: []collection.Option{
				{Value: "Todo", Color: ref.OptionColorGray},
			}},
		}},
		OptionRenames: []collection.OptionRename{{Key: "status", From: "Nope", To: "Todo"}},
	})
	if err == nil {
		t.Fatal("a rename of a value that is not an option must be rejected")
	}
}

func TestRetypeOfSameTypeEnqueuesNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := setupCollection(t, f, []collection.Property{
		{Key: "due", Name: "Due", Type: ref.PropertyTypeDate},
	})
	v := 2
	_, _, jobIDs, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{
			{Key: "due", Name: "Deadline", Type: ref.PropertyTypeDate},
		}},
	})
	if err != nil {
		t.Fatalf("put schema: %v", err)
	}
	if len(jobIDs) != 0 {
		t.Errorf("a rename-only change must not enqueue jobs, got %v", jobIDs)
	}
}

func TestRetypeResultCapsUnconvertedIDs(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := setupCollection(t, f, []collection.Property{
		{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeText},
	})
	for i := 0; i < 3; i++ {
		row := f.newPage(t, uuid.NewString()[:8], &pageID)
		setProps(t, f, row, map[string]any{"estimate": "abc"})
	}
	// The handler converts to the property's type in the stored schema, not
	// to the payload, so switch it via PutSchema first.
	v := 2
	if _, _, _, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{
			{Key: "estimate", Name: "Estimate", Type: ref.PropertyTypeNumber},
		}},
	}); err != nil {
		t.Fatalf("put schema: %v", err)
	}
	result, err := f.svc.RetypeHandler(f.ctx, db.New(f.pool), json.RawMessage(
		`{"collectionId":"`+pageID.String()+`","key":"estimate","from":"TEXT","to":"NUMBER"}`))
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Unconverted       int `json:"unconverted"`
		UnconvertedRowIDs []string
	}
	if err := json.Unmarshal(result, &res); err != nil {
		t.Fatal(err)
	}
	if res.Unconverted != 3 || len(res.UnconvertedRowIDs) != 3 {
		t.Fatalf("result = %+v", res)
	}
}

func TestRetypeHandlerRejectsBadPayload(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if _, err := f.svc.RetypeHandler(context.Background(), db.New(f.pool), json.RawMessage(`{`)); err == nil {
		t.Fatal("a broken payload must fail the job")
	}
	if _, err := f.svc.RetypeHandler(f.ctx, db.New(f.pool),
		json.RawMessage(`{"collectionId":"x","key":"k","from":"NOPE","to":"NUMBER"}`)); err == nil {
		t.Fatal("an unknown source type must fail the job")
	}
}

// TestRenameJobsConcurrentNoLostUpdates is two option renames on one
// multi-select running over the same 100 rows must not drop writes on a
// version conflict; every row ends up renamed by both jobs.
func TestRenameJobsConcurrentNoLostUpdates(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	pageID := setupCollection(t, f, []collection.Property{{Key: "tags", Name: "Tags", Type: ref.PropertyTypeMultiSelect}})
	var rowIDs []uuid.UUID
	for i := 0; i < 100; i++ {
		row := f.newPage(t, fmt.Sprintf("Row %d", i), &pageID)
		setProps(t, f, row, map[string]any{"tags": []any{"A", "C"}})
		rowIDs = append(rowIDs, row)
	}

	payload := func(from, to string) json.RawMessage {
		b, err := json.Marshal(map[string]string{
			"collectionId": pageID.String(), "key": "tags", "from": from, "to": to,
		})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, errs[0] = f.svc.OptionRenameHandler(f.ctx, db.New(f.pool), payload("A", "B"))
	}()
	go func() {
		defer wg.Done()
		_, errs[1] = f.svc.OptionRenameHandler(f.ctx, db.New(f.pool), payload("C", "D"))
	}()
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("rename job %d failed: %v", i, err)
		}
	}

	reported := 0
	for _, id := range rowIDs {
		props := rowProps(t, f, id)
		tagsAny, _ := props["tags"].([]any)
		if len(tagsAny) != 2 || !slices.Equal(tagsOf(tagsAny), []string{"B", "D"}) {
			t.Errorf("row %s tags = %#v, want [B D] (no old values left)", id, props["tags"])
			if reported++; reported == 10 {
				t.Logf("...and %d more rows may be wrong", len(rowIDs)-10)
				break
			}
		}
	}
}

// tagsOf renders a stored list as plain strings for assertions.
func tagsOf(tags []any) []string {
	out := make([]string, 0, len(tags))
	for _, entry := range tags {
		if s, ok := entry.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// TestRetypeJobRunsEveryConversion is the M5-T02b "Done when": every
// supported type change runs through an actually enqueued job, not only the
// unit-level convertValue. Targets that need options (SELECT, STATUS) carry
// them in the new schema; a bad value stays untouched and is reported.
func TestRetypeJobRunsEveryConversion(t *testing.T) {
	t.Parallel()

	prop := func(typ ref.PropertyType, options ...collection.Option) collection.Property {
		return collection.Property{Key: "value", Name: "Value", Type: typ, Options: options}
	}
	text := prop(ref.PropertyTypeText)
	number := prop(ref.PropertyTypeNumber)
	checkbox := prop(ref.PropertyTypeCheckbox)
	multi := prop(ref.PropertyTypeMultiSelect)
	selectTarget := prop(ref.PropertyTypeSelect, collection.Option{Value: "Todo", Color: ref.OptionColorGray})
	statusTarget := prop(ref.PropertyTypeStatus, collection.Option{Value: "One", Color: ref.OptionColorGray})
	urlTarget := prop(ref.PropertyTypeUrl)

	cases := []struct {
		name     string
		from, to collection.Property
		goodSeed any // must become wantGood...
		wantGood any
		badSeed  any // ... while this stays untouched (nil = no bad row).
	}{
		{"text to checkbox", text, checkbox, "true", true, "yes"},
		{"number to text", number, text, float64(3), "3", []any{"a", "b"}},
		{"checkbox to text", checkbox, text, true, "true", []any{"a", "b"}},
		{"text to multi select", text, multi, "a", []any{"a"}, float64(3)},
		{"multi select to select", multi, selectTarget, []any{"Todo"}, "Todo", []any{"a", "b"}},
		{"number to select as text", number, selectTarget, float64(3), "3", nil},
		{"number to status as text", number, statusTarget, float64(1), "1", nil},
		{"multi select to text", multi, text, []any{"a"}, "a", []any{"a", "b"}},
		{"multi select to url", multi, urlTarget, []any{"https://x.io"}, "https://x.io", []any{"a", "b"}},
		{"text to person", text, prop(ref.PropertyTypePerson), "ann.dev_2-x", "ann.dev_2-x", "https://x.io/ann"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			pageID := setupCollection(t, f, []collection.Property{tc.from})

			good := f.newPage(t, "Good", &pageID)
			setProps(t, f, good, map[string]any{"value": tc.goodSeed})
			var bad uuid.UUID
			if tc.badSeed != nil {
				bad = f.newPage(t, "Bad", &pageID)
				setProps(t, f, bad, map[string]any{"value": tc.badSeed})
			}

			v := 2
			if _, _, jobIDs, err := f.svc.PutSchema(f.ctx, f.actor, pageID, &v,
				collection.PutInput{Schema: collection.Schema{Properties: []collection.Property{tc.to}}}); err != nil {
				t.Fatalf("put schema: %v", err)
			} else if len(jobIDs) != 1 { // the type change enqueues exactly one job...
				t.Fatalf("jobIds = %v, want one retype job", jobIDs) // ... for this fixture.
			}

			jobs, err := db.New(f.pool).ListJobsByKind(f.ctx, ref.JobKindCollectionRetype)
			if err != nil || len(jobs) != 1 {
				t.Fatalf("retype jobs: %v (%d)", err, len(jobs))
			}
			result, err := f.svc.RetypeHandler(f.ctx, db.New(f.pool), jobs[0].Payload)
			if err != nil {
				t.Fatalf("retype handler: %v", err)
			}

			var res struct {
				Converted   int `json:"converted"`
				Unconverted int `json:"unconverted"`
			}
			if err := json.Unmarshal(result, &res); err != nil {
				t.Fatal(err)
			}

			if got := rowProps(t, f, good)["value"]; !reflect.DeepEqual(got, tc.wantGood) {
				t.Errorf("converted value = %#v (%T), want %#v", got, got, tc.wantGood)
			}
			if tc.badSeed != nil { // the bad value is untouched...
				if got := rowProps(t, f, bad)["value"]; !reflect.DeepEqual(got, tc.badSeed) {
					t.Errorf("bad value = %#v (%T), want untouched %#v", got, got, tc.badSeed)
				}
			}

			wantUnconverted := 0 // an absent value is not "unconverted"...
			if tc.badSeed != nil {
				wantUnconverted = 1 // ... only the rejected one is.
			}
			if res.Converted != 1 || res.Unconverted != wantUnconverted {
				t.Errorf("result = %+v, want 1 converted / %d unconverted", res, wantUnconverted)
			}
		})
	}
}
