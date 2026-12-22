-- name: CreateSection :one
INSERT INTO sections (short_id, space_id, title, x, y, width, height, color, z_index)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: ListSectionsBySpace :many
SELECT * FROM sections
WHERE space_id = $1
ORDER BY z_index ASC, created_at ASC;

-- name: GetSectionForUser :one
SELECT sec.*
FROM sections sec
JOIN spaces s ON s.id = sec.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE sec.id = $1 AND (s.owner_id = $2 OR sm.user_id = $2);

-- name: GetSectionWritableByUser :one
SELECT sec.*
FROM sections sec
JOIN spaces s ON s.id = sec.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE sec.id = $1 AND (s.owner_id = $2 OR sm.role = 'editor');

-- name: GetSectionByShortIDForUser :one
SELECT sec.*
FROM sections sec
JOIN spaces s ON s.id = sec.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $2
WHERE sec.short_id = $1 AND (s.owner_id = $2 OR sm.user_id = $2);

-- name: UpdateSectionScoped :one
UPDATE sections
SET
    title = COALESCE(sqlc.narg('title'), title),
    x = COALESCE(sqlc.narg('x'), x),
    y = COALESCE(sqlc.narg('y'), y),
    width = COALESCE(sqlc.narg('width'), width),
    height = COALESCE(sqlc.narg('height'), height),
    color = COALESCE(sqlc.narg('color'), color),
    z_index = COALESCE(sqlc.narg('z_index'), z_index),
    updated_at = NOW()
WHERE id = $1 AND space_id = $2
RETURNING *;

-- name: UpdateSectionForUser :one
UPDATE sections sec
SET
    title = COALESCE(sqlc.narg('title'), sec.title),
    x = COALESCE(sqlc.narg('x'), sec.x),
    y = COALESCE(sqlc.narg('y'), sec.y),
    width = COALESCE(sqlc.narg('width'), sec.width),
    height = COALESCE(sqlc.narg('height'), sec.height),
    color = COALESCE(sqlc.narg('color'), sec.color),
    z_index = COALESCE(sqlc.narg('z_index'), sec.z_index),
    updated_at = NOW()
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = sqlc.arg('user_id')
WHERE sec.id = sqlc.arg('id')
  AND s.id = sec.space_id
  AND (s.owner_id = sqlc.arg('user_id') OR sm.role = 'editor')
RETURNING sec.*;

-- name: DeleteSectionScoped :execrows
DELETE FROM sections WHERE id = $1 AND space_id = $2;
