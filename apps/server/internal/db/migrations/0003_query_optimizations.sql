-- +goose Up
-- +goose NO TRANSACTION
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_space_members_user_id ON space_members(user_id);

DROP INDEX CONCURRENTLY IF EXISTS idx_users_lower_email;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM users GROUP BY LOWER(email) HAVING COUNT(*) > 1) THEN
        RAISE EXCEPTION 'Cannot create idx_users_lower_email_uniq: duplicate case-insensitive emails exist in users table';
    END IF;
    IF EXISTS (SELECT 1 FROM spaces WHERE is_inbox = TRUE GROUP BY owner_id HAVING COUNT(*) > 1) THEN
        RAISE EXCEPTION 'Cannot create idx_spaces_owner_inbox: multiple inbox spaces exist for the same owner_id';
    END IF;
END $$;
-- +goose StatementEnd

CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS idx_users_lower_email_uniq ON users(LOWER(email));

CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS idx_spaces_owner_inbox ON spaces(owner_id) WHERE is_inbox = TRUE;

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_invites_created_by_created_at ON invites(created_by, created_at DESC);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_space_created_at ON items(space_id, created_at DESC);
DROP INDEX CONCURRENTLY IF EXISTS idx_items_space_id;

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_space_unplaced ON items(space_id) WHERE canvas_placed = FALSE;

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_section_canvas ON items(section_id, canvas_y ASC, canvas_x ASC) WHERE section_id IS NOT NULL;
DROP INDEX CONCURRENTLY IF EXISTS idx_items_section_id;

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_enrichment_pending ON items(created_at ASC, created_by) WHERE enrichment_status = 'pending';
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_enrichment_user_pending ON items(created_by, created_at ASC) WHERE enrichment_status = 'pending';
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_enrichment_processing ON items(updated_at) WHERE enrichment_status = 'processing';
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_enrichment_user_active ON items(created_by) WHERE enrichment_status IN ('pending', 'processing');

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_sections_space_order ON sections(space_id, z_index ASC, created_at ASC);
DROP INDEX CONCURRENTLY IF EXISTS idx_sections_space_id;

-- +goose Down
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_sections_space_id ON sections(space_id);
DROP INDEX CONCURRENTLY IF EXISTS idx_sections_space_order;

DROP INDEX CONCURRENTLY IF EXISTS idx_items_enrichment_user_active;
DROP INDEX CONCURRENTLY IF EXISTS idx_items_enrichment_processing;
DROP INDEX CONCURRENTLY IF EXISTS idx_items_enrichment_user_pending;
DROP INDEX CONCURRENTLY IF EXISTS idx_items_enrichment_pending;

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_section_id ON items(section_id);
DROP INDEX CONCURRENTLY IF EXISTS idx_items_section_canvas;

DROP INDEX CONCURRENTLY IF EXISTS idx_items_space_unplaced;

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_items_space_id ON items(space_id);
DROP INDEX CONCURRENTLY IF EXISTS idx_items_space_created_at;

DROP INDEX CONCURRENTLY IF EXISTS idx_invites_created_by_created_at;

DROP INDEX CONCURRENTLY IF EXISTS idx_spaces_owner_inbox;

DROP INDEX CONCURRENTLY IF EXISTS idx_users_lower_email_uniq;
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_users_lower_email ON users(LOWER(email));

DROP INDEX CONCURRENTLY IF EXISTS idx_space_members_user_id;
