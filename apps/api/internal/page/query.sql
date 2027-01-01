-- Pages (specs/database.md §3.1). Only the lookups that already have a
-- consumer live here; each milestone task adds its own queries.

-- name: GetPageSpaceID :one
-- The space a page lives in; authz resolves page access through it.
SELECT space_id FROM pages
WHERE id = $1 AND deleted_at IS NULL;

-- name: CreatePage :one
INSERT INTO pages (space_id, parent_id, position, title, icon,
                   frontmatter_raw, properties, content_md, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: DuplicateSubtree :many
-- The page and every live descendant, ordered parents first (by depth) and
-- siblings by position, so a copy can be inserted in one pass (specs/api.md
-- §2.4). Depth is computed here, not stored.
WITH RECURSIVE subtree AS (
  SELECT p.*, 0 AS depth FROM pages p
  WHERE p.id = @id AND p.deleted_at IS NULL
  UNION ALL
  SELECT c.*, s.depth + 1 FROM pages c
  JOIN subtree s ON c.parent_id = s.id
  WHERE c.deleted_at IS NULL
)
SELECT * FROM subtree ORDER BY depth, position;

-- name: InsertDuplicatedPage :one
-- One copied page (specs/api.md §2.4): a new id, version 1 and the caller
-- as author; the position is chosen by the duplicate path. Otherwise the
-- columns of CreatePage.
INSERT INTO pages (id, space_id, parent_id, position, title, icon,
                   frontmatter_raw, properties, content_md, is_collection,
                   created_by, updated_by)
VALUES (@id, @space_id, @parent_id, @position, @title, @icon,
        @frontmatter_raw, @properties, @content_md, @is_collection,
        @created_by, @updated_by)
RETURNING *;

-- name: CreatePageImported :one
-- The Thicket ZIP import path (MD§7): the importer assigns the id up front
-- (so [[…|uuid]] links can be rewritten before the insert) and restores the
-- archive's createdAt/updatedAt. Otherwise identical to CreatePage.
INSERT INTO pages (id, space_id, parent_id, position, title, icon,
                   frontmatter_raw, properties, content_md, created_at, updated_at, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING *;

-- name: GetPage :one
SELECT * FROM pages
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetPagePosition :one
-- The anchor page's position, for "insert after" placement.
SELECT position FROM pages
WHERE id = $1 AND deleted_at IS NULL;

-- name: MaxSiblingPosition :one
-- The largest live position among the siblings of (space, parent);
-- NULL when the sibling set is empty.
SELECT MAX(position) AS position
FROM pages
WHERE space_id = $1 AND parent_id IS NOT DISTINCT FROM $2
  AND deleted_at IS NULL;

-- name: NextSiblingPosition :one
-- The smallest live sibling position greater than $3, for the upper
-- bound of "insert after". NULL when there is none.
SELECT MIN(position) AS position
FROM pages
WHERE space_id = $1 AND parent_id IS NOT DISTINCT FROM $2
  AND position > $3 AND deleted_at IS NULL;

-- name: PrevSiblingPosition :one
-- The largest live sibling position smaller than $3, for the lower bound
-- of "insert before". NULL when there is none.
SELECT MAX(position) AS position
FROM pages
WHERE space_id = $1 AND parent_id IS NOT DISTINCT FROM $2
  AND position < $3 AND deleted_at IS NULL;

-- name: UpdatePageContent :execrows
-- Versioned write (specs/api.md §1.4): only applies when the stored
-- version still matches If-Match. version bumps by 1.
UPDATE pages
SET title = $2, icon = $3, frontmatter_raw = $4, properties = $5,
    content_md = $6, version = version + 1, updated_by = $7
WHERE id = $1 AND deleted_at IS NULL AND version = $8;

-- name: MovePage :exec
-- Reparents/repositions one page (a move never bumps version: the spec
-- returns the moved Page, and ordering is metadata, not content).
UPDATE pages
SET parent_id = $2, space_id = $3, position = $4, updated_by = $5
WHERE id = $1 AND deleted_at IS NULL;

-- name: MoveSubtreeSpace :exec
-- allow-deleted: a cross-space move carries the whole subtree, trashed
-- descendants included, so they stay with their parent's space.
WITH RECURSIVE subtree AS (
  SELECT p.id AS id FROM pages p WHERE p.id = @page_id::uuid
  UNION ALL
  SELECT c.id FROM pages c JOIN subtree s ON c.parent_id = s.id
)
UPDATE pages SET space_id = @space_id, updated_by = @updated_by
WHERE pages.id IN (SELECT subtree.id FROM subtree);

-- name: ListChildren :many
-- Direct children ordered by position, with hasChildren for the tree UI
-- (api.md §2.4 GET /spaces/{spaceId}/tree) and childCount, the number of
-- live direct children (v1.2). LIMIT 1001: the caller rejects more than
-- 1000 children with 400.
SELECT p.*, EXISTS(
  SELECT 1 FROM pages c WHERE c.parent_id = p.id AND c.deleted_at IS NULL
) AS has_children, (
  SELECT count(*) FROM pages c WHERE c.parent_id = p.id AND c.deleted_at IS NULL
) AS child_count
FROM pages p
WHERE p.space_id = $1 AND p.parent_id IS NOT DISTINCT FROM sqlc.arg(parent_id)::uuid
  AND p.deleted_at IS NULL
ORDER BY p.position
LIMIT 1001;

-- name: ListSpaceRecent :many
-- The space's live pages by updated_at desc with a limit (api.md §2.3
-- GET /spaces/{spaceId}/recent, v1.2). Permissions are the caller's: the
-- service checks CanReadSpace first, so the query needs no visibility join.
SELECT p.*, EXISTS(
  SELECT 1 FROM pages c WHERE c.parent_id = p.id AND c.deleted_at IS NULL
) AS has_children
FROM pages p
WHERE p.space_id = $1 AND p.deleted_at IS NULL
ORDER BY p.updated_at DESC, p.id
LIMIT $2;

-- name: PageHasChildren :one
SELECT EXISTS(
  SELECT 1 FROM pages WHERE parent_id = @page_id::uuid AND deleted_at IS NULL
);

-- name: PageBreadcrumbs :many
-- Ancestors of the page, outermost first, via one recursive walk up the
-- parent chain.
WITH RECURSIVE chain AS (
  SELECT p.id, p.parent_id, p.title, p.icon, p.is_collection, 0 AS depth
  FROM pages p
  WHERE p.id = $1 AND p.deleted_at IS NULL
  UNION ALL
  SELECT p.id, p.parent_id, p.title, p.icon, p.is_collection, c.depth + 1
  FROM pages p
  JOIN chain c ON p.id = c.parent_id
  WHERE p.deleted_at IS NULL
)
SELECT id, title, icon, is_collection FROM chain
WHERE depth > 0
ORDER BY depth DESC;

-- name: PageSubtreeIDs :many
-- The page and every live descendant, for subtree checks and cascade.
WITH RECURSIVE subtree AS (
  SELECT p0.id AS id FROM pages p0
  WHERE p0.id = $1 AND p0.deleted_at IS NULL
  UNION ALL
  SELECT p.id AS id FROM pages p
  JOIN subtree s ON p.parent_id = s.id
  WHERE p.deleted_at IS NULL
)
SELECT id FROM subtree;

-- name: SoftDeletePages :exec
-- One timestamp for a whole cascade (api.md §2.4 DELETE).
UPDATE pages SET deleted_at = $2
WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL;

-- name: TouchPageView :exec
-- Record that $1 viewed $2 (api.md §2.4): repeat views only move viewed_at.
INSERT INTO page_views (user_id, page_id, viewed_at)
VALUES ($1, $2, now())
ON CONFLICT (user_id, page_id) WHERE deleted_at IS NULL
DO UPDATE SET viewed_at = now();

-- name: ListRecentPageViews :many
-- Live pages the user viewed, newest view first, limited to the pages the
-- user can read: members always, MEMBERS/PUBLIC spaces for anyone signed
-- in, and everything for ADMIN (api.md §1.6, §2.4).
SELECT p.*, EXISTS(
  SELECT 1 FROM pages c WHERE c.parent_id = p.id AND c.deleted_at IS NULL
) AS has_children
FROM page_views pv
JOIN pages p ON p.id = pv.page_id AND p.deleted_at IS NULL
JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
LEFT JOIN space_members m
  ON m.space_id = p.space_id AND m.user_id = $1 AND m.deleted_at IS NULL
WHERE pv.user_id = $1 AND pv.deleted_at IS NULL
  AND (@isAdmin OR m.id IS NOT NULL OR s.visibility_key IN ('MEMBERS', 'PUBLIC'))
ORDER BY pv.viewed_at DESC
LIMIT $2;

-- Linking (specs/database.md §4.2, §11.6): derived rows are reconciled by
-- diff inside the save transaction.

-- name: ListPageLinksForPage :many
-- allow-deleted: reconcile must see soft-deleted rows to revive them when
-- a link reappears (specs/database.md §11.6).
SELECT * FROM page_links
WHERE source_page_id = $1;

-- name: InsertPageLink :exec
INSERT INTO page_links (source_page_id, target_page_id, target_title, link_kind_key)
VALUES ($1, $2, $3, $4);

-- name: RevivePageLink :exec
-- allow-deleted: reconcile clears deleted_at on re-added rows
-- (specs/database.md §11.6).
UPDATE page_links SET deleted_at = NULL
WHERE id = $1 AND deleted_at IS NOT NULL;

-- name: SoftDeletePageLink :exec
UPDATE page_links SET deleted_at = now()
WHERE id = $1 AND deleted_at IS NULL;

-- name: PagesByLowerTitle :many
-- Live pages whose title matches $1 case-insensitively, with their space:
-- the candidate set for link resolution (specs/markdown.md §3.1).
SELECT id, space_id FROM pages
WHERE lower(title) = lower($1) AND deleted_at IS NULL;

-- name: PageRowExists :one
-- allow-deleted: a link may point at a trashed page; only a row that is
-- gone altogether cannot be referenced.
SELECT EXISTS(SELECT 1 FROM pages WHERE id = $1);

-- name: ListUnresolvedLinksByName :many
-- Live, unresolved links whose target title matches $1 case-insensitively,
-- with the source page's space: the late-resolution set when a page is
-- created or renamed.
SELECT pl.id, pl.source_page_id, pl.link_kind_key, pl.target_title,
       p.space_id AS source_space_id
FROM page_links pl
JOIN pages p ON p.id = pl.source_page_id AND p.deleted_at IS NULL
WHERE pl.target_page_id IS NULL AND pl.deleted_at IS NULL
  AND lower(pl.target_title) = lower($1);

-- name: LinkSourceEditor :one
-- The author of a late-resolving link: the source page's last editor, with
-- their role, so late resolution runs inside their read scope. A
-- soft-deleted account is no author: the JOIN finds nobody and the link
-- stays unresolved.
SELECT COALESCE(p.updated_by, p.created_by)::uuid AS author_id, u.role_key
FROM pages p
JOIN users u ON u.id = COALESCE(p.updated_by, p.created_by) AND u.deleted_at IS NULL
WHERE p.id = @page_id AND p.deleted_at IS NULL;

-- name: ListOutgoingLinks :many
-- The page's live outgoing links ordered by title (api.md §2.4).
SELECT target_title, target_page_id
FROM page_links
WHERE source_page_id = @page_id AND deleted_at IS NULL
ORDER BY target_title, id;

-- name: SetPageLinkTarget :exec
-- Late resolution: point an unresolved link at its page.
UPDATE page_links SET target_page_id = $2
WHERE id = $1 AND deleted_at IS NULL AND target_page_id IS NULL;

-- name: LivePageLinkWithTargetExists :one
-- The natural key of specs/database.md §4.2: a resolved row may already
-- exist for the same (source, kind, target, title), in which case late
-- resolution drops the unresolved duplicate instead of violating the
-- live-unique index.
SELECT EXISTS(
  SELECT 1 FROM page_links
  WHERE source_page_id = @source_page_id AND link_kind_key = @link_kind_key
    AND target_page_id IS NOT DISTINCT FROM @target_page_id::uuid
    AND target_title = @target_title
    AND deleted_at IS NULL
) AS exists;

-- name: FindTagByName :one
-- allow-deleted: reconcile revives a soft-deleted tag when its name
-- reappears (specs/database.md §11.6); the live row wins the ordering.
-- citext makes the match case-insensitive.
SELECT * FROM tags
WHERE name = $1
ORDER BY deleted_at IS NULL DESC, deleted_at DESC NULLS FIRST
LIMIT 1;

-- name: FindLiveTagByName :one
-- Live-tag lookup for the admin tag-change endpoints (API§2.6): a
-- soft-deleted row does not count as a tag. citext makes the match
-- case-insensitive; the ::text cast keeps the scanned name a string.
SELECT id, created_at, updated_at, deleted_at, name::text AS name FROM tags
WHERE name = $1 AND deleted_at IS NULL
LIMIT 1;

-- name: InsertTag :exec
-- ON CONFLICT covers the race where a concurrent save inserts the same
-- name between this lookup and the insert (live-unique index).
INSERT INTO tags (name) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: ReviveTag :exec
-- allow-deleted: reconcile clears deleted_at when the tag name returns
-- (specs/database.md §11.6).
UPDATE tags SET deleted_at = NULL
WHERE id = $1 AND deleted_at IS NOT NULL;

-- name: ListPageTagsForPage :many
-- allow-deleted: reconcile must see soft-deleted rows to revive them when
-- a tag comes back (specs/database.md §11.6).
SELECT id, tag_id, deleted_at FROM page_tags
WHERE page_id = $1;

-- name: InsertPageTag :exec
INSERT INTO page_tags (page_id, tag_id) VALUES ($1, $2);

-- name: RevivePageTag :exec
-- allow-deleted: reconcile clears deleted_at on re-added rows
-- (specs/database.md §11.6).
UPDATE page_tags SET deleted_at = NULL
WHERE id = $1 AND deleted_at IS NOT NULL;

-- name: SoftDeletePageTag :exec
UPDATE page_tags SET deleted_at = now()
WHERE id = $1 AND deleted_at IS NULL;

-- Linking propagation (specs/markdown.md §3.1).

-- name: CurrentPageTitle :one
-- allow-deleted: rename propagation writes the title the target has now,
-- which a trashed page keeps.
SELECT title FROM pages WHERE id = $1;

-- name: LinkingPageIDs :many
-- Live source pages with a live link to $1, for rename propagation.
SELECT DISTINCT pl.source_page_id
FROM page_links pl
JOIN pages p ON p.id = pl.source_page_id AND p.deleted_at IS NULL
WHERE pl.target_page_id = $1 AND pl.deleted_at IS NULL;

-- name: UpdatePageBody :execrows
-- Content rewrite without a version bump or a revision (rename
-- propagation); version keeps its value on purpose, and updated_at is
-- preserved too: the CTE turns the trigger's opt-out GUC on for this
-- statement, so linking pages do not jump "newest first" lists. The GUC
-- is transaction-local, so this query must run as its own statement in
-- autocommit (as the job worker does); inside a shared transaction every
-- later UPDATE would silently keep its updated_at. It applies only to the
-- version the body was read at, so a concurrent save wins (no rows).
WITH preserve AS (
  SELECT set_config('thicket.preserve_updated_at', 'on', true) AS v
)
UPDATE pages p
SET content_md = $2
FROM preserve
WHERE p.id = $1 AND p.deleted_at IS NULL AND p.version = $3;

-- Tag-change propagation (API§2.6, plan V1.2-T13b).

-- name: TagChangePages :many
-- Live pages carrying the tag named $1, for the TAG_CHANGE job; trashed
-- pages keep their front-matter as it is. In tagged order, which the new
-- tag's rows then repeat.
SELECT p.id
FROM pages p
JOIN page_tags pt ON pt.page_id = p.id AND pt.deleted_at IS NULL
JOIN tags t ON t.id = pt.tag_id AND t.deleted_at IS NULL
WHERE t.name = $1 AND p.deleted_at IS NULL
ORDER BY pt.id;

-- name: LockPage :one
-- A page about to be rewritten without a version bump: the version guard
-- cannot tell two such writers apart, so they take turns on the row.
SELECT * FROM pages
WHERE id = $1 AND deleted_at IS NULL
FOR UPDATE;

-- name: UpdatePageFrontmatter :execrows
-- Front-matter rewrite without a version bump or a revision (tag change,
-- like UpdatePageBody for rename propagation): version keeps its value on
-- purpose, and the preserve GUC is transaction-local, so this must be the
-- last UPDATE of its transaction. It applies only to the version the row
-- was read at, so a concurrent save wins (no rows).
WITH preserve AS (
  SELECT set_config('thicket.preserve_updated_at', 'on', true) AS v
)
UPDATE pages p
SET frontmatter_raw = $2, properties = $3
FROM preserve
WHERE p.id = $1 AND p.deleted_at IS NULL AND p.version = $4;

-- name: RespellTag :exec
-- Gives the live tag the spelling of $1. citext matches any case, so a
-- rename that changes only the case lands here.
UPDATE tags SET name = $1
WHERE name = $1 AND name::text <> $1::text AND deleted_at IS NULL;

-- name: SoftDeleteTagIfUnused :exec
-- Deletes the live tag named $1 once no live page carries it (API§2.6).
-- Trashed pages keep their links; a restore reconciles them.
UPDATE tags SET deleted_at = now()
WHERE tags.name = $1 AND tags.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM page_tags pt
    JOIN pages p ON p.id = pt.page_id AND p.deleted_at IS NULL
    WHERE pt.tag_id = tags.id AND pt.deleted_at IS NULL
  );

