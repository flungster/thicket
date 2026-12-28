// Collection jobs: COLLECTION_RETYPE and COLLECTION_OPTION_RENAME
// (specs/collections.md §2.2–§2.3). Both walk the collection's rows and edit
// front-matter in place through the properties-patch path: version bumped,
// no revision written. Values that do not convert cleanly are left
// unchanged and reported (up to 200 row ids).

package collection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// maxUnconvertedReported caps the unconverted row ids in a job result
// (COL§2.2). maxPatchAttempts caps the writes per row; more conflicts mean
// too many concurrent edits and the job fails so it is retried.
const (
	maxUnconvertedReported = 200
	maxPatchAttempts       = 5
)

// rowJobPayload is the payload of both collection row jobs: the collection and
// the property key; userID attributes the row edits. A retype carries the
// from/to types, an option rename all of the property's renames. Rename jobs
// queued before Renames existed carry one from/to pair instead.
type rowJobPayload struct {
	CollectionID string         `json:"collectionId"`
	Key          string         `json:"key"`
	From         string         `json:"from,omitempty"`
	To           string         `json:"to,omitempty"`
	Renames      []OptionRename `json:"renames,omitempty"`
	UserID       string         `json:"userId,omitempty"`
}

// txBeginner starts the transaction of one row write: the pool, or a
// transaction that holds every row of the job (a savepoint per row).
type txBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// jobResult is what both handlers store in jobs.result.
type jobResult struct {
	Converted         int      `json:"converted"`
	Unconverted       int      `json:"unconverted"`
	UnconvertedRowIDs []string `json:"unconvertedRowIds"`
}

// RetypeHandler converts the rows' values for one property from the old
// type to the new one (COL§2.2). The target is the property's current type in
// the stored schema, not the payload's "to": jobs may finish out of order
// after further type changes.
func (s *Service) RetypeHandler(ctx context.Context, q *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
	var p rowJobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("retype payload: %w", err)
	}
	from, err := propertyType(p.From)
	if err != nil {
		return nil, err
	}
	collectionID, err := uuid.Parse(p.CollectionID)
	if err != nil {
		return nil, fmt.Errorf("collection id: %w", err)
	}
	schemaRow, err := q.GetLiveCollectionSchemaByPage(ctx, pgutil.UUID(collectionID))
	if err != nil {
		return nil, fmt.Errorf("get schema: %w", err)
	}
	doc, err := ParseSchema(schemaRow.Schema)
	if err != nil {
		return nil, fmt.Errorf("stored schema is invalid: %w", err)
	}
	var to ref.PropertyType
	found := false
	for _, prop := range doc.Properties {
		if prop.Key == p.Key {
			to = prop.Type
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("property %q is not in the stored schema", p.Key)
	}
	return s.runRowJob(ctx, s.pool, q, p, func(v any) (any, bool) {
		return convertValue(from, to, v)
	}, true) // retype counts failed conversions as unconverted (COL§2.2).
}

// OptionRenameHandler updates the rows after a property's option renames
// (COL§2.3): each value is replaced from its original, so options that trade
// names in one save do not collapse into one.
func (s *Service) OptionRenameHandler(ctx context.Context, q *db.Queries, payload json.RawMessage) (json.RawMessage, error) {
	var p rowJobPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("option-rename payload: %w", err)
	}
	renames := p.Renames
	if len(renames) == 0 {
		renames = []OptionRename{{Key: p.Key, From: p.From, To: p.To}}
	}
	transform := func(v any) (any, bool) { return renameValue(renames, p.Key, v) }
	if !chained(renames) {
		return s.runRowJob(ctx, s.pool, q, p, transform, false)
	}
	// A second pass over a renamed row would rename it again, so a retry must
	// not find rows this run already changed: write all of them or none.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin rename: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	result, err := s.runRowJob(ctx, tx, db.New(tx), p, transform, false)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit rename: %w", err)
	}
	return result, nil
}

// chained reports whether a rename's result is itself renamed, as in a swap.
func chained(renames []OptionRename) bool {
	for _, r := range renames {
		if _, again := renameTarget(r.Key, r.To, renames); again {
			return true
		}
	}
	return false
}

