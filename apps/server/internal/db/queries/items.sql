-- name: CreateItem :one
INSERT INTO items (
    short_id, space_id, section_id, created_by, kind,
    url, canonical_url, domain, title, ai_summary,
    user_note, user_note_en, tags, media_path, thumb_path, media_sha256,
    media_width, media_height, canvas_placed, canvas_x, canvas_y, canvas_w,
    enrichment_status, raw_meta
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10,
    $11, $12, $13, $14, $15, $16,
    $17, $18, $19, $20, $21, $22,
    $23, $24
)
RETURNING *;

-- name: FindDuplicateByCanonicalURL :one
SELECT sqlc.embed(i), s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $1
WHERE i.created_by = $1
  AND i.canonical_url = $2
  AND (s.owner_id = $1 OR sm.user_id = $1)
ORDER BY i.created_at DESC
LIMIT 1;

-- name: GetItemByIDForUser :one
SELECT sqlc.embed(i), s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE i.id = $1 AND (s.owner_id = $2 OR sm.user_id = $2);

-- name: GetItemWritableByUser :one
SELECT sqlc.embed(i), s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE i.id = $1 AND (s.owner_id = $2 OR sm.role = 'editor');

-- name: GetItemWritableForUpdate :one
SELECT sqlc.embed(i), s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE i.id = $1 AND (s.owner_id = $2 OR sm.role = 'editor')
FOR UPDATE OF i;

-- name: GetItemByShortIDForUser :one
SELECT sqlc.embed(i), s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE i.short_id = $1 AND (s.owner_id = $2 OR sm.user_id = $2);

-- name: CanUserAccessMediaPath :one
SELECT EXISTS (
    SELECT 1
    FROM items i
    JOIN spaces s ON s.id = i.space_id
    LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $1
    WHERE (i.media_path = $2 OR i.thumb_path = $2)
      AND (s.owner_id = $1 OR sm.user_id = $1)
) AS allowed;