-- name: LockUnfinishedTagChanges :many
-- Waits for the page each running TAG_CHANGE job is writing, and keeps new
-- follow-ups from appearing, until RetargetTagChanges has committed.
SELECT id FROM jobs
WHERE job_kind_key = 'TAG_CHANGE' AND job_status_key IN ('QUEUED', 'RUNNING')
  AND deleted_at IS NULL
ORDER BY id
FOR UPDATE;

-- name: RetargetTagChanges :exec
-- A new change of @from_name outdates the unfinished changes that lead to
-- it or start from it: they end where the new one ends. An empty @to_name
-- is a delete.
UPDATE jobs
SET payload = CASE WHEN @to_name::text = '' THEN payload - 'to'
                   ELSE jsonb_set(payload, '{to}', to_jsonb(@to_name::text)) END
WHERE job_kind_key = 'TAG_CHANGE' AND job_status_key IN ('QUEUED', 'RUNNING')
  AND deleted_at IS NULL
  AND lower(@from_name::text) IN (lower(payload->>'from'), lower(payload->>'to'));

-- name: LockTagChangePayload :one
-- The running job's payload as it is now; the lock holds off a retarget
-- until the work that follows from the payload has committed.
SELECT payload FROM jobs
WHERE id = $1 AND deleted_at IS NULL
FOR SHARE;

