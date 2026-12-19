-- name: SaveEmailConfirmation :exec
INSERT INTO email_confirmations (user_id, code_hash, expires_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO UPDATE
SET code_hash = EXCLUDED.code_hash, expires_at = EXCLUDED.expires_at, attempts = 0, created_at = now();

-- name: TryEmailConfirmation :one
-- Conta a tentativa e devolve o código na mesma consulta: tentativas simultâneas não furam o teto.
UPDATE email_confirmations
SET attempts = attempts + 1
WHERE user_id = $1 AND expires_at > now() AND attempts < sqlc.arg(max_attempts)::int
RETURNING code_hash;

-- name: DeleteEmailConfirmation :exec
DELETE FROM email_confirmations WHERE user_id = $1;

-- name: DeleteExpiredEmailConfirmations :execrows
DELETE FROM email_confirmations WHERE expires_at < now();

-- name: MarkEmailVerified :one
-- Quem já provou mantém a data da primeira vez.
UPDATE users
SET email_verified_at = coalesce(email_verified_at, now()), updated_at = now()
WHERE id = $1 AND deleted_at IS NULL
RETURNING *;
