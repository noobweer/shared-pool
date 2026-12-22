-- +goose Up
-- +goose NO TRANSACTION
CREATE EXTENSION IF NOT EXISTS vector;

ALTER TABLE items ADD COLUMN IF NOT EXISTS media_sha256 TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN IF NOT EXISTS embedding vector(768);
ALTER TABLE items ADD COLUMN IF NOT EXISTS embedding_status TEXT NOT NULL DEFAULT 'pending';
ALTER TABLE items ADD COLUMN IF NOT EXISTS embedding_model TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN IF NOT EXISTS embedding_updated_at TIMESTAMPTZ;

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'items_embedding_status_check' AND conrelid = 'items'::regclass
    ) THEN
        ALTER TABLE items ADD CONSTRAINT items_embedding_status_check
            CHECK (embedding_status IN ('pending', 'processing', 'done', 'failed', 'skipped'));
    END IF;
END $$;
-- +goose StatementEnd

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_media_path ON items(media_path) WHERE media_path <> '';
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_thumb_path ON items(thumb_path) WHERE thumb_path <> '';
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_media_sha256 ON items(created_by, media_sha256) WHERE media_sha256 <> '';
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_embedding_pending ON items(created_at ASC, created_by) WHERE embedding_status = 'pending' AND enrichment_status IN ('done', 'failed', 'skipped');
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_embedding_processing ON items(updated_at) WHERE embedding_status = 'processing';
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_embedding_hnsw ON items USING hnsw (embedding vector_cosine_ops) WITH (m = 16, ef_construction = 64);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_items_embedding_hnsw;
DROP INDEX CONCURRENTLY IF EXISTS idx_items_embedding_processing;
DROP INDEX CONCURRENTLY IF EXISTS idx_items_embedding_pending;
DROP INDEX CONCURRENTLY IF EXISTS idx_items_media_sha256;
DROP INDEX CONCURRENTLY IF EXISTS idx_items_thumb_path;
DROP INDEX CONCURRENTLY IF EXISTS idx_items_media_path;

ALTER TABLE items DROP CONSTRAINT IF EXISTS items_embedding_status_check;
ALTER TABLE items DROP COLUMN IF EXISTS embedding_updated_at;
ALTER TABLE items DROP COLUMN IF EXISTS embedding_model;
ALTER TABLE items DROP COLUMN IF EXISTS embedding_status;
ALTER TABLE items DROP COLUMN IF EXISTS embedding;
ALTER TABLE items DROP COLUMN IF EXISTS media_sha256;
