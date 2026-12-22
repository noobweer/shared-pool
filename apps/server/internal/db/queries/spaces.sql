-- name: CreateSpace :one
INSERT INTO spaces (short_id, owner_id, name, icon, is_inbox, visibility, sort_order)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListSpacesForUser :many
SELECT
    s.*,
    COALESCE(c.item_count, 0)::int AS item_count,
    COALESCE(c.unplaced_count, 0)::int AS unplaced_count
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $1
LEFT JOIN (
    SELECT
        space_id,
        COUNT(*)::int AS item_count,
        COUNT(*) FILTER (WHERE canvas_placed = FALSE)::int AS unplaced_count
    FROM items
    GROUP BY space_id
) c ON c.space_id = s.id
WHERE s.owner_id = $1 OR sm.user_id = $1
ORDER BY s.is_inbox DESC, s.sort_order ASC, s.created_at ASC;

-- name: ListWritableSpacesForUser :many
SELECT
    s.*,
    COALESCE(c.item_count, 0)::int AS item_count,
    COALESCE(c.unplaced_count, 0)::int AS unplaced_count
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $1
LEFT JOIN (
    SELECT
        space_id,
        COUNT(*)::int AS item_count,
        COUNT(*) FILTER (WHERE canvas_placed = FALSE)::int AS unplaced_count
    FROM items
    GROUP BY space_id
) c ON c.space_id = s.id
WHERE s.owner_id = $1 OR sm.role = 'editor'
ORDER BY s.is_inbox DESC, s.sort_order ASC, s.created_at ASC;

-- name: GetSpaceReadable :one
SELECT s.*
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE s.id = $1 AND (s.owner_id = $2 OR sm.user_id = $2);

-- name: GetSpaceWritable :one
SELECT s.*
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE s.id = $1 AND (s.owner_id = $2 OR sm.role = 'editor');

-- name: GetSpaceForUser :one
SELECT
    s.*,
    COALESCE(c.item_count, 0)::int AS item_count,
    COALESCE(c.unplaced_count, 0)::int AS unplaced_count
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
LEFT JOIN LATERAL (
    SELECT
        COUNT(*)::int AS item_count,
        COUNT(*) FILTER (WHERE i.canvas_placed = FALSE)::int AS unplaced_count
    FROM items i
    WHERE i.space_id = s.id
) c ON TRUE
WHERE s.id = $1 AND (s.owner_id = $2 OR sm.user_id = $2);

-- name: GetSpaceWritableByUser :one
SELECT
    s.*,
    COALESCE(c.item_count, 0)::int AS item_count,
    COALESCE(c.unplaced_count, 0)::int AS unplaced_count
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
LEFT JOIN LATERAL (
    SELECT
        COUNT(*)::int AS item_count,
        COUNT(*) FILTER (WHERE i.canvas_placed = FALSE)::int AS unplaced_count
    FROM items i
    WHERE i.space_id = s.id
) c ON TRUE
WHERE s.id = $1 AND (s.owner_id = $2 OR sm.role = 'editor');

-- name: GetSpaceForUpdate :one
SELECT *
FROM spaces
WHERE id = $1
FOR UPDATE;

-- name: GetInboxSpace :one
SELECT * FROM spaces
WHERE owner_id = $1 AND is_inbox = TRUE
ORDER BY created_at ASC
LIMIT 1;

-- name: UpdateSpace :one
UPDATE spaces
SET
    name = COALESCE(sqlc.narg('name'), name),
    icon = COALESCE(sqlc.narg('icon'), icon),
    visibility = COALESCE(sqlc.narg('visibility'), visibility),
    sort_order = COALESCE(sqlc.narg('sort_order'), sort_order),
    updated_at = NOW()
FROM (
    SELECT
        COUNT(*)::int AS item_count,
        COUNT(*) FILTER (WHERE i.canvas_placed = FALSE)::int AS unplaced_count
    FROM items i
    WHERE i.space_id = $1
) counts
WHERE spaces.id = $1 AND spaces.owner_id = $2
RETURNING spaces.*, counts.item_count, counts.unplaced_count;

-- name: ListSpaceMediaPaths :many
SELECT media_path, thumb_path
FROM items
WHERE space_id = $1 AND (media_path <> '' OR thumb_path <> '');

-- name: DeleteSpace :execrows
DELETE FROM spaces
WHERE id = $1 AND owner_id = $2 AND is_inbox = FALSE;

-- name: ListSpaceAudience :many
SELECT owner_id AS user_id FROM spaces WHERE id = $1
UNION
SELECT user_id FROM space_members WHERE space_id = $1;
