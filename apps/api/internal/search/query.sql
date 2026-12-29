-- Search queries (architecture.md §8). Permissions are applied here, in
-- Postgres: a page is only a hit when its space is in the caller's scope.

-- name: SearchPages :many
-- Full text: websearch_to_tsquery over the generated pages.search column,
-- ranked with ts_rank_cd (API§2.6). The snippet (ts_headline over the
-- HTML-escaped content, so it holds only <mark> markup) is computed only
-- for the rows that survive ORDER BY + LIMIT: on a broad term over a large
-- database, computing it for every match dominates the query (M7-T06).
-- The cursor is (rank, id): strictly worse rank, or equal rank with a
-- larger id.
WITH ranked AS (
    SELECT p.id, p.space_id, ts_rank_cd(p.search, w.ts) AS rank
    FROM pages p
    JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
    CROSS JOIN LATERAL (SELECT websearch_to_tsquery('thicket_search'::regconfig, @text) AS ts) w
    WHERE p.deleted_at IS NULL
      AND p.space_id = ANY(@scope_ids::uuid[])
      AND (@space_id::uuid IS NULL OR p.space_id = @space_id)
      AND (@author::uuid IS NULL OR p.created_by = @author)
      AND (@updated_after::timestamptz IS NULL OR p.updated_at > @updated_after)
      AND (@tags::text[] IS NULL OR cardinality(@tags::text[]) = 0 OR EXISTS (
            SELECT 1 FROM page_tags pt
            JOIN tags t ON t.id = pt.tag_id AND t.deleted_at IS NULL
            WHERE pt.page_id = p.id AND pt.deleted_at IS NULL
              AND t.name = ANY(CAST(@tags::text[] AS citext[]))))
      AND p.search @@ w.ts
      AND (@cursor_id::uuid IS NULL OR ts_rank_cd(p.search, w.ts) < @cursor_rank::real
           OR (ts_rank_cd(p.search, w.ts) = @cursor_rank::real AND p.id > @cursor_id::uuid))
    ORDER BY rank DESC, p.id
    LIMIT @limit_rows
)
SELECT p.id, p.space_id, r.rank,
       ts_headline('thicket_search', html_escape(p.content_md), w.ts,
                   'StartSel=<mark>, StopSel=</mark>, MaxFragments=2, MaxWords=20, MinWords=8') AS snippet
FROM ranked r
JOIN pages p ON p.id = r.id
CROSS JOIN LATERAL (SELECT websearch_to_tsquery('thicket_search'::regconfig, @text) AS ts) w
ORDER BY r.rank DESC, r.id;

-- name: SuggestPages :many
-- Quick switcher and [[ autocomplete: prefix match first, then trigram
-- similarity, then the caller's most recent view (plan M2-T06).
SELECT p.id
FROM pages p
JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
LEFT JOIN page_views pv
  ON pv.page_id = p.id AND pv.user_id = @user_id AND pv.deleted_at IS NULL
WHERE p.deleted_at IS NULL
  AND p.space_id = ANY(@scope_ids::uuid[])
  AND (@space_id::uuid IS NULL OR p.space_id = @space_id)
  AND (p.title ILIKE @prefix OR similarity(p.title, @text) > 0.2)
ORDER BY (p.title ILIKE @prefix) DESC, similarity(p.title, @text) DESC,
         pv.viewed_at DESC NULLS LAST, p.id
LIMIT @limit_rows;