// rowJobActor loads the user who started a row job, for attribution and for
// resolving links with their role. A deleted or disabled user keeps the
// attribution but has no role; old payloads carry no user at all.
func rowJobActor(ctx context.Context, q *db.Queries, userID string) (auth.User, error) {
	id, err := uuid.Parse(userID)
	if err != nil {
		return auth.User{}, nil
	}
	actor := auth.User{ID: id}
	row, err := q.GetUserByID(ctx, pgutil.UUID(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return actor, nil
	}
	if err != nil {
		return auth.User{}, fmt.Errorf("get user: %w", err)
	}
	if !row.DisabledAt.Valid {
		actor.Role = row.RoleKey
	}
	return actor, nil
}

// runRowJob applies transform to the property's value on every row that has
// one and patches the rows that converted. countUnconverted reports whether a
// value transform leaves alone is a failure: retype counts it (COL§2.2), while
// rename skips rows that carry no old option — neither converted nor unconverted (COL§2.3).
// Each row is written in its own transaction from txs; q reads the rows.
func (s *Service) runRowJob(ctx context.Context, txs txBeginner, q *db.Queries, p rowJobPayload, transform func(any) (any, bool), countUnconverted bool) (json.RawMessage, error) {
	collectionID, err := uuid.Parse(p.CollectionID)
	if err != nil {
		return nil, fmt.Errorf("collection id: %w", err)
	}
	rows, err := q.ListCollectionRows(ctx, pgutil.UUID(collectionID))
	if err != nil {
		return nil, fmt.Errorf("list rows: %w", err)
	}
	actor, err := rowJobActor(ctx, q, p.UserID)
	if err != nil {
		return nil, err
	}
	result := jobResult{UnconvertedRowIDs: []string{}}
	for _, row := range rows {
		id := pgutil.FromUUID(row.ID)
		props, readable := propsOf(row.Properties)
		if !readable {
			continue // unreadable properties: nothing to convert
		}
		v, ok := props[p.Key]
		if !ok || v == nil {
			continue // no value: nothing to convert, not unconverted
		}
		nv, ok := transform(v)
		if !ok {
			if countUnconverted {
				result.Unconverted++
				if len(result.UnconvertedRowIDs) < maxUnconvertedReported {
					result.UnconvertedRowIDs = append(result.UnconvertedRowIDs, id.String())
				}
			}
			continue
		}

		written := false
		for attempt := 0; ; attempt++ {
			err := s.writeJobRow(ctx, txs, row, p.Key, nv, actor) // one save path (COL§2.3)
			if err == nil {
				written = true // only count a write that actually changed the row
				break
			}
			if !errors.Is(err, page.ErrVersionConflict) { // version conflict: re-read and retry
				return nil, err
			}
			if attempt >= maxPatchAttempts-1 { // up to 5 writes; then retry the job
				return nil, fmt.Errorf("row %s changed during the job", id)
			}
			fresh, err := q.GetPage(ctx, row.ID) // version conflict: re-read
			if errors.Is(err, pgx.ErrNoRows) {
				break // the row was deleted meanwhile: nothing left to convert
			}
			if err != nil {
				return nil, fmt.Errorf("re-read row %s: %w", id, err)
			}
			freshProps, readable := propsOf(fresh.Properties)
			if !readable {
				break // unreadable properties: nothing to convert now
			}
			freshValue, has := freshProps[p.Key]
			if !has || freshValue == nil {
				break // the value was cleared meanwhile: nothing left to convert
			}
			nv, ok = transform(freshValue) // run the transformation on the new value
			if !ok {
				if countUnconverted {
					result.Unconverted++
					if len(result.UnconvertedRowIDs) < maxUnconvertedReported {
						result.UnconvertedRowIDs = append(result.UnconvertedRowIDs, id.String())
					}
				}
				break // the fresh value does not convert: leave it untouched
			}
			row = fresh
		}
		if written {
			result.Converted++
		}
	}
	return json.Marshal(result)
}

// propsOf decodes a stored properties blob; unreadable blobs report false.
func propsOf(raw []byte) (map[string]any, bool) {
	props := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &props); err != nil {
			return nil, false
		}
	}
	return props, true
}

// writeJobRow applies one row edit through the page save path: versioned
// write, link/tag reconciliation and SEARCH_INDEX enqueue in one transaction,
// no revision (COL§2.3). A version conflict is page.ErrVersionConflict.
func (s *Service) writeJobRow(ctx context.Context, txs txBeginner, row db.Page, key string, value any, actor auth.User) error {
	tx, err := txs.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin write of %s: %w", pgutil.FromUUID(row.ID), err)
	}
	if err := s.pages.WriteRow(ctx, tx, row, row.Title, map[string]any{key: value}, nil, actor, false); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit write of %s: %w", pgutil.FromUUID(row.ID), err)
	}
	return nil
}

// renameValue applies the renames to one stored value (COL§2.3): a bare string
// is replaced, a list has its matching entries replaced. It reports false when
// nothing matches.
func renameValue(renames []OptionRename, key string, v any) (any, bool) {
	switch x := v.(type) {
	case string:
		to, hit := renameTarget(key, x, renames)
		return to, hit
	case []any:
		changed := false
		out := make([]any, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				if to, hit := renameTarget(key, s, renames); hit {
					out = append(out, to)
					changed = true
					continue
				}
			}
			out = append(out, item)
		}
		return out, changed
	default:
		return nil, false
	}
}