-- Read endpoints (specs/api.md §2.6, task M2-T09a).

-- name: BacklinkSources :many
-- Live source pages with a live link to $1, newest source first, one row
-- per source page. Spaces outside the caller's scope are excluded.
SELECT pl.source_page_id AS id,
       min(pl.target_title)::text AS link_title,
       max(p.updated_at)::timestamptz AS updated_at
FROM page_links pl
JOIN pages p ON p.id = pl.source_page_id AND p.deleted_at IS NULL
JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
WHERE pl.target_page_id = @target_page_id::uuid AND pl.deleted_at IS NULL
  AND p.space_id = ANY(@scope_ids::uuid[])
GROUP BY pl.source_page_id
ORDER BY max(p.updated_at) DESC, pl.source_page_id;

-- name: ListTags :many
-- Tags with the number of live pages the caller can read, by name.
SELECT t.name::text AS name, count(*) AS page_count
FROM tags t
JOIN page_tags pt ON pt.tag_id = t.id AND pt.deleted_at IS NULL
JOIN pages p ON p.id = pt.page_id AND p.deleted_at IS NULL
JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
WHERE t.deleted_at IS NULL
  AND p.space_id = ANY(@scope_ids::uuid[])
GROUP BY t.name
ORDER BY t.name;

-- name: PagesByTag :many
-- Pages carrying the tag, in tagged order (page_tags.id, a uuidv7). The
-- keyset cursor is the last seen page_tags id; spaces outside the
-- caller's scope are excluded.
SELECT pt.id AS link_id, p.id, p.space_id, p.parent_id, p.position, p.title, p.icon,
       p.updated_at, p.is_collection,
       EXISTS(
         SELECT 1 FROM pages c WHERE c.parent_id = p.id AND c.deleted_at IS NULL
       ) AS has_children