-- name: ListItems :many
SELECT sqlc.embed(i), s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = sqlc.arg('user_id')
WHERE (s.owner_id = sqlc.arg('user_id') OR sm.user_id = sqlc.arg('user_id'))
  AND (sqlc.narg('space_id')::uuid IS NULL OR i.space_id = sqlc.narg('space_id'))
  AND (sqlc.narg('kind')::text IS NULL OR i.kind = sqlc.narg('kind'))
  AND (cardinality(sqlc.arg('tags')::text[]) = 0 OR i.tags @> sqlc.arg('tags')::text[])
  AND (
      sqlc.narg('query')::text IS NULL
      OR sqlc.narg('query')::text = ''
      OR i.search_vector @@ websearch_to_tsquery('simple', sqlc.narg('query'))
      OR i.title ILIKE '%' || REPLACE(REPLACE(REPLACE(sqlc.narg('query'), '\', '\\'), '%', '\%'), '_', '\_') || '%' ESCAPE '\'
      OR i.user_note ILIKE '%' || REPLACE(REPLACE(REPLACE(sqlc.narg('query'), '\', '\\'), '%', '\%'), '_', '\_') || '%' ESCAPE '\'
      OR i.domain ILIKE '%' || REPLACE(REPLACE(REPLACE(sqlc.narg('query'), '\', '\\'), '%', '\%'), '_', '\_') || '%' ESCAPE '\'
      OR immutable_tags_text(i.tags) ILIKE '%' || REPLACE(REPLACE(REPLACE(sqlc.narg('query'), '\', '\\'), '%', '\%'), '_', '\_') || '%' ESCAPE '\'
  )
ORDER BY
  CASE
      WHEN sqlc.narg('query')::text IS NOT NULL AND sqlc.narg('query')::text <> ''
      THEN ts_rank(i.search_vector, websearch_to_tsquery('simple', sqlc.narg('query')))
      ELSE 0
  END DESC,
  i.created_at DESC
LIMIT sqlc.arg('limit_count')
OFFSET sqlc.arg('offset_count');

-- name: UpdateItem :one
UPDATE items
SET
    space_id = COALESCE(sqlc.narg('space_id'), space_id),
    section_id = CASE
        WHEN sqlc.narg('space_id')::uuid IS NOT NULL AND sqlc.narg('space_id')::uuid <> space_id THEN NULL
        ELSE section_id
    END,
    canvas_placed = CASE
        WHEN sqlc.narg('space_id')::uuid IS NOT NULL AND sqlc.narg('space_id')::uuid <> space_id THEN FALSE
        ELSE COALESCE(sqlc.narg('canvas_placed'), canvas_placed)
    END,
    title = COALESCE(sqlc.narg('title'), title),
    user_note = COALESCE(sqlc.narg('user_note'), user_note),
    user_note_en = CASE
        WHEN sqlc.narg('user_note')::text IS NOT NULL AND sqlc.narg('user_note')::text IS DISTINCT FROM user_note THEN ''
        ELSE user_note_en
    END,
    tags = COALESCE(sqlc.narg('tags'), tags),
    embedding_status = CASE
        WHEN (sqlc.narg('title')::text IS NOT NULL AND sqlc.narg('title')::text IS DISTINCT FROM title)
          OR (sqlc.narg('user_note')::text IS NOT NULL AND sqlc.narg('user_note')::text IS DISTINCT FROM user_note)
          OR (sqlc.narg('tags')::text[] IS NOT NULL AND sqlc.narg('tags')::text[] IS DISTINCT FROM tags)
        THEN 'pending'
        ELSE embedding_status
    END,
    canvas_x = COALESCE(sqlc.narg('canvas_x'), canvas_x),
    canvas_y = COALESCE(sqlc.narg('canvas_y'), canvas_y),
    canvas_w = COALESCE(sqlc.narg('canvas_w'), canvas_w),
    updated_at = NOW()
WHERE id = sqlc.arg('id') AND space_id = sqlc.arg('expected_space_id')
RETURNING *;

-- name: DeleteItemScoped :execrows
DELETE FROM items WHERE id = $1 AND space_id = $2;

-- name: ListTagsForUser :many
SELECT tag::text AS tag, COUNT(*)::int AS count
FROM (
    SELECT unnest(i.tags) AS tag
    FROM items i
    JOIN spaces s ON s.id = i.space_id
    LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = sqlc.arg('user_id')
    WHERE (s.owner_id = sqlc.arg('user_id') OR sm.user_id = sqlc.arg('user_id'))
      AND (sqlc.narg('space_id')::uuid IS NULL OR i.space_id = sqlc.narg('space_id'))
) sub
GROUP BY tag
ORDER BY count DESC, tag ASC
LIMIT 100;

-- name: UpdateItemCanvasPlacementScoped :one
UPDATE items
SET
    section_id = $3,
    canvas_placed = $4,
    canvas_x = $5,
    canvas_y = $6,
    canvas_w = $7,
    updated_at = NOW()
WHERE id = $1 AND space_id = $2
RETURNING *;

-- name: UpdateItemCanvasPlacementForUser :one
UPDATE items i
SET
    section_id = sqlc.narg('section_id'),
    canvas_placed = sqlc.arg('canvas_placed'),
    canvas_x = sqlc.arg('canvas_x'),
    canvas_y = sqlc.arg('canvas_y'),
    canvas_w = sqlc.arg('canvas_w'),
    updated_at = NOW()
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = sqlc.arg('user_id')
WHERE i.id = sqlc.arg('id')
  AND s.id = i.space_id
  AND (s.owner_id = sqlc.arg('user_id') OR sm.role = 'editor')
  AND (
      sqlc.narg('section_id')::uuid IS NULL
      OR EXISTS (
          SELECT 1 FROM sections sec
          WHERE sec.id = sqlc.narg('section_id')::uuid AND sec.space_id = i.space_id
      )
  )
RETURNING i.id, i.space_id;

-- name: MoveItemToSpaceForUser :one
WITH orig AS (
    SELECT i.id, i.space_id AS old_space_id
    FROM items i
    JOIN spaces s ON s.id = i.space_id
    LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = sqlc.arg('user_id')
    JOIN spaces ts ON ts.id = sqlc.arg('target_space_id')
    LEFT JOIN space_members tsm ON tsm.space_id = ts.id AND tsm.user_id = sqlc.arg('user_id')
    WHERE i.id = sqlc.arg('id')
      AND i.space_id <> sqlc.arg('target_space_id')
      AND (s.owner_id = sqlc.arg('user_id') OR sm.role = 'editor')
      AND (ts.owner_id = sqlc.arg('user_id') OR tsm.role = 'editor')
    FOR UPDATE OF i
    FOR KEY SHARE OF ts
)
UPDATE items i
SET
    space_id = sqlc.arg('target_space_id'),
    section_id = NULL,
    canvas_placed = FALSE,
    updated_at = NOW()
FROM orig
WHERE i.id = orig.id
RETURNING i.id, orig.old_space_id, i.space_id AS new_space_id;

-- name: ListPendingEnrichmentForNextUser :many
WITH next_owner AS (
    SELECT created_by
    FROM items
    WHERE enrichment_status = 'pending'
    ORDER BY created_at ASC
    LIMIT 1
)
SELECT i.*
FROM items i
JOIN next_owner n ON n.created_by = i.created_by
WHERE i.enrichment_status = 'pending'
ORDER BY i.created_at ASC
LIMIT $1;

-- name: ReapStuckProcessingItems :execrows
UPDATE items
SET enrichment_status = 'pending', updated_at = NOW()
WHERE enrichment_status = 'processing'
  AND updated_at < NOW() - INTERVAL '5 minutes';

-- name: CountPendingEnrichmentForUser :one
SELECT COUNT(*)::int
FROM items
WHERE created_by = $1 AND enrichment_status IN ('pending', 'processing');

-- name: MarkItemsProcessing :exec
UPDATE items
SET enrichment_status = 'processing', updated_at = NOW()
WHERE id = ANY($1::uuid[]);

-- name: MergeItemEnrichment :exec
UPDATE items
SET
    title = CASE WHEN sqlc.arg('title')::text <> '' THEN sqlc.arg('title')::text ELSE title END,
    ai_summary = CASE
        WHEN kind = 'youtube' THEN ''
        WHEN sqlc.arg('ai_summary')::text <> '' THEN sqlc.arg('ai_summary')::text
        ELSE ai_summary
    END,
    user_note_en = CASE
        WHEN sqlc.arg('user_note_en')::text <> '' THEN sqlc.arg('user_note_en')::text
        ELSE user_note_en
    END,
    tags = ARRAY(
        SELECT t
        FROM (
            SELECT t, MIN(ord) AS first_ord
            FROM unnest(tags || sqlc.arg('tags')::text[]) WITH ORDINALITY AS u(t, ord)
            WHERE t <> ''
            GROUP BY t
            ORDER BY first_ord
            LIMIT 20
        ) sub
        ORDER BY t
    ),
    enrichment_status = sqlc.arg('enrichment_status')::text,
    embedding_status = CASE
        WHEN sqlc.arg('enrichment_status')::text IN ('done', 'failed', 'skipped') THEN 'pending'
        ELSE embedding_status
    END,
    updated_at = NOW()
WHERE id = sqlc.arg('id');

-- name: ResetItemEnrichment :exec
UPDATE items
SET enrichment_status = 'pending', updated_at = NOW()
WHERE id = $1;

-- name: ListItemsBySpaceRaw :many
SELECT * FROM items
WHERE space_id = $1
ORDER BY created_at DESC
LIMIT 200;

-- name: ListItemsBySectionForUser :many
SELECT sqlc.embed(i), s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE i.section_id = $1 AND (s.owner_id = $2 OR sm.user_id = $2)
ORDER BY i.canvas_y ASC, i.canvas_x ASC, i.created_at DESC
LIMIT 50;

-- name: GetSpaceByNameOrShortIDForUser :one
SELECT s.*
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE (s.owner_id = $2 OR sm.user_id = $2)
  AND (LOWER(s.name) = LOWER($1) OR LOWER(s.short_id) = LOWER($1))
LIMIT 1;
