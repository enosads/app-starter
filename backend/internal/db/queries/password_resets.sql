-- name: CreatePasswordReset :one
INSERT INTO password_resets (user_id, code_hash, expires_at)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetActivePasswordReset :one
SELECT * FROM password_resets
WHERE user_id = $1
  AND used_at IS NULL
  AND expires_at > now()
ORDER BY created_at DESC
LIMIT 1;

-- name: IncrementResetAttempts :one
UPDATE password_resets
SET attempts = attempts + 1
WHERE id = $1
RETURNING attempts;

-- name: MarkPasswordResetUsed :exec
UPDATE password_resets
SET used_at = now()
WHERE id = $1;

-- name: InvalidateUserPasswordResets :exec
UPDATE password_resets
SET used_at = now()
WHERE user_id = $1 AND used_at IS NULL;

-- name: DeleteExpiredPasswordResets :execrows
DELETE FROM password_resets WHERE expires_at < now() - interval '7 days';