// convertValue converts a property value to the new type when the conversion
// is clean (COL§2.2): "3" → 3, "true" → true, a string becomes a
// one-element list, and the lossless reverse directions. Anything else is
// unconverted and stays as it is.
func convertValue(from, to ref.PropertyType, v any) (any, bool) {
	// Same type: nothing to do.
	if from == to {
		return v, true
	}
	switch to {
	case ref.PropertyTypeText, ref.PropertyTypeUrl:
		switch x := v.(type) {
		case string:
			return x, true
		case float64:
			return numberString(x), true
		case bool:
			return strconv.FormatBool(x), true
		case []any: // a one-item list collapses to its entry (COL§2.2)...
			if len(x) == 1 { // ... for TEXT and URL only.
				if s, ok := x[0].(string); ok {
					return s, true
				}
			}
			return nil, false
		default:
			return nil, false
		}
	case ref.PropertyTypeNumber:
		switch x := v.(type) {
		case float64:
			return x, true
		case string:
			if n, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil &&
				!math.IsInf(n, 0) && !math.IsNaN(n) { // inf/NaN are not JSON numbers
				return n, true
			}
			return nil, false
		default:
			return nil, false
		}
	case ref.PropertyTypeCheckbox:
		switch x := v.(type) {
		case bool:
			return x, true
		case string:
			switch strings.ToLower(x) {
			case "true":
				return true, true
			case "false":
				return false, true
			}
			return nil, false
		default:
			return nil, false
		}
	case ref.PropertyTypeSelect, ref.PropertyTypeStatus:
		switch x := v.(type) {
		case string:
			return x, true // unknown option values are kept (COL§2.1) and shown greyed
		case float64: // a number becomes its text form
			return numberString(x), true
		case []any:
			if len(x) == 1 {
				if s, ok := x[0].(string); ok {
					return s, true
				}
			}
			return nil, false
		default:
			return nil, false
		}
	case ref.PropertyTypeMultiSelect:
		switch x := v.(type) {
		case []any:
			for _, item := range x {
				if _, ok := item.(string); !ok {
					return nil, false
				}
			}
			return x, true
		case string:
			return []any{x}, true
		default:
			return nil, false
		}
	case ref.PropertyTypeDate: // only real YYYY-MM-DD or RFC 3339 (COL§2.1)
		if s, ok := v.(string); ok && (validDateOnly(s) || validRFC3339(s)) {
			return s, true
		}
		return nil, false
	case ref.PropertyTypePerson: // only username strings (COL§2.1)
		switch x := v.(type) {
		case string:
			if validation.UsernamePattern.MatchString(x) {
				return x, true
			}
			return nil, false
		case []any: // a one-item list collapses to its entry...
			if len(x) == 1 { // ... which must be a valid username too.
				if s, ok := x[0].(string); ok && validation.UsernamePattern.MatchString(s) {
					return s, true
				}
			}
			return nil, false
		default:
			return nil, false
		}
	case ref.PropertyTypePageLink: // only "[[Title|uuid]]" (COL§2.1)
		if s, ok := v.(string); ok && pageLinkPattern.MatchString(s) {
			return s, true
		}
		return nil, false
	default:
		return nil, false
	}
}

// numberString renders a JSON number without a trailing .0 when it is one.
func numberString(n float64) string {
	if n == math.Trunc(n) && math.Abs(n) < 1e15 {
		return strconv.FormatInt(int64(n), 10)
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// pageLinkPattern matches the PAGE_LINK storage form "[[Title|uuid]]" (COL§2.1).
var pageLinkPattern = regexp.MustCompile(`^\[\[[^[\]|]*\|[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\]\]$`)

// validRFC3339 reports whether s parses as an RFC 3339 datetime (COL§2.1).
func validRFC3339(s string) bool {
	_, err := time.Parse(time.RFC3339, s)
	return err == nil
}

// validDateOnly reports whether s is a real YYYY-MM-DD calendar date (COL§2.1);
// 2027-13-45 matches the shape but is not a date.
func validDateOnly(s string) bool {
	if !cursorDatePattern.MatchString(s) {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// propertyType parses a ref.PropertyType from a job payload.
func propertyType(s string) (ref.PropertyType, error) {
	t := ref.PropertyType(s)
	if !t.Valid() {
		return "", fmt.Errorf("unknown property type %q", s)
	}
	return t, nil
}
