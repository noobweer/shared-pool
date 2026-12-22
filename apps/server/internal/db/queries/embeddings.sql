-- name: ListPendingEmbeddingsForNextUser :many
SELECT i.*
FROM items i
WHERE i.created_by = (
    SELECT created_by
    FROM items
    WHERE embedding_status = 'pending'
      AND enrichment_status IN ('done', 'failed', 'skipped')
    ORDER BY created_at ASC
    LIMIT 1
)
  AND i.embedding_status = 'pending'
  AND i.enrichment_status IN ('done', 'failed', 'skipped')
ORDER BY i.created_at ASC
LIMIT $1;

-- name: MarkEmbeddingsProcessing :exec
UPDATE items
SET embedding_status = 'processing', updated_at = NOW()
WHERE id = ANY($1::uuid[]);

-- name: ReapStuckProcessingEmbeddings :execrows
UPDATE items
SET embedding_status = 'pending', updated_at = NOW()
WHERE embedding_status = 'processing'
  AND updated_at < NOW() - INTERVAL '10 minutes';

-- name: SetItemEmbedding :exec
UPDATE items
SET
    embedding = sqlc.arg('embedding')::vector(768),
    embedding_model = sqlc.arg('embedding_model')::text,
    embedding_status = 'done',
    embedding_updated_at = NOW(),
    updated_at = NOW()
WHERE id = sqlc.arg('id');

-- name: MarkItemEmbeddingStatus :exec
UPDATE items
SET
    embedding_status = sqlc.arg('embedding_status')::text,
    updated_at = NOW()
WHERE id = sqlc.arg('id');

-- name: ResetItemEmbeddingPending :exec
UPDATE items
SET
    embedding_status = 'pending',
    updated_at = NOW()
WHERE id = $1;

-- name: ResetAllEmbeddingsPending :execrows
UPDATE items
SET
    embedding_status = 'pending',
    updated_at = NOW()
WHERE embedding_status <> 'pending' OR embedding IS NULL OR embedding_model <> $1;

-- name: CountPendingEmbeddingsForUser :one
SELECT COUNT(*)::int FROM items
WHERE created_by = $1
  AND embedding_status IN ('pending', 'processing');

-- name: ListItemMediaPaths :many
SELECT media_path, thumb_path
FROM items
WHERE media_path <> '' OR thumb_path <> '';

-- name: SearchItemsSemantic :many
SELECT sqlc.embed(i),
       s.name AS space_name,
       s.short_id AS space_short_id,
       (1 - (i.embedding <=> sqlc.arg('query_embedding')::vector(768)))::float8 AS similarity
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = sqlc.arg('user_id')
WHERE (s.owner_id = sqlc.arg('user_id') OR sm.user_id = sqlc.arg('user_id'))
  AND (sqlc.narg('space_id')::uuid IS NULL OR i.space_id = sqlc.narg('space_id'))
  AND (sqlc.narg('kind')::text IS NULL OR i.kind = sqlc.narg('kind'))
  AND (sqlc.narg('tag')::text IS NULL OR sqlc.narg('tag')::text = ANY(i.tags))
  AND i.embedding_status = 'done'
  AND i.embedding IS NOT NULL
  AND i.embedding_model = sqlc.arg('embedding_model')::text
ORDER BY i.embedding <=> sqlc.arg('query_embedding')::vector(768)
LIMIT sqlc.arg('limit_count');

-- name: FindSimilarItemsForUser :many
WITH target AS (
    SELECT i.id, i.embedding, i.embedding_model
    FROM items i
    JOIN spaces s ON s.id = i.space_id
    LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = sqlc.arg('user_id')
    WHERE i.id = sqlc.arg('item_id')
      AND (s.owner_id = sqlc.arg('user_id') OR sm.user_id = sqlc.arg('user_id'))
      AND i.embedding_status = 'done'
      AND i.embedding IS NOT NULL
      AND (sqlc.arg('embedding_model')::text = '' OR i.embedding_model = sqlc.arg('embedding_model')::text)
)
SELECT sqlc.embed(i),
       s.name AS space_name,
       s.short_id AS space_short_id,
       (1 - (i.embedding <=> t.embedding))::float8 AS similarity
FROM target t
CROSS JOIN items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = sqlc.arg('user_id')
WHERE i.id <> t.id
  AND (s.owner_id = sqlc.arg('user_id') OR sm.user_id = sqlc.arg('user_id'))
  AND i.embedding_status = 'done'
  AND i.embedding IS NOT NULL
  AND i.embedding_model = t.embedding_model
  AND (1 - (i.embedding <=> t.embedding))::float8 >= sqlc.arg('min_similarity')::float8
ORDER BY i.embedding <=> t.embedding
LIMIT sqlc.arg('limit_count');

-- name: FindDuplicateByMediaSHA256 :one
SELECT sqlc.embed(i), s.name AS space_name, s.short_id AS space_short_id
FROM items i
JOIN spaces s ON s.id = i.space_id
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = $1
WHERE i.created_by = $1
  AND i.media_sha256 = $2
  AND (s.owner_id = $1 OR sm.user_id = $1)
ORDER BY i.created_at DESC
LIMIT 1;

-- name: ComputeSpaceEmbeddingCentroids :many
SELECT s.id AS space_id,
       s.name AS space_name,
       COUNT(i.id)::int AS item_count,
       AVG(i.embedding)::vector(768) AS centroid
FROM spaces s
LEFT JOIN space_members sm ON sm.space_id = s.id AND sm.user_id = sqlc.arg('user_id')
JOIN items i ON i.space_id = s.id
WHERE (s.owner_id = sqlc.arg('user_id') OR sm.role = 'editor')
  AND s.is_inbox = FALSE
  AND i.embedding_status = 'done'
  AND i.embedding IS NOT NULL
  AND i.embedding_model = sqlc.arg('embedding_model')::text
GROUP BY s.id, s.name
HAVING COUNT(i.id) >= 3
ORDER BY s.name ASC;