FROM page_tags pt
JOIN tags t ON t.id = pt.tag_id AND t.deleted_at IS NULL
JOIN pages p ON p.id = pt.page_id AND p.deleted_at IS NULL
JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
WHERE t.name = @name AND pt.deleted_at IS NULL
  AND p.space_id = ANY(@scope_ids::uuid[])
  AND (@cursor_id::uuid IS NULL OR pt.id > @cursor_id)
ORDER BY pt.id
LIMIT @limit_rows;

-- name: ListFavorites :many
-- The user's live favorites joined with live, readable pages, by
-- favorite position.
SELECT f.page_id, p.space_id, p.parent_id, p.position, p.title, p.icon,
       p.updated_at, p.is_collection,
       EXISTS(
         SELECT 1 FROM pages c WHERE c.parent_id = p.id AND c.deleted_at IS NULL
       ) AS has_children
FROM favorites f
JOIN pages p ON p.id = f.page_id AND p.deleted_at IS NULL
JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
WHERE f.user_id = @user_id::uuid AND f.deleted_at IS NULL
  AND p.space_id = ANY(@scope_ids::uuid[])
ORDER BY f.position, f.id;

-- name: FindFavorite :one
-- allow-deleted: PUT revives a soft-deleted favorite (specs/database.md
-- §11.6); the live row wins the ordering.
SELECT * FROM favorites
WHERE user_id = @user_id::uuid AND page_id = @page_id::uuid
ORDER BY deleted_at IS NULL DESC, deleted_at DESC NULLS FIRST
LIMIT 1;

