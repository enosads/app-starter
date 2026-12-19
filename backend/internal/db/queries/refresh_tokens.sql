-- name: CreateRefreshToken :one
INSERT INTO refresh_tokens (user_id, token_hash, expires_at)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetRefreshTokenByHash :one
SELECT * FROM refresh_tokens
WHERE token_hash = $1;

-- name: LockRefreshToken :one
-- Trava a linha até o fim da transação: renovações simultâneas do mesmo token entram em fila.
SELECT * FROM refresh_tokens
WHERE token_hash = $1
FOR UPDATE;

-- name: SupersedeRefreshToken :execrows
-- Só alcança o token que ninguém usou. Zero linhas quer dizer que ele já foi trocado ou revogado.
UPDATE refresh_tokens
SET revoked_at = now(), superseded = true
WHERE id = $1 AND revoked_at IS NULL;

-- name: RotateRefreshToken :exec
UPDATE refresh_tokens
SET revoked_at = now(), replaced_by = $2
WHERE id = $1;

-- name: RevokeRefreshToken :exec
UPDATE refresh_tokens
SET revoked_at = now()
WHERE id = $1;

-- name: RevokeUserRefreshTokens :exec
UPDATE refresh_tokens
SET revoked_at = now()
WHERE user_id = $1 AND revoked_at IS NULL;

-- name: DeleteExpiredRefreshTokens :execrows
DELETE FROM refresh_tokens
WHERE expires_at < now() - interval '7 days';
