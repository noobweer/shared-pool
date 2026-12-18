-- name: CreateItem :one
INSERT INTO items (
    short_id, space_id, section_id, created_by, kind,
    url, canonical_url, domain, title, ai_summary,
    user_note, user_note_en, tags, media_path, thumb_path,
    media_width, media_height, canvas_placed, canvas_x, canvas_y, canvas_w,
    enrichment_status, raw_meta
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10,
    $11, $12, $13, $14, $15,
    $16, $17, $18, $19, $20, $21,
    $22, $23
)
RETURNING *;

-- name: FindDuplicateByCanonicalURL :one
SELECT i.*, s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
WHERE i.created_by = $1 AND i.canonical_url = $2
ORDER BY i.created_at DESC
LIMIT 1;

-- name: GetItemByIDForUser :one
SELECT i.*, s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE i.id = $1 AND (s.owner_id = $2 OR sm.user_id = $2);

-- name: GetItemByShortIDForUser :one
SELECT i.*, s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE i.short_id = $1 AND (s.owner_id = $2 OR sm.user_id = $2);

-- name: ListItems :many
SELECT i.*, s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = sqlc.arg('user_id')
WHERE (s.owner_id = sqlc.arg('user_id') OR sm.user_id = sqlc.arg('user_id'))
  AND (sqlc.narg('space_id')::uuid IS NULL OR i.space_id = sqlc.narg('space_id'))
  AND (sqlc.narg('kind')::text IS NULL OR i.kind = sqlc.narg('kind'))
  AND (sqlc.narg('tag')::text IS NULL OR sqlc.narg('tag')::text = ANY(i.tags))
  AND (
      sqlc.narg('query')::text IS NULL
      OR sqlc.narg('query')::text = ''
      OR i.search_vector @@ websearch_to_tsquery('simple', sqlc.narg('query'))
      OR i.title ILIKE '%' || sqlc.narg('query') || '%'
      OR i.user_note ILIKE '%' || sqlc.narg('query') || '%'
      OR i.domain ILIKE '%' || sqlc.narg('query') || '%'
      OR EXISTS (SELECT 1 FROM unnest(i.tags) t WHERE t ILIKE '%' || sqlc.narg('query') || '%')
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
    title = COALESCE(sqlc.narg('title'), title),
    user_note = COALESCE(sqlc.narg('user_note'), user_note),
    tags = COALESCE(sqlc.narg('tags'), tags),
    canvas_placed = COALESCE(sqlc.narg('canvas_placed'), canvas_placed),
    canvas_x = COALESCE(sqlc.narg('canvas_x'), canvas_x),
    canvas_y = COALESCE(sqlc.narg('canvas_y'), canvas_y),
    canvas_w = COALESCE(sqlc.narg('canvas_w'), canvas_w),
    updated_at = NOW()
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: DeleteItem :exec
DELETE FROM items WHERE id = $1;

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

-- name: UpdateItemCanvasPlacement :one
UPDATE items
SET
    section_id = $2,
    canvas_placed = $3,
    canvas_x = $4,
    canvas_y = $5,
    canvas_w = $6,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: MoveItemToSpaceAndSection :one
UPDATE items
SET
    space_id = $2,
    section_id = $3,
    canvas_placed = $4,
    updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: ListPendingEnrichmentItems :many
SELECT * FROM items
WHERE enrichment_status = 'pending'
ORDER BY created_at ASC
LIMIT $1;

-- name: CountPendingEnrichment :one
SELECT COUNT(*)::int FROM items WHERE enrichment_status IN ('pending', 'processing');

-- name: MarkItemsProcessing :exec
UPDATE items
SET enrichment_status = 'processing', updated_at = NOW()
WHERE id = ANY($1::uuid[]);

-- name: UpdateItemEnrichment :exec
UPDATE items
SET
    title = CASE WHEN sqlc.arg('title')::text <> '' THEN sqlc.arg('title')::text ELSE title END,
    ai_summary = CASE WHEN kind = 'youtube' THEN '' ELSE sqlc.arg('ai_summary')::text END,
    user_note_en = sqlc.arg('user_note_en')::text,
    tags = sqlc.arg('tags')::text[],
    enrichment_status = sqlc.arg('enrichment_status')::text,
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
SELECT i.*, s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE i.section_id = $1 AND (s.owner_id = $2 OR sm.user_id = $2)
ORDER BY i.canvas_y ASC, i.canvas_x ASC, i.created_at DESC
LIMIT 50;

-- name: GetSpaceByNameOrShortIDForUser :one
SELECT *
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE (s.owner_id = $2 OR sm.user_id = $2)
  AND (LOWER(s.name) = LOWER($1) OR LOWER(s.short_id) = LOWER($1))
LIMIT 1;


