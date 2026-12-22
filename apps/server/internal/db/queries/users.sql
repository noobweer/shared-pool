-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: CreateUser :one
INSERT INTO users (email, password_hash, display_name, role)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE LOWER(email) = LOWER($1);

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: LockUserForUpdate :one
SELECT id FROM users WHERE id = $1 FOR UPDATE;

-- name: UpdateUserDisplayName :one
UPDATE users
SET display_name = $2, updated_at = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdateUserPasswordHash :exec
UPDATE users
SET password_hash = $2, updated_at = NOW()
WHERE id = $1;

-- name: CreateSession :one
INSERT INTO sessions (token_hash, user_id, expires_at)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetUserBySessionHash :one
SELECT u.*
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.expires_at > NOW();

-- name: DeleteSession :one
DELETE FROM sessions WHERE token_hash = $1 RETURNING user_id;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= NOW();

-- name: CreateInvite :one
INSERT INTO invites (code, created_by, expires_at)
VALUES ($1, $2, $3)
RETURNING *;

-- name: CountActiveInvitesByCreator :one
SELECT COUNT(*)::int FROM invites
WHERE created_by = $1 AND used_by IS NULL AND expires_at > NOW();

-- name: CheckInviteValid :one
SELECT code FROM invites
WHERE code = $1 AND used_by IS NULL AND expires_at > NOW();

-- name: LockValidInvite :one
SELECT code FROM invites
WHERE code = $1 AND used_by IS NULL AND expires_at > NOW()
FOR UPDATE;

-- name: ClaimInvite :one
UPDATE invites
SET used_by = $2, used_at = NOW()
WHERE code = $1 AND used_by IS NULL AND expires_at > NOW()
RETURNING code;

-- name: ListInvitesByCreator :many
SELECT * FROM invites
WHERE created_by = $1
ORDER BY created_at DESC
LIMIT 20;

-- name: DeleteInvite :execrows
DELETE FROM invites
WHERE code = $1 AND created_by = $2;

-- name: CreateAPIToken :one
INSERT INTO api_tokens (user_id, name, token_hash, prefix)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: CountAPITokens :one
SELECT COUNT(*)::int FROM api_tokens WHERE user_id = $1;

-- name: ListAPITokens :many
SELECT id, user_id, name, prefix, last_used_at, created_at
FROM api_tokens
WHERE user_id = $1
ORDER BY created_at DESC;

-- name: DeleteAPIToken :one
DELETE FROM api_tokens
WHERE id = $1 AND user_id = $2
RETURNING token_hash;

-- name: GetUserByAPITokenHash :one
SELECT u.*
FROM api_tokens t
JOIN users u ON u.id = t.user_id
WHERE t.token_hash = $1;

-- name: TouchAPIToken :exec
UPDATE api_tokens
SET last_used_at = NOW()
WHERE token_hash = $1
  AND (last_used_at IS NULL OR last_used_at < NOW() - INTERVAL '5 minutes');

-- name: GetUserByTelegramID :one
SELECT * FROM users WHERE telegram_user_id = $1;

-- name: LinkTelegramUser :execrows
UPDATE users SET telegram_user_id = $2, updated_at = NOW()
WHERE id = $1 AND telegram_user_id IS NULL;

-- name: UnlinkTelegramUser :exec
UPDATE users SET telegram_user_id = NULL, updated_at = NOW() WHERE id = $1;