-- name: LastFavoritePosition :one
-- The largest live favorite position of the user; NULL when empty. The
-- append key is between this and "".
SELECT COALESCE(MAX(position), '')::text AS position
FROM favorites
WHERE user_id = @user_id::uuid AND deleted_at IS NULL;

-- name: InsertFavorite :exec
-- ON CONFLICT covers the race of two concurrent PUTs between the lookup
-- and the insert (live-unique index).
INSERT INTO favorites (user_id, page_id, position)
VALUES (@user_id::uuid, @page_id::uuid, @position)
ON CONFLICT DO NOTHING;

-- name: ReviveFavorite :exec
-- allow-deleted: PUT clears deleted_at and re-appends the position
-- (specs/database.md §11.6).
UPDATE favorites SET position = @position, deleted_at = NULL
WHERE id = @id::uuid AND deleted_at IS NOT NULL;

-- name: SoftDeleteFavorite :exec
UPDATE favorites SET deleted_at = now()
WHERE user_id = @user_id::uuid AND page_id = @page_id::uuid AND deleted_at IS NULL;

-- name: HitPages :many
-- Re-reads page rows for summary/snippet consumers (backlinks, search
-- hits) in the order of $1 (specs/api.md §2.6). Owned by the page domain
-- because it selects whole pages.
SELECT p.*, EXISTS(
  SELECT 1 FROM pages c WHERE c.parent_id = p.id AND c.deleted_at IS NULL
) AS has_children, s.name AS space_name
FROM pages p
JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
WHERE p.id = ANY(@ids::uuid[]) AND p.deleted_at IS NULL
ORDER BY array_position(@ids::uuid[], p.id);

