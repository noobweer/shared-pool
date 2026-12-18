-- +goose Up
-- +goose StatementBegin
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_single_owner ON users (role) WHERE role = 'owner';
CREATE INDEX IF NOT EXISTS idx_users_lower_email ON users (LOWER(email));
CREATE INDEX IF NOT EXISTS idx_items_media_path ON items (media_path) WHERE media_path <> '';
CREATE INDEX IF NOT EXISTS idx_items_thumb_path ON items (thumb_path) WHERE thumb_path <> '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_items_thumb_path;
DROP INDEX IF EXISTS idx_items_media_path;
DROP INDEX IF EXISTS idx_users_lower_email;
DROP INDEX IF EXISTS idx_users_single_owner;
-- +goose StatementEnd
