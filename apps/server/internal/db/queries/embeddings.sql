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