-- name: LatestLivePageRevision :one
-- The newest live revision of a page, for the coalescing rule
-- (specs/database.md §5.1).
SELECT * FROM page_revisions
WHERE page_id = @page_id::uuid AND deleted_at IS NULL
ORDER BY created_at DESC
LIMIT 1;

-- name: InsertPageRevision :exec
INSERT INTO page_revisions (page_id, page_version, title, frontmatter_raw, content_md, author_id)
VALUES (@page_id::uuid, @page_version, @title, @frontmatter_raw, @content_md, @author_id::uuid);

-- name: UpdatePageRevision :exec
-- Coalesced save: the burst's revision row takes the latest snapshot;
-- created_at stays so the 10-minute window keeps measuring from the burst
-- start.
UPDATE page_revisions
SET page_version = @page_version, title = @title,
    frontmatter_raw = @frontmatter_raw, content_md = @content_md
WHERE id = @id::uuid AND deleted_at IS NULL;

-- name: ListPageRevisions :many
-- allow-deleted: history keeps naming authors whose account was deleted;
-- the revisions themselves are still filtered.
-- Newest first, keyset-paged on (created_at, id) per the index
-- page_revisions_page_idx (specs/api.md §1.3).
SELECT r.*, u.display_name AS author_display_name
FROM page_revisions r
LEFT JOIN users u ON u.id = r.author_id
WHERE r.page_id = @page_id::uuid AND r.deleted_at IS NULL
  AND (@cursor_created_at::timestamptz IS NULL
       OR (r.created_at, r.id) < (@cursor_created_at::timestamptz, @cursor_id::uuid))
