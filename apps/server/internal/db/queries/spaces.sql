-- name: CreateSpace :one
INSERT INTO spaces (short_id, owner_id, name, icon, is_inbox, visibility, sort_order)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListSpacesForUser :many
SELECT
    s.*,
    (SELECT COUNT(*)::int FROM items i WHERE i.space_id = s.id) AS item_count,
    (SELECT COUNT(*)::int FROM items i WHERE i.space_id = s.id AND i.canvas_placed = FALSE) AS unplaced_count
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $1
WHERE s.owner_id = $1 OR sm.user_id = $1
ORDER BY s.is_inbox DESC, s.sort_order ASC, s.created_at ASC;

-- name: ListWritableSpacesForUser :many
SELECT
    s.*,
    (SELECT COUNT(*)::int FROM items i WHERE i.space_id = s.id) AS item_count,
    (SELECT COUNT(*)::int FROM items i WHERE i.space_id = s.id AND i.canvas_placed = FALSE) AS unplaced_count
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $1
WHERE s.owner_id = $1 OR sm.role = 'editor'
ORDER BY s.is_inbox DESC, s.sort_order ASC, s.created_at ASC;

-- name: GetSpaceForUser :one
SELECT
    s.*,
    (SELECT COUNT(*)::int FROM items i WHERE i.space_id = s.id) AS item_count,
    (SELECT COUNT(*)::int FROM items i WHERE i.space_id = s.id AND i.canvas_placed = FALSE) AS unplaced_count
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE s.id = $1 AND (s.owner_id = $2 OR sm.user_id = $2);

-- name: GetSpaceWritableByUser :one
SELECT
    s.*,
    (SELECT COUNT(*)::int FROM items i WHERE i.space_id = s.id) AS item_count,
    (SELECT COUNT(*)::int FROM items i WHERE i.space_id = s.id AND i.canvas_placed = FALSE) AS unplaced_count
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE s.id = $1 AND (s.owner_id = $2 OR sm.role = 'editor');

-- name: GetInboxSpace :one
SELECT * FROM spaces
WHERE owner_id = $1 AND is_inbox = TRUE
LIMIT 1;

-- name: UpdateSpace :one
UPDATE spaces
SET
    name = COALESCE(sqlc.narg('name'), name),
    icon = COALESCE(sqlc.narg('icon'), icon),
    visibility = COALESCE(sqlc.narg('visibility'), visibility),
    sort_order = COALESCE(sqlc.narg('sort_order'), sort_order),
    updated_at = NOW()
WHERE id = $1 AND owner_id = $2
RETURNING *;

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