ORDER BY r.created_at DESC, r.id DESC
LIMIT @limit_rows;

-- name: GetPageRevision :one
-- allow-deleted: history keeps naming authors whose account was deleted.
SELECT r.*, u.display_name AS author_display_name
FROM page_revisions r
LEFT JOIN users u ON u.id = r.author_id
WHERE r.id = @id::uuid AND r.deleted_at IS NULL;

-- Trash (specs/api.md §2.7, specs/database.md §11 rules 1/4).

-- name: ListTrashPages :many
-- allow-deleted: the trash listing reads deleted pages (api.md §2.7).
-- Top-level deleted pages (parent live or null) in spaces where the caller
-- is owner or editor; admins see everything.
SELECT p.id, p.title, p.icon, p.space_id, s.name AS space_name, p.deleted_at
FROM pages p
JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
LEFT JOIN space_members m
  ON m.space_id = p.space_id AND m.user_id = @user_id::uuid AND m.deleted_at IS NULL
WHERE p.deleted_at IS NOT NULL
  AND (@is_admin OR m.role_key IN ('OWNER', 'EDITOR'))
  AND (@space_id::uuid IS NULL OR p.space_id = @space_id::uuid)
  AND (p.parent_id IS NULL
       OR EXISTS (SELECT 1 FROM pages par WHERE par.id = p.parent_id AND par.deleted_at IS NULL))
  AND (@cursor_deleted_at::timestamptz IS NULL
       OR (p.deleted_at, p.id) < (@cursor_deleted_at::timestamptz, @cursor_id::uuid))
ORDER BY p.deleted_at DESC, p.id DESC
LIMIT @limit_rows;

-- name: GetDeletedPage :one
-- allow-deleted: trash restore and purge target deleted pages only.
SELECT * FROM pages WHERE id = $1 AND deleted_at IS NOT NULL;

-- name: ReviveDeletedSubtree :many
-- allow-deleted: restore clears deleted_at on the page and every descendant
-- sharing its deletion timestamp, bumping each version once
-- (specs/database.md §11 rule 4).
WITH RECURSIVE revived AS (
  SELECT p.id AS id FROM pages p WHERE p.id = $1 AND p.deleted_at = $2
  UNION ALL
  SELECT c.id FROM pages c JOIN revived r ON c.parent_id = r.id
  WHERE c.deleted_at = $2
)
UPDATE pages SET deleted_at = NULL, version = version + 1
WHERE pages.id IN (SELECT revived.id FROM revived)
RETURNING pages.id, pages.properties;

-- Test fixtures (revisions_integration_test.go): the two statements below let
-- the coalescing and cursor tests age revisions without hand-written SQL.

-- name: BackdatePageRevisions :exec
-- allow-deleted: test fixture; ages every revision of a page past the
-- coalescing window, whether or not the rows are soft-deleted.
UPDATE page_revisions SET created_at = $1
WHERE page_id = $2;

-- name: AgeLatestPageRevision :exec
-- allow-deleted: test fixture; ages only the newest revision of a page, so
-- cursor paging sees distinct sort values.
UPDATE page_revisions SET created_at = $1
WHERE id = (SELECT pr.id FROM page_revisions pr
            WHERE pr.page_id = $2 ORDER BY pr.created_at DESC, pr.id DESC LIMIT 1);

-- name: SiblingPositionTaken :one
-- Whether a live page already holds this key among (space, parent).
SELECT EXISTS(
  SELECT 1 FROM pages
  WHERE space_id = @space_id AND parent_id IS NOT DISTINCT FROM @parent_id::uuid
    AND position = @position AND deleted_at IS NULL
);

-- name: PlaceDeletedPage :exec
-- allow-deleted: restore picks the parent and position while the row is
-- still deleted, so reviving it cannot hit the sibling position index.
UPDATE pages SET parent_id = @parent_id, position = @position
WHERE id = @id AND deleted_at IS NOT NULL;
